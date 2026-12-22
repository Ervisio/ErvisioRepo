package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Arguments are checked against the schema of the tool before it runs: a
// misspelled one is an error that names the right one instead of being
// ignored, and the names other tools and clients use are accepted.

// argAliases maps other names of an argument, in plain form (see plain), to
// the arguments they may stand for; the first one the tool has wins.
var argAliases = map[string][]string{
	"repository": {"repo"}, "reponame": {"repo"}, "fullname": {"repo"}, "project": {"repo"},
	"file": {"path"}, "filepath": {"path"}, "filename": {"path"}, "dir": {"path"}, "directory": {"path"}, "folder": {"path"},
	"files": {"paths"}, "filepaths": {"paths"}, "paths": {"files"},
	"branch": {"ref", "head"}, "branchname": {"branch", "ref"}, "revision": {"ref", "sha"}, "commit": {"sha", "ref"},
	"commitsha": {"sha", "ref"}, "sha": {"ref"}, "tag": {"ref"}, "ref": {"branch", "sha", "head", "from"}, "basebranch": {"base", "branch"},
	"headbranch": {"head"}, "sourcebranch": {"head"}, "targetbranch": {"base"}, "tagname": {"tag"},
	"frombranch": {"from", "branch"}, "target": {"from"}, "newname": {"name"},
	"offset": {"start_line", "from_line"}, "startline": {"from_line"}, "fromline": {"start_line"}, "from": {"start_line", "from_line"},
	"linestart": {"start_line", "from_line"}, "endline": {"to_line"}, "toline": {"end_line"}, "lineend": {"end_line", "to_line"},
	"to": {"end_line", "to_line"}, "end": {"end_line", "to_line"}, "start": {"start_line", "from_line"}, "tail": {"lines"}, "taillines": {"lines"}, "maxlines": {"lines"},
	"issue": {"number"}, "issuenumber": {"number"}, "pull": {"number"}, "pullnumber": {"number"}, "pullrequest": {"number"},
	"pr": {"number"}, "prnumber": {"number"}, "index": {"number"}, "issueid": {"number"}, "pullid": {"number"},
	"id":  {"run_id", "job_id", "release_id", "item_id", "thread_id", "comment_id", "number"},
	"run": {"run_id"}, "job": {"job_id"}, "release": {"release_id"}, "comment": {"comment_id", "body"},
	"q": {"query"}, "query": {"q", "grep"}, "search": {"query", "q", "grep"}, "text": {"query", "body", "content"},
	"pattern": {"query", "grep"}, "filter": {"glob", "grep"}, "include": {"glob"}, "regex": {"regexp"}, "isregexp": {"regexp"},
	"caseinsensitive": {"ignore_case"}, "contextlines": {"context"}, "workflowid": {"workflow"}, "workflowfile": {"workflow"},
	"limit": {"per_page", "lines"}, "count": {"per_page", "limit"}, "pagesize": {"per_page", "limit"}, "maxresults": {"limit", "per_page"},
	"description": {"body"}, "message": {"body"}, "body": {"message", "description"}, "commitmessage": {"message"},
	"contents": {"content"}, "blobsha": {"sha"}, "oid": {"sha"}, "oldstring": {"old_text"}, "newstring": {"new_text"},
	"old": {"old_text"}, "new": {"new_text"}, "newpath": {"move_to"}, "renameto": {"move_to"}, "org": {"owner"}, "organization": {"org", "owner"},
	"user": {"username"}, "login": {"username"}, "mergemethod": {"method"}, "waitseconds": {"timeout"}, "seconds": {"timeout"},
}

// plain is a name without case and separators: perPage, per_page and
// per-page are the same argument.
func plain(name string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(name))
}

// parseArgs decodes and checks the arguments of t.
func (t *tool) parseArgs(raw []byte) (args, error) {
	a := args{}
	if s := bytes.TrimSpace(raw); len(s) > 0 && string(s) != "null" {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&a); err != nil {
			return nil, errors.New("the arguments must be a JSON object")
		}
	}
	if t.fix != nil {
		t.fix(a)
	}
	if _, ok := t.props["repo"]; ok {
		joinRepo(a, t.props)
	}
	out, err := checkObject(a, t.props, t.required, t.name, "")
	if err != nil {
		return a, err
	}
	return out, nil
}

// joinRepo accepts the repository in two arguments (owner and repo or name).
func joinRepo(a args, props map[string]any) {
	if _, ok := props["owner"]; ok {
		return
	}
	owner := a.str("owner")
	if owner == "" || strings.Contains(a.str("repo"), "/") {
		return
	}
	for _, k := range []string{"repo", "name", "repository", "repo_name", "repoName"} {
		if _, taken := props[k]; taken && k != "repo" {
			continue
		}
		if name := a.str(k); name != "" {
			delete(a, k)
			delete(a, "owner")
			a["repo"] = owner + "/" + name
			return
		}
	}
}

