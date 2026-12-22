// Package buildcache keeps the caches of the jobs of a repository on the
// machine of the runner, between one job and the next.
//
// Two kinds of folders are kept. The download and compile caches of the
// tools (see Tools) are stacks of immutable layers: a job in a container
// mounts them with OverlayFS and what it adds lands in a layer of its own.
// Build folders inside the workspace (Cargo's target, folders listed in the
// repository settings) are immutable snapshots: a job works on a copy.
//
// Nothing a job does touches what is stored (see dropUnchanged for times). Its additions join the store
// in one rename, after its programs are gone and only when it ended by
// itself: a cancelled or killed job leaves nothing behind. Jobs that run
// side by side never see each other's files.
//
// Entries belong to a repository and to a scope, normally a branch or a pull
// request, which the server decides with each job (Policy).
package buildcache

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// maxLayers is how many layers a cache may have before they are merged.
	// It also bounds the mount options, which must fit in 4 KiB.
	maxLayers = 6
	// minSave is the size below which additions are not worth a new layer:
	// tools rewrite lock files and statistics even when nothing changed.
	minSave = 512 << 10
	// maxRemoved bounds the remembered reasons of removals.
	maxRemoved = 200
	// plainKeep is how long a job that does not run any more is remembered as
	// one that gets no mounts.
	plainKeep = 60 * 24 * time.Hour
)

// minFree is the free space of a disk below which caches are given up: a
// tenth of it, at most 10 GiB.
func minFree(total int64) int64 { return min(total/10, 10<<30) }

// room is the free space above minFree, any amount where it cannot be told.
func (s *Store) room() int64 {
	free, total := diskSpace(s.root)
	if total == 0 {
		return math.MaxInt64
	}
	return free - minFree(total)
}

// Reasons why a job started without a cache (Begun.Cold) or an entry was
// removed.
const (
	ColdFirst   = "first"   // nothing was kept here yet
	ColdExpired = "expired" // unused for longer than it is kept
	ColdCleared = "cleared" // somebody deleted it
	ColdSpace   = "space"   // removed to respect a limit or free the disk
)

// Run is the workflow run an entry was saved by.
type Run struct {
	ID       string `json:"id"`
	Number   int64  `json:"number"`
	Workflow string `json:"workflow"`
}

// Policy is what the server decided for a job.
type Policy struct {
	// Repository is the id of the repository, Job names the job within it.
	Repository string `json:"repository"`
	Job        string `json:"job"`
	// Write is the scope the job saves to, "" when it must not; Read are the
	// scopes it may start from, best first.
	Write string   `json:"write"`
	Read  []string `json:"read"`
	// Folders are further folders of the workspace to keep.
	Folders []string `json:"folders"`
	Limits  Limits   `json:"limits"`
	Run     Run      `json:"run"`
}

// Limits are the rules of a repository.
type Limits struct {
	// KeepSeconds is how long an unused entry stays, 0 for ever.
	KeepSeconds int64 `json:"keep_seconds"`
	// MaxBytes bounds what the repository keeps here, 0 without limit.
	MaxBytes int64 `json:"max_bytes"`
	// Epoch grows when somebody clears the caches of the repository: older
	// entries, and what the jobs running then save, are dropped.
	Epoch int64 `json:"epoch"`
}

// Store is a folder with the caches of one runner. Several processes may
// use it at once.
type Store struct {
	root string
	mu   sync.Mutex
	now  func() time.Time
}

// Open prepares the store in root.
func Open(root string) (*Store, error) {
	for _, d := range []string{"", "r", "w", "trash"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			return nil, fmt.Errorf("build cache folder: %w", err)
		}
	}
	return &Store{root: root, now: time.Now}, nil
}

// ---- index ----

// index lists the entries of a repository (r/<id>/index.json).
type index struct {
	Limits  Limits             `json:"limits"`
	Entries map[string]*entry  `json:"entries"`
	Sizes   map[string]Size    `json:"sizes"` // folder of the pool → size
	Removed map[string]removal `json:"removed"`
	// Plain are the jobs that get no mounts (Store.Plain), with the time of
	// their last run.
	Plain map[string]time.Time `json:"plain,omitempty"`
	// Off: the server said to forget the repository; the jobs still running
	// save nothing.
	Off bool `json:"off,omitempty"`
}

type removal struct {
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// entry is what one scope keeps for one environment: the caches of the
// tools, or the build folders of one job.
type entry struct {
	Kind  string           `json:"kind"`
	Scope string           `json:"scope"`
	Env   string           `json:"env"`
	Job   string           `json:"job,omitempty"`
	Parts map[string]*part `json:"parts"` // tool or folder → content
	Made  time.Time        `json:"made"`
	Saved time.Time        `json:"saved"`
	Used  time.Time        `json:"used"`
	Run   Run              `json:"run"`
}

// part is a stack of folders of the pool (r/<id>/d/<dir>), newest first; a
// build folder has one.
type part struct {
	Dirs  []string `json:"dirs"`
	Cargo bool     `json:"cargo,omitempty"`
}

// Kinds of entries.
const (
	KindTools   = "tools"
	KindFolders = "folders"
)

// idRe guards every id that becomes a path.
var idRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func entryID(kind, scope, env, job string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{kind, scope, env, job}, "\x00")))
	return hex.EncodeToString(h[:8])
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) repo(id string) string           { return filepath.Join(s.root, "r", id) }
func (s *Store) pool(repo, dir string) string    { return filepath.Join(s.repo(repo), "d", dir) }
func (s *Store) work(task string) string         { return filepath.Join(s.root, "w", task) }
func (s *Store) content(repo, dir string) string { return filepath.Join(s.pool(repo, dir), "data") }

// lock serializes the changes of the index; it is never held while files are
// copied or deleted.
func (s *Store) lock() (func(), error) {
	s.mu.Lock()
	unlock, err := lockFile(filepath.Join(s.root, "lock"))
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return func() { unlock(); s.mu.Unlock() }, nil
}

