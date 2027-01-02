package httpapi

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomdehoog/corestone/internal/frontends"
)

// Frontends are linked and served by role: an admin frontend is neither
// listed nor loadable for a user, and nothing is served without a session.
func TestFrontends(t *testing.T) {
	s, _ := newAuthServer(t)
	dir := t.TempDir()
	for name, body := range map[string]string{
		"admin/index.html": "<p>admin app</p>",
		"risk/index.html":  "<p>risk app</p>",
		"frontends.json": `{"frontends":[
 {"id":"risk","dir":"risk","mount":"/views/risk/","spa":true,"role":"user","permissions":["entries:r"],
  "scopes":["/projects/safety"],"excludedScopes":["/projects/safety/archive"],
  "links":[{"target":"cs-ext-views","label":"Risk matrix","icon":"risk","href":"/views/risk/?{context}","order":10}]},
 {"id":"admin","dir":"admin","mount":"/admin/","role":"admin","permissions":["config.entries:w"],
  "links":[{"target":"cs-ext-admin","label":"Administration","href":"/admin/?folder={folder}","order":1}]}]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	if s.Frontends, err = frontends.Open(filepath.Join(dir, "frontends.json")); err != nil {
		t.Fatal(err)
	}
	// As the server program wires it: frontends first, then the API.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.ServeFrontend(w, r) {
			s.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	browser := func() *browserClient {
		jar, _ := cookiejar.New(nil)
		return &browserClient{t: t, url: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	}
	anon, ada, bob := browser(), browser(), browser()
	ada.ok("POST", "/api/auth/setup", `{"name":"Ada","email":"ada@example.org","password":"pw1"}`, 201)
	ada.ok("POST", "/api/accounts", `{"name":"Bob","email":"bob@example.org","password":"pw2"}`, 201)
	bob.ok("POST", "/api/auth/login", `{"email":"bob@example.org","password":"pw2"}`, 200)

	// Without a session: no list, and the pages lead to the main app to sign in.
	anon.ok("GET", "/api/frontends", "", 401)
	anon.ok("GET", "/admin/", "", 302)
	anon.ok("GET", "/views/risk/", "", 302)

	// The admin sees both links, in target and order; the user only the view.
	all := ada.ok("GET", "/api/frontends", "", 200)
	for _, want := range []string{
		`{"frontend":"admin","target":"cs-ext-admin","label":"Administration","href":"/admin/?folder={folder}","order":1,"scopes":[],"excludedScopes":[]}`,
		`{"frontend":"risk","target":"cs-ext-views","label":"Risk matrix","icon":"risk","href":"/views/risk/?{context}","order":10,"scopes":["projects/safety"],"excludedScopes":["projects/safety/archive"]}`,
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("links for the admin lack %s:\n%s", want, all)
		}
	}
	if own := bob.ok("GET", "/api/frontends", "", 200); strings.Contains(own, "cs-ext-admin") || !strings.Contains(own, "cs-ext-views") {
		t.Fatalf("links for a user: %s", own)
	}

	// The files follow the same rule.
	if body := ada.ok("GET", "/admin/?folder=a", "", 200); !strings.Contains(body, "admin app") {
		t.Fatalf("admin page %q", body)
	}
	bob.ok("GET", "/admin/", "", 403)
	if body := bob.ok("GET", "/views/risk/any/route", "", 200); !strings.Contains(body, "risk app") {
		t.Fatalf("view page %q", body)
	}
	// Paths of no frontend go on to the API.
	bob.ok("GET", "/api/health", "", 200)

	// Without sign-in (testing only) everybody counts as admin.
	s.Accounts = nil
	if open := anon.ok("GET", "/api/frontends", "", 200); !strings.Contains(open, "cs-ext-admin") {
		t.Fatalf("links without sign-in: %s", open)
	}
	anon.ok("GET", "/admin/", "", 200)
}
