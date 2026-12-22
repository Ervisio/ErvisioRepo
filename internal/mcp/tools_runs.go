package mcp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Limits of the run tools.
const (
	logRows = 1000 // page of GET .../logs
	// failedJobs bounds the failed jobs whose steps and logs are read.
	failedJobs = 5
	// errorLines and tailLines are the lines of a failed step that a run
	// shows: its marked errors and its end.
	errorLines = 10
	tailLines  = 15
	maxLogLine = 2000
)

// ansi are the terminal escape sequences of a log line.
var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

// cleanLog makes a log line readable: no colors, the last state of a line
// redrawn with carriage returns, a bounded length.
func cleanLog(s string) string {
	s = strings.TrimRight(ansi.ReplaceAllString(s, ""), "\r\n ")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	if cut, ok := clip(s, maxLogLine); ok {
		return cut + " [cut]"
	}
	return s
}

type runJob struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	LogLength  int64     `json:"logLength"`
	LogExpired bool      `json:"logExpired"`
	URL        string    `json:"url"`
	Wait       *waitInfo `json:"wait"`
}

// waitInfo is why a run or a job has not started.
type waitInfo struct {
	Reason string `json:"reason"`
}

func (w *waitInfo) approval() bool { return w != nil && w.Reason == "approval" }

// needsApproval reports whether nothing of a run goes on until somebody
// approves it: the run itself, or the jobs that are left.
func needsApproval(run *waitInfo, jobs []runJob) bool {
	if run.approval() {
		return true
	}
	return slices.ContainsFunc(jobs, func(j runJob) bool { return j.Wait.approval() }) &&
		!slices.ContainsFunc(jobs, func(j runJob) bool {
			return j.Status == "queued" || j.Status == "in_progress" || j.Status == "waiting" && !j.Wait.approval()
		})
}

func (j *runJob) failed() bool { return j.Conclusion == "failure" || j.Conclusion == "timed_out" }

type jobStep struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	LogIndex   int64  `json:"logIndex"`
	LogLength  int64  `json:"logLength"`
}

func (s *jobStep) failed() bool { return s.Conclusion == "failure" || s.Conclusion == "timed_out" }

// title is the name on one line: a step without a name has its whole script.
func (s *jobStep) title() string {
	first, _, more := strings.Cut(strings.TrimSpace(s.Name), "\n")
	first, cut := clip(first, 200)
	if more || cut {
		return first + " ..."
	}
	return first
}

// jobDetail is the answer of GET /actions/jobs/{id}.
type jobDetail struct {
	Job   runJob    `json:"job"`
	Steps []jobStep `json:"steps"`
}

// logSpan is a range of log rows, from included, to excluded.
type logSpan struct{ from, to int64 }

// failedSpan is where the log of the failed steps is; the whole log when no
// step says so (a job that never started them).
func (d *jobDetail) failedSpan() logSpan {
	for _, s := range d.Steps {
		if s.failed() && s.LogLength > 0 {
			return logSpan{s.LogIndex, s.LogIndex + s.LogLength}
		}
	}
	return logSpan{0, d.Job.LogLength}
}

// rows reads the log rows of span from the job at base.
func (c *call) rows(base string, span logSpan) ([]string, error) {
	var out []string
	for from := span.from; from < span.to; {
		var page struct {
			Lines []struct {
				Index   int64  `json:"index"`
				Content string `json:"content"`
			} `json:"lines"`
			Next int64 `json:"next"`
		}
		q := url.Values{"from": {strconv.FormatInt(from, 10)}, "limit": {strconv.FormatInt(min(span.to-from, logRows), 10)}}
		if err := c.get(base+"/logs", q, &page); err != nil {
			return nil, err
		}
		for _, l := range page.Lines {
			if l.Index < span.to {
				out = append(out, cleanLog(l.Content))
			}
		}
		if len(page.Lines) == 0 || page.Next <= from {
			break
		}
		from = page.Next
	}
	return out, nil
}