func (s *Store) load(repo string) (*index, error) {
	idx := &index{}
	data, err := os.ReadFile(filepath.Join(s.repo(repo), "index.json"))
	if err == nil {
		err = json.Unmarshal(data, idx)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// A damaged index: start over, the sweep removes the folders.
		idx = &index{}
	}
	if idx.Entries == nil {
		idx.Entries = map[string]*entry{}
	}
	if idx.Sizes == nil {
		idx.Sizes = map[string]Size{}
	}
	if idx.Removed == nil {
		idx.Removed = map[string]removal{}
	}
	if idx.Plain == nil {
		idx.Plain = map[string]time.Time{}
	}
	for id, e := range idx.Entries {
		// Folders somebody deleted by hand.
		for name, p := range e.Parts {
			if len(p.Dirs) == 0 || slices.ContainsFunc(p.Dirs, func(d string) bool { return !idRe.MatchString(d) || !isDir(s.content(repo, d)) }) {
				delete(e.Parts, name)
			}
		}
		if len(e.Parts) == 0 {
			delete(idx.Entries, id)
		}
	}
	return idx, nil
}

func (s *Store) save(repo string, idx *index) error {
	if len(idx.Removed) > maxRemoved {
		type old struct {
			id string
			at time.Time
		}
		var list []old
		for id, r := range idx.Removed {
			list = append(list, old{id, r.At})
		}
		slices.SortFunc(list, func(a, b old) int { return a.at.Compare(b.at) })
		for _, o := range list[:len(list)-maxRemoved] {
			delete(idx.Removed, o.id)
		}
	}
	if err := os.MkdirAll(s.repo(repo), 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(s.repo(repo), "index.json"), idx)
}

// writeJSON replaces a file in one step. Its folder must exist: the end of a
// job takes away the one of its lease, which must not come back.
func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // a path of the store
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (idx *index) drop(id, reason string, now time.Time) {
	delete(idx.Entries, id)
	idx.Removed[id] = removal{Reason: reason, At: now}
}

// total is what the entries of the repository hold together.
func (idx *index) total() int64 {
	var n int64
	for d := range idx.dirs() {
		n += idx.Sizes[d].Bytes
	}
	return n
}

// dirs are the folders of the pool in use by the entries.
func (idx *index) dirs() map[string]bool {
	out := map[string]bool{}
	for _, e := range idx.Entries {
		for _, p := range e.Parts {
			for _, d := range p.Dirs {
				out[d] = true
			}
		}
	}
	return out
}

// expire drops the entries unused for longer than the repository keeps them
// and all of them after a clean-up.
func (idx *index) expire(l Limits, leased map[string]bool, now time.Time) {
	if l.Epoch > idx.Limits.Epoch {
		for id := range idx.Entries {
			idx.drop(id, ColdCleared, now)
		}
		clear(idx.Plain)
	}
	maps.DeleteFunc(idx.Plain, func(_ string, at time.Time) bool { return now.Sub(at) > plainKeep })
	l.Epoch = max(l.Epoch, idx.Limits.Epoch)
	idx.Limits = l
	if l.KeepSeconds <= 0 {
		return
	}
	for id, e := range idx.Entries {
		if !leased[id] && now.Sub(e.Used) > time.Duration(l.KeepSeconds)*time.Second {
			idx.drop(id, ColdExpired, now)
		}
	}
}

// evict drops the least recently used entries until the rest fits in limit.
func (idx *index) evict(limit int64, leased map[string]bool, now time.Time) {
	for limit > 0 && idx.total() > limit {
		id := ""
		for k, e := range idx.Entries {
			if !leased[k] && (id == "" || e.Used.Before(idx.Entries[id].Used)) {
				id = k
			}
		}
		if id == "" {
			return
		}
		idx.drop(id, ColdSpace, now)
	}
}

// ---- leases ----

// lease is what a running job uses (w/<task>/lease.json): neither its
// entries nor their folders are removed meanwhile.
type lease struct {
	Repository string           `json:"repository"`
	Epoch      int64            `json:"epoch"`
	Env        string           `json:"env"`
	Job        string           `json:"job"`
	Entries    []string         `json:"entries"`
	Tools      map[string]*part `json:"tools"`
	Folders    []leasedFolder   `json:"folders"`
	// Cold: the job started without any cache.
	Cold bool `json:"cold"`
	// Cloned is when the copies of the build folders were ready.
	Cloned time.Time `json:"cloned"`
}

type leasedFolder struct {
	Path  string `json:"path"`
	Dir   string `json:"dir"`
	Cargo bool   `json:"cargo"`
	// Placed: moved into the workspace; Parked: put aside during a checkout.
	// Gone: put aside and found empty.
	Placed bool `json:"placed"`
	Parked bool `json:"parked"`
	Gone   bool `json:"gone,omitempty"`
}

func (s *Store) leaseOf(task string) (*lease, error) {
	if !idRe.MatchString(task) {
		return nil, fmt.Errorf("invalid task id %q", task)
	}
	data, err := os.ReadFile(filepath.Join(s.work(task), "lease.json"))
	if err != nil {
		return nil, err
	}
	l := &lease{}
	if err := json.Unmarshal(data, l); err != nil {
		return nil, fmt.Errorf("lease of the job: %w", err)
	}
	return l, nil
}

func (s *Store) saveLease(task string, l *lease) error {
	return writeJSON(filepath.Join(s.work(task), "lease.json"), l)
}

// leases returns, per repository, the entries and folders in use by the jobs
// other than except.
func (s *Store) leases(except string) (entries, dirs map[string]map[string]bool) {
	entries, dirs = map[string]map[string]bool{}, map[string]map[string]bool{}
	for _, w := range readDirs(filepath.Join(s.root, "w")) {
		l, err := s.leaseOf(w.Name())
		if err != nil || w.Name() == except {
			continue
		}
		if entries[l.Repository] == nil {
			entries[l.Repository], dirs[l.Repository] = map[string]bool{}, map[string]bool{}
		}
		for _, id := range l.Entries {
			entries[l.Repository][id] = true
		}
		for _, p := range l.Tools {
			for _, d := range p.Dirs {
				dirs[l.Repository][d] = true
			}
		}
		for _, f := range l.Folders {
			if f.Dir != "" {
				dirs[l.Repository][f.Dir] = true
			}
		}
	}
	return entries, dirs
}

