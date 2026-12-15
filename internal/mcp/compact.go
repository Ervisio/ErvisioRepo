package mcp

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Output limits.
const (
	maxFileBytes = 256 << 10
	maxOutput    = 256 << 10
	maxLogLines  = 2000
	defPerPage   = 30
	maxPerPage   = 100
)

// noisyKeys are fields dropped from every result: links, avatars, sizes
// and the user objects that repeat a login already given.
var noisyKeys = map[string]bool{
	"url": true, "authorUser": true, "sizes": true, "storageState": true, "totalSizeBytes": true,
	"reactions": true, "editedBy": true, "closedByUser": true, "mergedByUser": true,
}

// compact decodes a JSON answer and drops the noisy fields, the URLs and
// the null values.
func compact(body []byte) (any, error) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, errors.New("the API answered something that is not JSON")
	}
	return prune(v), nil
}

func prune(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if val == nil || noisyKeys[k] || strings.HasSuffix(k, "Url") || strings.HasSuffix(k, "URL") {
				delete(t, k)
				continue
			}
			t[k] = prune(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = prune(t[i])
		}
		return t
	}
	return v
}

// drop removes keys from every object of a decoded value (one level).
func drop(v any, keys ...string) any {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range keys {
			delete(t, k)
		}
	case []any:
		for _, e := range t {
			drop(e, keys...)
		}
	}
	return v
}

// pick keeps only keys in an object (and in each object of a list).
func pick(v any, keys ...string) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for _, k := range keys {
			if val, ok := t[k]; ok {
				out[k] = val
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = pick(e, keys...)
		}
		return out
	}
	return v
}

// result compacts an answer for the model.
func (c *call) result(r *response, keys ...string) (any, error) {
	v, err := compact(r.body)
	if err != nil {
		return nil, err
	}
	if len(keys) > 0 {
		v = pick(v, keys...)
	}
	return v, nil
}

// paging is the page of a list tool.
type paging struct {
	page, perPage int64
}

func (a args) paging() (paging, error) {
	page, err := a.int("page", 1)
	if err != nil {
		return paging{}, err
	}
	per, err := a.int("per_page", defPerPage)
	if err != nil {
		return paging{}, err
	}
	return paging{page: max(page, 1), perPage: min(max(per, 1), maxPerPage)}, nil
}

// offsetQuery sets offset and limit for the page.
func (p paging) offsetQuery(q url.Values) url.Values {
	if q == nil {
		q = url.Values{}
	}
	q.Set("offset", strconv.FormatInt((p.page-1)*p.perPage, 10))
	q.Set("limit", strconv.FormatInt(p.perPage, 10))
	return q
}

// list is a page of items; next is the next page, 0 when none.
func (p paging) list(items []any, more bool) map[string]any {
	if items == nil {
		items = []any{}
	}
	out := map[string]any{"items": items, "page": p.page}
	if more {
		out["next_page"] = p.page + 1
	}
	return out
}

// items decodes a list answer (a JSON array, or the array under key).
func items(r *response, key string) ([]any, error) {
	v, err := compact(r.body)
	if err != nil {
		return nil, err
	}
	if key != "" {
		m, _ := v.(map[string]any)
		v = m[key]
	}
	list, _ := v.([]any)
	return list, nil
}

// Coverage. Endpoints that list by user (the user's repositories, issues,
// todos, notifications, searches) return every repository the user can
// see; a connection that covers selected repositories only must not see
// the private ones it does not cover. Public repositories stay visible,
// as they are to anyone.

// coversRepo reports whether the connection may see repository owner/name
// in a list. visibility is the one the API gave ("" when unknown).
func (c *call) coversRepo(owner, name, visibility string) bool {
	g := c.p.Connector
	if g == nil || g.AllRepos || visibility == "public" {
		return true
	}
	key := strings.ToLower(owner + "/" + name)
	if v, ok := c.covered[key]; ok {
		return v
	}
	ok := false
	if c.store != nil {
		row, err := c.store.GetRepoByPath(c.ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
		// Unknown or unreadable: hidden.
		if err == nil {
			ok = row.Repo.Visibility == "public" || g.Covers(row.Repo.ID, row.Repo.OwnerID)
		}
	}
	if c.covered == nil {
		c.covered = map[string]bool{}
	}
	c.covered[key] = ok
	return ok
}

// coverFilter keeps the items whose repository the connection covers;
// repoOf returns the owner, name and visibility of an item ("" owner keeps
// it).
func (c *call) coverFilter(list []any, repoOf func(m map[string]any) (owner, name, visibility string)) []any {
	out := list[:0]
	for _, e := range list {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		owner, name, vis := repoOf(m)
		if owner == "" || c.coversRepo(owner, name, vis) {
			out = append(out, e)
		}
	}
	return out
}

func s(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

// repoOfFullName reads fullName ("owner/name") and visibility.
func repoOfFullName(m map[string]any) (string, string, string) {
	owner, name, ok := strings.Cut(s(m, "fullName"), "/")
	if !ok {
		return "", "", ""
	}
	return owner, name, s(m, "visibility")
}

// repoOfOwnerRepo reads owner and repo (issues, notifications).
func repoOfOwnerRepo(m map[string]any) (string, string, string) {
	if s(m, "owner") == "" || s(m, "repo") == "" {
		// Unknown repository: drop it rather than risk a leak.
		return "-", "-", ""
	}
	return s(m, "owner"), s(m, "repo"), ""
}

// clip cuts a text at limit bytes on a rune boundary.
func clip(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	cut := limit
	for cut > 0 && !utf8RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}

// clipTail keeps the last limit bytes of a text, on a rune boundary.
func clipTail(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	cut := len(text) - limit
	for cut < len(text) && !utf8RuneStart(text[cut]) {
		cut++
	}
	return text[cut:], true
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
