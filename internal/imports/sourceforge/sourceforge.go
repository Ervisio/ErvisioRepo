// Package sourceforge imports the tickets of a SourceForge project
// through its REST API (Allura, read anonymously for public projects):
// the tickets of its trackers become issues, with their labels, their
// milestone and their discussion posts as comments.
//
// SourceForge numbers the tickets of each tracker on their own. The
// first tracker keeps its numbers; the tickets of the next ones come
// after the highest number of the trackers before them, and carry the
// name of their tracker as a label. Merge requests are not in the API and
// the "Files" area is not imported.
package sourceforge

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/imports/kit"
	"github.com/Ervisio/ErvisioRepo/internal/issues"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

const (
	prefix = "sourceforge"
	source = "SourceForge"
	// numbersKey keeps the number offsets of the trackers in the state
	// of the import.
	numbersKey = "sourceforge.numbers"
	pageSize   = 100
	// maxPages bounds the listing of one tracker or thread.
	maxPages = 5000
)

// Importer imports from SourceForge.
type Importer struct{ s kit.Services }

// New returns the importer of SourceForge.
func New(s kit.Services) *Importer { return &Importer{s: s} }

// Provider implements imports.Importer.
func (*Importer) Provider() string { return remotes.ProviderSourceForge }

// Kinds implements imports.Importer. Labels come with the tickets: the
// API has no list of them.
func (*Importer) Kinds() []string {
	return []string{ghsync.ImportLabels, ghsync.ImportMilestones, ghsync.ImportIssues}
}

// Supported implements imports.Importer.
func (*Importer) Supported() bool { return true }

// Import implements imports.Importer.
func (im *Importer) Import(ctx context.Context, c imports.Context) error {
	if c.API == nil {
		return errors.New("the SourceForge API is not available for this remote")
	}
	parts := strings.Split(c.Remote.URL.RepoPath(), "/")
	if len(parts) != 3 || (parts[0] != "p" && parts[0] != "u") || parts[1] == "" {
		return fmt.Errorf("%q is not a SourceForge repository path", c.Remote.URL.RepoPath())
	}
	r := &run{s: im.s, c: c, api: c.API,
		project: "/" + parts[0] + "/" + url.PathEscape(parts[1]),
		ic:      im.s.ImportContext(c, source, prefix, "https://sourceforge.net")}
	if err := r.readTrackers(ctx); err != nil {
		imports.KindFailed(ctx, c, ghsync.ImportIssues, err)
		return nil
	}
	if len(r.trackers) == 0 {
		c.Note(ctx, "the SourceForge project has no ticket tracker: there are no issues to import")
		return nil
	}
	return kit.Run(ctx, c, source, []kit.Kind{
		{Name: ghsync.ImportLabels, Run: r.labels},
		{Name: ghsync.ImportMilestones, Run: r.milestones},
		{Name: ghsync.ImportIssues, Run: r.issues},
	})
}

// ---- API shapes ----

type tool struct {
	Name       string `json:"name"`
	MountPoint string `json:"mount_point"`
	MountLabel string `json:"mount_label"`
	Label      string `json:"label"`
}

type milestone struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	DueDate     string `json:"due_date"`
	Complete    bool   `json:"complete"`
}

// trackerPage is one page of the index of a tracker.
type trackerPage struct {
	Tickets []struct {
		Num int64 `json:"ticket_num"`
	} `json:"tickets"`
	Count         int64       `json:"count"`
	Milestones    []milestone `json:"milestones"`
	TrackerConfig struct {
		Options struct {
			OpenStatusNames   string `json:"open_status_names"`
			ClosedStatusNames string `json:"closed_status_names"`
		} `json:"options"`
	} `json:"tracker_config"`
}

type attachment struct {
	URL string `json:"url"`
}

type post struct {
	Slug        string       `json:"slug"`
	Text        string       `json:"text"`
	Author      string       `json:"author"`
	Timestamp   string       `json:"timestamp"`
	LastEdited  *string      `json:"last_edited"`
	Attachments []attachment `json:"attachments"`
}