// sweep moves the folders of the pool nobody refers to into the trash.
func (s *Store) sweep(repo string, idx *index, leased map[string]bool) {
	used := idx.dirs()
	for _, d := range readDirs(filepath.Join(s.repo(repo), "d")) {
		if used[d.Name()] || leased[d.Name()] {
			continue
		}
		s.discard(s.pool(repo, d.Name()))
		delete(idx.Sizes, d.Name())
	}
}

// discard moves p into the trash, which emptyTrash deletes without the lock.
func (s *Store) discard(p string) {
	if err := os.Rename(p, filepath.Join(s.root, "trash", newID())); err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = removeTree(p)
	}
}

func readDirs(dir string) []fs.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	return entries
}

func (s *Store) emptyTrash() {
	for _, d := range readDirs(filepath.Join(s.root, "trash")) {
		_ = removeTree(filepath.Join(s.root, "trash", d.Name()))
	}
}

// ---- begin ----

// BeginIn starts a job.
type BeginIn struct {
	Task   string `json:"task"`
	Policy Policy `json:"policy"`
	// Env names the system the job runs on: what was compiled on another one
	// is not reused.
	Env string `json:"env"`
	// Mounts lists the tools whose cache the job can mount.
	Mounts []string `json:"mounts"`
}

// Begun is what a job starts from.
type Begun struct {
	Tools   []Mount  `json:"tools"`
	Folders []Folder `json:"folders"`
	// From is the run that saved what the job starts from and Scope its
	// scope; Cold is why there is nothing (Cold…).
	From  Run    `json:"from"`
	Scope string `json:"scope"`
	Bytes int64  `json:"bytes"`
	Cold  string `json:"cold"`
	// Plain: this job gets no mounts, see Store.Plain.
	Plain bool `json:"plain"`
}

// Mount are the layers of a cache, newest first, and the folders OverlayFS
// needs for the changes; paths are relative to the store.
type Mount struct {
	Tool  string   `json:"tool"`
	Lower []string `json:"lower"`
	Upper string   `json:"upper"`
	Work  string   `json:"work"`
	Bytes int64    `json:"bytes"`
}

// Folder is a build folder to be placed in the workspace.
type Folder struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// Begin picks the caches of a job and reserves them.
func (s *Store) Begin(in BeginIn) (*Begun, error) {
	p := in.Policy
	if !idRe.MatchString(in.Task) || !idRe.MatchString(p.Repository) {
		return nil, errors.New("invalid task or repository id")
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	idx, err := s.load(p.Repository)
	if err != nil {
		return nil, err
	}
	now := s.now()
	leasedEntries, leasedDirs := s.leases("")
	idx.Off = false
	idx.expire(p.Limits, leasedEntries[p.Repository], now)

	out := &Begun{Tools: []Mount{}, Folders: []Folder{}}
	l := &lease{Repository: p.Repository, Epoch: idx.Limits.Epoch, Env: in.Env, Job: p.Job, Tools: map[string]*part{}}
	if _, out.Plain = idx.Plain[p.Job]; out.Plain {
		idx.Plain[p.Job], in.Mounts = now, nil
	}
	work := s.work(in.Task)
	if err := removeTree(work); err != nil {
		return nil, fmt.Errorf("work folder: %w", err)
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return nil, fmt.Errorf("work folder: %w", err)
	}
	var newest time.Time
	use := func(id string, e *entry) {
		e.Used = now
		l.Entries = append(l.Entries, id)
		if e.Saved.After(newest) {
			newest, out.From, out.Scope = e.Saved, e.Run, e.Scope
		}
	}
	if id, e := idx.pick(KindTools, p.Read, in.Env, ""); e != nil {
		for _, name := range slices.Sorted(keysOf(e.Parts)) {
			if !slices.Contains(in.Mounts, name) {
				continue
			}
			part := e.Parts[name]
			if len(part.Dirs) > maxStack {
				continue
			}
			m := Mount{Tool: name, Upper: "w/" + in.Task + "/t/" + name + "/u", Work: "w/" + in.Task + "/t/" + name + "/w"}
			for _, d := range part.Dirs {
				m.Lower = append(m.Lower, "r/"+p.Repository+"/d/"+d+"/data")
				m.Bytes += idx.Sizes[d].Bytes
			}
			for _, d := range []string{m.Upper, m.Work} {
				if err := os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(d)), 0o755); err != nil { //nolint:gosec // seen by the job
					return nil, fmt.Errorf("work folder: %w", err)
				}
			}
			l.Tools[name] = part
			out.Tools = append(out.Tools, m)
			out.Bytes += m.Bytes
		}
		if len(l.Tools) > 0 {
			use(id, e)
		}
	}
	for _, name := range in.Mounts {
		if _, ok := ToolByName(name); ok && l.Tools[name] == nil {
			// Where the runner copies it to at the end, if the job used it.
			if err := os.MkdirAll(filepath.Join(work, "h", name), 0o700); err != nil {
				return nil, fmt.Errorf("work folder: %w", err)
			}
		}
	}
	if id, e := idx.pick(KindFolders, p.Read, in.Env, p.Job); e != nil {
		var need int64
		for _, name := range slices.Sorted(keysOf(e.Parts)) {
			part := e.Parts[name]
			n := idx.Sizes[part.Dirs[0]].Bytes
			need += n
			l.Folders = append(l.Folders, leasedFolder{Path: name, Dir: part.Dirs[0], Cargo: part.Cargo})
			out.Folders = append(out.Folders, Folder{Path: name, Bytes: n})
		}
		if s.room() < need {
			// No room for the copy the job works on.
			l.Folders, out.Folders = nil, []Folder{}
			out.Cold = ColdSpace
		} else {
			out.Bytes += need
			use(id, e)
		}
	}
	if len(out.Tools)+len(out.Folders) == 0 {
		l.Cold = true
		if out.Cold == "" {
			out.Cold = idx.whyCold(p, in.Env)
		}
	} else {
		out.Cold = ""
	}
	if err := s.saveLease(in.Task, l); err != nil {
		return nil, fmt.Errorf("lease: %w", err)
	}
	s.sweep(p.Repository, idx, leasedDirs[p.Repository])
	if err := s.save(p.Repository, idx); err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}
	return out, nil
}