// checkObject returns in with the names of props, or an error that explains
// what is wrong. where is the path of the object in the arguments.
func checkObject(in map[string]any, props map[string]any, required []string, tool, where string) (map[string]any, error) {
	out := make(map[string]any, len(in))
	for _, k := range sortedKeys(in) {
		if in[k] == nil {
			continue // as if missing
		}
		name, ok := argName(k, in, props)
		if !ok {
			return nil, unknownArg(k, props, tool, where)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("argument %s is given twice", where+name)
		}
		schema, _ := props[name].(map[string]any)
		v, err := checkValue(in[k], schema, tool, where+name)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	for _, k := range required {
		if out[k] == nil {
			return nil, fmt.Errorf("argument %s is required", where+k)
		}
	}
	return out, nil
}

// argName finds the argument k stands for: itself, the same name written
// another way, or an alias, unless the argument is given too.
func argName(k string, in, props map[string]any) (string, bool) {
	if _, ok := props[k]; ok {
		return k, true
	}
	p := plain(k)
	for name := range props {
		if plain(name) == p {
			return name, true
		}
	}
	for _, name := range argAliases[p] {
		if _, ok := props[name]; ok && in[name] == nil {
			return name, true
		}
	}
	return "", false
}

func unknownArg(k string, props map[string]any, tool, where string) error {
	msg := fmt.Sprintf("unknown argument %s of %s", where+k, tool)
	if near := nearest(k, props); near != "" {
		msg += fmt.Sprintf("; did you mean %s?", where+near)
	} else {
		msg += "."
	}
	if len(props) == 0 {
		return errors.New(msg + " It takes no arguments.")
	}
	return errors.New(msg + " Accepted: " + strings.Join(sortedKeys(props), ", "))
}

// nearest is the argument with the most similar name, "" when none is.
func nearest(k string, props map[string]any) string {
	p := plain(k)
	for _, name := range argAliases[p] {
		if _, ok := props[name]; ok {
			return name
		}
	}
	best, dist := "", max(len(p)/3, 1)+1
	for _, name := range sortedKeys(props) {
		q := plain(name)
		d := distance(p, q)
		if len(p) > 3 && (strings.Contains(q, p) || strings.Contains(p, q) && len(q) > 3) {
			d = 1
		}
		if d < dist {
			best, dist = name, d
		}
	}
	return best
}

// distance is the Levenshtein distance.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diag := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := diag
			if a[i] != b[j] {
				cost++
			}
			diag = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

// checkValue checks v against a property schema and repairs the harmless
// mistakes: numbers and booleans in quotes, one string for a list.
func checkValue(v any, schema map[string]any, tool, name string) (any, error) {
	switch schema["type"] {
	case "integer":
		switch n := v.(type) {
		case json.Number:
			if _, err := n.Int64(); err == nil {
				return n, nil
			}
			if f, err := n.Float64(); err == nil && f == float64(int64(f)) {
				return json.Number(strconv.FormatInt(int64(f), 10)), nil
			}
		case string:
			if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				return json.Number(strconv.FormatInt(i, 10)), nil
			}
		}
		return nil, fmt.Errorf("argument %s must be an integer", name)
	case "boolean":
		switch b := v.(type) {
		case bool:
			return b, nil
		case string:
			if x, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
				return x, nil
			}
		}
		return nil, fmt.Errorf("argument %s must be true or false", name)
	case "string":
		switch s := v.(type) {
		case json.Number:
			return s.String(), nil
		case string:
			return checkEnum(s, schema, name)
		}
		return nil, fmt.Errorf("argument %s must be a string", name)
	case "array":
		list, ok := v.([]any)
		if !ok {
			list = []any{v}
		}
		items, _ := schema["items"].(map[string]any)
		out := make([]any, len(list))
		for i, e := range list {
			var err error
			if out[i], err = checkValue(e, items, tool, fmt.Sprintf("%s[%d]", name, i)); err != nil {
				return nil, err
			}
		}
		return out, nil
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("argument %s must be an object", name)
		}
		props, _ := schema["properties"].(map[string]any)
		if props == nil {
			return m, nil
		}
		required, _ := schema["required"].([]string)
		return checkObject(m, props, required, tool, name+".")
	}
	return v, nil
}

func checkEnum(s string, schema map[string]any, name string) (any, error) {
	values, _ := schema["enum"].([]string)
	if len(values) == 0 {
		return s, nil
	}
	for _, e := range values {
		if strings.EqualFold(e, strings.TrimSpace(s)) {
			return e, nil
		}
	}
	return nil, fmt.Errorf("argument %s must be one of: %s", name, strings.Join(values, ", "))
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