type thread struct {
	ID    string `json:"_id"`
	Posts []post `json:"posts"`
	Count int    `json:"count"`
}

type ticket struct {
	Num          int64          `json:"ticket_num"`
	Summary      string         `json:"summary"`
	Description  string         `json:"description"`
	Status       string         `json:"status"`
	ReportedBy   string         `json:"reported_by"`
	AssignedTo   *string        `json:"assigned_to"`
	Labels       []string       `json:"labels"`
	Private      bool           `json:"private"`
	CreatedDate  string         `json:"created_date"`
	ModDate      string         `json:"mod_date"`
	CustomFields map[string]any `json:"custom_fields"`
	Attachments  []attachment   `json:"attachments"`
	Thread       *thread        `json:"discussion_thread"`
	ThreadURL    string         `json:"discussion_thread_url"`
}

// ---- run ----

// tracker is a ticket tool of the project.
type tracker struct {
	mount, label string
	nums         []int64
	milestones   []milestone
	closed       map[string]bool
	offset       int64
}

type run struct {
	s        kit.Services
	c        imports.Context
	ic       ghsync.ImportContext
	api      *remotes.API
	project  string // API path of the project
	trackers []*tracker
}

// readTrackers lists the ticket trackers of the project with their
// ticket numbers, milestones and statuses, and gives them their offsets.
func (r *run) readTrackers(ctx context.Context) error {
	var p struct {
		Tools []tool `json:"tools"`
	}
	if err := r.api.Get(ctx, r.project+"/", &p); err != nil {
		return fmt.Errorf("read the project: %w", err)
	}
	for _, t := range p.Tools {
		if t.Name != "tickets" || t.MountPoint == "" {
			continue
		}
		tr := &tracker{mount: t.MountPoint, label: cmp.Or(t.MountLabel, t.Label, t.MountPoint)}
		if err := r.readTracker(ctx, tr); err != nil {
			return err
		}
		r.trackers = append(r.trackers, tr)
	}
	return r.number(ctx)
}

func (r *run) readTracker(ctx context.Context, tr *tracker) error {
	base := r.project + "/" + url.PathEscape(tr.mount) + "/"
	for page := 0; page < maxPages; page++ {
		var tp trackerPage
		if err := r.api.Get(ctx, base+"?limit="+strconv.Itoa(pageSize)+"&page="+strconv.Itoa(page), &tp); err != nil {
			return fmt.Errorf("read the tracker %s: %w", tr.mount, err)
		}
		if page == 0 {
			tr.milestones = tp.Milestones
			tr.closed = closedStatuses(tp.TrackerConfig.Options.ClosedStatusNames)
		}
		for _, t := range tp.Tickets {
			if t.Num > 0 {
				tr.nums = append(tr.nums, t.Num)
			}
		}
		// SourceForge filters a page after paging it, so a short or even
		// empty page is not the end: only the announced count is.
		if int64(page+1)*pageSize >= tp.Count {
			break
		}
	}
	slices.Sort(tr.nums)
	tr.nums = slices.Compact(tr.nums)
	return nil
}

// closedStatuses returns the statuses that close a ticket, from the
// configuration of its tracker (or the usual ones).
func closedStatuses(names string) map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(names) {
		out[strings.ToLower(n)] = true
	}
	if len(out) == 0 {
		for _, n := range []string{"closed", "fixed", "wont-fix", "invalid", "duplicate", "works-for-me", "rejected", "out-of-date"} {
			out[n] = true
		}
	}
	return out
}

// numbers are the offsets of the trackers, by mount point, chosen on the
// first attempt.
type numbers struct {
	Offsets map[string]int64 `json:"offsets"`
	// Top is the highest local number given.
	Top int64 `json:"top"`
}