// pick returns the entry of the first scope that has one.
func (idx *index) pick(kind string, scopes []string, env, job string) (string, *entry) {
	for _, sc := range scopes {
		id := entryID(kind, sc, env, job)
		if e := idx.Entries[id]; e != nil {
			return id, e
		}
	}
	return "", nil
}

func (idx *index) whyCold(p Policy, env string) string {
	why, at := ColdFirst, time.Time{}
	for _, sc := range p.Read {
		for _, id := range []string{entryID(KindFolders, sc, env, p.Job), entryID(KindTools, sc, env, "")} {
			if r, ok := idx.Removed[id]; ok && r.At.After(at) {
				why, at = r.Reason, r.At
			}
		}
	}
	return why
}

func keysOf[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// ---- build folders during the job ----

// Clone copies the build folders the job starts from, while it gets going.
func (s *Store) Clone(ctx context.Context, task string) (Size, error) {
	var sum Size
	l, err := s.leaseOf(task)
	if err != nil {
		return sum, err
	}
	if err := os.MkdirAll(filepath.Join(s.work(task), "c"), 0o700); err != nil {
		return sum, err
	}
	for i, f := range l.Folders {
		n, err := copyTree(ctx, s.content(l.Repository, f.Dir), s.clone(task, i))
		if err != nil {
			return sum, fmt.Errorf("copy %s: %w", f.Path, err)
		}
		sum.Bytes += n.Bytes
		sum.Files += n.Files
	}
	l.Cloned = s.now()
	return sum, s.saveLease(task, l)
}

func (s *Store) clone(task string, i int) string {
	return filepath.Join(s.work(task), "c", fmt.Sprint(i))
}

// Place moves the copies into the workspace, each once its place is there:
// after a checkout, next to the sources it was built from. A folder the
// workspace already has is left alone. It returns the ones now in place and
// how many still wait.
func (s *Store) Place(ctx context.Context, task, workspace string, checkedOut bool) (placed []string, left int, err error) {
	l, err := s.leaseOf(task)
	if err != nil {
		return nil, 0, err
	}
	if l.Cloned.IsZero() {
		return nil, 0, nil
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, len(l.Folders), nil //nolint:nilerr // no workspace yet
	}
	defer func() { _ = root.Close() }()
	changed := false
	for i := range l.Folders {
		f := &l.Folders[i]
		if f.Placed && !f.Parked || f.Gone {
			continue
		}
		if !f.Placed && !readyFor(root, f, checkedOut) {
			left++
			continue
		}
		ok, err := s.moveIn(ctx, root, f.Path, s.clone(task, i))
		if err != nil {
			return placed, left, fmt.Errorf("place %s: %w", f.Path, err)
		}
		if !ok {
			left++
			continue
		}
		f.Placed, f.Parked, changed = true, false, true
		placed = append(placed, f.Path)
	}
	if changed {
		err = s.saveLease(task, l)
	}
	return placed, left, err
}

// readyFor reports whether the sources a build folder belongs to are there.
func readyFor(root *os.Root, f *leasedFolder, checkedOut bool) bool {
	git, manifest := checkedOut, !f.Cargo
	for dir := parentOf(f.Path); ; dir = parentOf(dir) {
		if _, err := root.Lstat(filepath.FromSlash(join(dir, ".git"))); err == nil {
			git = true
		}
		if _, err := root.Lstat(filepath.FromSlash(join(dir, "Cargo.toml"))); err == nil {
			manifest = true
		}
		if dir == "." {
			break
		}
	}
	return git && manifest
}

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return "."
}

