package buildcache

import (
	"fmt"
	"os"
	"path/filepath"
)

// Docker mounts the caches when it starts the container of a job: where that
// does not work the job itself fails. So the runner tries it once with a
// container of its own, before any job depends on it.

// Probed is the answer of OpProbe.
type Probed struct {
	// Mount is a cache to try, to be ended like the one of a job.
	Mount Mount `json:"mount"`
	// Options are further options for every mount.
	Options string `json:"options"`
}

const probeFile = "kept"

// Probe prepares a small cache for Try.
func (s *Store) Probe(task string) (*Probed, error) {
	if !idRe.MatchString(task) {
		return nil, fmt.Errorf("invalid task id %q", task)
	}
	base := "w/" + task + "/"
	m := Mount{Tool: "probe", Lower: []string{base + "l"}, Upper: base + "u", Work: base + "w"}
	for _, d := range []string{m.Lower[0], m.Upper, m.Work} {
		if err := os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(d)), 0o755); err != nil { //nolint:gosec // as the ones of a job
			return nil, fmt.Errorf("work folder: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.root, filepath.FromSlash(m.Lower[0]), probeFile), []byte("1"), 0o644); err != nil { //nolint:gosec // as the ones of a job
		return nil, fmt.Errorf("work folder: %w", err)
	}
	out := &Probed{Mount: m}
	// Some kernels have these on: a layer would then hold references to the
	// ones below instead of the files, and could not be merged. Older ones do
	// not know the options.
	for _, o := range []string{"redirect_dir", "metacopy"} {
		if _, err := os.Stat("/sys/module/overlay/parameters/" + o); err == nil {
			out.Options += "," + o + "=off"
		}
	}
	return out, nil
}

// Try does in dir, a mounted probe, what the tools do in their caches.
func Try(dir string) error {
	kept, added := filepath.Join(dir, probeFile), filepath.Join(dir, "added")
	if data, err := os.ReadFile(kept); err != nil {
		return err
	} else if string(data) != "1" {
		return fmt.Errorf("%s: unexpected content", kept)
	}
	if err := os.WriteFile(kept, []byte("2"), 0o600); err != nil {
		return err
	}
	if err := os.Mkdir(added, 0o700); err != nil {
		return err
	}
	if err := os.Rename(kept, filepath.Join(added, probeFile)); err != nil {
		return err
	}
	return os.RemoveAll(added)
}