func (r *run) number(ctx context.Context) error {
	var nb numbers
	if _, err := r.c.Load(ctx, numbersKey, &nb); err != nil {
		return err
	}
	if nb.Offsets == nil {
		nb.Offsets = map[string]int64{}
	}
	// The trackers numbered by an earlier attempt keep their offsets; the
	// last of them may have grown since. The trackers new to the import
	// come after.
	var fresh []*tracker
	last := int64(-1)
	for _, tr := range r.trackers {
		off, ok := nb.Offsets[tr.mount]
		if !ok {
			fresh = append(fresh, tr)
			continue
		}
		tr.offset = off
		last = max(last, off)
	}
	for _, tr := range r.trackers {
		if _, ok := nb.Offsets[tr.mount]; ok && tr.offset == last {
			nb.Top = max(nb.Top, tr.offset+highest(tr))
		}
	}
	for _, tr := range fresh {
		tr.offset = nb.Top
		nb.Offsets[tr.mount] = tr.offset
		nb.Top += highest(tr)
	}
	if err := r.c.Save(ctx, numbersKey, nb); err != nil {
		return err
	}
	if len(r.trackers) > 1 {
		var b strings.Builder
		b.WriteString("SourceForge trackers were merged into the issues:")
		for i, tr := range r.trackers {
			if i > 0 {
				b.WriteString(";")
			}
			fmt.Fprintf(&b, " %s #N is #(N+%d)", tr.label, tr.offset)
		}
		r.c.Note(ctx, b.String())
	}
	return r.s.Issues.ReserveNumbers(ctx, r.c.RepoID, nb.Top)
}

// highest is the highest ticket number of tr (0 without tickets).
func highest(tr *tracker) int64 {
	if len(tr.nums) == 0 {
		return 0
	}
	return tr.nums[len(tr.nums)-1]
}

// limit is the highest ticket number of tr that fits before the next
// tracker (tickets created after the first attempt may not); 0 for no
// limit.
func (r *run) limit(tr *tracker) int64 {
	next := int64(0)
	for _, o := range r.trackers {
		if o.offset > tr.offset && (next == 0 || o.offset < next) {
			next = o.offset
		}
	}
	if next == 0 {
		return 0
	}
	return next - tr.offset
}

func (r *run) labels(ctx context.Context) error {
	if !r.ic.Includes(ghsync.ImportIssues) {
		r.c.Note(ctx, "SourceForge has no list of labels: the labels are imported with the tickets")
	}
	return nil
}

func (r *run) milestones(ctx context.Context) error {
	for _, tr := range r.trackers {
		for _, m := range tr.milestones {
			gm := issues.GitHubMilestone{ID: milestoneID(m.Name), Title: m.Name, State: issues.StateOpen, DueOn: dueDate(m.DueDate)}
			if m.Description != "" {
				gm.Description = &m.Description
			}
			if m.Complete {
				gm.State = issues.StateClosed
			}
			if _, err := r.s.Issues.ImportMilestone(ctx, r.ic, gm); err != nil {
				return err
			}
		}
	}
	return nil
}

// milestoneID keys a milestone by its name: the trackers of a project
// share their milestones by name, as the repository does.
func milestoneID(name string) int64 { return kit.SyntheticID("milestone", name) }

// dueDate parses the due date of a milestone (MM/DD/YYYY or YYYY-MM-DD).
func dueDate(s string) *time.Time {
	if t, err := time.Parse("01/02/2006", strings.TrimSpace(s)); err == nil {
		return &t
	}
	return kit.Date(strings.TrimSpace(s))
}

func (r *run) issues(ctx context.Context) error {
	var skipped kit.Skipped
	progress := importprogress.From(ctx)
	var total int64
	for _, tr := range r.trackers {
		total += int64(len(tr.nums))
	}
	progress.Total(total)
	for _, tr := range r.trackers {
		lim := r.limit(tr)
		for _, n := range tr.nums {
			if lim > 0 && n > lim {
				skipped.Add(fmt.Sprintf("%s #%d: created after the first attempt of the import", tr.label, n))
			} else if err := r.ticket(ctx, tr, n, &skipped); err != nil {
				return fmt.Errorf("%s #%d: %w", tr.label, n, err)
			}
			progress.Add(1)
		}
	}
	skipped.Note(ctx, r.c, "SourceForge tickets were")
	return r.s.Issues.RecountComments(ctx, r.c.RepoID)
}