func join(dir, name string) string {
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

// moveIn renames from to the folder rel of the workspace; false when its
// parent is missing or something has that name.
func (s *Store) moveIn(ctx context.Context, root *os.Root, rel, from string) (bool, error) {
	if _, err := root.Lstat(filepath.FromSlash(rel)); err == nil {
		return false, nil
	}
	parent, err := root.Open(filepath.FromSlash(parentOf(rel)))
	if err != nil {
		return false, nil //nolint:nilerr // not there (yet)
	}
	defer func() { _ = parent.Close() }()
	return true, move(ctx, from, at(parent, rel[strings.LastIndexByte(rel, '/')+1:]))
}

// moveOut renames the folder rel of the workspace to dst; false when it is
// not a folder.
func (s *Store) moveOut(ctx context.Context, root *os.Root, rel, dst string) (bool, error) {
	fi, err := root.Lstat(filepath.FromSlash(rel))
	if err != nil || !fi.IsDir() {
		return false, nil //nolint:nilerr // nothing to keep
	}
	parent, err := root.Open(filepath.FromSlash(parentOf(rel)))
	if err != nil {
		return false, nil //nolint:nilerr // nothing to keep
	}
	defer func() { _ = parent.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return false, err
	}
	if err := move(ctx, at(parent, rel[strings.LastIndexByte(rel, '/')+1:]), dst); err != nil {
		return false, err
	}
	if !isDir(dst) {
		// Replaced by a link since it was looked at.
		return false, os.Remove(dst)
	}
	return true, nil
}

// Park puts the build folders aside before a checkout, which deletes the
// files below in.Below that do not belong to the repository; Place brings them
// back. The
// ones the job made itself are treated like the ones it was given. Of a
// folder of Cargo only the third-party part survives, as between two jobs:
// what an earlier checkout built must not mix with what the next one builds.
func (s *Store) Park(ctx context.Context, in TaskIn) error {
	l, err := s.leaseOf(in.Task)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(in.Workspace)
	if err != nil {
		return nil //nolint:nilerr // no workspace yet
	}
	defer func() { _ = root.Close() }()
	if l.Cloned.IsZero() {
		if len(l.Folders) > 0 {
			// The copies are not ready; nothing is in place.
			return nil
		}
		l.Cloned = s.now()
	}
	cargo := findCargoTargets(in.Workspace)
	cleaned := func(rel string) bool { return in.Below == "." || inside(in.Below, rel) }
	for _, rel := range slices.Concat(cargo, in.Folders) {
		if CheckFolder(rel) == nil && cleaned(rel) && !slices.ContainsFunc(l.Folders, func(f leasedFolder) bool { return f.Path == rel }) {
			l.Folders = append(l.Folders, leasedFolder{Path: rel, Cargo: slices.Contains(cargo, rel), Placed: true})
		}
	}
	for i := range l.Folders {
		f := &l.Folders[i]
		if !f.Placed || f.Parked || !cleaned(f.Path) {
			continue
		}
		dst := s.clone(in.Task, i)
		ok, err := s.moveOut(ctx, root, f.Path, dst)
		if err != nil {
			return fmt.Errorf("put %s aside: %w", f.Path, err)
		}
		if !ok {
			continue
		}
		f.Parked = true
		if !f.Cargo {
			continue
		}
		use, since := s.useOf(in.Task, l, i)
		next, kept, err := cleanCargo(dst, use, in.JobWorkspace+"/"+f.Path, in.JobWorkspace, since, s.now())
		if err != nil {
			return fmt.Errorf("clean %s: %w", f.Path, err)
		}
		if !kept {
			// Nothing to bring back.
			if err := removeTree(dst); err != nil {
				return err
			}
			f.Placed, f.Parked, f.Gone = false, false, true
			continue
		}
		if err := writeJSON(dst+".json", parkedUse{Use: next, Since: s.now()}); err != nil {
			return err
		}
	}
	return s.saveLease(in.Task, l)
}

// parkedUse is the use record of a folder that was put aside.
type parkedUse struct {
	Use   *cargoUse `json:"use"`
	Since time.Time `json:"since"`
}

// useOf returns the use record of a build folder of the job and when the job
// got it: as it was put aside last, else as it came from the pool.
func (s *Store) useOf(task string, l *lease, i int) (*cargoUse, time.Time) {
	var p parkedUse
	if data, err := os.ReadFile(s.clone(task, i) + ".json"); err == nil && json.Unmarshal(data, &p) == nil && p.Use != nil {
		return p.Use, p.Since
	}
	f := l.Folders[i]
	if f.Dir == "" || !f.Placed {
		return nil, time.Time{}
	}
	use := &cargoUse{}
	if data, err := os.ReadFile(filepath.Join(s.pool(l.Repository, f.Dir), "use.json")); err == nil {
		_ = json.Unmarshal(data, use)
	}
	return use, l.Cloned
}

// ---- end ----

// FinishIn ends a job: its programs are gone and its workspace is about to
// be deleted.
type FinishIn struct {
	Task   string `json:"task"`
	Policy Policy `json:"policy"`
	// Workspace is the folder of the workspace here, JobWorkspace the path
	// the job knew it by.
	Workspace    string `json:"workspace"`
	JobWorkspace string `json:"job_workspace"`
	// Harvested are the caches copied out of the container because they were
	// not mounted, below w/<task>/h/<tool>.
	Harvested map[string]string `json:"harvested"`
}

// Finished is what was kept of a job.
type Finished struct {
	Saved bool  `json:"saved"`
	Bytes int64 `json:"bytes"`
	// Parts are the caches and folders that changed.
	Parts []PartSize `json:"parts"`
	// Skipped says why nothing was saved, when that is worth telling.
	Skipped string `json:"skipped"`
}

// PartSize is the size of a cache or build folder.
type PartSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// ready is new content waiting in the work folder for its place in the pool.
type ready struct {
	id    string
	name  string
	size  Size
	cargo bool
}

// Finish stores what the job added and ends its lease.
func (s *Store) Finish(ctx context.Context, in FinishIn) (*Finished, error) {
	l, err := s.leaseOf(in.Task)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.End(in.Task) }()
	out := &Finished{Parts: []PartSize{}}
	if in.Policy.Write == "" || in.Policy.Repository != l.Repository {
		return out, nil
	}
	tools, err := s.collectTools(ctx, in, l)
	if err != nil {
		return nil, err
	}
	folders, err := s.collectFolders(ctx, in, l)
	if err != nil {
		return nil, err
	}
	if len(tools)+len(folders) == 0 {
		return out, nil
	}

	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	idx, err := s.load(l.Repository)
	if err != nil {
		return nil, err
	}
	now := s.now()
	leasedEntries, leasedDirs := s.leases(in.Task)
	if idx.Off || idx.Limits.Epoch != l.Epoch {
		// Cleared while the job ran: what it holds is what was to go.
		out.Skipped = ColdCleared
		return out, s.save(l.Repository, idx)
	}
	for _, id := range l.Entries {
		// In use until now.
		if e := idx.Entries[id]; e != nil {
			e.Used = now
		}
	}
	if err := s.commit(in, l, idx, tools, folders, now); err != nil {
		return nil, err
	}
	idx.evict(idx.Limits.MaxBytes, leasedEntries[l.Repository], now)
	for _, r := range append(tools, folders...) {
		out.Parts = append(out.Parts, PartSize{Name: r.name, Bytes: r.size.Bytes})
		out.Bytes += r.size.Bytes
	}
	out.Saved = idx.Entries[entryID(KindTools, in.Policy.Write, l.Env, "")] != nil ||
		idx.Entries[entryID(KindFolders, in.Policy.Write, l.Env, in.Policy.Job)] != nil
	if !out.Saved {
		out.Skipped = ColdSpace
	}
	s.sweep(l.Repository, idx, leasedDirs[l.Repository])
	return out, s.save(l.Repository, idx)
}

