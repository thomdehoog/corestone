package frontends

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const valid = `{"frontends":[
 {"id":"risk-view","dir":"risk","mount":"/views/risk","spa":true,"role":"user",
  "permissions":["entries:r","links:r","config.entries:r"],
  "scopes":["/projects/safety"],"excludedScopes":["/projects/safety/archive"],"apiScopes":["/projects/safety"],
  "links":[{"target":"cs-ext-views","label":"Risk matrix","icon":"risk","href":"/views/risk/?{context}","order":10}]},
 {"id":"admin","dir":"admin","mount":"/admin/","role":"admin",
  "permissions":["config.entries:w","config.entries:d","auth:w","users:d"],
  "links":[{"target":"cs-ext-admin","label":"Administration","href":"/admin/?folder={folder}","order":1}]}]}`

func TestParse(t *testing.T) {
	dir := t.TempDir()
	def, err := Parse([]byte(valid), dir)
	if err != nil {
		t.Fatal(err)
	}
	admin, risk := def.Frontends[0], def.Frontends[1] // sorted by id
	if admin.ID != "admin" || risk.Mount != "/views/risk/" || risk.Dir != filepath.Join(dir, "risk") ||
		strings.Join(risk.Scopes, ",") != "projects/safety" || !risk.SPA {
		t.Fatalf("definition %+v", def.Frontends)
	}
	// Neither folder has an index.html yet: said, not refused.
	if len(def.Warnings) != 2 || !strings.Contains(def.Warnings[0], "no index.html") {
		t.Fatalf("warnings %v", def.Warnings)
	}
	bad := func(what, old, new, want string) {
		t.Helper()
		if !strings.Contains(valid, old) {
			t.Fatalf("%s: fixture has no %q", what, old)
		}
		_, err := Parse([]byte(strings.Replace(valid, old, new, 1)), dir)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	bad("mount below the API", `"/views/risk"`, `"/api/risk"`, "which Corestone serves itself")
	bad("mount at the root", `"/views/risk"`, `"/"`, "not the root")
	bad("same mount twice", `"/admin/"`, `"/views/risk/"`, "overlaps")
	bad("same id twice", `"id":"admin"`, `"id":"risk-view"`, "used twice")
	bad("unknown permission", `"links:r"`, `"links:x"`, `unknown permission "links:x"`)
	bad("no delete for authorization", `"auth:w"`, `"auth:d"`, `unknown permission "auth:d"`)
	bad("unknown role", `"role":"user"`, `"role":"guest"`, "role must be")
	bad("relative scope", `"scopes":["/projects/safety"]`, `"scopes":["projects/safety"]`, "from the repository root")
	bad("link leaving the mount", `"href":"/admin/?folder={folder}"`, `"href":"https://elsewhere.example/"`, "must lead into the frontend's mount")
	bad("unknown key", `"spa":true`, `"spa":true,"html":"<b>"`, "unknown field")
	if _, err := Parse([]byte(strings.Replace(valid, `"apiScopes":["/projects/safety"]`, `"apiScopes":["/projects/other"]`, 1)), dir); err != nil {
		t.Fatal(err)
	} else if def, _ := Parse([]byte(strings.Replace(valid, `"apiScopes":["/projects/safety"]`, `"apiScopes":["/projects/other"]`, 1)), dir); !strings.Contains(strings.Join(def.Warnings, "\n"), "outside its apiScopes") {
		t.Errorf("warnings %v", def.Warnings)
	}
}

func TestActive(t *testing.T) {
	for _, c := range []struct {
		folder           string
		scopes, excluded []string
		want             bool
	}{
		{"anywhere", nil, nil, true},
		{"projects/safety", []string{"projects/safety"}, nil, true},
		{"projects/safety/sub", []string{"projects/safety"}, nil, true},
		{"projects/safetynet", []string{"projects/safety"}, nil, false},
		{"projects", []string{"projects/safety"}, nil, false},
		{"archive/2026", []string{"archive/2026"}, []string{"archive"}, false}, // exclusion always wins
		{"x", []string{""}, []string{"archive"}, true},
		{"", nil, []string{""}, false},
	} {
		if got := Active(c.folder, c.scopes, c.excluded); got != c.want {
			t.Errorf("Active(%q, %v, %v) = %v", c.folder, c.scopes, c.excluded, got)
		}
	}
}

func TestReloadAndServe(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "frontends.json")
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("risk/index.html", "<p>risk</p>")
	write("risk/app.js", "risk()")
	write("admin/index.html", "<p>admin</p>")
	write("secret.txt", "outside")
	write("frontends.json", valid)
	reg, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	get := func(url string) (int, string) {
		t.Helper()
		f := reg.Match(strings.SplitN(url, "?", 2)[0])
		if f == nil {
			return 0, ""
		}
		w := httptest.NewRecorder()
		Serve(w, httptest.NewRequest(http.MethodGet, url, nil), f)
		return w.Code, w.Body.String()
	}
	for url, want := range map[string]string{
		"/views/risk/":              "200 <p>risk</p>",
		"/views/risk/app.js":        "200 risk()",
		"/views/risk/some/route":    "200 <p>risk</p>", // a single-page app
		"/views/risk/../secret.txt": "400",             // cannot leave the folder
		"/admin/":                   "200 <p>admin</p>",
		"/admin/?folder=a":          "200 <p>admin</p>",
		"/admin/missing.js":         "404",
		"/views/risk":               "301",
		"/views/other/":             "0",
	} {
		code, body := get(url)
		if s := strings.TrimSpace(strings.Join([]string{itoa(code), body}, " ")); !strings.HasPrefix(s, want) {
			t.Errorf("%s: %q, want %q", url, s, want)
		}
	}

	// An invalid file is rejected; the last valid definition stays.
	time.Sleep(10 * time.Millisecond)
	write("frontends.json", `{"frontends":[{"id":"x"}]}`)
	if reg.Reload() || len(reg.All()) != 2 {
		t.Fatalf("an invalid file took effect: %+v", reg.All())
	}
	// A valid change applies: the removed frontend stops being served.
	write("frontends.json", strings.Replace(valid, `"id":"risk-view"`, `"id":"risk"`, 1)+"\n")
	if !reg.Reload() || reg.All()[1].ID != "risk" {
		t.Fatalf("the change did not apply: %+v", reg.All())
	}
	write("frontends.json", `{"frontends":[]}`)
	if !reg.Reload() || reg.Match("/admin/") != nil {
		t.Fatal("a removed frontend is still served")
	}
	if reg.Reload() {
		t.Fatal("an unchanged file was applied again")
	}
	var none *Registry
	if none.All() != nil || none.Match("/admin/") != nil {
		t.Fatal("no registry must mean no frontends")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	return string([]byte{byte('0' + n/100), byte('0' + n/10%10), byte('0' + n%10)})
}
