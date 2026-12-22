package buildcache

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Cargo build folders ("target").
//
// Only what Cargo compiled from third-party packages is kept: crates from a
// registry or from Git, which never change once downloaded. Everything that
// comes from the repository itself is removed before the folder is stored,
// and so are the finished products (binaries, installers, documentation,
// reports). The next build therefore compiles the code of the repository
// again whatever the times of its files say, and a step that collects
// target/release/bundle/* cannot pick up the output of an earlier build.
//
// Units (one compiled crate with given features and flags) nobody used for a
// while go too, or the folder would grow at every dependency update.

const (
	// unitKeep is how long an unused unit stays; unitKeepUntracked applies
	// from its compilation where the filesystem does not record accesses.
	unitKeep          = 14 * 24 * time.Hour
	unitKeepUntracked = 45 * 24 * time.Hour
	// incrementalKeep is how long the incremental state of a crate stays
	// after its last build.
	incrementalKeep = 3 * 24 * time.Hour
	// maxDepInfo bounds a dependency file that is read.
	maxDepInfo = 16 << 20
)

// cargoUse remembers when each unit was last used.
type cargoUse struct {
	// Tracked: the filesystem records accesses.
	Tracked bool             `json:"tracked"`
	Units   map[string]int64 `json:"units"` // profile/unit → unix time
}

var (
	unitRe = regexp.MustCompile(`^(.+)-([0-9a-f]{16})$`)
	// thirdPartyRe matches the sources Cargo downloaded, and those of the
	// standard library. Cargo names them by their absolute path; the hashes
	// tell them from a folder of the repository called registry/src.
	thirdPartyRe = regexp.MustCompile(`^(/|[A-Za-z]:/).*/(registry/src/[^/]+-[0-9a-f]{16}/|git/checkouts/[^/]+-[0-9a-f]{16}/[0-9a-f]+/|lib/rustlib/src/rust/)`)
)

// isCargoTarget reports whether dir is a build folder of Cargo.
func isCargoTarget(dir string) bool {
	return regular(filepath.Join(dir, ".rustc_info.json"))
}

func regular(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular()
}

func isDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

