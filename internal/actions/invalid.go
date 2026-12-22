package actions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v4"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// maxRunError bounds the error text of a run.
const maxRunError = 2000

// workflowError is a mistake in a workflow file with its line (0: unknown).
type workflowError struct {
	Line int
	Msg  string
}

func (e *workflowError) Error() string {
	if e.Line > 0 {
		return "line " + strconv.Itoa(e.Line) + ": " + e.Msg
	}
	return e.Msg
}

func errorAt(n *yaml.Node, format string, a ...any) error {
	line := 0
	if n != nil {
		line = n.Line
	}
	return &workflowError{Line: line, Msg: fmt.Sprintf(format, a...)}
}

// yamlLineRe finds the line in the errors of the YAML decoder.
var yamlLineRe = regexp.MustCompile(`\bline (\d+)(?:, column \d+)?: *`)

// explainError splits the error of a workflow file into a message without
// its path and the line it is about.
func explainError(path string, err error) (string, int) {
	var we *workflowError
	if errors.As(err, &we) && we.Line > 0 {
		return truncate(we.Msg, maxRunError), we.Line
	}
	msg := err.Error()
	for _, p := range []string{"parse " + path + ": ", path + ": ", "yaml: ", "go-yaml: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	line := 0
	if m := yamlLineRe.FindStringSubmatchIndex(msg); m != nil {
		line, _ = strconv.Atoi(msg[m[2]:m[3]])
		if strings.Count(msg, "line ") == 1 {
			msg = msg[:m[0]] + msg[m[1]:]
		}
	}
	return truncate(strings.TrimSpace(msg), maxRunError), line
}

// syntaxErrorLine finds the line of a YAML syntax error, 0 when raw parses.
// The decoder names the line where the enclosing block began, which can be
// far above the mistake: the first lines of the file that already give the
// same error end on it.
func syntaxErrorLine(raw []byte) int {
	message := func(b []byte) string {
		var n yaml.Node
		if err := yaml.Unmarshal(b, &n); err != nil {
			return yamlLineRe.ReplaceAllString(err.Error(), "")
		}
		return ""
	}
	want := message(raw)
	if want == "" {
		return 0
	}
	lines := bytes.SplitAfter(raw, []byte("\n"))
	return sort.Search(len(lines), func(i int) bool {
		return message(bytes.Join(lines[:i+1], nil)) == want
	}) + 1
}

// nameRe finds the name of a workflow in a file that does not parse.
var nameRe = regexp.MustCompile(`(?m)^name:[ \t]*["']?([^"'#\r\n]+)`)

// workflowName reads the name of a workflow file that may not parse.
func workflowName(f workflowFile) string {
	var doc yaml.Node
	if yaml.Unmarshal(f.Content, &doc) != nil {
		if m := nameRe.FindSubmatch(f.Content); m != nil {
			return strings.TrimSpace(string(m[1]))
		}
		return f.Path
	}
	if len(doc.Content) == 1 {
		if n := mapGet(doc.Content[0], "name"); n != nil && n.Kind == yaml.ScalarNode && n.Value != "" {
			return n.Value
		}
	}
	return f.Path
}

// invalidRun records a failed run without jobs for a workflow file that
// cannot start, so that the mistake is visible where the run is expected.
func (s *Service) invalidRun(ctx context.Context, in runInput, f workflowFile, name string, cause error) error {
	msg, line := explainError(f.Path, cause)
	msg, name = printable(msg), printable(name)
	if n := syntaxErrorLine(f.Content); n > 0 {
		line = n
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("run id: %w", err)
	}
	title := s.runTitle(ctx, in, name)
	content := append([]byte{}, f.Content...) // the column takes no NULL
	var eff effects
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		eff = effects{}
		started, err := startedRun(ctx, q, in, f.Path)
		if err != nil || started != uuid.Nil {
			return err
		}
		num, err := q.NextActionsRunNumber(ctx, dbgen.NextActionsRunNumberParams{RepoID: in.Repo.ID, WorkflowPath: f.Path})
		if err != nil {
			return fmt.Errorf("run number: %w", err)
		}
		run, err := q.InsertActionsRun(ctx, dbgen.InsertActionsRunParams{ID: id, RepoID: in.Repo.ID, WorkflowPath: f.Path,
			WorkflowName: truncate(name, 1024), Workflow: content, Event: in.Event, EventAction: in.Action, Ref: in.Ref,
			Sha: in.Sha, Title: title, RunNumber: num, Status: "queued", ActorID: nullID(in.ActorID),
			TriggerActorID: nullID(in.ActorID), EventPayload: []byte("{}"), HeadRepoID: nullID(in.HeadRepoID), Fork: in.Fork,
			SystemActor: truncate(in.SystemActor, 64), EventKey: in.EventKey, Error: msg,
			ErrorLine: int32(min(line, 1<<30))}) // #nosec G115 -- bounded
		if err != nil {
			return fmt.Errorf("insert run: %w", err)
		}
		return s.finishRun(ctx, q, run, "failure", &eff)
	})
	if err != nil {
		return err
	}
	s.apply(ctx, eff)
	if eff.report {
		s.reportRun(ctx, id)
	}
	return nil
}