// failures explains why the failed jobs of a run failed: their failed steps
// and last error lines.
func (c *call) failures(owner, name string, jobs []runJob) []any {
	var out []any
	for _, j := range jobs {
		if !j.failed() || len(out) >= failedJobs {
			continue
		}
		f := map[string]any{"job": j.Name, "job_id": j.ID}
		out = append(out, f)
		base := path("repos", owner, name, "actions", "jobs", j.ID)
		var d jobDetail
		if err := c.get(base, nil, &d); err != nil {
			continue
		}
		var steps []any
		for _, s := range d.Steps {
			if s.failed() {
				steps = append(steps, s.title())
			}
		}
		if steps != nil {
			f["failed_steps"] = steps
		}
		if d.Job.LogExpired {
			f["notice"] = "the log has expired"
			continue
		}
		span := d.failedSpan()
		span.from = max(span.from, span.to-logRows)
		rows, err := c.rows(base, span)
		if err != nil {
			continue
		}
		if last := lastErrors(rows); last != "" {
			f["last_lines"] = last
		}
	}
	return out
}

// lastErrors is the end of a failed step, after the errors marked before it.
func lastErrors(rows []string) string {
	rows = slices.DeleteFunc(rows, func(r string) bool { return strings.TrimSpace(r) == "" })
	tail := max(len(rows)-tailLines, 0)
	var out []string
	for _, r := range rows[:tail] {
		if text, ok := strings.CutPrefix(r, "##[error]"); ok || strings.HasPrefix(r, "::error") {
			out = append(out, text)
		}
	}
	out = out[max(len(out)-errorLines, 0):]
	return strings.Join(append(out, rows[tail:]...), "\n")
}

// runView is the answer of get_run and wait_run.
func (c *call) runView(owner, name string, run any, jobs []any, list []runJob) map[string]any {
	link := s(asMap(run), "url")
	out := asMap(pick(prune(run), runKeys...))
	if link != "" {
		out["url"] = link
	}
	out["jobs"] = pick(prune(jobs), "id", "name", "status", "conclusion", "runsOn", "runner", "wait",
		"carriedOver", "startedAt", "completedAt", "logLength")
	if f := c.failures(owner, name, list); f != nil {
		out["failures"] = f
	}
	return out
}

func getRun(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	base, err := runPath(a)
	if err != nil {
		return nil, err
	}
	var run any
	if err := c.get(base, nil, &run); err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodGet, base+"/jobs", nil, nil)
	if err != nil {
		if r != nil && r.status == http.StatusNotFound {
			return c.runView(owner, name, run, nil, nil), nil // imported from GitHub: no jobs here
		}
		return nil, err
	}
	var jobs []any
	var list []runJob
	if err := errors.Join(r.decode(&jobs), r.decode(&list)); err != nil {
		return nil, err
	}
	return c.runView(owner, name, run, jobs, list), nil
}

func waitRun(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	base, err := runPath(a)
	if err != nil {
		return nil, err
	}
	timeout, err := a.int("timeout", 50)
	if err != nil {
		return nil, err
	}
	q := url.Values{"timeout": {strconv.FormatInt(min(max(timeout, 0), 55), 10)}}
	seen, _ := a["seen_failures"].([]any)
	for _, v := range seen {
		q.Add("failed", fmt.Sprint(v))
	}
	r, err := c.do(http.MethodGet, base+"/wait", q, nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Run  any   `json:"run"`
		Jobs []any `json:"jobs"`
	}
	var typed struct {
		Run struct {
			Wait *waitInfo `json:"wait"`
		} `json:"run"`
		Jobs []runJob `json:"jobs"`
	}
	if err := errors.Join(r.decode(&raw), r.decode(&typed)); err != nil {
		return nil, err
	}
	// Failures reported by an earlier call are not explained again.
	fresh := slices.DeleteFunc(slices.Clone(typed.Jobs), func(j runJob) bool { return slices.Contains(seen, any(j.ID)) })
	out := c.runView(owner, name, raw.Run, raw.Jobs, fresh)
	done := out["status"] == "completed"
	out["done"] = done
	if !done {
		out["notice"] = "still running: call wait_run again"
		failed := []any{}
		for _, j := range typed.Jobs {
			if j.failed() {
				failed = append(failed, j.ID)
			}
		}
		if len(failed) > 0 {
			out["notice"] = "a job failed while the others still run: call wait_run again with seen_failures to go on waiting"
			out["seen_failures"] = failed
		}
		if needsApproval(typed.Run.Wait, typed.Jobs) {
			out["notice"] = "the run needs the approval of a maintainer: tell the user instead of waiting"
		}
	}
	return out, nil
}

