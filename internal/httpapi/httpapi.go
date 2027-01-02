// Package httpapi is the REST layer of Corestone (design guide
// §6): artifact APIs (CRUD for entries, documents, links, comments) and
// service APIs (search, tree, effective schemas, overlay analysis, workflow
// evaluation, relationship analysis, history, validation, reindex). It is
// deliberately thin: request decoding, ETag/If-Match handling and status
// code mapping; every rule lives in the Foundation.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/thomdehoog/corestone/internal/accounts"
	"github.com/thomdehoog/corestone/internal/foundation"
	"github.com/thomdehoog/corestone/internal/frontends"
	"github.com/thomdehoog/corestone/internal/gitx"
	"github.com/thomdehoog/corestone/internal/model"
	"github.com/thomdehoog/corestone/internal/ojson"
	"github.com/thomdehoog/corestone/internal/projection"
)

const (
	maxBody       = 4 << 20
	maxAttachment = 32 << 20
	// maxSave bounds the attachments of one Save together; each file is
	// also bounded by maxAttachment on its own.
	maxSave = 128 << 20
)

// Server serves the API for one Foundation.
type Server struct {
	F   *foundation.Foundation
	Hub *Hub
	// Version is reported by GET /api/health.
	Version string
	// Accounts, when set, requires signing in (-auth local); nil keeps the
	// API open with the author named by the client (-auth none).
	Accounts *accounts.Store
	// Diagrams is where the draw.io web app is served ("" when diagrams are off);
	// GET /api/auth tells the client.
	Diagrams string
	// Frontends are the separate apps served next to the main app (the admin,
	// further views); nil when no definition file was given.
	Frontends *frontends.Registry
	roles     *roles
	mux       *http.ServeMux
}

