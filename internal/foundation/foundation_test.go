package foundation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/thomdehoog/corestone/internal/gitx"
	"github.com/thomdehoog/corestone/internal/model"
	"github.com/thomdehoog/corestone/internal/ojson"
	"github.com/thomdehoog/corestone/internal/projection"
	"github.com/thomdehoog/corestone/internal/testutil"
)

// typeOfBase reports a validation error from the overlay type rule.
func typeOfBase(err error) bool {
	return errors.Is(err, model.ErrValidation) && strings.Contains(err.Error(), "type of its base")
}

func open(t *testing.T) *Foundation {
	t.Helper()
	f, err := Open(context.Background(), t.TempDir()+"/repo.git", "main", testutil.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func obj(t *testing.T, s string) *ojson.Object {
	t.Helper()
	o, err := ojson.ParseObject([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return o
}

// linkTypes is the root links/types.json of the test domain.
const linkTypes = `{"types":[
	{"id":"verifies","reverseName":"verified by","sourceTypes":["testcase"],"targetTypes":["requirement"],"cardinality":"many-to-one"},
	{"id":"related"}]}`

// seedCommits is the number of commits seed makes (one per file).
const seedCommits = 8

func seed(t *testing.T, f *Foundation) {
	t.Helper()
	put := func(rel, body string) { putConfig(t, f, "", rel, body) }
	put("entries/workflows/dev-workflow.json", `{"initial":"open","states":["open","review","done"],
		"transitions":[{"id":"submit","name":"Send to review","from":"open","to":"review"},{"id":"approve","from":"review","to":"done"},
			{"id":"wave","from":"review","to":"done"},{"id":"reject","from":"review","to":"open"}]}`)
	put("entries/enums/priority-enum.json", `{"options":[{"value":"low"},{"value":"medium"},{"value":"high"}]}`)
	put("entries/requirement-fields.json", `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority","required":true},
		{"id":"rationale","type":"multiline"},{"id":"effort","type":"integer"},{"id":"owner","type":"reference"},{"id":"spec","type":"hyperlink"},
		{"id":"status","name":"Status","type":"workflow","workflow":"dev"}]}`)
	put("entries/types.json", `{"types":[
		{"id":"requirement","displayName":"Requirement","hid":{"prefix":"REQ"}},
		{"id":"testcase","hid":{"prefix":"TC","digits":3}}]}`)
	put("documents/types.json", `{"types":[{"id":"spec","hid":{"prefix":"SPEC"}}]}`)
	put("links/verifies-fields.json", `{"fields":[{"id":"coverage","type":"enum","options":[{"value":"full"},{"value":"partial"}]}]}`)
	put("links/types.json", linkTypes)
	put("comments/types.json", `{"types":[{"id":"comment"}]}`)
}

// stateOf is the state of the artifact's workflow field "status".
func stateOf(v *View) string {
	s, _ := model.FieldsObject(v.Data).Get("status")
	return model.WorkflowStateOf(s)
}

// putConfig stores a configuration file and fails the test on errors.
func putConfig(t *testing.T, f *Foundation, scope, rel, body string) *ConfigWrite {
	t.Helper()
	res, err := f.PutConfig(context.Background(), scope, rel, []byte(body), "")
	if err != nil {
		t.Fatalf("%s/%s: %v", scope, rel, err)
	}
	return res
}

func create(t *testing.T, f *Foundation, kind model.Kind, body string) *View {
	t.Helper()
	v, err := f.CreateArtifact(context.Background(), kind, obj(t, body))
	if err != nil {
		t.Fatalf("create %s: %v", body, err)
	}
	return v
}

func TestLifecycle(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)

	r1 := create(t, f, model.KindEntry, `{"path":"specs/boot","type":"requirement","title":"Boot fast","fields":{"priority":"high","rationale":"latency sells","effort":3}}`)
	if r1.Meta.HID != "REQ-1" || stateOf(r1) != "open" || r1.ETag == "" {
		t.Fatalf("created %+v", r1.Meta)
	}
	r2 := create(t, f, model.KindEntry, `{"path":"specs/boot","type":"requirement","title":"Show progress","fields":{"priority":"low"}}`)
	if r2.Meta.HID != "REQ-2" {
		t.Fatalf("hid %s", r2.Meta.HID)
	}
	tc := create(t, f, model.KindEntry, `{"path":"tests","type":"testcase","title":"Cold boot"}`)
	if tc.Meta.HID != "TC-001" {
		t.Fatalf("padded hid %s", tc.Meta.HID)
	}
	// validation
	for _, bad := range []string{
		`{"path":"specs","type":"requirement","title":"no prio"}`,                                     // required field
		`{"path":"specs","type":"requirement","title":"x","fields":{"priority":"urgent"}}`,            // enum value
		`{"path":"specs","type":"requirement","title":"x","fields":{"priority":"low","effort":"3"}}`,  // integer type
		`{"path":"specs","type":"requirement","title":"x","hid":"REQ-1","fields":{"priority":"low"}}`, // duplicate hid
		`{"path":"../x","type":"requirement","title":"x","fields":{"priority":"low"}}`,                // folder
		`{"path":"specs","type":"requirement","title":"","fields":{"priority":"low"}}`,                // title
		`{"path":"specs","type":"requirement","title":"x","base":"` + model.NewGUID() + `","fields":{"priority":"low"}}`,
		`{"path":"specs","type":"requirement","title":"x","fields":{"priority":"low","owner":"` + model.NewGUID() + `"}}`, // dangling reference
		`{"path":"specs","type":"verifies","title":"x"}`,                                                                  // link type as entry
	} {
		_, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, bad))
		if err == nil {
			t.Errorf("accepted %s", bad)
		} else if !errors.Is(err, model.ErrValidation) && !errors.Is(err, model.ErrConflict) {
			t.Errorf("%s: unexpected error class %v", bad, err)
		}
	}
	// update with ETag
	upd, err := f.UpdateArtifact(ctx, r1.Meta.GUID, r1.ETag, obj(t, `{"title":"Boot in under 2 s","fields":{"effort":5,"rationale":null}}`))
	if err != nil {
		t.Fatal(err)
	}
	if upd.Meta.Title != "Boot in under 2 s" || upd.Data.Object("fields").String("rationale") != "" || upd.Data.Object("fields").Len() != 3 { // priority, effort, status
		t.Fatalf("update result %s", ojson.MustEncode(upd.Data, ojson.Style{}))
	}
	if _, err := f.UpdateArtifact(ctx, r1.Meta.GUID, r1.ETag, obj(t, `{"title":"stale"}`)); !errors.Is(err, model.ErrPrecondition) {
		t.Fatalf("stale etag: %v", err)
	}
	if _, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, `{"hid":"REQ-2"}`)); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("duplicate hid on update: %v", err)
	}
	// a workflow field is written by transitions only
	for _, bypass := range []string{`{"workflows":{"dev":"done"}}`, `{"fields":{"status":{"state":"done"}}}`, `{"fields":{"status":"done"}}`, `{"fields":{"status":null}}`} {
		if _, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, bypass)); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("workflow bypass accepted: %s (%v)", bypass, err)
		}
	}
	if _, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, `{"path":"specs/boot","type":"requirement","title":"Born done","fields":{"priority":"low","status":{"state":"done"}}}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("an artifact created in a chosen state: %v", err)
	}
	// no-op update creates no commit
	before, _ := f.Repo.Head(ctx)
	same, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, `{"title":"Boot in under 2 s"}`))
	if err != nil || same.ETag != upd.ETag {
		t.Fatalf("noop %v", err)
	}
	if after, _ := f.Repo.Head(ctx); after != before {
		t.Fatal("no-op update created a commit")
	}
	// HID rename and lookup history
	ren, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, `{"hid":"REQ-1000"}`))
	if err != nil || ren.Meta.HID != "REQ-1000" {
		t.Fatal(err)
	}
	hist, _ := f.HIDLookup(ctx, "REQ-1")
	if len(hist) != 1 || hist[0].GUID != r1.Meta.GUID || hist[0].Current {
		t.Fatalf("hid lookup %+v", hist)
	}
	r3 := create(t, f, model.KindEntry, `{"path":"specs","type":"requirement","title":"next","fields":{"priority":"low"}}`)
	if r3.Meta.HID != "REQ-1001" {
		t.Fatalf("generated hid must skip history: %s", r3.Meta.HID)
	}

	// overlay
	ov := create(t, f, model.KindEntry, `{"path":"specs/boot/variants","type":"requirement","title":"Embedded variant","base":"`+r1.Meta.GUID+`","fields":{"priority":"medium"}}`)
	res, err := f.Overlay(ctx, ov.Meta.GUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Chain) != 2 || res.Fields.String("priority") != "medium" || res.Origin["effort"] != r1.Meta.GUID {
		t.Fatalf("overlay %+v", res)
	}
	base, _ := f.Overlay(ctx, r1.Meta.GUID)
	if len(base.Overlays) != 1 || base.Overlays[0].GUID != ov.Meta.GUID {
		t.Fatal("reverse overlay listing")
	}
	if _, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, `{"base":"`+ov.Meta.GUID+`"}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("overlay cycle accepted: %v", err)
	}
	// overlay may omit required fields that the base provides
	if _, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, `{"path":"specs","type":"requirement","title":"thin overlay","base":"`+r1.Meta.GUID+`"}`)); err != nil {
		t.Fatalf("thin overlay: %v", err)
	}
	// an overlay has the type of its base: on create, on a base change, and on a retype of either side
	if _, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, `{"path":"tests","type":"testcase","title":"wrong type","base":"`+r1.Meta.GUID+`"}`)); !typeOfBase(err) {
		t.Fatalf("overlay of another type accepted on create: %v", err)
	}
	if _, err := f.UpdateArtifact(ctx, tc.Meta.GUID, "", obj(t, `{"base":"`+r1.Meta.GUID+`"}`)); !typeOfBase(err) {
		t.Fatalf("base of another type accepted on update: %v", err)
	}
	if _, err := f.UpdateArtifact(ctx, ov.Meta.GUID, "", obj(t, `{"type":"testcase"}`)); !typeOfBase(err) {
		t.Fatalf("overlay retyped away from its base: %v", err)
	}
	if _, err := f.UpdateArtifact(ctx, r1.Meta.GUID, "", obj(t, `{"type":"testcase"}`)); !typeOfBase(err) {
		t.Fatalf("base retyped away from its overlays: %v", err)
	}
	r4 := create(t, f, model.KindEntry, `{"path":"specs","type":"requirement","title":"other base","fields":{"priority":"high"}}`)
	if _, err := f.UpdateArtifact(ctx, ov.Meta.GUID, "", obj(t, `{"base":"`+r4.Meta.GUID+`"}`)); err != nil {
		t.Fatalf("change to a base of the same type: %v", err)
	}
	if _, err := f.UpdateArtifact(ctx, ov.Meta.GUID, "", obj(t, `{"base":"`+r1.Meta.GUID+`"}`)); err != nil {
		t.Fatalf("change back: %v", err)
	}

	// create underlay: a new level between an overlay and its base, in one commit, values unchanged
	ovBefore, _ := f.Overlay(ctx, ov.Meta.GUID)
	if _, inherited := ovBefore.Fields.Get("status"); inherited || ovBefore.Origin["status"] != "" {
		t.Fatalf("a workflow state is part of the overlay: %+v", ovBefore.Overlay)
	}
	if _, err := f.CreateUnderlay(ctx, ov.Meta.GUID, "", "mid", []string{"status"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a workflow state moved to a base: %v", err)
	}
	commits := func() int { l, _ := f.Repo.Log(ctx, mustHead(t, f), nil, 0); return len(l) }
	nCommits := commits()
	if _, err := f.CreateUnderlay(ctx, ov.Meta.GUID, "", "mid", []string{"nope"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("underlay with a field the entry does not set: %v", err)
	}
	if _, err := f.CreateUnderlay(ctx, ov.Meta.GUID, "stale", "mid", []string{"priority"}); !errors.Is(err, model.ErrPrecondition) {
		t.Fatalf("underlay with a stale ETag: %v", err)
	}
	und, err := f.CreateUnderlay(ctx, ov.Meta.GUID, "", "mid", []string{"priority"})
	if err != nil {
		t.Fatalf("underlay: %v", err)
	}
	if commits() != nCommits+1 {
		t.Fatalf("underlay must be one commit: %d", commits()-nCommits)
	}
	mid := und.Base.Meta
	if mid.Title != "mid" || mid.Type != "requirement" || mid.Base != r1.Meta.GUID || und.Entry.Meta.Base != mid.GUID || mid.HID == "" {
		t.Fatalf("underlay levels: base %+v entry base %s", mid, und.Entry.Meta.Base)
	}
	ovAfter, _ := f.Overlay(ctx, ov.Meta.GUID)
	if ovAfter.Fields.String("priority") != ovBefore.Fields.String("priority") || ovAfter.Origin["priority"] != mid.GUID || ovAfter.Origin["effort"] != r1.Meta.GUID {
		t.Fatalf("underlay changed effective values: %+v", ovAfter)
	}
	if _, has := und.Entry.Data.Object("fields").Get("priority"); has {
		t.Fatal("moved field still set in the entry")
	}
	// an entry without a base: required fields must move, the title defaults to the entry's
	if _, err := f.CreateUnderlay(ctx, r4.Meta.GUID, "", "", nil); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("base without its required fields: %v", err)
	}
	und, err = f.CreateUnderlay(ctx, r4.Meta.GUID, "", "", []string{"priority"})
	if err != nil {
		t.Fatalf("underlay of an entry without base: %v", err)
	}
	if und.Base.Meta.Title != "other base" || und.Base.Meta.Base != "" || und.Entry.Meta.Base != und.Base.Meta.GUID {
		t.Fatalf("underlay without base: %+v", und.Base.Meta)
	}

	// links: endpoint rules, cardinality, duplicates
	if _, err := f.CreateLink(ctx, obj(t, `{"type":"verifies","source":"`+r1.Meta.GUID+`","target":"`+tc.Meta.GUID+`"}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("wrong direction accepted: %v", err)
	}
	l1, err := f.CreateLink(ctx, obj(t, `{"type":"verifies","source":"`+tc.Meta.GUID+`","target":"`+r1.Meta.GUID+`","fields":{"coverage":"full"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if l1.Meta.Folder != "" || !strings.HasPrefix(l1.Meta.Path, ".corestone/links/") {
		t.Fatalf("link stored at %s", l1.Meta.Path)
	}
	if _, err := f.CreateLink(ctx, obj(t, `{"type":"verifies","source":"`+tc.Meta.GUID+`","target":"`+r1.Meta.GUID+`"}`)); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("duplicate link: %v", err)
	}
	if _, err := f.CreateLink(ctx, obj(t, `{"type":"verifies","source":"`+tc.Meta.GUID+`","target":"`+r2.Meta.GUID+`"}`)); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("many-to-one violated: %v", err)
	}
	if _, err := f.CreateLink(ctx, obj(t, `{"type":"verifies","source":"`+tc.Meta.GUID+`","target":"`+r1.Meta.GUID+`","fields":{"coverage":"none"}}`)); err == nil {
		t.Fatal("link field validation")
	}
	if _, err := f.CreateLink(ctx, obj(t, `{"type":"related","source":"`+r1.Meta.GUID+`","target":"`+r2.Meta.GUID+`"}`)); err != nil {
		t.Fatal(err)
	}
	rel, err := f.Relationships(ctx, r1.Meta.GUID)
	if err != nil || len(rel.Incoming) != 1 || len(rel.Outgoing) != 1 || rel.Incoming[0].Other.HID != "TC-001" {
		t.Fatalf("relationships %+v %v", rel, err)
	}
	// incoming links read by their reverse name; without one the display name serves both ways
	if rel.Incoming[0].Role != "verified by" || rel.Outgoing[0].Role != "related" {
		t.Fatalf("roles %q %q", rel.Incoming[0].Role, rel.Outgoing[0].Role)
	}
	if rel2, _ := f.Relationships(ctx, r2.Meta.GUID); len(rel2.Incoming) != 1 || rel2.Incoming[0].Role != "related" {
		t.Fatalf("reverse fallback %+v", rel2)
	}
	if len(rel.AsTarget) != 2 || len(rel.AsSource) != 1 { // verifies+related as target, related as source
		t.Fatalf("allowed link types %d %d", len(rel.AsSource), len(rel.AsTarget))
	}

	// comments and threads
	c1, err := f.CreateComment(ctx, obj(t, `{"subject":"`+r1.Meta.GUID+`","text":"Is 2 s realistic?","author":"alice"}`))
	if err != nil {
		t.Fatal(err)
	}
	c2, err := f.CreateComment(ctx, obj(t, `{"subject":"`+r1.Meta.GUID+`","parent":"`+c1.Meta.GUID+`","text":"On the fast SKU yes."}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.CreateComment(ctx, obj(t, `{"subject":"`+r2.Meta.GUID+`","parent":"`+c1.Meta.GUID+`","text":"wrong thread"}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatal("cross-subject parent accepted")
	}
	comments, _ := f.Comments(ctx, r1.Meta.GUID)
	if len(comments) != 2 || comments[0].Meta.GUID != c1.Meta.GUID || comments[1].Data.String("parent") != c1.Meta.GUID || comments[1].Data.String("text") == "" {
		t.Fatalf("comments %+v", comments)
	}
	// Comments are part of their subject's history.
	commented := map[string]bool{}
	commitLog, _ := f.History(ctx, r1.Meta.GUID, 0)
	for _, h := range commitLog {
		commented[h.Trailers["Corestone-Guid"]] = true
	}
	if !commented[c1.Meta.GUID] || !commented[c2.Meta.GUID] {
		t.Fatalf("comment commits missing from subject history %+v", commitLog)
	}
	_ = c2

	// workflow evaluation and transitions
	ws, _ := f.Workflows(ctx, r1.Meta.GUID)
	if len(ws) != 1 || ws[0].ID != "status" || ws[0].Name != "Status" || ws[0].State != "open" || len(ws[0].Available) != 1 || ws[0].Available[0].ID != "submit" {
		t.Fatalf("workflows %+v", ws)
	}
	for _, illegal := range []string{"approve", "review", "nope"} { // not from this state; a state is no transition; unknown
		if _, err := f.Transition(ctx, r1.Meta.GUID, "status", illegal, ""); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("illegal transition %q accepted", illegal)
		}
	}
	tr, err := f.Transition(ctx, r1.Meta.GUID, "status", "submit", "")
	if err != nil || stateOf(tr) != "review" {
		t.Fatalf("transition: %v %+v", err, tr.Meta)
	}
	// the field records the transition and the state before it; the commit names the transition
	if s, _ := json.Marshal(model.FieldsObject(tr.Data).Object("status")); string(s) != `{"state":"review","transition":"submit","previous":"open"}` {
		t.Fatalf("stored workflow value %s", s)
	}
	if log, _ := f.History(ctx, r1.Meta.GUID, 0); log[0].Subject != "Send to review: REQ-1000 (status: open to review)" {
		t.Fatalf("transition subject %q", log[0].Subject)
	}
	ws, _ = f.Workflows(ctx, r1.Meta.GUID)
	if ws[0].State != "review" || ws[0].Transition != "submit" || ws[0].Previous != "open" || len(ws[0].Available) != 3 {
		t.Fatalf("workflows after the transition %+v", ws)
	}
	for _, f2 := range []string{"dev", "publish", "priority"} { // a workflow's id, nothing, another field
		if _, err := f.Transition(ctx, r1.Meta.GUID, f2, "submit", ""); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("transition on %q accepted", f2)
		}
	}

	// attachments
	if err := f.PutAttachment(ctx, r1.Meta.GUID, "notes.txt", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := f.PutAttachment(ctx, r1.Meta.GUID, ".corestone.json", []byte("x")); err == nil {
		t.Fatal("reserved attachment name accepted")
	}
	got, _, err := f.Attachment(ctx, r1.Meta.GUID, "notes.txt")
	if err != nil || string(got) != "hello" {
		t.Fatal("attachment read")
	}
	// the listing knows its size (the projection records it as the file is stored)
	if v, err := f.Get(ctx, r1.Meta.GUID); err != nil || len(v.Attachments) != 1 || v.Attachments[0].Size != 5 {
		t.Fatalf("attachment listing %+v %v", v.Attachments, err)
	}

	// move: identity, metadata locality and attachments follow
	putConfig(t, f, "archive", "entries/types.json", `{"types":[{"id":"requirement"}]}`)
	putConfig(t, f, "archive", "entries/fields.json", `{"fields":[{"id":"reason","type":"text"}]}`)
	mv, err := f.MoveArtifact(ctx, r1.Meta.GUID, "archive/2026")
	if err != nil {
		t.Fatal(err)
	}
	if mv.Meta.Folder != "archive/2026" || mv.Meta.HID != "REQ-1000" {
		t.Fatalf("moved %+v", mv.Meta)
	}
	v, err := f.Get(ctx, r1.Meta.GUID)
	if err != nil || v.Meta.Folder != "archive/2026" || len(v.Attachments) != 1 || stateOf(v) != "review" {
		t.Fatalf("after move %+v %v", v, err)
	}
	comments, _ = f.Comments(ctx, r1.Meta.GUID)
	if len(comments) != 2 || comments[0].Meta.Folder != "archive" {
		t.Fatalf("comments did not follow to the nearest scope: %+v", comments[0].Meta)
	}
	eff, loc, _ := f.SchemaOf(ctx, r1.Meta.GUID)
	if loc.Folder != "archive/2026" || eff.Field("reason") == nil || eff.Field("priority") == nil {
		t.Fatal("effective schema at new location")
	}
	hist, _ = f.HIDLookup(ctx, "REQ-1000")
	if len(hist) != 1 || !hist[0].Current {
		t.Fatal("hid after move")
	}
	log, _ := f.History(ctx, r1.Meta.GUID, 0)
	if len(log) < 5 || !strings.Contains(log[0].Subject, "moved") || log[len(log)-1].Trailers["Corestone-Op"] != "create" {
		t.Fatalf("history %+v", log)
	}

	// folder move (rename) keeps everything
	n, err := f.MoveFolder(ctx, "specs/boot", "specs/startup")
	if err != nil || n < 2 {
		t.Fatalf("folder move %d %v", n, err)
	}
	v2, _ := f.Get(ctx, r2.Meta.GUID)
	if v2.Meta.Folder != "specs/startup" {
		t.Fatalf("r2 folder %s", v2.Meta.Folder)
	}
	vo, _ := f.Get(ctx, ov.Meta.GUID)
	if vo.Meta.Folder != "specs/startup/variants" {
		t.Fatalf("overlay folder %s", vo.Meta.Folder)
	}
	if _, err := f.MoveFolder(ctx, "specs", "specs/inner"); !errors.Is(err, model.ErrValidation) {
		t.Fatal("move into itself accepted")
	}
	if _, err := f.MoveFolder(ctx, "nope", "x"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("moving a missing folder")
	}

	// delete cascades links, comments, replies and attachments
	if err := f.DeleteArtifact(ctx, r1.Meta.GUID, "wrong"); !errors.Is(err, model.ErrPrecondition) {
		t.Fatal("delete precondition")
	}
	if err := f.DeleteArtifact(ctx, r1.Meta.GUID, ""); err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{r1.Meta.GUID, l1.Meta.GUID, c1.Meta.GUID, c2.Meta.GUID} {
		if _, err := f.Get(ctx, g); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("%s survived cascade: %v", g, err)
		}
	}
	del, _ := f.DB.Deleted(ctx, "", 10)
	if len(del) != 5 { // r1, both links, both comments
		t.Fatalf("deleted %d", len(del))
	}
	head, _ := f.Repo.Head(ctx)
	entries, _ := f.Repo.ListTree(ctx, head)
	for _, e := range entries {
		if strings.Contains(e.Path, r1.Meta.GUID) {
			t.Fatalf("file survived delete: %s", e.Path)
		}
	}
	// The history index matches a full Git scan for live, moved and deleted
	// artifacts, both as maintained by writes and as rebuilt by a reindex.
	histGUIDs := []string{r1.Meta.GUID, r2.Meta.GUID, ov.Meta.GUID, l1.Meta.GUID, c1.Meta.GUID, c2.Meta.GUID}
	assertHistoryIndexed(t, f, histGUIDs...)
	if err := f.DB.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertHistoryIndexed(t, f, histGUIDs...)
	// overlay base is now dangling: validation reports it, overlay resolution fails cleanly
	issues, _ := f.DB.Validate(ctx)
	found := false
	for _, is := range issues {
		if is.Code == "dangling-base" {
			found = true
		}
	}
	if !found {
		t.Fatalf("validation missed dangling base: %+v", issues)
	}
	if _, err := f.Overlay(ctx, ov.Meta.GUID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("dangling overlay: %v", err)
	}

	// The live projection equals a rebuild after all of this.
	live := dump(t, f.DB)
	if err := f.DB.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	if rebuilt := dump(t, f.DB); rebuilt != live {
		t.Fatalf("rebuild differs\n--- live\n%s--- rebuilt\n%s", live, rebuilt)
	}
	st, _ := f.Status(ctx)
	if !st.InSync || st.Stats.Artifacts["entry"] == 0 {
		t.Fatalf("status %+v", st)
	}
}

func TestFormatFidelityAndDirectPush(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)
	g := model.NewGUID()
	// A hand-written file: tabs, CRLF, no trailing newline, custom property.
	raw := "{\r\n\t\"guid\": \"" + g + "\",\r\n\t\"kind\": \"entry\",\r\n\t\"type\": \"requirement\",\r\n\t\"x-tool\": {\"keep\": [1, 2]},\r\n\t\"title\": \"Hand made\",\r\n\t\"fields\": {\r\n\t\t\"priority\": \"low\"\r\n\t}\r\n}"
	head, _ := f.Repo.Head(ctx)
	c, err := f.Repo.BuildCommit(ctx, head, "external push", []gitx.Op{{Path: "ext/" + g + "/.corestone.json", Content: []byte(raw)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Repo.Publish(ctx, head, c); err != nil {
		t.Fatal(err)
	}
	// Reads resynchronize automatically.
	v, err := f.Get(ctx, g)
	if err != nil || v.Meta.Title != "Hand made" {
		t.Fatalf("get after push: %v", err)
	}
	// A title edit keeps everything else byte for byte.
	upd, err := f.UpdateArtifact(ctx, g, "", obj(t, `{"title":"Hand made (edited)"}`))
	if err != nil {
		t.Fatal(err)
	}
	stored, _, _ := f.Repo.ReadPath(ctx, mustHead(t, f), upd.Meta.Path)
	want := strings.Replace(raw, "Hand made", "Hand made (edited)", 1)
	// the update also gives the workflow field its initial state (appended to the fields)
	want = strings.Replace(want, "\"priority\": \"low\"\r\n\t}", "\"priority\": \"low\",\r\n\t\t\"status\": {\r\n\t\t\t\"state\": \"open\"\r\n\t\t}\r\n\t}", 1)
	if !bytes.Equal(stored, []byte(want)) {
		t.Fatalf("format not preserved:\n%q\n%q", stored, want)
	}
	if !strings.Contains(string(stored), `"x-tool": {`) {
		t.Fatal("unknown property lost")
	}
}

func mustHead(t *testing.T, f *Foundation) string {
	h, err := f.Repo.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestConcurrentWritersAndSecondProcess(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)
	// A second Foundation on the same repository and database = second server process.
	g, err := Open(ctx, f.Repo.Dir, "main", dsnOf(t, f))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			fd := f
			if i%2 == 1 {
				fd = g
			}
			_, err := fd.CreateArtifact(ctx, model.KindEntry, obj(t, fmt.Sprintf(`{"path":"specs/%d","type":"requirement","title":"R%d","fields":{"priority":"low"}}`, i%3, i)))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, fd := range []*Foundation{f, g} {
		if err := fd.DB.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		res, total, err := fd.Search(ctx, projection.Query{Kinds: []model.Kind{model.KindEntry}, Subtree: true, Limit: 100})
		if err != nil || total != n {
			t.Fatalf("total %d err %v", total, err)
		}
		seen := map[string]bool{}
		for _, r := range res {
			if seen[r.HID] {
				t.Fatalf("duplicate HID %s under concurrency", r.HID)
			}
			seen[r.HID] = true
		}
		live := dump(t, fd.DB)
		if err := fd.DB.Reindex(ctx); err != nil {
			t.Fatal(err)
		}
		if dump(t, fd.DB) != live {
			t.Fatal("live projection differs from rebuild after concurrent writes")
		}
	}
	log, _ := f.Repo.Log(ctx, mustHead(t, f), nil, 0)
	if len(log) != n+seedCommits {
		t.Fatalf("commits %d", len(log))
	}
}

func dsnOf(t *testing.T, f *Foundation) string {
	t.Helper()
	var sp string
	if err := f.DB.SQL().QueryRow(`SHOW search_path`).Scan(&sp); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(strings.Split(sp, ",")[0])
	dsn := testutilBase(t)
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + "search_path=" + base + ",public"
}

func testutilBase(t *testing.T) string {
	dsn := envDSN()
	if dsn == "" {
		t.Skip("CORESTONE_TEST_DSN not set")
	}
	return dsn
}

func dump(t *testing.T, p *projection.DB) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT concat_ws('|', guid, kind, type, title, hid, folder, file_path, blob_sha, base, source, target, subject, parent, fields::text, md5(search_text), valid, created_commit, modified_commit) FROM artifacts ORDER BY guid`,
		`SELECT concat_ws('|', guid, field, value) FROM artifact_fields ORDER BY 1`,
		`SELECT concat_ws('|', guid, name, path, blob_sha) FROM artifact_files ORDER BY 1`,
		`SELECT concat_ws('|', path, scope, category, name, blob_sha, valid) FROM config_files ORDER BY 1`,
		`SELECT concat_ws('|', guid, hid, since_commit, until_commit) FROM hid_history ORDER BY 1`,
		`SELECT concat_ws('|', guid, kind, title, hid, last_path, deleted_commit) FROM deleted_artifacts ORDER BY 1`,
		`SELECT concat_ws('|', path, guid, message) FROM file_issues ORDER BY 1`,
	} {
		rows, err := p.SQL().Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			b.WriteString(s + "\n")
		}
		rows.Close()
	}
	return b.String()
}

func TestConfigFiles(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)

	// A reference to something not written yet is accepted with a warning,
	// and the warning clears once the definition exists.
	putConfig(t, f, "tasks", "entries/types.json", `{"inheritance":"off","types":[{"id":"task"}]}`)
	res := putConfig(t, f, "tasks", "entries/fields.json", `{"fields":[{"id":"size","type":"integer"},{"id":"status","type":"workflow","workflow":"task"}]}`)
	if len(res.Warnings) != 1 || res.Path != "tasks/.corestone/config/entries/fields.json" || res.ETag == "" {
		t.Fatalf("write %+v", res)
	}
	if res := putConfig(t, f, "tasks", "entries/workflows/task-workflow.json", `{"states":["open","done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`); len(res.Warnings) != 0 {
		t.Fatalf("warnings after completing the configuration: %+v", res.Warnings)
	}
	types, err := f.Types(ctx, "tasks/sprint")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range types {
		ids = append(ids, s.Type)
	}
	// Only the entry types are cut off: document, link and comment types still inherit.
	if strings.Join(ids, ",") != "comment,related,spec,task,verifies" {
		t.Fatalf("types in the task folder: %v", ids)
	}
	if w, err := f.WorkflowDef(ctx, "task", "task", "tasks"); err != nil || w.Scope != "tasks" {
		t.Fatalf("task workflow %+v %v", w, err)
	}

	// Files that do not parse, and paths outside the layout, are rejected.
	for rel, body := range map[string]string{
		"entries/types.json":          `{"types":[{"id":"a"},{"id":"a"}]}`,
		"entries/fields.json":         `{"fields":[{"id":"x","type":"nope"}]}`,
		"entries/schema.json":         `{}`,
		"docs/types.json":             `{"types":[]}`,
		"entries/../types.json":       `{"types":[]}`,
		"entries/enums/p-enum.json":   `not json`,
		"entries/workflows/x.json":    `{"states":["a"]}`,
		"entries/enums/priority.json": `{"options":[{"value":"a"}]}`,
	} {
		if _, err := f.PutConfig(ctx, "tasks", rel, []byte(body), ""); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", rel, err)
		}
	}

	// Read back with the ETag; stale writes and deletes are refused.
	data, etag, err := f.ConfigFile(ctx, "tasks", "entries/fields.json")
	if err != nil || !strings.Contains(string(data), "size") {
		t.Fatalf("read %s %v", data, err)
	}
	if _, err := f.PutConfig(ctx, "tasks", "entries/fields.json", []byte(`{"fields":[]}`), "stale"); !errors.Is(err, model.ErrPrecondition) {
		t.Fatalf("stale write: %v", err)
	}
	// Deleting what a field refers to leaves the reference dangling, and is reported.
	warnings, err := f.DeleteConfig(ctx, "tasks", "entries/workflows/task-workflow.json", "")
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0].Message, `field "status" of type "task" uses workflow "task"`) {
		t.Fatalf("delete leaves a dangling workflow: %+v %v", warnings, err)
	}
	if warnings, err := f.DeleteConfig(ctx, "tasks", "entries/fields.json", etag); err != nil || len(warnings) != 0 {
		t.Fatalf("delete of the fields: %+v %v", warnings, err)
	}
	if _, err := f.DeleteConfig(ctx, "tasks", "entries/fields.json", ""); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	files, err := f.ConfigFiles(ctx, "tasks", false)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %+v %v", files, err)
	}
}

