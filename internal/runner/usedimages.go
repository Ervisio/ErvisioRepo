package runner

import (
	"bufio"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitea.com/gitea/runner/act/model"
)

const (
	// keepImagesFile lists the images the daily prune must leave alone, one
	// "<unix time of the last use> <image>" per line, next to the state file.
	keepImagesFile = "keep-images"
	// keepImagesFor is how long an image a job used is spared.
	keepImagesFor = 7 * 24 * time.Hour
	// refreshMark is the line that records the last refresh.
	refreshMark = "#refreshed"
)

// usedImages remembers when jobs last used each image. Docker does not know:
// its prune goes by the age of the download, and deleted images of daily use.
type usedImages struct {
	path string
	log  *slog.Logger

	mu     sync.Mutex
	last   map[string]time.Time
	latest time.Time // last refresh
}

func loadUsedImages(stateFile string, log *slog.Logger) *usedImages {
	u := &usedImages{path: filepath.Join(filepath.Dir(stateFile), keepImagesFile), log: log, last: map[string]time.Time{}}
	f, err := os.Open(u.path)
	if err != nil {
		return u
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		at, name, ok := strings.Cut(sc.Text(), " ")
		sec, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil {
			continue
		}
		if name == refreshMark {
			u.latest = time.Unix(sec, 0)
			continue
		}
		u.last[name] = time.Unix(sec, 0)
	}
	return u
}

// touch records that the images are needed now.
func (u *usedImages) touch(images ...string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	for _, s := range images {
		if s = strings.TrimSpace(s); s != "" && !strings.ContainsAny(s, " \t\r\n$") {
			u.last[imageRef(s)] = now
		}
	}
	u.save(now)
}

// save writes the list; the caller holds mu.
func (u *usedImages) save(now time.Time) {
	names := make([]string, 0, len(u.last))
	for name, at := range u.last {
		if now.Sub(at) > keepImagesFor {
			delete(u.last, name)
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	if !u.latest.IsZero() {
		fmt.Fprintf(&b, "%d %s\n", u.latest.Unix(), refreshMark)
	}
	for _, name := range names {
		fmt.Fprintf(&b, "%d %s\n", u.last[name].Unix(), name)
	}
	tmp := u.path + ".tmp"
	err := os.WriteFile(tmp, []byte(b.String()), 0o600)
	if err == nil {
		err = os.Rename(tmp, u.path)
	}
	if err != nil {
		u.log.Warn("list of the images in use not saved", "path", u.path, "err", err)
	}
}

// ready reports whether every image was prepared here before.
func (u *usedImages) ready(images []string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest.IsZero() {
		return false
	}
	for _, s := range images {
		if _, ok := u.last[imageRef(s)]; !ok {
			return false
		}
	}
	return true
}

func (u *usedImages) refreshDue() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return time.Since(u.latest) >= refreshEvery
}

func (u *usedImages) refreshed() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.latest = time.Now()
	u.save(u.latest)
}

// nextRefresh is the time until the next refresh is due.
func (u *usedImages) nextRefresh() time.Duration {
	u.mu.Lock()
	defer u.mu.Unlock()
	return max(refreshEvery-time.Since(u.latest), refreshRetry)
}

// jobImages lists the images a job names itself: its container, its
// services and its docker:// steps. Names with expressions are left out.
func jobImages(job *model.Job) []string {
	var out []string
	if c := job.Container(); c != nil {
		out = append(out, c.Image)
	}
	for _, s := range job.Services {
		if s != nil {
			out = append(out, s.Image)
		}
	}
	for _, st := range job.Steps {
		if st != nil && strings.HasPrefix(st.Uses, "docker://") {
			out = append(out, strings.TrimPrefix(st.Uses, "docker://"))
		}
	}
	return out
}