// ---- job logs ----

func jobLog(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	ids := []string{a.str("job_id")}
	if ids[0] == "" {
		if a.str("run_id") == "" {
			return nil, errors.New("give job_id, or run_id for the failed jobs of a run")
		}
		if ids, err = c.failedJobIDs(a); err != nil {
			return nil, err
		}
	}
	o := &output{}
	if len(ids) == 0 {
		return o, c.noFailedJob(o, a)
	}
	for _, id := range ids {
		if err := c.oneJobLog(o, a, path("repos", owner, name, "actions", "jobs", id), pageBytes/len(ids)); err != nil {
			return nil, err
		}
	}
	return o, nil
}

// noFailedJob answers for a run without failed jobs, which may have failed
// before it had any (an invalid workflow file).
func (c *call) noFailedJob(o *output, a args) error {
	base, err := runPath(a)
	if err != nil {
		return err
	}
	var run struct {
		Error        string `json:"error"`
		ErrorLine    int    `json:"errorLine"`
		WorkflowPath string `json:"workflowPath"`
	}
	if err := c.get(base, nil, &run); err != nil {
		return err
	}
	switch {
	case run.Error == "":
		o.text("no job of this run has failed")
	case run.ErrorLine > 0:
		o.text(fmt.Sprintf("the run failed before it had any job: %s:%d: %s", run.WorkflowPath, run.ErrorLine, run.Error))
	default:
		o.text(fmt.Sprintf("the run failed before it had any job: %s: %s", run.WorkflowPath, run.Error))
	}
	return nil
}

func (c *call) failedJobIDs(a args) ([]string, error) {
	base, err := runPath(a)
	if err != nil {
		return nil, err
	}
	var jobs []runJob
	if err := c.get(base+"/jobs", nil, &jobs); err != nil {
		return nil, err
	}
	var ids []string
	for _, j := range jobs {
		if j.failed() && len(ids) < failedJobs {
			ids = append(ids, j.ID)
		}
	}
	return ids, nil
}

// oneJobLog adds the log of the job at base, at most limit bytes of it.
func (c *call) oneJobLog(o *output, a args, base string, limit int) error {
	var d jobDetail
	if err := c.get(base, nil, &d); err != nil {
		return err
	}
	h := (&header{}).add("job", d.Job.Name).add("job_id", d.Job.ID).add("status", d.Job.Status).
		add("conclusion", d.Job.Conclusion).add("url", d.Job.URL)
	if len(d.Steps) > 0 {
		h.line("steps:")
		for _, st := range d.Steps {
			state := st.Conclusion
			if state == "" {
				state = st.Status
			}
			lines := "no log"
			if st.LogLength > 0 {
				lines = fmt.Sprintf("lines %d-%d", st.LogIndex+1, st.LogIndex+st.LogLength)
			}
			h.line("  %d. %s: %s (%s)", st.Index, st.title(), state, lines)
		}
	}
	if d.Job.LogExpired {
		o.text(h.line("notice: the log has expired").String())
		return nil
	}
	span, err := d.span(a)
	if err != nil {
		return err
	}
	if a.raw("grep") != "" {
		return c.grepLog(o, h, a, base, &d, span, limit)
	}
	want, err := a.int("lines", maxLogLines)
	if err != nil {
		return err
	}
	want = min(max(want, 1), maxLogLines)
	forward := a.has("from_line")
	if forward {
		span.to = min(span.to, span.from+want)
	} else {
		span.from = max(span.from, span.to-want)
	}
	rows, err := c.rows(base, span)
	if err != nil {
		return err
	}
	rows, dropped := fitRows(rows, limit, forward)
	if !forward {
		span.from += int64(dropped)
	}
	last := span.from + int64(len(rows))
	if len(rows) == 0 {
		h.line("lines: 0 of %d", d.Job.LogLength)
	} else {
		h.line("lines: %d-%d of %d", span.from+1, last, d.Job.LogLength)
	}
	switch {
	case forward && last < d.Job.LogLength && len(rows) > 0:
		h.line("next: from_line=%d", last+1)
	case !forward && span.from > 0 && len(rows) > 0:
		h.line("previous: to_line=%d", span.from)
	}
	if d.Job.Status != "completed" {
		h.line("notice: the job is still running, more lines will come")
	}
	o.text(h.String())
	o.text(strings.Join(rows, "\n"))
	return nil
}

