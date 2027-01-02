// Package frontends serves separate single-page apps — the admin, further
// views — from the Corestone process and tells the main app where to link
// to them. They are declared in a definition file the operator controls;
// the file is watched and applied without a restart.
package frontends

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thomdehoog/corestone/internal/model"
)

// Frontend is one declared frontend.
type Frontend struct {
	ID    string `json:"id"`
	Dir   string `json:"dir"`   // folder with the built static files
	Mount string `json:"mount"` // URL path the files are served under
	SPA   bool   `json:"spa"`   // unknown paths below Mount fall back to index.html
	// Role says who sees the links and may load the files: "user" or "admin".
	Role string `json:"role"`
	// Permissions is what the frontend may do through the API.
	Permissions []string `json:"permissions"`
	// Scopes and ExcludedScopes say in which repository folders the links
	// appear; APIScopes which folders the frontend may reach.
	Scopes         []string `json:"scopes,omitempty"`
	ExcludedScopes []string `json:"excludedScopes,omitempty"`
	APIScopes      []string `json:"apiScopes,omitempty"`
	Links          []Link   `json:"links"`
}

// Link is a navigation point the main app draws for a frontend.
type Link struct {
	Target string `json:"target"` // id of the element in the main app
	Label  string `json:"label"`
	Icon   string `json:"icon,omitempty"`
	Href   string `json:"href"` // may hold {folder}, {guid}, {context}
	Order  int    `json:"order"`
}

// Definition is a valid definition file.
type Definition struct {
	Frontends []Frontend
	// Warnings are likely mistakes that do not make the file invalid.
	Warnings []string
}

// reserved are URL paths a frontend cannot be mounted at or below.
var reserved = []string{"/api/", "/drawio/", "/chunks/", "/folder/", "/artifact/"}

// Parse reads and checks a definition file. dir is the folder of the file:
// a relative "dir" of a frontend is resolved against it.
func Parse(data []byte, dir string) (*Definition, error) {
	var raw struct {
		Frontends []Frontend `json:"frontends"`
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("not a valid definition: %w", err)
	}
	def := &Definition{Frontends: raw.Frontends}
	ids, mounts := map[string]bool{}, map[string]bool{}
	for i := range def.Frontends {
		f := &def.Frontends[i]
		if f.ID == "" || strings.ContainsAny(f.ID, " /\t\n") {
			return nil, fmt.Errorf("frontend %d: id %q is not a name", i, f.ID)
		}
		if ids[f.ID] {
			return nil, fmt.Errorf("frontend id %q is used twice", f.ID)
		}
		ids[f.ID] = true
		fail := func(format string, a ...any) (*Definition, error) {
			return nil, fmt.Errorf("frontend %q: %s", f.ID, fmt.Sprintf(format, a...))
		}
		if !strings.HasPrefix(f.Mount, "/") || path.Clean(f.Mount) != strings.TrimSuffix(f.Mount, "/") || f.Mount == "/" {
			return fail("mount %q must be a path such as \"/admin/\", and not the root", f.Mount)
		}
		if !strings.HasSuffix(f.Mount, "/") {
			f.Mount += "/"
		}
		for _, r := range reserved {
			if strings.HasPrefix(f.Mount, r) {
				return fail("mount %q is below %s, which Corestone serves itself", f.Mount, r)
			}
		}
		for m := range mounts {
			if strings.HasPrefix(m, f.Mount) || strings.HasPrefix(f.Mount, m) {
				return fail("mount %q overlaps the mount %q of another frontend", f.Mount, m)
			}
		}
		mounts[f.Mount] = true
		if f.Dir == "" {
			return fail("dir is missing")
		}
		if !filepath.IsAbs(f.Dir) {
			f.Dir = filepath.Join(dir, f.Dir)
		}
		if f.Role != "user" && f.Role != "admin" {
			return fail("role must be \"user\" or \"admin\", not %q", f.Role)
		}
		for _, p := range f.Permissions {
			if _, ok := model.ParsePermission(p); !ok {
				return fail("unknown permission %q", p)
			}
		}
		for name, list := range map[string]*[]string{"scopes": &f.Scopes, "excludedScopes": &f.ExcludedScopes, "apiScopes": &f.APIScopes} {
			for j, s := range *list {
				if !strings.HasPrefix(s, "/") {
					return fail("%s: %q must be a path from the repository root, starting with \"/\"", name, s)
				}
				clean, err := model.CleanFolder(s)
				if err != nil {
					return fail("%s: %v", name, err)
				}
				(*list)[j] = clean // "" is the root
			}
		}
		for j, l := range f.Links {
			if l.Target == "" || l.Label == "" {
				return fail("link %d needs a target and a label", j)
			}
			if !strings.HasPrefix(l.Href, f.Mount) {
				return fail("link %q: href %q must lead into the frontend's mount %s", l.Label, l.Href, f.Mount)
			}
			if l.Icon != "" && !model.ValidIconName(l.Icon) {
				return fail("link %q: icon %q is not an icon name", l.Label, l.Icon)
			}
		}
		if st, err := os.Stat(filepath.Join(f.Dir, "index.html")); err != nil || st.IsDir() {
			def.Warnings = append(def.Warnings, fmt.Sprintf("frontend %q: no index.html in %s", f.ID, f.Dir))
		}
		// A link shown where the frontend cannot read is a likely mistake.
		if len(f.APIScopes) > 0 {
			scopes := f.Scopes
			if len(scopes) == 0 {
				scopes = []string{""}
			}
			for _, s := range scopes {
				if !Active(s, f.APIScopes, nil) {
					def.Warnings = append(def.Warnings, fmt.Sprintf("frontend %q: its links appear in /%s, which is outside its apiScopes", f.ID, s))
				}
			}
		}
	}
	sort.SliceStable(def.Frontends, func(i, j int) bool { return def.Frontends[i].ID < def.Frontends[j].ID })
	return def, nil
}

// inside reports whether folder is scope or below it; "" is the root.
func inside(folder, scope string) bool {
	return scope == "" || folder == scope || strings.HasPrefix(folder, scope+"/")
}

// Active reports whether folder is inside at least one scope (none given:
// everywhere) and inside no excluded scope. Exclusion always wins.
func Active(folder string, scopes, excluded []string) bool {
	for _, e := range excluded {
		if inside(folder, e) {
			return false
		}
	}
	if len(scopes) == 0 {
		return true
	}
	for _, s := range scopes {
		if inside(folder, s) {
			return true
		}
	}
	return false
}