// New builds the API handler.
func New(f *foundation.Foundation) *Server {
	s := &Server{F: f, Hub: NewHub(f), roles: newRoles(f), mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Accounts == nil {
		// The client names its user (percent-encoded) so commits carry them as author.
		if user, err := url.PathUnescape(r.Header.Get("X-Corestone-User")); err == nil && user != "" {
			r = r.WithContext(gitx.WithAuthor(r.Context(), user))
		}
		s.mux.ServeHTTP(w, r)
		return
	}
	// Signed in: the account is the commit author; otherwise only signing in is open.
	acc, err := s.Accounts.Session(r.Context(), sessionToken(r))
	if err != nil {
		fail(w, err)
		return
	}
	if acc != nil {
		if acc.Role, err = s.roles.of(r.Context(), acc.GUID); err != nil {
			fail(w, err)
			return
		}
		ctx := accounts.WithAccount(r.Context(), acc)
		r = r.WithContext(gitx.WithIdentity(ctx, acc.Name, acc.Email))
	} else if !public(r) {
		writeError(w, http.StatusUnauthorized, "sign in required")
		return
	}
	s.mux.ServeHTTP(w, r)
}

// public reports the requests that need no session: health and signing in.
func public(r *http.Request) bool {
	p := r.URL.Path
	return p == "/api/health" || p == "/api/auth" || strings.HasPrefix(p, "/api/auth/")
}

func (s *Server) routes() {
	m := s.mux
	// repository services
	m.HandleFunc("GET /api/health", s.health)
	m.HandleFunc("GET /api/frontends", s.frontendLinks)
	s.authRoutes()
	m.HandleFunc("GET /api/repository", s.status)
	m.HandleFunc("GET /api/repository/tree", s.tree)
	m.HandleFunc("GET /api/repository/search", s.search)
	m.HandleFunc("POST /api/repository/query", s.tableQuery)
	m.HandleFunc("POST /api/repository/query/parse", s.parseQuery)
	m.HandleFunc("POST /api/artifacts/details", s.details)
	m.HandleFunc("GET /api/repository/types", s.types)
	m.HandleFunc("GET /api/repository/values", s.values)
	m.HandleFunc("GET /api/repository/options", s.options)
	m.HandleFunc("GET /api/repository/validate", s.validate)
	m.HandleFunc("POST /api/repository/reindex", s.reindex)
	m.HandleFunc("POST /api/repository/folders/move", s.moveFolder)
	m.HandleFunc("POST /api/repository/maintenance/relocate-metadata", s.relocate)
	m.HandleFunc("GET /api/repository/hids/{hid}", s.hid)
	m.HandleFunc("GET /api/repository/deleted", s.deleted)
	m.HandleFunc("GET /api/ws", s.Hub.Serve)

	// artifact APIs, one collection per kind
	for _, k := range []struct {
		path string
		kind model.Kind
	}{{"entries", model.KindEntry}, {"documents", model.KindDocument}, {"links", model.KindLink}, {"comments", model.KindComment}} {
		kind := k.kind
		m.HandleFunc("POST /api/"+k.path, func(w http.ResponseWriter, r *http.Request) { s.create(w, r, kind) })
		if kind.IsFolderKind() {
			m.HandleFunc("POST /api/"+k.path+"/check", func(w http.ResponseWriter, r *http.Request) { s.check(w, r, kind) })
		}
		m.HandleFunc("GET /api/"+k.path+"/{guid}", func(w http.ResponseWriter, r *http.Request) { s.get(w, r, kind) })
		m.HandleFunc("PUT /api/"+k.path+"/{guid}", func(w http.ResponseWriter, r *http.Request) { s.update(w, r, kind) })
		m.HandleFunc("PATCH /api/"+k.path+"/{guid}", func(w http.ResponseWriter, r *http.Request) { s.update(w, r, kind) })
		m.HandleFunc("DELETE /api/"+k.path+"/{guid}", func(w http.ResponseWriter, r *http.Request) { s.delete(w, r, kind) })
	}
	m.HandleFunc("GET /api/artifacts/{guid}", func(w http.ResponseWriter, r *http.Request) { s.get(w, r, "") })
	m.HandleFunc("PUT /api/artifacts/{guid}", func(w http.ResponseWriter, r *http.Request) { s.update(w, r, "") })
	m.HandleFunc("PATCH /api/artifacts/{guid}", func(w http.ResponseWriter, r *http.Request) { s.update(w, r, "") })
	m.HandleFunc("DELETE /api/artifacts/{guid}", func(w http.ResponseWriter, r *http.Request) { s.delete(w, r, "") })
	m.HandleFunc("GET /api/artifacts/{guid}/schema", s.schemaOf)
	m.HandleFunc("GET /api/artifacts/{guid}/overlay", s.overlay)
	m.HandleFunc("GET /api/artifacts/{guid}/documents", s.documents)
	m.HandleFunc("GET /api/artifacts/{guid}/workflows", s.workflows)
	m.HandleFunc("POST /api/artifacts/{guid}/transition", s.transition)
	m.HandleFunc("POST /api/artifacts/{guid}/save", s.save)
	m.HandleFunc("GET /api/artifacts/{guid}/relationships", s.relationships)
	m.HandleFunc("GET /api/artifacts/{guid}/comments", s.comments)
	m.HandleFunc("GET /api/artifacts/{guid}/history", s.history)
	m.HandleFunc("GET /api/artifacts/{guid}/versions/{blob}", s.version)
	m.HandleFunc("GET /api/artifacts/{guid}/versions/{blob}/files/{name}", s.versionFile)
	m.HandleFunc("POST /api/artifacts/{guid}/move", s.move)
	m.HandleFunc("POST /api/artifacts/{guid}/underlay", s.underlay)
	m.HandleFunc("GET /api/artifacts/{guid}/files/{name}", s.getFile)
	m.HandleFunc("PUT /api/artifacts/{guid}/files/{name}", s.putFile)
	m.HandleFunc("DELETE /api/artifacts/{guid}/files/{name}", s.deleteFile)

	// configuration
	m.HandleFunc("GET /api/config", s.getConfig)
	m.HandleFunc("GET /api/config/effective", s.configAnalysis)
	m.HandleFunc("GET /api/icons/{name}", s.icon)
	m.HandleFunc("GET /api/config/schema", s.configSchema)
	m.HandleFunc("POST /api/config/preview", s.previewConfig)
	m.HandleFunc("PUT /api/config", s.configAdmin(s.putConfig))
	m.HandleFunc("DELETE /api/config", s.configAdmin(s.deleteConfig))
	m.HandleFunc("GET /api/schemas/effective", s.effectiveSchema)
	m.HandleFunc("GET /api/workflows/{id}", s.getWorkflow)

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})
}