// span is the part of the log the arguments select: a step, the failed
// steps, a range of lines, or everything.
func (d *jobDetail) span(a args) (logSpan, error) {
	span := logSpan{0, d.Job.LogLength}
	switch step := a.str("step"); {
	case step != "":
		i := slices.IndexFunc(d.Steps, func(s jobStep) bool { return strconv.Itoa(s.Index) == step || strings.EqualFold(s.Name, step) })
		if i < 0 {
			i = slices.IndexFunc(d.Steps, func(s jobStep) bool { return strings.Contains(strings.ToLower(s.Name), strings.ToLower(step)) })
		}
		if i < 0 {
			return span, fmt.Errorf("no step %q in job %s", step, d.Job.Name)
		}
		span = logSpan{d.Steps[i].LogIndex, d.Steps[i].LogIndex + d.Steps[i].LogLength}
	case a.str("failed_only") == "true", a.str("job_id") == "" && a.str("failed_only") != "false":
		span = d.failedSpan()
	}
	from, err := a.int("from_line", 0)
	if err != nil {
		return span, err
	}
	to, err := a.int("to_line", 0)
	if err != nil {
		return span, err
	}
	if from > 0 {
		span.from = max(span.from, from-1)
	}
	if to > 0 {
		span.to = min(span.to, to)
	}
	if span.from >= span.to && (from > 0 || to > 0) {
		return span, fmt.Errorf("no lines in this range: the log has %d", d.Job.LogLength)
	}
	return span, nil
}

// fitRows keeps the first rows, or the last ones, that fit in limit bytes
// and returns how many it dropped.
func fitRows(rows []string, limit int, first bool) ([]string, int) {
	size := 0
	for n := range rows {
		i := n
		if !first {
			i = len(rows) - 1 - n
		}
		if size += len(rows[i]) + 1; size > limit && n > 0 {
			if first {
				return rows[:n], len(rows) - n
			}
			return rows[i+1:], i + 1
		}
	}
	return rows, 0
}

// grepLog adds the lines of the log that match, with the lines around them.
func (c *call) grepLog(o *output, h *header, a args, base string, d *jobDetail, span logSpan, limit int) error {
	re, err := regexp.Compile("(?i)" + a.raw("grep"))
	if err != nil {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(a.raw("grep")))
	}
	n, err := a.int("context", 0)
	if err != nil {
		return err
	}
	around := int(min(max(n, 0), 20))
	var b strings.Builder
	matches, next := 0, int64(0)
	var before []string // the last lines not written yet
	after, last := 0, int64(-1)
	err = c.scan(base+"/logs/raw", func(r io.Reader) error {
		br := bufio.NewReaderSize(r, 64<<10)
		for i := int64(0); i < span.to; i++ {
			raw, rerr := br.ReadString('\n')
			if raw == "" && rerr != nil {
				break
			}
			if i < span.from {
				continue
			}
			line := cleanLog(dropTime(raw))
			switch hit := re.MatchString(line); {
			case hit:
				if b.Len() > limit {
					next = i + 1
					return nil
				}
				start := i - int64(len(before))
				if around > 0 && last >= 0 && start > last+1 {
					b.WriteString("--\n")
				}
				for j, l := range before {
					fmt.Fprintf(&b, "%d- %s\n", start+int64(j)+1, l)
				}
				fmt.Fprintf(&b, "%d: %s\n", i+1, line)
				before, after, last = nil, around, i
				matches++
			case after > 0:
				fmt.Fprintf(&b, "%d- %s\n", i+1, line)
				after--
				last = i
			case around > 0:
				if len(before) == around {
					before = before[1:]
				}
				before = append(before, line)
			}
			if rerr != nil {
				break
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	h.line("lines: %d", d.Job.LogLength).line("matches: %d", matches)
	if next > 0 {
		h.line("next: from_line=%d", next)
	}
	o.text(h.String())
	o.text(b.String())
	return nil
}

// dropTime removes the time the raw log puts before each line.
func dropTime(line string) string {
	if t, rest, ok := strings.Cut(line, " "); ok && len(t) >= 20 && t[4] == '-' && t[10] == 'T' {
		return rest
	}
	return line
}