// commit moves the new content into the pool and points the entries to it.
func (s *Store) commit(in FinishIn, l *lease, idx *index, tools, folders []ready, now time.Time) error {
	p := in.Policy
	adopt := func(r ready) error {
		if err := os.MkdirAll(filepath.Dir(s.pool(l.Repository, r.id)), 0o700); err != nil {
			return fmt.Errorf("pool: %w", err)
		}
		if err := os.Rename(filepath.Join(s.work(in.Task), "n", r.id), s.pool(l.Repository, r.id)); err != nil {
			return fmt.Errorf("store %s: %w", r.name, err)
		}
		idx.Sizes[r.id] = r.size
		return nil
	}
	touch := func(kind, job string) *entry {
		id := entryID(kind, p.Write, l.Env, job)
		e := idx.Entries[id]
		if e == nil {
			e = &entry{Kind: kind, Scope: p.Write, Env: l.Env, Job: job, Parts: map[string]*part{}, Made: now}
			idx.Entries[id] = e
			if kind == KindTools {
				// A new scope starts from what the job started from.
				for name, t := range l.Tools {
					e.Parts[name] = &part{Dirs: slices.Clone(t.Dirs)}
				}
			}
		}
		e.Saved, e.Used, e.Run = now, now, p.Run
		return e
	}
	if len(tools) > 0 {
		e := touch(KindTools, "")
		for _, r := range tools {
			have, from := e.Parts[r.name], l.Tools[r.name]
			switch {
			case have == nil && from == nil:
				e.Parts[r.name] = &part{Dirs: []string{r.id}}
			case have == nil:
				e.Parts[r.name] = &part{Dirs: append([]string{r.id}, from.Dirs...)}
			case from != nil && slices.Equal(have.Dirs, from.Dirs):
				have.Dirs = append([]string{r.id}, have.Dirs...)
			default:
				// Another job saved first.
				if t, _ := ToolByName(r.name); !t.Merge {
					continue
				}
				have.Dirs = append([]string{r.id}, have.Dirs...)
			}
			if err := adopt(r); err != nil {
				return err
			}
		}
	}
	if len(folders) > 0 {
		e := touch(KindFolders, p.Job)
		e.Parts = map[string]*part{}
		for _, r := range folders {
			if err := adopt(r); err != nil {
				return err
			}
			e.Parts[r.name] = &part{Dirs: []string{r.id}, Cargo: r.cargo}
		}
	}
	return nil
}

