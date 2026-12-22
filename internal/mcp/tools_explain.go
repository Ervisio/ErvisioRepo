package mcp

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

// explain_run: why a run failed, with what is needed to fix it. Each part
// after the failed steps is optional: a part that cannot be read is left out.

const (
	explainRuns    = 10 // earlier failures looked at
	explainLogs    = 3  // of them, those whose error lines are compared
	excerptLines   = 40
	explainCommits = 15
	explainFiles   = 60
)

func explainRunTool() *tool {
	return &tool{name: "explain_run", title: "Explain a failed run", method: http.MethodGet,
		route: "/repos/{owner}/{name}/actions/runs/{id}",
		desc: "Why a run failed, in one call: failed steps with their error lines, the lines of the workflow concerned, what " +
			"changed since the last green run of the workflow, and similar failures.",
		props: props(repoProps, map[string]any{"run_id": pStr("From list_runs")}), required: []string{"repo", "run_id"}, run: explainRun}
}

type explainedRun struct {
	ID           string    `json:"id"`
	RunNumber    int64     `json:"runNumber"`
	WorkflowPath string    `json:"workflowPath"`
	WorkflowName string    `json:"workflowName"`
	Event        string    `json:"event"`
	Ref          string    `json:"ref"`
	Sha          string    `json:"sha"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	CreatedAt    time.Time `json:"createdAt"`
	Error        string    `json:"error"`
	ErrorLine    int       `json:"errorLine"`
	URL          string    `json:"url"`
}

func (r *explainedRun) String() string {
	return fmt.Sprintf("#%d of %s on %s, commit %.10s (run_id %s)", r.RunNumber, r.CreatedAt.UTC().Format("2006-01-02 15:04"),
		shortRef(r.Ref), r.Sha, r.ID)
}

type explainedJob struct {
	runJob
	Key string `json:"key"`
}

// calls reports whether k is a job of the reusable workflow j calls.
func (j *explainedJob) calls(k explainedJob) bool {
	rest, ok := strings.CutPrefix(k.Key, j.Key)
	return ok && rest != "" && (rest[0] == '.' || rest[0] == '[')
}

// failedJob is a failed job with its first failed step.
type failedJob struct {
	explainedJob
	step *jobStep
	last string
	note string
}

type explainer struct {
	c           *call
	owner, name string
	base        string
	run         explainedRun
}

func explainRun(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	p, err := runPath(a)
	if err != nil {
		return nil, err
	}
	e := &explainer{c: c, owner: owner, name: name, base: path("repos", owner, name)}
	if err := c.get(p, nil, &e.run); err != nil {
		return nil, err
	}
	var jobs []explainedJob
	if err := c.get(p+"/jobs", nil, &jobs); err != nil && e.run.Error == "" {
		return nil, err
	}
	state := e.run.Conclusion
	if state == "" {
		state = e.run.Status
	}
	h := (&header{}).add("run", e.run.String()).add("workflow", strings.TrimSpace(e.run.WorkflowName+" "+e.run.WorkflowPath)).
		add("event", e.run.Event).add("title", e.run.Title).add("state", state).add("url", e.run.URL)
	o := &output{}
	var failed []failedJob
	for _, j := range jobs {
		// A job that calls a workflow fails with a job of it, which says more.
		inner := slices.ContainsFunc(jobs, func(k explainedJob) bool { return k.failed() && j.calls(k) })
		if j.failed() && !inner && len(failed) < failedJobs {
			failed = append(failed, e.job(j, true))
		}
	}
	switch {
	case e.run.Error != "":
		h.line("the run failed before it had any job: %s", e.run.Error)
		o.text(h.String())
		if e.run.ErrorLine > 0 {
			o.text(e.excerpt(e.run.WorkflowPath, e.run.ErrorLine-5, e.run.ErrorLine+5))
		}
	case len(failed) == 0:
		o.text(h.line("no job of this run has failed").String())
		return o, nil
	default:
		if e.run.Status != "completed" {
			h.line("notice: the run is still going, more jobs may fail")
		}
		o.text(h.String())
	}
	for i := range failed {
		o.text(e.describe(&failed[i]))
	}
	o.text(e.sinceGreen())
	o.text(e.similar(failed))
	c.forgive()
	return o, nil
}

// job reads the failed step of j, with the end of its log when logs is set.
func (e *explainer) job(j explainedJob, logs bool) failedJob {
	f := failedJob{explainedJob: j}
	base := e.base + path("actions", "jobs", j.ID)
	var d jobDetail
	if e.c.get(base, nil, &d) != nil {
		return f
	}
	if i := slices.IndexFunc(d.Steps, func(s jobStep) bool { return s.failed() }); i >= 0 {
		f.step = &d.Steps[i]
	}
	switch {
	case d.Job.LogExpired:
		f.note = "the log has expired"
	case logs:
		span := d.failedSpan()
		span.from = max(span.from, span.to-logRows)
		if rows, err := e.c.rows(base, span); err == nil {
			f.last = lastErrors(rows)
		}
	}
	return f
}

func (e *explainer) describe(f *failedJob) string {
	h := (&header{}).line("Job %s (job_id %s): %s", f.Name, f.ID, f.Conclusion)
	if f.step != nil {
		h.line("failed step %d: %s", f.step.Index, f.step.title())
	}
	h.add("notice", f.note)
	if f.last != "" {
		h.line("last lines:\n%s", f.last)
	}
	if part := e.workflowPart(f); part != "" {
		h.line("%s", part)
	}
	return h.String()
}

// ---- the workflow ----

// excerpt is the lines from..to of a file at the commit of the run.
func (e *explainer) excerpt(file string, from, to int) string {
	rows := e.file(file)
	from, to = max(from, 1), min(to, len(rows), max(from, 1)+excerptLines-1)
	if from > to {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s, lines %d-%d:\n", file, from, to)
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i, strings.TrimRight(rows[i-1], "\r"))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (e *explainer) file(p string) []string {
	_, _, files, err := e.c.blobs(e.owner, e.name, e.run.Sha, []string{p}, []string{""}, 512<<10)
	if err != nil || files[0].Content == nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(*files[0].Content, "\n"), "\n")
}

// workflowPart is the failed step in the workflow file, or its job when the
// step cannot be told.
func (e *explainer) workflowPart(f *failedJob) string {
	// The key of a job of a reusable workflow has those of its callers first,
	// each with the index of the matrix if it has one: "deploy[1].build".
	file, keys := e.run.WorkflowPath, strings.Split(f.Key, ".")
	for _, caller := range keys[:len(keys)-1] {
		caller, _, _ = strings.Cut(caller, "[")
		_, uses := findJob(e.parse(file), caller)
		if uses == nil || !strings.HasPrefix(uses.Value, "./") {
			return ""
		}
		file = strings.TrimPrefix(uses.Value, "./")
	}
	key := keys[len(keys)-1]
	job, _ := findJob(e.parse(file), key)
	if job == nil {
		return ""
	}
	from, to := job.first, job.last
	if f.step != nil {
		if s := job.step(f.step.Name); s != nil {
			from, to = s.first, s.last
		}
	}
	return e.excerpt(file, from, to)
}

func (e *explainer) parse(file string) *yaml.Node {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.Join(e.file(file), "\n")), &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	return doc.Content[0]
}

// yamlPart is a job or a step with the lines it covers.
type yamlPart struct {
	node        *yaml.Node
	first, last int
}

// field returns the value of a key of a mapping and the line where the next
// key starts, 0 for the last one.
func field(m *yaml.Node, key string) (k, v *yaml.Node, next int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil, 0
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			if i+2 < len(m.Content) {
				next = m.Content[i+2].Line
			}
			return m.Content[i], m.Content[i+1], next
		}
	}
	return nil, nil, 0
}

// findJob returns job key of a workflow and, when it calls another
// workflow, the reference.
func findJob(root *yaml.Node, key string) (*yamlPart, *yaml.Node) {
	_, jobs, after := field(root, "jobs")
	k, job, next := field(jobs, key)
	if job == nil {
		return nil, nil
	}
	if next == 0 {
		next = after
	}
	last := lastLine(job)
	if next > 0 {
		last = min(last, next-1)
	}
	_, uses, _ := field(job, "uses")
	return &yamlPart{node: job, first: k.Line, last: last}, uses
}

// lastLine is where a node ends, as far as its parts tell.
func lastLine(n *yaml.Node) int {
	last := n.Line
	if n.Kind == yaml.ScalarNode && n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		last += strings.Count(strings.TrimRight(n.Value, "\n"), "\n") + 1
	}
	for _, c := range n.Content {
		last = max(last, lastLine(c))
	}
	return last
}

// step finds the step the runner calls name: its own name, or what it runs.
func (p *yamlPart) step(name string) *yamlPart {
	_, steps, _ := field(p.node, "steps")
	if steps == nil {
		return nil
	}
	want := strings.TrimSpace(name)
	for _, s := range steps.Content {
		for _, key := range []string{"name", "run", "uses"} {
			_, v, _ := field(s, key)
			if v == nil {
				continue
			}
			got := strings.TrimSpace(v.Value)
			fixed, _, dynamic := strings.Cut(got, "${{")
			if got == want || "Run "+got == want || "Run "+firstLine(got) == want || dynamic && fixed != "" && strings.HasPrefix(want, fixed) {
				return &yamlPart{node: s, first: s.Line, last: lastLine(s)}
			}
			if key == "name" {
				break // a step with a name is called by it
			}
		}
	}
	return nil
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(l)
}

// ---- other runs ----

func (e *explainer) runs(q url.Values) []explainedRun {
	q.Set("workflow", e.run.WorkflowPath)
	var out struct {
		Runs []explainedRun `json:"runs"`
	}
	if e.c.get(e.base+"/actions/runs", q, &out) != nil {
		return nil
	}
	return slices.DeleteFunc(out.Runs, func(r explainedRun) bool { return r.ID == e.run.ID || !r.CreatedAt.Before(e.run.CreatedAt) })
}

// sinceGreen compares the run with the last one that passed before it, on
// the same branch if there is one.
func (e *explainer) sinceGreen() string {
	branch := shortRef(e.run.Ref)
	green := e.runs(url.Values{"status": {"success"}, "branch": {branch}, "perPage": {"50"}})
	if len(green) == 0 {
		green = e.runs(url.Values{"status": {"success"}, "perPage": {"50"}})
	}
	if len(green) == 0 {
		return "Since the last green run: this workflow has no earlier green run."
	}
	g := green[0]
	h := (&header{}).add("Last green run", g.String())
	if g.Sha == e.run.Sha {
		return h.line("it ran on the same commit: the cause may be outside the code (flaky test, service, runner, secret). " +
			"rerun with failed_only tells.").String()
	}
	var cmp struct {
		MergeBase string `json:"mergeBase"`
		Ahead     int    `json:"ahead"`
		Behind    int    `json:"behind"`
		Commits   []struct {
			Sha     string `json:"sha"`
			Summary string `json:"summary"`
			Author  struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"commits"`
	}
	if e.c.get(e.base+"/compare", url.Values{"base": {g.Sha}, "head": {e.run.Sha}, "diff": {"false"}}, &cmp) != nil {
		return h.line("its commit is not in the repository any more").String()
	}
	h.line("commits since: %d", cmp.Ahead)
	for _, cm := range cmp.Commits[:min(len(cmp.Commits), explainCommits)] {
		h.line("  %.10s %s (%s)", cm.Sha, cm.Summary, cm.Author.Name)
	}
	if cmp.Ahead > explainCommits {
		h.line("  ... %d more: compare base=%.10s head=%.10s", cmp.Ahead-explainCommits, g.Sha, e.run.Sha)
	}
	if cmp.Behind > 0 {
		h.line("it also lacks %d commits the green run had", cmp.Behind)
	}
	var patch patchPage
	q := url.Values{"base": {g.Sha}, "head": {e.run.Sha}, "statOnly": {"true"}, "limit": {fmt.Sprint(explainFiles)}}
	if e.c.get(e.base+"/patch", q, &patch) == nil && patch.Files > 0 {
		h.line("files changed: %d (+%d -%d)\n%s", patch.Files, patch.Additions, patch.Deletions, strings.TrimSuffix(patch.stat(), "\n"))
		if patch.Files > len(patch.Items) {
			h.line("... %d more: compare with stat_only", patch.Files-len(patch.Items))
		}
	}
	return h.String()
}