func (r *run) ticket(ctx context.Context, tr *tracker, n int64, skipped *kit.Skipped) error {
	var res struct {
		Ticket ticket `json:"ticket"`
	}
	err := r.api.Get(ctx, r.project+"/"+url.PathEscape(tr.mount)+"/"+strconv.FormatInt(n, 10)+"/", &res)
	if remotes.NotFound(err) {
		skipped.Add(fmt.Sprintf("%s #%d: not found", tr.label, n))
		return nil
	}
	if err != nil {
		return err
	}
	t := res.Ticket
	if t.Private {
		skipped.Add(fmt.Sprintf("%s #%d: private", tr.label, n))
		return nil
	}
	gi := issues.GitHubIssue{ID: kit.SyntheticID("ticket", tr.mount, strconv.FormatInt(n, 10)), Number: tr.offset + n,
		Title: t.Summary, State: issues.StateOpen, User: user(t.ReportedBy),
		CreatedAt: date(t.CreatedDate), UpdatedAt: date(t.ModDate)}
	if gi.UpdatedAt.IsZero() {
		gi.UpdatedAt = gi.CreatedAt
	}
	body := r.text(tr, t.Description) + attachments(t.Attachments)
	gi.Body = &body
	status := strings.ToLower(strings.TrimSpace(t.Status))
	if tr.closed[status] || strings.HasPrefix(status, "closed") {
		gi.State = issues.StateClosed
		reason := issues.ReasonCompleted
		switch status {
		case "wont-fix", "invalid", "works-for-me", "rejected", "out-of-date", "closed-rejected", "closed-invalid",
			"closed-wont-fix", "closed-works-for-me", "closed-out-of-date":
			reason = issues.ReasonNotPlanned
		case "duplicate", "closed-duplicate":
			reason = issues.ReasonDuplicate
		}
		gi.StateReason = &reason
	}
	if t.AssignedTo != nil {
		if u := user(*t.AssignedTo); u != nil {
			gi.Assignees = []ghsync.GitHubUser{*u}
		}
	}
	for _, l := range t.Labels {
		gi.Labels = append(gi.Labels, issues.GitHubLabel{Name: l})
	}
	if len(r.trackers) > 1 {
		gi.Labels = append(gi.Labels, issues.GitHubLabel{Name: tr.label})
	}
	if ms, _ := t.CustomFields["_milestone"].(string); ms != "" {
		gi.Milestone = &issues.GitHubMilestone{ID: milestoneID(ms), Title: ms, State: issues.StateOpen,
			CreatedAt: gi.CreatedAt, UpdatedAt: gi.CreatedAt}
	}
	row, _, err := r.s.Issues.ImportIssue(ctx, r.ic, gi)
	if errors.Is(err, issues.ErrNumberTaken) {
		skipped.Add(fmt.Sprintf("%s #%d: the number #%d is taken", tr.label, n, gi.Number))
		return nil
	}
	if err != nil {
		return err
	}
	posts, err := r.posts(ctx, t)
	if err != nil {
		return err
	}
	for _, p := range posts {
		created := date(p.Timestamp)
		updated := created
		if p.LastEdited != nil {
			if e := date(*p.LastEdited); e.After(created) {
				updated = e
			}
		}
		id := kit.SyntheticID("post", tr.mount, strconv.FormatInt(n, 10), p.Slug)
		_, _, err := r.s.Issues.ImportComment(ctx, r.ic, row.ID, issues.ImportedComment{ID: id, User: user(p.Author),
			Body: r.text(tr, p.Text) + attachments(p.Attachments), CreatedAt: created, UpdatedAt: updated})
		if err != nil {
			return err
		}
	}
	return nil
}

