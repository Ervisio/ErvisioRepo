package buildcache

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// maxStack is where a cache is not mounted any more, and given up when its
// layers cannot be merged: the options of the mount would not fit in one page.
const maxStack = 20

// mergeLayers replaces the caches of a repository that have too many layers
// with a single one, made of hard links: nothing is copied. A job may start
// or save meanwhile.
func (s *Store) mergeLayers(repo string) error {
	for {
		task := "merge-" + newID()
		dirs, err := s.leaseDeep(repo, task)
		if err != nil || dirs == nil {
			return err
		}
		err = s.mergeStack(repo, task, dirs)
		if eerr := s.End(task); err == nil {
			err = eerr
		}
		if err != nil {
			return err
		}
	}
}

// leaseDeep reserves the layers of a cache that has too many; nil when none
// has.
func (s *Store) leaseDeep(repo, task string) ([]string, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	idx, err := s.load(repo)
	if err != nil {
		return nil, err
	}
	mergeable := canReadLayers(s.root)
	changed := false
	for _, e := range idx.Entries {
		for name, p := range e.Parts {
			if len(p.Dirs) <= maxLayers {
				continue
			}
			if !mergeable {
				if len(p.Dirs) > maxStack {
					delete(e.Parts, name)
					changed = true
				}
				continue
			}
			if err := os.MkdirAll(s.work(task), 0o700); err != nil {
				return nil, fmt.Errorf("work folder: %w", err)
			}
			if err := s.saveLease(task, &lease{Repository: repo, Tools: map[string]*part{name: p}}); err != nil {
				return nil, fmt.Errorf("lease: %w", err)
			}
			return slices.Clone(p.Dirs), nil
		}
	}
	if changed {
		return nil, s.save(repo, idx)
	}
	return nil, nil
}

func (s *Store) mergeStack(repo, task string, dirs []string) error {
	srcs := make([]string, len(dirs))
	for i, d := range dirs {
		srcs[i] = s.content(repo, d)
	}
	id := newID()
	staged := filepath.Join(s.work(task), "n", id)
	if err := os.MkdirAll(staged, 0o700); err != nil {
		return err
	}
	if err := mergeDirs(filepath.Join(staged, "data"), srcs); err != nil {
		return fmt.Errorf("merge layers: %w", err)
	}
	size, err := sizeOf(filepath.Join(staged, "data"))
	if err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	idx, err := s.load(repo)
	if err != nil {
		return err
	}
	used := false
	for _, e := range idx.Entries {
		for _, p := range e.Parts {
			if n := len(p.Dirs) - len(dirs); n >= 0 && slices.Equal(p.Dirs[n:], dirs) {
				p.Dirs = append(slices.Clone(p.Dirs[:n]), id)
				used = true
			}
		}
	}
	if !used {
		return nil
	}
	if err := os.Rename(staged, s.pool(repo, id)); err != nil {
		return fmt.Errorf("store merged layer: %w", err)
	}
	idx.Sizes[id] = size
	_, leased := s.leases(task)
	s.sweep(repo, idx, leased[repo])
	return s.save(repo, idx)
}

// mergeDirs builds in dst what OverlayFS shows for srcs, the newest first.
// The files are immutable: they are linked, not copied.
func mergeDirs(dst string, srcs []string) error {
	first, err := os.Lstat(srcs[0])
	if err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return err
	}
	// dirs lists the layers that contribute to a folder; a closed name is
	// settled, nothing below shows through.
	type found struct {
		dirs   []string
		closed bool
	}
	names := map[string]*found{}
	var order []string
	for _, src := range srcs {
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(src, e.Name())
			f := names[e.Name()]
			if f != nil && f.closed {
				continue
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if f != nil && !info.IsDir() {
				// Something deleted or replaced by a folder higher up.
				f.closed = true
				continue
			}
			if f == nil {
				f = &found{}
				names[e.Name()] = f
			}
			switch {
			case info.IsDir():
				if f.dirs == nil {
					order = append(order, e.Name())
				}
				f.dirs = append(f.dirs, p)
				f.closed = opaque(p)
			case whiteout(info):
				f.closed = true
			default:
				f.closed = true
				if err := os.Link(p, filepath.Join(dst, e.Name())); err != nil {
					return err
				}
			}
		}
	}
	for _, name := range order {
		if err := mergeDirs(filepath.Join(dst, name), names[name].dirs); err != nil {
			return err
		}
	}
	chown(dst, first)
	if err := os.Chmod(dst, first.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(dst, longAgo, first.ModTime())
}