// similar lists the earlier runs of the workflow where the same step of the
// same job failed.
func (e *explainer) similar(failed []failedJob) string {
	if len(failed) == 0 {
		return ""
	}
	earlier := e.runs(url.Values{"status": {"failure"}, "perPage": {fmt.Sprint(explainRuns + 1)}})
	h, found := &header{}, 0
	for i, r := range earlier[:min(len(earlier), explainRuns)] {
		var jobs []explainedJob
		if e.c.get(e.base+path("actions", "runs", r.ID, "jobs"), nil, &jobs) != nil {
			continue
		}
		for _, j := range jobs {
			k := slices.IndexFunc(failed, func(f failedJob) bool { return f.Key == j.Key })
			if !j.failed() || k < 0 {
				continue
			}
			f := e.job(j, i < explainLogs)
			same := f.step != nil && failed[k].step != nil && f.step.Name == failed[k].step.Name
			if !same {
				continue
			}
			how := "same step"
			if x := errorKey(f.last); x != "" && x == errorKey(failed[k].last) {
				how = "same step and same error"
			}
			h.line("  %s, job %s: %s", r.String(), j.Name, how)
			found++
			break
		}
	}
	if found == 0 {
		return "Similar failures: none in the earlier runs of this workflow."
	}
	return fmt.Sprintf("Similar failures: %d of the last %d failed runs\n%s", found, min(len(earlier), explainRuns), h)
}

var variable = regexp.MustCompile(`0x[0-9a-fA-F]+|[0-9a-f]{7,}|[0-9]+`)

// errorKey is the last line that speaks of an error, without the numbers
// that change from run to run.
func errorKey(lines string) string {
	rows := strings.Split(lines, "\n")
	for _, r := range slices.Backward(rows) {
		l := strings.ToLower(r)
		if strings.Contains(l, "error") || strings.Contains(l, "fail") || strings.Contains(l, "panic") {
			if !strings.Contains(l, "exit code") && !strings.Contains(l, "exitcode") {
				return strings.TrimSpace(variable.ReplaceAllString(r, "#"))
			}
		}
	}
	return ""
}
