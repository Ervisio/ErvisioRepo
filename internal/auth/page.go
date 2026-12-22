package auth

import (
	"net/http"

	"github.com/google/uuid"
)

// PagePrincipal returns who a browser loading a page of the web UI is, from
// its session cookie: the zero Principal when it is signed out, when the
// session is over, or when it cannot be looked up now. Unlike LoadSession it
// neither answers the request nor touches cookies: a page always loads, and
// its API calls report the problems.
func (m *Middleware) PagePrincipal(r *http.Request) (Principal, bool) {
	token := m.Cookies.Session(r)
	if token == "" || m.Sessions == nil {
		return Principal{}, false
	}
	s, err := m.Sessions.Lookup(r.Context(), token)
	if err != nil {
		return Principal{}, false
	}
	p := s.Principal()
	return p, p.UserID != uuid.Nil
}
