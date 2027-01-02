package frontends

import (
	"context"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Registry holds the definition in effect and follows its file.
type Registry struct {
	file string
	cur  atomic.Pointer[Definition]
	seen string // size and time of the file as last read
}

// Open reads the definition file. A file that is missing or invalid at the
// start is an error: the operator named it.
func Open(file string) (*Registry, error) {
	r := &Registry{file: file}
	def, stamp, err := r.read()
	if err != nil {
		return nil, err
	}
	r.cur.Store(def)
	r.seen = stamp
	for _, w := range def.Warnings {
		log.Printf("frontends: %s", w)
	}
	return r, nil
}

func (r *Registry) read() (*Definition, string, error) {
	st, err := os.Stat(r.file)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(r.file)
	if err != nil {
		return nil, "", err
	}
	def, err := Parse(data, filepath.Dir(r.file))
	return def, st.ModTime().String() + "/" + st.Mode().String() + "/" + time.Duration(st.Size()).String(), err
}

// Watch applies changes of the file until ctx ends. An invalid file is
// rejected and logged once; the last valid definition stays in effect.
func (r *Registry) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.Reload()
		}
	}
}

// Reload reads the file if it changed and reports whether a new definition
// took effect.
func (r *Registry) Reload() bool {
	st, err := os.Stat(r.file)
	if err != nil {
		if r.seen != "missing" {
			r.seen = "missing"
			log.Printf("frontends: %s is gone; keeping the last valid definition", r.file)
		}
		return false
	}
	stamp := st.ModTime().String() + "/" + st.Mode().String() + "/" + time.Duration(st.Size()).String()
	if stamp == r.seen {
		return false
	}
	def, stamp, err := r.read()
	r.seen = stamp
	if err != nil {
		log.Printf("frontends: %s rejected, keeping the last valid definition: %v", r.file, err)
		return false
	}
	r.cur.Store(def)
	log.Printf("frontends: %s applied (%d frontends)", r.file, len(def.Frontends))
	for _, w := range def.Warnings {
		log.Printf("frontends: %s", w)
	}
	return true
}

// All returns the frontends in effect. A nil registry has none.
func (r *Registry) All() []Frontend {
	if r == nil {
		return nil
	}
	return r.cur.Load().Frontends
}

// Match finds the frontend a URL path belongs to.
func (r *Registry) Match(urlPath string) *Frontend {
	all := r.All()
	for i := range all {
		if strings.HasPrefix(urlPath, all[i].Mount) || urlPath+"/" == all[i].Mount {
			return &all[i]
		}
	}
	return nil
}

// Serve answers a request below a frontend's mount from its folder: the
// file asked for, or index.html for the mount itself and, in a single-page
// app, for any path that is not a file.
func Serve(w http.ResponseWriter, r *http.Request, f *Frontend) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path+"/" == f.Mount {
		http.Redirect(w, r, f.Mount, http.StatusMovedPermanently)
		return
	}
	rel := path.Clean("/" + strings.TrimPrefix(r.URL.Path, f.Mount)) // cannot leave the folder
	name := filepath.Join(f.Dir, filepath.FromSlash(rel))
	if st, err := os.Stat(name); err != nil || st.IsDir() {
		if rel != "/" && !f.SPA {
			http.NotFound(w, r)
			return
		}
		name = filepath.Join(f.Dir, "index.html")
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, name)
}