// ---- helpers --------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}

// fail maps domain errors to status codes. Internal details are logged,
// never sent.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		// The client went away (navigation, abort): nothing to report.
		writeError(w, 499, "client closed request")
		return
	case errors.Is(err, context.DeadlineExceeded):
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusGatewayTimeout, "the request took too long")
		return
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, strip(err, model.ErrNotFound, "not found"))
	case errors.Is(err, model.ErrValidation):
		writeError(w, http.StatusBadRequest, strip(err, model.ErrValidation, "validation failed"))
	case errors.Is(err, model.ErrPrecondition):
		writeError(w, http.StatusPreconditionFailed, strip(err, model.ErrPrecondition, "precondition failed"))
	case errors.Is(err, model.ErrMaintenance):
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, strip(err, model.ErrMaintenance, "repository is in maintenance mode"))
	case errors.Is(err, model.ErrConflict):
		writeError(w, http.StatusConflict, strip(err, model.ErrConflict, "conflict"))
	case errors.Is(err, model.ErrUnavailable):
		w.Header().Set("Retry-After", "5")
		log.Printf("httpapi: unavailable: %v", err)
		writeError(w, http.StatusServiceUnavailable, "projection temporarily unavailable")
	default:
		log.Printf("httpapi: internal error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// strip renders "<sentinel>: detail" as "detail" (or a default).
func strip(err, sentinel error, def string) string {
	msg := err.Error()
	if i := strings.Index(msg, sentinel.Error()+": "); i >= 0 {
		return msg[i+len(sentinel.Error())+2:]
	}
	if msg == sentinel.Error() {
		return def
	}
	return msg
}

func readObject(w http.ResponseWriter, r *http.Request) (*ojson.Object, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large or unreadable")
		return nil, false
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return ojson.NewObject(), true
	}
	o, err := ojson.ParseBody(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "request body must be a JSON object: "+err.Error())
		return nil, false
	}
	return o, true
}

// ifMatch extracts the expected ETag from If-Match (RFC 9110: quoted,
// optionally weak, "*" or a list; the first tag wins for a list).
func ifMatch(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("If-Match"))
	if h == "" {
		return ""
	}
	if h == "*" {
		return "*"
	}
	first := strings.TrimSpace(strings.Split(h, ",")[0])
	first = strings.TrimPrefix(first, "W/")
	return strings.Trim(first, `"`)
}

func setETag(w http.ResponseWriter, etag string) {
	if etag != "" {
		w.Header().Set("ETag", `"`+etag+`"`)
	}
}

// guidParam validates the {guid} path value; invalid values are 404s.
func guidParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	g, err := model.NormalizeGUID(r.PathValue("guid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return "", false
	}
	return g, true
}

func intParam(r *http.Request, name string, def int) int {
	if v := r.URL.Query().Get(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func boolParam(r *http.Request, name string, def bool) bool {
	v := r.URL.Query().Get(name)
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// ---- artifact APIs --------------------------------------------------------

func (s *Server) create(w http.ResponseWriter, r *http.Request, kind model.Kind) {
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	var v *foundation.View
	var err error
	switch kind {
	case model.KindLink:
		v, err = s.F.CreateLink(r.Context(), body)
	case model.KindComment:
		v, err = s.F.CreateComment(r.Context(), body)
	default:
		v, err = s.F.CreateArtifact(r.Context(), kind, body)
	}
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, v.ETag)
	w.Header().Set("Location", "/api/"+collection(v.Meta.Kind)+"/"+v.Meta.GUID)
	writeJSON(w, http.StatusCreated, v)
}

// check answers whether an entry or document could be created from the
// body (as for creating it), without creating it: {ok, problems}. A
// problem is reported as a result, not as an error status.
func (s *Server) check(w http.ResponseWriter, r *http.Request, kind model.Kind) {
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	err := s.F.CheckArtifact(r.Context(), kind, body)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "problems": []string{}})
	case errors.Is(err, model.ErrValidation):
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "problems": []string{strip(err, model.ErrValidation, "validation failed")}})
	default:
		fail(w, err)
	}
}