// posts returns the discussion posts of t: those of its thread, read
// page by page when the API gives its address, else those the ticket
// carries.
func (r *run) posts(ctx context.Context, t ticket) ([]post, error) {
	var inline []post
	if t.Thread != nil {
		inline = t.Thread.Posts
	}
	p, ok := strings.CutPrefix(t.ThreadURL, r.api.Root)
	if !ok || p == "" || (t.Thread != nil && t.Thread.Count > 0 && t.Thread.Count <= len(inline)) {
		return clean(inline), nil
	}
	p = strings.SplitN(p, "?", 2)[0]
	var all []post
	for page := 0; page < maxPages; page++ {
		var res struct {
			Thread thread `json:"thread"`
		}
		err := r.api.Get(ctx, p+"?limit="+strconv.Itoa(pageSize)+"&page="+strconv.Itoa(page), &res)
		if remotes.NotFound(err) {
			return clean(inline), nil
		}
		if err != nil {
			return nil, fmt.Errorf("read the discussion: %w", err)
		}
		all = append(all, res.Thread.Posts...)
		if len(res.Thread.Posts) < pageSize || (res.Thread.Count > 0 && len(all) >= res.Thread.Count) {
			break
		}
	}
	if len(all) < len(inline) {
		all = inline
	}
	return clean(all), nil
}

// clean drops the posts without a slug or a text and the repeated ones.
func clean(posts []post) []post {
	seen := map[string]bool{}
	out := posts[:0:0]
	for _, p := range posts {
		if p.Slug == "" || strings.TrimSpace(p.Text) == "" && len(p.Attachments) == 0 || seen[p.Slug] {
			continue
		}
		seen[p.Slug] = true
		out = append(out, p)
	}
	return out
}

// ticketRef matches the ticket links of Allura: [#12] in the same
// tracker, [bugs:#12] in another one.
var ticketRef = regexp.MustCompile(`\[(?:([A-Za-z0-9_-]+):)?#([0-9]{1,9})\]`)

// text rewrites the ticket links of a body of the tracker tr to the
// local issue numbers.
func (r *run) text(tr *tracker, body string) string {
	if !strings.Contains(body, "#") {
		return body
	}
	return kit.ReplaceText(body, func(s string) string {
		return ticketRef.ReplaceAllStringFunc(s, func(m string) string {
			sm := ticketRef.FindStringSubmatch(m)
			target := tr
			if sm[1] != "" {
				target = nil
				for _, o := range r.trackers {
					if strings.EqualFold(o.mount, sm[1]) {
						target = o
					}
				}
			}
			n, err := strconv.ParseInt(sm[2], 10, 64)
			if target == nil || err != nil || n <= 0 || !slices.Contains(target.nums, n) {
				return m
			}
			return "#" + strconv.FormatInt(target.offset+n, 10)
		})
	})
}

// attachments lists the attachments of a ticket or a post as links (the
// files stay on SourceForge).
func attachments(list []attachment) string {
	var b strings.Builder
	for _, a := range list {
		u, err := url.Parse(a.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		name := path.Base(u.Path)
		if n, err := url.PathUnescape(name); err == nil {
			name = n
		}
		if b.Len() == 0 {
			b.WriteString("\n\n**Attachments:**\n")
		}
		fmt.Fprintf(&b, "- [%s](%s)\n", strings.NewReplacer("[", `\[`, "]", `\]`).Replace(name), u.String())
	}
	return b.String()
}

// user is the author of a SourceForge record; anonymous posts have
// "*anonymous".
func user(name string) *ghsync.GitHubUser {
	name = strings.TrimSpace(name)
	if name == "" || name == "*anonymous" || name == "nobody" {
		return kit.User(0, "anonymous")
	}
	return kit.User(0, name)
}

// date parses a timestamp of the API ("2014-01-14 12:28:05.393000", UTC).
func date(s string) time.Time {
	t, err := time.Parse(time.DateTime, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}
