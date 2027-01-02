package httpapi

import (
	"net/http"
	"sort"

	"github.com/thomdehoog/corestone/internal/accounts"
	"github.com/thomdehoog/corestone/internal/frontends"
)

// mayUse reports whether the role of a request covers a frontend's role.
// Without sign-in (-auth none, for testing) everybody counts as admin, so
// the administration links keep their place.
func (s *Server) mayUse(role accounts.Role, f *frontends.Frontend) bool {
	return s.Accounts == nil || f.Role == "user" || role == accounts.RoleAdmin
}

// frontendLinks lists the navigation points of the frontends the current
// user may use. The main app draws them itself (label, icon, link only) and
// shows each only while the current folder is inside its scopes. Kept apart
// from /api/auth so that it can be fetched again after the definition file
// changed.
func (s *Server) frontendLinks(w http.ResponseWriter, r *http.Request) {
	type link struct {
		Frontend       string   `json:"frontend"`
		Target         string   `json:"target"`
		Label          string   `json:"label"`
		Icon           string   `json:"icon,omitempty"`
		Href           string   `json:"href"`
		Order          int      `json:"order"`
		Scopes         []string `json:"scopes"`
		ExcludedScopes []string `json:"excludedScopes"`
	}
	var role accounts.Role
	if acc := accounts.FromContext(r.Context()); acc != nil {
		role = acc.Role
	}
	links := []link{}
	all := s.Frontends.All()
	for i := range all {
		f := &all[i]
		if !s.mayUse(role, f) {
			continue
		}
		for _, l := range f.Links {
			links = append(links, link{f.ID, l.Target, l.Label, l.Icon, l.Href, l.Order,
				append([]string{}, f.Scopes...), append([]string{}, f.ExcludedScopes...)})
		}
	}
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].Target != links[j].Target {
			return links[i].Target < links[j].Target
		}
		if links[i].Order != links[j].Order {
			return links[i].Order < links[j].Order
		}
		return links[i].Frontend < links[j].Frontend
	})
	writeJSON(w, http.StatusOK, map[string]any{"links": links})
}

// ServeFrontend answers a request that belongs to a declared frontend and
// reports whether it did. The files are served only to users with the
// frontend's role: without a session the browser is sent to the main app to
// sign in, and a signed-in user without the role is refused.
func (s *Server) ServeFrontend(w http.ResponseWriter, r *http.Request) bool {
	f := s.Frontends.Match(r.URL.Path)
	if f == nil {
		return false
	}
	var role accounts.Role
	if s.Accounts != nil {
		acc, err := s.Accounts.Session(r.Context(), sessionToken(r))
		if err != nil {
			fail(w, err)
			return true
		}
		if acc == nil {
			http.Redirect(w, r, "/", http.StatusFound)
			return true
		}
		if role, err = s.roles.of(r.Context(), acc.GUID); err != nil {
			fail(w, err)
			return true
		}
	}
	if !s.mayUse(role, f) {
		http.Error(w, "this page is for administrators", http.StatusForbidden)
		return true
	}
	frontends.Serve(w, r, f)
	return true
}