func collection(k model.Kind) string {
	switch k {
	case model.KindEntry:
		return "entries"
	case model.KindDocument:
		return "documents"
	case model.KindLink:
		return "links"
	case model.KindComment:
		return "comments"
	}
	return "artifacts"
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, kind model.Kind) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	v, err := s.F.Get(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	if kind != "" && v.Meta.Kind != kind {
		writeError(w, http.StatusNotFound, "no "+string(kind)+" with this GUID")
		return
	}
	setETag(w, v.ETag)
	if inm := ifNoneMatch(r); inm != "" && inm == v.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func ifNoneMatch(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if h == "" || h == "*" {
		return ""
	}
	return strings.Trim(strings.TrimPrefix(strings.TrimSpace(strings.Split(h, ",")[0]), "W/"), `"`)
}

func (s *Server) update(w http.ResponseWriter, r *http.Request, kind model.Kind) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	if kind != "" {
		if !s.checkKind(w, r, guid, kind) {
			return
		}
	}
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	v, err := s.F.UpdateArtifact(r.Context(), guid, ifMatch(r), body)
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, v.ETag)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) checkKind(w http.ResponseWriter, r *http.Request, guid string, kind model.Kind) bool {
	loc, err := s.F.DB.Locate(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return false
	}
	if loc.Kind != kind {
		writeError(w, http.StatusNotFound, "no "+string(kind)+" with this GUID")
		return false
	}
	return true
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request, kind model.Kind) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	if kind != "" && !s.checkKind(w, r, guid, kind) {
		return
	}
	if err := s.F.DeleteArtifact(r.Context(), guid, ifMatch(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) schemaOf(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	eff, loc, err := s.F.SchemaOf(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema": eff, "type": loc.Type, "folder": loc.Folder, "kind": loc.Kind})
}

func (s *Server) overlay(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	ov, err := s.F.Overlay(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) documents(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	docs, err := s.F.UsedInDocuments(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	ws, err := s.F.Workflows(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": ws})
}

func (s *Server) transition(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	v, err := s.F.Transition(r.Context(), guid, body.String("field"), body.String("transition"), ifMatch(r))
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, v.ETag)
	writeJSON(w, http.StatusOK, v)
}

// save publishes everything the detail form changed as one commit. The
// body is the JSON change set, or multipart/form-data with that JSON in a
// "changes" part and one "file" part per attachment to store. A document's
// save may create entries (addEntries, each with a key "new:…" the content
// uses; their files are "entryfile:<key>" parts); the response's created
// gives the GUID each got.
func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	var body *ojson.Object
	var files []foundation.SaveFile
	entryFiles := map[string][]foundation.SaveFile{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxSave+maxBody)
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, http.StatusBadRequest, "malformed multipart body: "+err.Error())
			return
		}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the save is larger than %d MiB in total or unreadable", maxSave>>20))
				return
			}
			limit := int64(maxAttachment)
			if part.FormName() == "changes" {
				limit = maxBody
			}
			data, err := io.ReadAll(io.LimitReader(part, limit+1))
			if err != nil {
				writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the save is larger than %d MiB in total or unreadable", maxSave>>20))
				return
			}
			if int64(len(data)) > limit {
				if part.FormName() == "changes" {
					writeError(w, http.StatusRequestEntityTooLarge, "the changes are too large")
				} else {
					writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("attachment %q is larger than %d MiB", part.FileName(), maxAttachment>>20))
				}
				return
			}
			switch part.FormName() {
			case "changes":
				if body, err = ojson.ParseBody(data); err != nil {
					writeError(w, http.StatusBadRequest, "changes must be a JSON object: "+err.Error())
					return
				}
			case "file":
				files = append(files, foundation.SaveFile{Name: part.FileName(), Content: data})
			default:
				if key, ok := strings.CutPrefix(part.FormName(), "entryfile:"); ok {
					entryFiles[key] = append(entryFiles[key], foundation.SaveFile{Name: part.FileName(), Content: data})
				}
			}
		}
		if body == nil {
			body = ojson.NewObject()
		}
	} else if body, ok = readObject(w, r); !ok {
		return
	}
	req := &foundation.SaveRequest{Patch: body.Object("patch"), PutFiles: files}
	for _, v := range body.Array("transitions") {
		if o, ok := v.(*ojson.Object); ok {
			req.Transitions = append(req.Transitions, foundation.SaveTransition{Field: o.String("field"), Transition: o.String("transition")})
		}
	}
	for _, v := range body.Array("addLinks") {
		if o, ok := v.(*ojson.Object); ok {
			req.AddLinks = append(req.AddLinks, o)
		}
	}
	for _, v := range body.Array("addComments") {
		if o, ok := v.(*ojson.Object); ok {
			req.AddComments = append(req.AddComments, o)
		}
	}
	// A removed link is its GUID, or {guid, etag} with the version the user saw.
	req.RemoveLinkETags = map[string]string{}
	for _, v := range body.Array("removeLinks") {
		switch x := v.(type) {
		case string:
			req.RemoveLinks = append(req.RemoveLinks, x)
		case *ojson.Object:
			if g := x.String("guid"); g != "" {
				req.RemoveLinks = append(req.RemoveLinks, g)
				req.RemoveLinkETags[g] = strings.Trim(x.String("etag"), `"`)
			}
		}
	}
	req.Overwrite = strings.Trim(body.String("overwrite"), `"`)
	keys := map[string]bool{}
	for _, v := range body.Array("addEntries") {
		if o, ok := v.(*ojson.Object); ok {
			e := foundation.SaveEntry{Key: o.String("key"), Request: o.Clone(), Files: entryFiles[o.String("key")]}
			e.Request.Delete("key")
			keys[e.Key] = true
			req.AddEntries = append(req.AddEntries, e)
		}
	}
	for k := range entryFiles {
		if !keys[k] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("files are given for %s, which is not among the new entries", k))
			return
		}
	}
	for _, v := range body.Array("removeFiles") {
		if n, ok := v.(string); ok {
			req.RemoveFiles = append(req.RemoveFiles, n)
		}
	}
	v, err := s.F.Save(r.Context(), guid, ifMatch(r), req)
	var conflict *foundation.SaveConflict
	if errors.As(err, &conflict) {
		// The overlapping changes, for the user to cancel or overwrite.
		writeJSON(w, http.StatusPreconditionFailed, map[string]any{"error": "changed by someone else meanwhile",
			"status": http.StatusPreconditionFailed, "etag": conflict.ETag, "conflicts": conflict.Conflicts})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, v.ETag)
	if len(req.Created) > 0 {
		writeJSON(w, http.StatusOK, struct {
			*foundation.View
			Created map[string]string `json:"created"`
		}{v, req.Created})
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) relationships(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	rel, err := s.F.Relationships(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (s *Server) comments(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	c, err := s.F.Comments(r.Context(), guid)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"comments": c})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	h, err := s.F.HistoryPage(r.Context(), guid, intParam(r, "limit", 200), r.URL.Query().Get("before"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// version serves an artifact as it was: /versions/{blob}?commit=<sha>.
func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	v, err := s.F.Version(r.Context(), guid, r.PathValue("blob"), r.URL.Query().Get("commit"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) versionFile(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	data, sha, err := s.F.VersionFile(r.Context(), guid, r.PathValue("blob"), r.URL.Query().Get("commit"), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	serveAttachment(w, r.PathValue("name"), sha, data)
}

func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	v, err := s.F.MoveArtifact(r.Context(), guid, body.String("path"))
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, v.ETag)
	writeJSON(w, http.StatusOK, v)
}

// underlay creates a new base below an entry from fields it sets itself:
// {"title": "...", "fields": ["id", ...]}.
func (s *Server) underlay(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	var fields []string
	for _, v := range body.Array("fields") {
		id, isString := v.(string)
		if !isString {
			writeError(w, http.StatusBadRequest, "fields must be field ids")
			return
		}
		fields = append(fields, id)
	}
	u, err := s.F.CreateUnderlay(r.Context(), guid, ifMatch(r), body.String("title"), fields)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	data, sha, err := s.F.Attachment(r.Context(), guid, r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	serveAttachment(w, r.PathValue("name"), sha, data)
}

func serveAttachment(w http.ResponseWriter, name, sha string, data []byte) {
	setETag(w, sha)
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Content-Disposition", "inline; filename=\""+strings.ReplaceAll(name, `"`, "")+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Attachments are user content served from the application origin: a
	// sandboxed policy keeps an uploaded HTML file from running as the app.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}

func (s *Server) putFile(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAttachment))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "attachment too large")
		return
	}
	if err := s.F.PutAttachment(r.Context(), guid, r.PathValue("name"), data); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) {
	guid, ok := guidParam(w, r)
	if !ok {
		return
	}
	if err := s.F.DeleteAttachment(r.Context(), guid, r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- repository services --------------------------------------------------

// health is the liveness/readiness probe: 200 while the projection
// database answers, 503 otherwise. Maintenance mode is reported but is not
// a failure: the API keeps serving what the current phase allows.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	st := s.F.DB.Status()
	body := map[string]any{
		"status":      "ok",
		"version":     s.Version,
		"database":    true,
		"maintenance": st.Maintenance,
		"sessions":    s.Hub.Clients(),
	}
	if err := s.F.DB.Ping(ctx); err != nil {
		body["status"] = "unavailable"
		body["database"] = false
		writeJSON(w, http.StatusServiceUnavailable, body)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.F.Status(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	t, err := s.F.Tree(r.Context(), q.Get("path"), boolParam(r, "subtree", false), intParam(r, "limit", projection.DefaultLimit), intParam(r, "offset", 0))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	q := projection.Query{
		Text:    qs.Get("q"),
		Type:    qs.Get("type"),
		Folder:  qs.Get("path"),
		Subtree: boolParam(r, "subtree", true),
		HID:     qs.Get("hid"),
		Sort:    qs.Get("sort"),
		Limit:   intParam(r, "limit", projection.DefaultLimit),
		Offset:  intParam(r, "offset", 0),
		Lang:    qs.Get("query"),
		Strict:  boolParam(r, "strict", false),
	}
	warnings := []projection.Warning{}
	q.Warnings = &warnings
	for _, k := range qs["kind"] {
		for _, part := range strings.Split(k, ",") {
			if part = strings.TrimSpace(part); part != "" {
				kind, err := model.ParseKind(part)
				if err != nil {
					fail(w, err)
					return
				}
				q.Kinds = append(q.Kinds, kind)
			}
		}
	}
	for key, vals := range qs {
		switch {
		case strings.HasPrefix(key, "field."):
			if q.Fields == nil {
				q.Fields = map[string]string{}
			}
			q.Fields[strings.TrimPrefix(key, "field.")] = vals[0]
		}
	}
	if v := qs.Get("valid"); v != "" {
		b := boolParam(r, "valid", true)
		q.Valid = &b
	}
	res, total, err := s.F.Search(r.Context(), q)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"artifacts": res, "total": total, "limit": q.Limit, "offset": q.Offset}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	writeJSON(w, http.StatusOK, out)
}

// readJSON decodes a JSON request body into v.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large or unreadable")
		return false
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return true
	}
	if err := json.Unmarshal(data, v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

var collections = map[string]model.Kind{"entries": model.KindEntry, "documents": model.KindDocument, "links": model.KindLink, "comments": model.KindComment}

// tableQuery returns the sorted GUIDs of a generic table (TSK-34):
// {filter: {q, path, subtree, kind, type, types, hid, fields, states, valid},
// sort: [{col, dir}], limit} -> {total, ids, truncated}.
func (s *Server) tableQuery(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Filter struct {
			Q       string            `json:"q"`
			Query   string            `json:"query"`  // in the query language; combined with the rest by AND
			Strict  bool              `json:"strict"` // refuse a query with warnings
			Path    string            `json:"path"`
			Subtree *bool             `json:"subtree"`
			Kind    []string          `json:"kind"`
			Type    string            `json:"type"`
			Types   []string          `json:"types"`
			HID     string            `json:"hid"`
			Fields  map[string]string `json:"fields"`
			Valid   *bool             `json:"valid"`
		} `json:"filter"`
		Sort  []string `json:"sort"` // "~" in front: descending
		Limit int      `json:"limit"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	f := body.Filter
	for i, t := range f.Types {
		// "entries/*" names the collection; the filter wants the kind.
		if c, ok := strings.CutSuffix(t, "/*"); ok {
			if k, ok := collections[c]; ok {
				f.Types[i] = string(k) + "/*"
			}
		}
	}
	q := projection.Query{Text: f.Q, Type: f.Type, Types: f.Types, Folder: f.Path, Subtree: f.Subtree == nil || *f.Subtree,
		HID: f.HID, Fields: f.Fields, Valid: f.Valid, Lang: f.Query, Strict: f.Strict}
	for _, k := range f.Kind {
		kind, err := model.ParseKind(k)
		if err != nil {
			fail(w, err)
			return
		}
		q.Kinds = append(q.Kinds, kind)
	}
	res, err := s.F.TableQuery(r.Context(), q, body.Sort, body.Limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// parseQuery parses a query of the query language without running it:
// {query} -> {tree, warnings}. The tree is null for an empty query. A
// query that cannot be parsed is refused with the position of the problem.
func (s *Server) parseQuery(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query string `json:"query"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	tree, warnings, err := s.F.DB.CompileQuery(r.Context(), body.Query)
	if err != nil {
		fail(w, err)
		return
	}
	if warnings == nil {
		warnings = []projection.Warning{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tree": tree, "warnings": warnings})
}

// details returns table rows by GUID: {ids, columns} -> {artifacts, related}.
// Without columns every field value is included.
func (s *Server) details(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs     []string `json:"ids"`
		Columns []string `json:"columns"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	res, err := s.F.Details(r.Context(), body.IDs, body.Columns)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) types(w http.ResponseWriter, r *http.Request) {
	types, err := s.F.Types(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": types})
}

// values lists field values in use (?type=&field=&path=), most frequent first.
func (s *Server) values(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	vals, err := s.F.FieldValues(r.Context(), q.Get("type"), q.Get("field"), q.Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": vals})
}

// options lists the options of a dynamic enumeration field.
func (s *Server) options(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts, warnings, err := s.F.FieldOptions(r.Context(), q.Get("type"), q.Get("field"), q.Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"options": opts}
	if len(warnings) > 0 {
		out["warnings"] = warnings // of the source's query
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	issues, err := s.F.DB.Validate(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	errs := 0
	for _, i := range issues {
		if i.Severity == "error" {
			errs++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"issues": issues, "errors": errs, "warnings": len(issues) - errs})
}

func (s *Server) reindex(w http.ResponseWriter, r *http.Request) {
	if s.F.DB.Maintenance() {
		fail(w, model.ErrMaintenance)
		return
	}
	s.F.Reindex()
	if s.Accounts != nil {
		// Accounts are rebuilt from their file just like the projection from Git.
		if err := s.Accounts.Load(r.Context()); err != nil {
			log.Printf("httpapi: reload accounts: %v", err)
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) moveFolder(w http.ResponseWriter, r *http.Request) {
	body, ok := readObject(w, r)
	if !ok {
		return
	}
	n, err := s.F.MoveFolder(r.Context(), body.String("from"), body.String("to"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": n})
}

func (s *Server) relocate(w http.ResponseWriter, r *http.Request) {
	n, err := s.F.RelocateMetadata(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"relocated": n})
}

func (s *Server) hid(w http.ResponseWriter, r *http.Request) {
	hid := r.PathValue("hid")
	if err := model.ValidateHID(hid); err != nil {
		fail(w, err)
		return
	}
	recs, err := s.F.HIDLookup(r.Context(), hid)
	if err != nil {
		fail(w, err)
		return
	}
	if len(recs) == 0 {
		writeError(w, http.StatusNotFound, "no artifact ever carried this HID")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hid": r.PathValue("hid"), "records": recs})
}

func (s *Server) deleted(w http.ResponseWriter, r *http.Request) {
	filter := ""
	if q := r.URL.Query().Get("guid"); q != "" {
		g, err := model.NormalizeGUID(q)
		if err != nil {
			fail(w, err)
			return
		}
		filter = g
	}
	d, err := s.F.DB.Deleted(r.Context(), filter, intParam(r, "limit", 200))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": d})
}

// ---- configuration --------------------------------------------------------

// getConfig lists a folder's configuration files (?scope=, ?all=true for
// every folder), or returns one file with its ETag when ?path= is given.
func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if rel := q.Get("path"); rel != "" {
		data, sha, err := s.F.ConfigFile(r.Context(), q.Get("scope"), rel)
		if err != nil {
			fail(w, err)
			return
		}
		if n, _ := model.ClassifyConfig(rel); n.Role == model.RoleIcon {
			writeIcon(w, r, data, sha)
			return
		}
		setETag(w, sha)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
		return
	}
	files, err := s.F.ConfigFiles(r.Context(), q.Get("scope"), boolParam(r, "all", false))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": configOut(files)})
}

// icon serves an icon as seen from a folder (?path=), nearest folder first.
func (s *Server) icon(w http.ResponseWriter, r *http.Request) {
	data, sha, err := s.F.Icon(r.Context(), r.PathValue("name"), r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeIcon(w, r, data, sha)
}

// writeIcon sends an SVG icon. Clients revalidate with the ETag, so a
// replaced icon shows up at once; the sandbox keeps a directly opened file inert.
func writeIcon(w http.ResponseWriter, r *http.Request, data []byte, sha string) {
	setETag(w, sha)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if inm := ifNoneMatch(r); inm != "" && inm == sha {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = w.Write(data)
}

func configOut(files []projection.ConfigRecord) []map[string]any {
	out := make([]map[string]any, 0, len(files))
	for _, f := range files {
		m := map[string]any{"path": f.Path, "scope": f.Scope, "name": f.Name, "etag": f.BlobSHA, "valid": f.Valid}
		if f.Error != "" {
			m["error"] = f.Error
		}
		if f.Data != nil {
			m["definition"] = json.RawMessage(f.Data)
		}
		out = append(out, m)
	}
	return out
}

// configAnalysis answers what configuration is in effect in a folder
// (?scope=) and where each entry comes from: the file providing it, the
// files it replaces, and the entries removed on the way down.
func (s *Server) configAnalysis(w http.ResponseWriter, r *http.Request) {
	a, err := s.F.ConfigAnalysis(r.Context(), r.URL.Query().Get("scope"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) effectiveSchema(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eff, err := s.F.EffectiveSchema(r.Context(), q.Get("type"), q.Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eff)
}

func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	q := r.URL.Query()
	res, err := s.F.PutConfig(r.Context(), q.Get("scope"), q.Get("path"), data, ifMatch(r))
	if err != nil {
		fail(w, err)
		return
	}
	setETag(w, res.ETag)
	writeJSON(w, http.StatusOK, res)
}

// configSchema answers the JSON Schema of the configuration file of a path
// (?path=entries/types.json): its keys with their meaning, generated from
// the definitions the server parses the files with.
func (s *Server) configSchema(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	n, ok := model.ClassifyConfig(rel)
	if !ok {
		writeError(w, http.StatusBadRequest, "not a configuration file: "+rel)
		return
	}
	schema, ok := model.ConfigSchema(n)
	if !ok {
		writeError(w, http.StatusNotFound, "no schema: "+rel+" is not a JSON file")
		return
	}
	w.Header().Set("Content-Type", "application/schema+json")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(ojson.MustEncode(schema, ojson.DefaultStyle))
}

// previewConfig checks a candidate configuration file without writing it:
// refused like a save when invalid, else the warnings a save would answer.
func (s *Server) previewConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	q := r.URL.Query()
	warnings, err := s.F.PreviewConfig(r.Context(), q.Get("scope"), q.Get("path"), data)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"warnings": warnings})
}

func (s *Server) deleteConfig(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	warnings, err := s.F.DeleteConfig(r.Context(), q.Get("scope"), q.Get("path"), ifMatch(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"warnings": warnings})
}

// getWorkflow resolves a workflow for an artifact type at a folder
// (?type=&path=): workflows may be specific to a type.
func (s *Server) getWorkflow(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wf, err := s.F.WorkflowDef(r.Context(), q.Get("type"), r.PathValue("id"), q.Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wf)
}
