package httpapi

import (
	"errors"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/orgs"
	"github.com/Ervisio/ErvisioRepo/internal/releases"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Title, description and Open Graph tags of the public pages, for search
// engines and for the preview of a link in a chat: neither runs the SPA.
// They hold what an anonymous visitor may read, whoever asks.

const (
	siteName = "ErvisioRepo"
	// maxMetaDescription is about what previews and result pages show.
	maxMetaDescription = 200
)

// pageMeta describes a public page.
type pageMeta struct {
	title, description string
	// path is the canonical address, without the host.
	path string
	// kind is the Open Graph type.
	kind string
	// image is an absolute URL, or empty.
	image string
}

// setMeta writes m; a later call (a release in its repository) replaces it.
func (c *pageCall) setMeta(m pageMeta) {
	base := strings.TrimRight(c.d.Meta.PublicURL, "/")
	c.out.title = m.title + " · " + siteName
	tags := []string{}
	prop := func(attr, name, value string) {
		if value != "" {
			tags = append(tags, `<meta `+attr+`="`+name+`" content="`+html.EscapeString(value)+`">`)
		}
	}
	prop("name", "description", m.description)
	prop("property", "og:site_name", siteName)
	prop("property", "og:type", m.kind)
	prop("property", "og:title", m.title)
	prop("property", "og:description", m.description)
	if base != "" {
		prop("property", "og:url", base+m.path)
		tags = append(tags, `<link rel="canonical" href="`+html.EscapeString(base+m.path)+`">`)
	}
	prop("name", "twitter:card", "summary")
	if strings.HasPrefix(m.image, "/") {
		m.image = base + m.image
	}
	if strings.HasPrefix(m.image, "https://") || strings.HasPrefix(m.image, "http://") {
		prop("property", "og:image", m.image)
	}
	c.out.meta = tags
}

// repoMeta describes the public repository of the page.
func (c *pageCall) repoMeta(r repos.Repo) {
	list := []repos.Repo{r}
	if r.AvatarURL == "" {
		if err := c.d.Repos.MarkOwnerAvatars(c.ctx, list); err != nil {
			c.d.Log.WarnContext(c.ctx, "page lookup", "error", err)
		}
	}
	image := r.AvatarURL
	if image == "" {
		image = list[0].OwnerAvatarURL
	}
	m := pageMeta{title: r.FullName(), description: cutText(r.Description), path: "/" + jsEscape(r.Owner) + "/" + jsEscape(r.Name),
		kind: "object", image: image}
	if m.description == "" {
		m.description = "Repository " + r.FullName()
	}
	c.setMeta(m)
}

// releasePage preloads the release and, in a public repository, describes it.
func releasePage(c *pageCall) {
	id, tag := c.param("id"), c.param("*")
	if tag != "" {
		c.repoFetch("/releases"+jsQuery("tag", tag, "limit", "1"), "")
	} else {
		c.repoFetch("/releases/"+jsEscape(id), "")
	}
	c.repoFetch("/releases/latest", "")
	if c.repo.Visibility != authz.Public || c.d.Releases == nil {
		return
	}
	var rel releases.Release
	if tag != "" {
		list, err := c.d.Releases.List(c.ctx, auth.Principal{}, c.repo.Owner, c.repo.Name, tag, 0, 1)
		if err != nil {
			return
		}
		if len(list) == 0 {
			// A draft is there for the people who can see it.
			c.out.missing = !authz.Allowed(c.repo.Permission, authz.ActPush)
			return
		}
		rel = list[0]
	} else {
		uid, err := uuid.Parse(id)
		if err != nil {
			c.out.missing = true
			return
		}
		if rel, err = c.d.Releases.Get(c.ctx, auth.Principal{}, c.repo.Owner, c.repo.Name, uid); err != nil {
			return
		}
	}
	title := rel.Name
	if title == "" {
		title = rel.Tag
	}
	full := c.repo.FullName()
	m := pageMeta{title: title + " · " + full, description: cutText(plainText(rel.Body)), kind: "article",
		path:  "/" + jsEscape(c.repo.Owner) + "/" + jsEscape(c.repo.Name) + "/releases/tag/" + jsEscape(rel.Tag),
		image: c.repo.AvatarURL}
	if m.description == "" {
		m.description = "Release " + rel.Tag + " of " + full
	}
	c.setMeta(m)
}

// profilePage serves /<name>: a user, or an organization, whose page the
// client opens instead.
func profilePage(c *pageCall) {
	name := c.param("owner")
	if c.d.Identity == nil {
		return
	}
	p, err := c.d.Identity.UserProfile(c.ctx, name)
	if errors.Is(err, identity.ErrNotFound) {
		c.orgMeta(name)
		return
	}
	if err != nil {
		return
	}
	c.fetch("/users/"+jsEscape(name), "")
	m := pageMeta{title: p.Username, description: cutText(p.Details.Bio), path: "/" + jsEscape(p.Username), kind: "profile", image: p.AvatarURL}
	if p.DisplayName != "" && p.DisplayName != p.Username {
		m.title = p.DisplayName + " (" + p.Username + ")"
	}
	if m.description == "" {
		m.description = m.title + " on " + siteName
	}
	c.setMeta(m)
}

func orgPage(c *pageCall) {
	c.orgMeta(c.param("org"))
}

func (c *pageCall) orgMeta(name string) {
	if c.d.Orgs == nil {
		return
	}
	o, err := c.d.Orgs.GetPublicOrg(c.ctx, auth.Principal{}, name)
	if errors.Is(err, orgs.ErrNotFound) {
		c.out.missing = true
		return
	}
	if err != nil {
		return
	}
	c.fetch("/orgs/"+jsEscape(name), "")
	m := pageMeta{title: o.Name, description: cutText(o.Description), path: "/orgs/" + jsEscape(o.Name), kind: "profile", image: o.AvatarURL}
	if o.DisplayName != "" && o.DisplayName != o.Name {
		m.title = o.DisplayName + " (" + o.Name + ")"
	}
	if m.description == "" {
		m.description = m.title + " on " + siteName
	}
	c.setMeta(m)
}

var (
	mdFence  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	mdImage  = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdTag    = regexp.MustCompile(`<[^>]*>`)
	mdPrefix = regexp.MustCompile(`(?m)^\s*(?:#{1,6}\s+|[-*+]\s+|\d+\.\s+|>\s?|\|)`)
	mdMark   = regexp.MustCompile("\\*\\*|__|~~|`")
)

// plainText drops the Markdown syntax that would be noise in a preview.
func plainText(md string) string {
	if len(md) > 8<<10 {
		md = strings.ToValidUTF8(md[:8<<10], "")
	}
	for _, r := range []struct {
		re *regexp.Regexp
		to string
	}{{mdFence, " "}, {mdImage, " "}, {mdLink, "$1"}, {mdTag, " "}, {mdPrefix, ""}, {mdMark, ""}} {
		md = r.re.ReplaceAllString(md, r.to)
	}
	return md
}

// cutText makes s one line of at most maxMetaDescription characters, cut
// at a word.
func cutText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxMetaDescription {
		return s
	}
	cut := string([]rune(s)[:maxMetaDescription-1])
	if i := strings.LastIndexByte(cut, ' '); i > maxMetaDescription/2 {
		cut = cut[:i]
	}
	return cut + "…"
}