// collectTools prepares the layers with what the job added to the caches.
func (s *Store) collectTools(ctx context.Context, in FinishIn, l *lease) ([]ready, error) {
	var out []ready
	take := func(name, dir string, below *part) error {
		t, ok := ToolByName(name)
		if !ok || !isDir(dir) {
			return nil
		}
		if err := s.cleanTool(t, dir); err != nil {
			return fmt.Errorf("clean %s: %w", name, err)
		}
		if below != nil {
			var dirs []string
			for _, d := range below.Dirs {
				dirs = append(dirs, s.content(l.Repository, d))
			}
			if err := dropUnchanged(ctx, dir, dirs); err != nil {
				return fmt.Errorf("compare %s: %w", name, err)
			}
		}
		size, err := sizeOf(dir)
		if err != nil {
			return fmt.Errorf("size of %s: %w", name, err)
		}
		if size.Bytes < minSave {
			return nil
		}
		r := ready{id: newID(), name: name, size: size}
		if err := s.stage(ctx, in.Task, r.id, dir); err != nil {
			return fmt.Errorf("store %s: %w", name, err)
		}
		out = append(out, r)
		return nil
	}
	for name, p := range l.Tools {
		if err := take(name, filepath.Join(s.work(in.Task), "t", name, "u"), p); err != nil {
			return nil, err
		}
	}
	for name, base := range in.Harvested {
		if base == "" || strings.ContainsAny(base, `/\`) || base == "." || base == ".." || l.Tools[name] != nil {
			continue
		}
		if err := take(name, filepath.Join(s.work(in.Task), "h", name, base), nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// cleanTool deletes what is not kept of a cache. The job wrote the folder and
// this may run as root next to the volumes of others: nothing here may follow
// a link out of it.
func (s *Store) cleanTool(t Tool, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, d := range t.Drop {
		found, _ := fs.Glob(root.FS(), d)
		for _, p := range found {
			if err := removeIn(root, p); err != nil {
				return err
			}
		}
	}
	if t.Name != "go-build" {
		return nil
	}
	// As "go clean -testcache": a job runs its tests, it does not repeat the
	// result of another one. They may depend on more than the code.
	const file = "testexpire.txt"
	if err := removeIn(root, file); err != nil {
		return err
	}
	f, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%d\n", s.now().UnixNano())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *Store) stage(ctx context.Context, task, id, from string) error {
	to := filepath.Join(s.work(task), "n", id, "data")
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return move(ctx, from, to)
}

// credentialFiles are deleted at the top of the folders listed in the
// repository settings, and one level below: the files where the tools keep
// their passwords and tokens.
var credentialFiles = map[string]bool{
	".npmrc": true, ".yarnrc": true, ".yarnrc.yml": true, ".netrc": true, "_netrc": true, ".pypirc": true, "pip.conf": true,
	".git-credentials": true, "credentials": true, "credentials.toml": true, "gradle.properties": true, "settings.xml": true,
	"auth.json": true, ".env": true, "NuGet.Config": true, "nuget.config": true,
}

// collectFolders moves the build folders out of the workspace and cleans
// them.
func (s *Store) collectFolders(ctx context.Context, in FinishIn, l *lease) ([]ready, error) {
	if in.Workspace == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(in.Workspace)
	if err != nil {
		return nil, nil //nolint:nilerr // the job has no workspace
	}
	defer func() { _ = root.Close() }()
	cargo := findCargoTargets(in.Workspace)
	var out []ready
	for _, rel := range cargo {
		r, err := s.collect(ctx, in, l, root, rel, true)
		if err != nil {
			return nil, err
		}
		if r != nil {
			out = append(out, *r)
		}
	}
	for _, rel := range in.Policy.Folders {
		if CheckFolder(rel) != nil || slices.ContainsFunc(cargo, func(c string) bool { return inside(c, rel) || inside(rel, c) }) {
			continue
		}
		r, err := s.collect(ctx, in, l, root, rel, false)
		if err != nil {
			return nil, err
		}
		if r != nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *Store) collect(ctx context.Context, in FinishIn, l *lease, root *os.Root, rel string, cargo bool) (*ready, error) {
	r := &ready{id: newID(), name: rel, cargo: cargo}
	dir := filepath.Join(s.work(in.Task), "n", r.id)
	data := filepath.Join(dir, "data")
	ok, err := s.moveOut(ctx, root, rel, data)
	if err != nil {
		return nil, fmt.Errorf("take %s: %w", rel, err)
	}
	if !ok {
		return nil, nil
	}
	if cargo {
		// The record of the snapshot it started from, if it did.
		var use *cargoUse
		since := time.Time{}
		if i := slices.IndexFunc(l.Folders, func(f leasedFolder) bool { return f.Path == rel && f.Cargo }); i >= 0 {
			use, since = s.useOf(in.Task, l, i)
		}
		next, kept, err := cleanCargo(data, use, in.JobWorkspace+"/"+rel, in.JobWorkspace, since, s.now())
		if err != nil {
			return nil, fmt.Errorf("clean %s: %w", rel, err)
		}
		if !kept {
			return nil, removeTree(dir)
		}
		if err := writeJSON(filepath.Join(dir, "use.json"), next); err != nil {
			return nil, err
		}
	} else if err := dropCredentials(data); err != nil {
		return nil, fmt.Errorf("clean %s: %w", rel, err)
	}
	if r.size, err = sizeOf(data); err != nil {
		return nil, fmt.Errorf("size of %s: %w", rel, err)
	}
	if r.size.Bytes < minSave && cargo || r.size.Files == 0 {
		return nil, removeTree(dir)
	}
	return r, nil
}

func dropCredentials(dir string) error {
	for _, e := range readDirs(dir) {
		p := filepath.Join(dir, e.Name())
		if credentialFiles[e.Name()] && !e.IsDir() {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
		if !e.IsDir() {
			continue
		}
		for _, f := range readDirs(p) {
			if credentialFiles[f.Name()] && !f.IsDir() {
				if err := os.Remove(filepath.Join(p, f.Name())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// CheckFolder validates a folder of the repository settings: relative to the
// workspace, without wildcards, not the workspace itself nor Git's.
func CheckFolder(p string) error {
	if p == "" || len(p) > 200 {
		return errors.New("a folder has 1 to 200 characters")
	}
	if strings.ContainsAny(p, "\\\x00\r\n*?[]{}$:\"<>|") {
		return fmt.Errorf("%q: use a plain path with /, without wildcards or variables", p)
	}
	for _, seg := range strings.Split(p, "/") {
		switch {
		case seg == "" || seg == "." || seg == ".." || strings.TrimSpace(seg) != seg:
			return fmt.Errorf("%q must be relative to the root of the repository, such as app/build", p)
		case strings.EqualFold(seg, ".git"):
			return fmt.Errorf("%q: the folder of Git cannot be kept", p)
		case strings.HasPrefix(seg, "~"):
			return fmt.Errorf("%q must be inside the repository", p)
		}
	}
	return nil
}

// Jobs lists the jobs that began and did not end.
func (s *Store) Jobs() []string {
	out := []string{}
	for _, w := range readDirs(filepath.Join(s.root, "w")) {
		out = append(out, w.Name())
	}
	return out
}

// Plain remembers that a job tries to delete or move the folder of a cache.
// That fails on a mount: the next ones with its name get none.
func (s *Store) Plain(task string) error {
	l, err := s.leaseOf(task)
	if err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	idx, err := s.load(l.Repository)
	if err != nil {
		return err
	}
	idx.Plain[l.Job] = s.now()
	return s.save(l.Repository, idx)
}

// End drops the work folder of a job and with it its lease.
func (s *Store) End(task string) error {
	if !idRe.MatchString(task) {
		return fmt.Errorf("invalid task id %q", task)
	}
	s.discard(s.work(task))
	s.emptyTrash()
	return nil
}

// ---- upkeep ----

// ApplyIn are the rules in force and what is going on.
type ApplyIn struct {
	// Limit bounds all repositories together, LimitPercent as a share of the
	// disk when Limit is 0; Elsewhere is what the other store of the runner
	// holds.
	Limit        int64 `json:"limit"`
	LimitPercent int64 `json:"limit_percent"`
	Elsewhere    int64 `json:"elsewhere"`
	// Repos are the rules of the repositories, by id.
	Repos map[string]RepoRules `json:"repos"`
	// Fresh: the runner has just started, so that no job runs and the work
	// folders are what a crash left behind.
	Fresh bool `json:"fresh"`
}

// RepoRules are the rules of a repository.
type RepoRules struct {
	Limits Limits `json:"limits"`
	// Forget: the repository is gone or switched its cache off.
	Forget bool `json:"forget"`
	// Drop are entries somebody deleted, with the time they were saved as
	// the deleter saw it (unix milliseconds): a newer one stays.
	Drop map[string]int64 `json:"drop"`
}

// Report is what the store holds.
type Report struct {
	Bytes   int64         `json:"bytes"`
	Limit   int64         `json:"limit"`
	Free    int64         `json:"free"`
	Disk    int64         `json:"disk"`
	Entries []ReportEntry `json:"entries"`
}

// ReportEntry is an entry as shown to people.
type ReportEntry struct {
	ID         string     `json:"id"`
	Repository string     `json:"repository"`
	Kind       string     `json:"kind"`
	Scope      string     `json:"scope"`
	Env        string     `json:"env"`
	Job        string     `json:"job"`
	Bytes      int64      `json:"bytes"`
	Parts      []PartSize `json:"parts"`
	Made       time.Time  `json:"made"`
	Saved      time.Time  `json:"saved"`
	Used       time.Time  `json:"used"`
	Run        Run        `json:"run"`
}

// Apply enforces the rules and reports what is left.
func (s *Store) Apply(in ApplyIn) (*Report, error) {
	// The daily clean-up of the installer deletes what lies in the cache folder
	// of the runner untouched for two weeks.
	_ = os.Chtimes(s.root, s.now(), s.now())
	if in.Fresh {
		for _, w := range readDirs(filepath.Join(s.root, "w")) {
			s.discard(s.work(w.Name()))
		}
	}
	// The disk is measured with the trash gone; more goes while it is short.
	// This comes first: on a full disk nothing else works, not even writing
	// the index, which finds out by itself what is gone (load).
	s.emptyTrash()
	for range 1000 {
		if s.room() >= 0 || !s.giveUpOldest() {
			break
		}
		s.emptyTrash()
	}
	for _, id := range s.repos() {
		if err := s.mergeLayers(id); err != nil {
			return nil, err
		}
	}
	rep, err := s.enforce(in)
	s.emptyTrash()
	return rep, err
}

func (s *Store) repos() []string {
	var out []string
	for _, r := range readDirs(filepath.Join(s.root, "r")) {
		if idRe.MatchString(r.Name()) {
			out = append(out, r.Name())
		}
	}
	return out
}

func (s *Store) enforce(in ApplyIn) (*Report, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	now := s.now()
	leasedEntries, leasedDirs := s.leases("")
	all := map[string]*index{}
	for _, id := range s.repos() {
		idx, err := s.load(id)
		if err != nil {
			return nil, err
		}
		rules, known := in.Repos[id]
		if !known {
			rules.Limits = idx.Limits
		}
		if rules.Forget {
			idx.Off = true
			for e := range idx.Entries {
				idx.drop(e, ColdCleared, now)
			}
		}
		for e, saved := range rules.Drop {
			if have := idx.Entries[e]; have != nil && have.Saved.UnixMilli() <= saved {
				idx.drop(e, ColdCleared, now)
			}
		}
		idx.expire(rules.Limits, leasedEntries[id], now)
		idx.evict(idx.Limits.MaxBytes, leasedEntries[id], now)
		all[id] = idx
	}
	free, disk := diskSpace(s.root)
	limit := in.Limit
	if limit <= 0 {
		limit = disk / 100 * in.LimitPercent
	}
	if limit > 0 {
		s.evictAll(all, max(limit-in.Elsewhere, 1), leasedEntries, now)
	}

	rep := &Report{Limit: limit, Free: free, Disk: disk, Entries: []ReportEntry{}}
	for id, idx := range all {
		s.sweep(id, idx, leasedDirs[id])
		if _, busy := leasedEntries[id]; !busy && len(idx.Entries) == 0 && (idx.Off || len(idx.Removed)+len(idx.Plain) == 0) {
			s.discard(s.repo(id))
			continue
		}
		if err := s.save(id, idx); err != nil {
			return nil, fmt.Errorf("index: %w", err)
		}
		rep.Bytes += idx.total()
		rep.Entries = append(rep.Entries, idx.report(id)...)
	}
	slices.SortFunc(rep.Entries, func(a, b ReportEntry) int {
		return cmp.Or(cmp.Compare(a.Repository, b.Repository), cmp.Compare(a.ID, b.ID))
	})
	return rep, nil
}

// evictAll drops the least recently used entries of all repositories until
// the rest fits in limit.
func (s *Store) evictAll(all map[string]*index, limit int64, leased map[string]map[string]bool, now time.Time) {
	for {
		var sum int64
		for _, idx := range all {
			sum += idx.total()
		}
		if sum <= limit {
			return
		}
		repo, id := oldest(all, leased)
		if id == "" {
			return
		}
		all[repo].drop(id, ColdSpace, now)
	}
}

func oldest(all map[string]*index, leased map[string]map[string]bool) (repo, id string) {
	var at time.Time
	for r, idx := range all {
		for k, e := range idx.Entries {
			if !leased[r][k] && (id == "" || e.Used.Before(at)) {
				repo, id, at = r, k, e.Used
			}
		}
	}
	return repo, id
}

// giveUpOldest drops the least recently used entry of the store; false when
// jobs use all of them.
func (s *Store) giveUpOldest() bool {
	unlock, err := s.lock()
	if err != nil {
		return false
	}
	defer unlock()
	all := map[string]*index{}
	for _, id := range s.repos() {
		if idx, err := s.load(id); err == nil {
			all[id] = idx
		}
	}
	leasedEntries, leasedDirs := s.leases("")
	repo, id := oldest(all, leasedEntries)
	if id == "" {
		return false
	}
	all[repo].drop(id, ColdSpace, s.now())
	s.sweep(repo, all[repo], leasedDirs[repo])
	_ = s.save(repo, all[repo])
	return true
}

// report lists the entries of a repository. A layer several entries share
// counts for the first one, so that the sizes add up.
func (idx *index) report(repo string) []ReportEntry {
	ids := slices.Collect(keysOf(idx.Entries))
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(idx.Entries[a].Made.Compare(idx.Entries[b].Made), cmp.Compare(a, b))
	})
	seen := map[string]bool{}
	var out []ReportEntry
	for _, id := range ids {
		e := idx.Entries[id]
		r := ReportEntry{ID: id, Repository: repo, Kind: e.Kind, Scope: e.Scope, Env: e.Env, Job: e.Job,
			Parts: []PartSize{}, Made: e.Made, Saved: e.Saved, Used: e.Used, Run: e.Run}
		for _, name := range slices.Sorted(keysOf(e.Parts)) {
			p := PartSize{Name: name}
			for _, d := range e.Parts[name].Dirs {
				if !seen[d] {
					seen[d] = true
					p.Bytes += idx.Sizes[d].Bytes
				}
			}
			r.Bytes += p.Bytes
			r.Parts = append(r.Parts, p)
		}
		out = append(out, r)
	}
	return out
}