// Removal markers ("type": null) take an inherited type or field out of a
// folder: saving warns about artifacts that still use a removed type, and the
// type can no longer be created there.
func TestRemovalMarkersOnSave(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)
	create(t, f, model.KindEntry, `{"path":"lab/a","type":"testcase","title":"T"}`)
	r := create(t, f, model.KindEntry, `{"path":"lab","type":"requirement","title":"R","fields":{"priority":"low","effort":3}}`)

	res := putConfig(t, f, "lab", "entries/types.json", `{"types":[{"id":"testcase","type":null}]}`)
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].Message, `type "testcase" is removed here, but 1 artifact(s)`) {
		t.Fatalf("warnings %+v", res.Warnings)
	}
	if _, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, `{"path":"lab/b","type":"testcase","title":"T2"}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a removed type was created: %v", err)
	}
	create(t, f, model.KindEntry, `{"path":"other","type":"testcase","title":"T3"}`)

	// A removed field is no longer part of the type there: the required
	// priority is not asked for, and the stored value stays in the artifact.
	if res := putConfig(t, f, "lab", "entries/requirement-fields.json", `{"fields":[{"id":"priority","type":null}]}`); len(res.Warnings) != 0 {
		t.Fatalf("warnings %+v", res.Warnings)
	}
	s, err := f.EffectiveSchema(ctx, "requirement", "lab")
	if err != nil || s.Field("priority") != nil || s.Field("effort") == nil {
		t.Fatalf("schema in lab: %+v %v", s, err)
	}
	create(t, f, model.KindEntry, `{"path":"lab","type":"requirement","title":"R2"}`)
	if got, err := f.Get(ctx, r.Meta.GUID); err != nil || got.Data.Object("fields").String("priority") != "low" {
		t.Fatalf("the stored value of a removed field: %+v %v", got, err)
	}
	// A marker that removes nothing is saved with a warning.
	if res := putConfig(t, f, "lab", "entries/fields.json", `{"fields":[{"id":"nothing","type":null}]}`); len(res.Warnings) != 1 ||
		!strings.Contains(res.Warnings[0].Message, `removes field "nothing", which is not inherited here`) {
		t.Fatalf("warnings %+v", res.Warnings)
	}
}

func TestEnforcement(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)
	invalid := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: want a validation error, got %v", what, err)
		}
	}
	entry := func(body string) error {
		_, err := f.CreateArtifact(ctx, model.KindEntry, obj(t, body))
		return err
	}

	// Types must be defined where the artifact lives, for every kind.
	invalid("undefined entry type", entry(`{"path":"a","type":"nope","title":"x"}`))
	invalid("missing type", entry(`{"path":"a","title":"x"}`))
	invalid("document type used for an entry", entry(`{"path":"a","type":"spec","title":"x"}`))
	r := create(t, f, model.KindEntry, `{"path":"a","type":"requirement","title":"R","fields":{"priority":"low","effort":3}}`)
	tc := create(t, f, model.KindEntry, `{"path":"a","type":"testcase","title":"T"}`)
	_, err := f.CreateLink(ctx, obj(t, `{"type":"blocks","source":"`+tc.Meta.GUID+`","target":"`+r.Meta.GUID+`"}`))
	invalid("undefined link type", err)
	putConfig(t, f, "quiet", "comments/types.json", `{"inheritance":"off","types":[]}`)
	q := create(t, f, model.KindEntry, `{"path":"quiet","type":"requirement","title":"Q","fields":{"priority":"low"}}`)
	_, err = f.CreateComment(ctx, obj(t, `{"subject":"`+q.Meta.GUID+`","text":"hi"}`))
	invalid("comment where no comment type is defined", err)
	if _, err := f.CreateComment(ctx, obj(t, `{"subject":"`+r.Meta.GUID+`","text":"hi"}`)); err != nil {
		t.Fatalf("comment with the root comment type: %v", err)
	}

	// Fields must be defined to be added or changed.
	invalid("undefined field on create", entry(`{"path":"a","type":"requirement","title":"x","fields":{"priority":"low","colour":"red"}}`))
	_, err = f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"fields":{"colour":"red"}}`))
	invalid("undefined field on update", err)

	// A field removed from the configuration stays on existing artifacts:
	// kept unchanged on save, not changeable, removable.
	putConfig(t, f, "", "entries/requirement-fields.json", `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority","required":true},
		{"id":"rationale","type":"multiline"},{"id":"owner","type":"reference"},{"id":"spec","type":"hyperlink"},
		{"id":"status","name":"Status","type":"workflow","workflow":"dev"}]}`)
	if _, err := f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"title":"R renamed"}`)); err != nil {
		t.Fatalf("save with a field no longer defined: %v", err)
	}
	_, err = f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"fields":{"effort":4}}`))
	invalid("changing a field no longer defined", err)
	v, err := f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"fields":{"effort":null}}`))
	if err != nil || v.Meta.Fields["effort"] != nil {
		t.Fatalf("removing a field no longer defined: %+v %v", v, err)
	}

	// A field made required later is enforced on the next save.
	putConfig(t, f, "", "entries/requirement-fields.json", `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority","required":true},
		{"id":"rationale","type":"multiline","required":true},{"id":"owner","type":"reference"},{"id":"spec","type":"hyperlink"},
		{"id":"status","name":"Status","type":"workflow","workflow":"dev"}]}`)
	_, err = f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"title":"R again"}`))
	invalid("save without a field made required later", err)
	if _, err := f.UpdateArtifact(ctx, r.Meta.GUID, "", obj(t, `{"title":"R again","fields":{"rationale":"now given"}}`)); err != nil {
		t.Fatalf("save once the required field is filled: %v", err)
	}

	// Moves: into a folder whose entry types are cut off, refused for the
	// artifact and for a folder holding it; a folder that brings its own
	// configuration may move.
	putConfig(t, f, "tasks", "entries/types.json", `{"inheritance":"off","types":[{"id":"task"}]}`)
	_, err = f.MoveArtifact(ctx, r.Meta.GUID, "tasks")
	invalid("moving a requirement into the task folder", err)
	_, err = f.MoveFolder(ctx, "a", "tasks/a")
	invalid("moving a folder of requirements into the task folder", err)
	create(t, f, model.KindEntry, `{"path":"kit/parts","type":"requirement","title":"K","fields":{"priority":"low","rationale":"r"}}`)
	putConfig(t, f, "kit", "entries/types.json", `{"types":[{"id":"requirement"}]}`)
	if _, err := f.MoveFolder(ctx, "kit", "tasks/kit"); err != nil {
		t.Fatalf("a folder with its own configuration: %v", err)
	}

	// Direct pushes cannot be refused; validation reports what they bring.
	head := mustHead(t, f)
	g := model.NewGUID()
	c, err := f.Repo.BuildCommit(ctx, head, "direct push", []gitx.Op{
		{Path: "a/" + g + "/.corestone.json", Content: []byte(`{"guid":"` + g + `","kind":"entry","type":"ghost","title":"pushed"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Repo.Publish(ctx, head, c); err != nil {
		t.Fatal(err)
	}
	_, _ = f.UpdateArtifact(ctx, tc.Meta.GUID, "", obj(t, `{"title":"T"}`)) // sync
	issues, err := f.DB.Validate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, i := range issues {
		found[i.Code+" "+i.GUID] = true
	}
	if !found["unknown-type "+g] {
		t.Fatalf("validation missed the pushed artifact of an undefined type: %+v", issues)
	}
}

// A configuration file sent on a single line is stored in the repository's
// format; one sent with line breaks keeps the layout its author chose.
func TestConfigFilesAreFormatted(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	const want = "{\n  \"types\": [\n    {\n      \"id\": \"note\",\n      \"displayName\": \"Note\"\n    }\n  ]\n}\n"
	own := "{\"types\": [\n  {\"id\": \"note\", \"displayName\": \"Note\"}\n]}\n"
	for sent, stored := range map[string]string{
		`{"types":[{"id":"note","displayName":"Note"}]}`:        want, // one line: formatted
		`{"types":[{"id":"note","displayName":"Note"}]}` + "\n": want, // a line break at the end is no layout
		own: own, // the author's layout: kept
	} {
		res := putConfig(t, f, "lab", "entries/types.json", sent)
		data, sha, err := f.ConfigFile(ctx, "lab", "entries/types.json")
		if err != nil || string(data) != stored || sha != res.ETag {
			t.Fatalf("sent %q: stored %q (etag %s, answered %s), %v", sent, data, sha, res.ETag, err)
		}
	}
	// a layout is kept for icons too, and still checked
	dot := "<svg xmlns=\"http://www.w3.org/2000/svg\">\n<g><circle r=\"6\"/></g>\n</svg>\n"
	putConfig(t, f, "lab", "icons/own.svg", dot)
	if data, _, _ := f.ConfigFile(ctx, "lab", "icons/own.svg"); string(data) != dot {
		t.Fatalf("stored %q", data)
	}
	if _, err := f.PutConfig(ctx, "lab", "entries/types.json", []byte("{\"types\": [\n  {\"id\": \"note\", \"fields\": []}\n]}"), ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("an invalid file with a layout passed: %v", err)
	}
	// Icons too: an element per line.
	res := putConfig(t, f, "lab", "icons/dot.svg", `<svg xmlns="http://www.w3.org/2000/svg"><g><circle r="6"/></g></svg>`)
	if data, sha, err := f.ConfigFile(ctx, "lab", "icons/dot.svg"); err != nil || sha != res.ETag ||
		string(data) != "<svg xmlns=\"http://www.w3.org/2000/svg\">\n  <g>\n    <circle r=\"6\"/>\n  </g>\n</svg>\n" {
		t.Fatalf("stored %q, %v", data, err)
	}
	// A one-line save over any stored file is formatted.
	putConfig(t, f, "lab", "entries/types.json", `{"types":[{"id":"note","displayName":"Note"},{"id":"memo"}]}`)
	if data, _, _ := f.ConfigFile(ctx, "lab", "entries/types.json"); !strings.Contains(string(data), "    {\n      \"id\": \"memo\"\n    }\n") {
		t.Fatalf("stored %q", data)
	}
}

// A preview answers what a save would, without writing anything.
func TestPreviewConfig(t *testing.T) {
	f := open(t)
	ctx := context.Background()
	seed(t, f)
	before, _, err := f.ConfigFile(ctx, "", "entries/types.json")
	if err != nil {
		t.Fatal(err)
	}
	// invalid: the reason a save would give
	if _, err := f.PreviewConfig(ctx, "lab", "entries/types.json", []byte(`{"types":[{"id":"x","fields":[]}]}`)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("an invalid file passed: %v", err)
	}
	// valid, with a typo in an icon name and an enumeration nobody defines
	w, err := f.PreviewConfig(ctx, "lab", "entries/types.json", []byte(`{"types":[{"id":"memo","presentation":{"icon":"no-such-icon"}}]}`))
	if err != nil || len(w) != 1 || !strings.Contains(w[0].Message, `type "memo" uses icon "no-such-icon", which is not defined`) {
		t.Fatalf("warnings %+v %v", w, err)
	}
	w, err = f.PreviewConfig(ctx, "lab", "entries/memo-fields.json", []byte(`{"fields":[{"id":"tone","name":"Tone","type":"enum","enum":"tone"}]}`))
	if err != nil || len(w) == 0 {
		t.Fatalf("warnings %+v %v", w, err)
	}
	// a candidate for an existing file replaces it in the check
	w, err = f.PreviewConfig(ctx, "", "entries/types.json", before)
	if err != nil || len(w) != 0 {
		t.Fatalf("the stored file has warnings: %+v %v", w, err)
	}
	// nothing was written
	if _, _, err := f.ConfigFile(ctx, "lab", "entries/types.json"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("the preview wrote a file: %v", err)
	}
}