// findCargoTargets returns the build folders of Cargo inside a workspace,
// relative to it, with slashes.
func findCargoTargets(workspace string) []string {
	const maxDepth = 6
	var out []string
	_ = filepath.WalkDir(workspace, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil //nolint:nilerr // an unreadable folder is not searched
		}
		rel, err := filepath.Rel(workspace, p)
		if err != nil || rel == "." {
			return nil //nolint:nilerr // cannot happen below workspace
		}
		rel = filepath.ToSlash(rel)
		if d.Name() == ".git" || d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if isCargoTarget(p) {
			out = append(out, rel)
			return filepath.SkipDir
		}
		if strings.Count(rel, "/")+1 >= maxDepth {
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

// cleanCargo reduces a build folder to what may be kept. use is the record
// stored with it, nil for a new one; since is when the job got the folder:
// units read after it are in use. kept is false when nothing is worth
// keeping or the layout is not one this code knows.
// folder is the path the job knew it by and workspace the one of its
// workspace.
func cleanCargo(root string, use *cargoUse, folder, workspace string, since, now time.Time) (next *cargoUse, kept bool, err error) {
	c := &cargoCleaner{root: root, folder: slashes(folder), workspace: slashes(workspace), since: since, now: now,
		next: &cargoUse{Units: map[string]int64{}}}
	if use != nil {
		c.prev = use.Units
		c.next.Tracked = use.Tracked
	}
	if c.prev == nil {
		c.prev = map[string]int64{}
	}
	if err := c.scan(root); err != nil {
		return nil, false, err
	}
	if err := c.expire(); err != nil {
		return nil, false, err
	}
	return c.next, len(c.next.Units) > 0, nil
}

func slashes(p string) string { return strings.TrimSuffix(strings.ReplaceAll(p, `\`, "/"), "/") }

type cargoCleaner struct {
	root string
	// folder and workspace are paths of the job, not of this process.
	folder, workspace string
	since, now        time.Time
	prev              map[string]int64
	next              *cargoUse
	units             []cargoUnit
	profiles          []*cargoProfile
}

// cargoUnit is a unit of a third-party package.
type cargoUnit struct {
	key     string
	profile *cargoProfile
	hash    string
	// dirs are its folders, the one with the fingerprint first.
	dirs []string
	// built and read are the newest modification and access times of its
	// fingerprint.
	built, read time.Time
	drop        bool
}

type cargoProfile struct {
	dir string
	// flat: the files of all units share the deps folder (every version up
	// to now by default).
	flat bool
}

// scan cleans a folder that holds profiles (debug, release), folders of
// target triples or nested build folders (cargo llvm-cov); the rest is
// deleted.
func (c *cargoCleaner) scan(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		switch {
		case e.Name() == ".rustc_info.json" || e.Name() == "CACHEDIR.TAG":
			continue
		case !e.IsDir() || !holdsProfile(p, 3):
			if err := removeTree(p); err != nil {
				return err
			}
		case isDir(filepath.Join(p, ".fingerprint")):
			err = c.flatProfile(p)
		case nestedLayout(p):
			err = c.nestedProfile(p)
		default:
			err = c.scan(p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func holdsProfile(dir string, depth int) bool {
	if isDir(filepath.Join(dir, ".fingerprint")) || nestedLayout(dir) {
		return true
	}
	if depth == 0 {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() && holdsProfile(filepath.Join(dir, e.Name()), depth-1) {
			return true
		}
	}
	return false
}

// nestedLayout reports whether a profile has one folder per unit,
// build/<package>/<hash>/{fingerprint,out} (-Z build-dir-new-layout).
func nestedLayout(dir string) bool {
	pkgs, err := os.ReadDir(filepath.Join(dir, "build"))
	if err != nil {
		return false
	}
	for _, p := range pkgs {
		units, err := os.ReadDir(filepath.Join(dir, "build", p.Name()))
		if err != nil {
			continue
		}
		for _, u := range units {
			if isDir(filepath.Join(dir, "build", p.Name(), u.Name(), "fingerprint")) {
				return true
			}
		}
	}
	return false
}

// keepOnly deletes the entries of dir that are not in names.
func keepOnly(dir string, names ...string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
next:
	for _, e := range entries {
		for _, n := range names {
			if e.Name() == n && e.IsDir() {
				continue next
			}
		}
		if err := removeTree(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func readDirs(dir string) []fs.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	return entries
}

// flatProfile cleans .fingerprint/<package>-<hash>, build/<package>-<hash>
// and deps/<file>-<hash>.*.
func (c *cargoCleaner) flatProfile(dir string) error {
	if err := keepOnly(dir, ".fingerprint", "build", "deps", "incremental"); err != nil {
		return err
	}
	prof := &cargoProfile{dir: dir, flat: true}
	c.profiles = append(c.profiles, prof)
	// What each unit was compiled from, by hash.
	origin := map[string]bool{} // hash → third-party
	note := func(hash, file string) {
		ext := c.thirdParty(file)
		if have, ok := origin[hash]; ok {
			ext = ext && have
		}
		origin[hash] = ext
	}
	for _, e := range readDirs(filepath.Join(dir, "deps")) {
		if stem, ok := strings.CutSuffix(e.Name(), ".d"); ok && !e.IsDir() {
			if m := unitRe.FindStringSubmatch(stem); m != nil {
				note(m[2], filepath.Join(dir, "deps", e.Name()))
			}
		}
	}
	for _, b := range readDirs(filepath.Join(dir, "build")) {
		m := unitRe.FindStringSubmatch(b.Name())
		if m == nil || !b.IsDir() {
			continue
		}
		for _, e := range readDirs(filepath.Join(dir, "build", b.Name())) {
			if strings.HasSuffix(e.Name(), ".d") && !e.IsDir() {
				note(m[2], filepath.Join(dir, "build", b.Name(), e.Name()))
			}
		}
	}
	// A package is kept when units of it are known to be third-party and
	// none is not: the run of a build script says nothing about itself.
	good, bad := map[string]bool{}, map[string]bool{}
	prints := readDirs(filepath.Join(dir, ".fingerprint"))
	for _, f := range prints {
		if m := unitRe.FindStringSubmatch(f.Name()); m != nil {
			if ext, ok := origin[m[2]]; ok && ext {
				good[m[1]] = true
			} else if ok {
				bad[m[1]] = true
			}
		}
	}
	for _, f := range prints {
		p := filepath.Join(dir, ".fingerprint", f.Name())
		m := unitRe.FindStringSubmatch(f.Name())
		if m == nil || !f.IsDir() || !good[m[1]] || bad[m[1]] {
			if err := removeTree(p); err != nil {
				return err
			}
			continue
		}
		c.addUnit(prof, f.Name(), m[2], p, filepath.Join(dir, "build", f.Name()))
	}
	return c.pruneIncremental(filepath.Join(dir, "incremental"))
}

// nestedProfile cleans build/<package>/<hash>/{fingerprint,out,run}.
func (c *cargoCleaner) nestedProfile(dir string) error {
	if err := keepOnly(dir, "build", "incremental"); err != nil {
		return err
	}
	prof := &cargoProfile{dir: dir}
	c.profiles = append(c.profiles, prof)
	for _, pkg := range readDirs(filepath.Join(dir, "build")) {
		pdir := filepath.Join(dir, "build", pkg.Name())
		good, bad := false, false
		_ = filepath.WalkDir(pdir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".d") && filepath.Base(filepath.Dir(p)) != "fingerprint" {
				if c.thirdParty(p) {
					good = true
				} else {
					bad = true
				}
			}
			return nil
		})
		if !pkg.IsDir() || !good || bad {
			if err := removeTree(pdir); err != nil {
				return err
			}
			continue
		}
		for _, u := range readDirs(pdir) {
			c.addUnit(prof, path.Join(pkg.Name(), u.Name()), u.Name(), filepath.Join(pdir, u.Name(), "fingerprint"), filepath.Join(pdir, u.Name()))
		}
	}
	return c.pruneIncremental(filepath.Join(dir, "incremental"))
}

func (c *cargoCleaner) addUnit(prof *cargoProfile, name, hash, fingerprint string, more ...string) {
	rel, err := filepath.Rel(c.root, prof.dir)
	if err != nil {
		return
	}
	u := cargoUnit{key: filepath.ToSlash(rel) + "/" + name, profile: prof, hash: hash, dirs: append([]string{fingerprint}, more...)}
	for _, e := range readDirs(fingerprint) {
		if strings.HasPrefix(e.Name(), "doc-") || c.readsWorkspace(filepath.Join(fingerprint, e.Name())) {
			// Its result is not kept, or depends on files of the repository.
			u.drop = true
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			if t := info.ModTime(); t.After(u.built) {
				u.built = t
			}
			if t := accessTime(info); t.After(u.read) {
				u.read = t
			}
		}
	}
	c.units = append(c.units, u)
}

// readsWorkspace reports whether the fingerprint of a build script names a
// file of the workspace outside of the build folder.
func (c *cargoCleaner) readsWorkspace(file string) bool {
	name := filepath.Base(file)
	if c.workspace == "" || !strings.HasPrefix(name, "run-build-script") || !strings.HasSuffix(name, ".json") || !regular(file) {
		return false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return true
	}
	text := strings.ReplaceAll(string(data), `\\`, "/")
	for {
		i := strings.Index(text, `"`+c.workspace+"/")
		if i < 0 {
			return false
		}
		text = text[i+1:]
		if !strings.HasPrefix(text, c.folder+"/") {
			return true
		}
	}
}

// expire drops the units not used for unitKeep, then the files in the deps
// folders that belong to no unit left.
func (c *cargoCleaner) expire() error {
	for _, u := range c.units {
		if _, old := c.prev[u.key]; old && u.built.Before(c.since) && u.read.After(c.since) {
			// Copied long before and read since: accesses are recorded.
			c.next.Tracked = true
			break
		}
	}
	hashes := map[*cargoProfile]map[string]bool{}
	for _, u := range c.units {
		last, known := c.prev[u.key]
		if !known || u.built.After(c.since) || u.read.After(c.since) {
			last = c.now.Unix()
		}
		keep := c.now.Sub(time.Unix(last, 0)) < unitKeep
		if !c.next.Tracked {
			keep = c.now.Sub(u.built) < unitKeepUntracked
		}
		if !keep || u.drop {
			for _, d := range u.dirs {
				if err := removeTree(d); err != nil {
					return err
				}
			}
			continue
		}
		c.next.Units[u.key] = last
		if hashes[u.profile] == nil {
			hashes[u.profile] = map[string]bool{}
		}
		hashes[u.profile][u.hash] = true
	}
	for _, prof := range c.profiles {
		if !prof.flat {
			continue
		}
		for _, name := range []string{"deps", "build"} {
			for _, e := range readDirs(filepath.Join(prof.dir, name)) {
				if hashes[prof][hashOf(e.Name())] {
					continue
				}
				if err := removeTree(filepath.Join(prof.dir, name, e.Name())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// hashOf is the unit hash in the name of a file: libserde-<hash>.rlib,
// serde-<hash>.serde.1a2b-cgu.0.rcgu.o.
func hashOf(name string) string {
	stem, _, _ := strings.Cut(name, ".")
	if m := unitRe.FindStringSubmatch(stem); m != nil {
		return m[2]
	}
	return ""
}

func (c *cargoCleaner) pruneIncremental(dir string) error {
	for _, e := range readDirs(dir) {
		info, err := e.Info()
		if err != nil || c.now.Sub(info.ModTime()) > incrementalKeep {
			if err := removeTree(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// thirdParty reports whether every source named by a dependency file of
// rustc comes from a registry, a Git dependency, the toolchain or the build
// folder itself, and one at least from the first three. Anything else is
// code of the repository, or unknown.
func (c *cargoCleaner) thirdParty(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDepInfo))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(c.root, file)
	if err != nil {
		return false
	}
	rel = "/" + filepath.ToSlash(rel)
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		// "<output>: <source> <source>...", spaces in names escaped.
		out, list, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok || strings.HasPrefix(out, "#") {
			continue
		}
		// Where the build folder was when this was written.
		built := strings.TrimSuffix(unescape(out), rel)
		for _, src := range splitDeps(list) {
			src = unescape(src)
			switch {
			case thirdPartyRe.MatchString(src):
				found = true
			case strings.HasSuffix(unescape(out), rel) && strings.HasPrefix(src, built+"/"):
			case strings.Contains(src, "/build/") && strings.Contains(src, "/out/"):
				// Generated by a build script; the first rule names the .d
				// file itself, the others the libraries.
			default:
				return false
			}
		}
	}
	return found
}

func unescape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\ `, " "), `\`, "/")
}

// splitDeps splits at the spaces that are not escaped.
func splitDeps(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' || (i > 0 && s[i-1] == '\\') {
			continue
		}
		if i > start {
			out = append(out, s[start:i])
		}
		start = i + 1
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// errNothingKept marks a folder without anything worth keeping.
var errNothingKept = errors.New("nothing to keep")
