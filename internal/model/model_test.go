package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/thomdehoog/corestone/internal/ojson"
)

func TestGUID(t *testing.T) {
	g := NewGUID()
	if !IsGUID(g) || g != strings.ToLower(g) {
		t.Fatalf("bad guid %s", g)
	}
	if n, err := NormalizeGUID(strings.ToUpper(g)); err != nil || n != g {
		t.Fatal("normalize")
	}
	if _, err := NormalizeGUID("nope"); !errors.Is(err, ErrValidation) {
		t.Fatal("accepted garbage guid")
	}
}

func TestCleanFolder(t *testing.T) {
	good := map[string]string{"": "", "/a/b/": "a/b", "sp ace/ü": "sp ace/ü", "a\\b": "a/b"}
	for in, want := range good {
		got, err := CleanFolder(in)
		if err != nil || got != want {
			t.Errorf("CleanFolder(%q)=%q,%v want %q", in, got, err, want)
		}
	}
	bad := []string{"..", "a/../b", ".corestone", "a/.corestone/b", NewGUID(), "a/" + NewGUID(), ":magic", "a\x00b", "a\nb", "a/ x", strings.Repeat("a/", 40)}
	for _, in := range bad {
		if _, err := CleanFolder(in); err == nil {
			t.Errorf("CleanFolder(%q) accepted", in)
		}
	}
	if got := Ancestors("a/b/c"); strings.Join(got, "|") != "a/b/c|a/b|a|" {
		t.Fatalf("Ancestors %v", got)
	}
	if got := Lineage("a/b"); strings.Join(got, "|") != "|a|a/b" {
		t.Fatalf("Lineage %v", got)
	}
	if !IsWithin("a/b", "a") || IsWithin("ab", "a") || !IsWithin("x", "") {
		t.Fatal("IsWithin")
	}
	if MetadataPath("", "links", "g") != ".corestone/links/g.json" || MetadataPath("a", "schemas", "t") != "a/.corestone/schemas/t.json" {
		t.Fatal("MetadataPath")
	}
}

func TestSchemaComposition(t *testing.T) {
	base := map[string]string{
		"|entries/types.json": `{"types":[{"id":"req","displayName":"Requirement","hid":{"prefix":"REQ"},
		  "presentation":{"icon":"a","color":"red"},"x-custom":1}]}`,
		"|entries/req-fields.json": `{"fields":[{"id":"prio","name":"Priority","type":"enum","options":[{"value":"low"},{"value":"high"}]},
		  {"id":"owner","type":"text"},{"id":"status","type":"workflow","workflow":"dev"}]}`,
		"|entries/workflows/dev-workflow.json":     `{"states":["open","done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`,
		"|entries/workflows/publish-workflow.json": `{"states":["draft","out"],"transitions":[{"id":"publish","from":"draft","to":"out"}]}`,
	}
	team := map[string]string{
		"entries/types.json": `{"types":[{"id":"req","presentation":{"icon":"b"}}]}`,
		"entries/req-fields.json": `{"fields":[{"id":"prio","name":"Prio","type":"enum","options":[{"value":"p1"}]},{"id":"cost","type":"currency","currency":"EUR"},
		  {"id":"release","type":"workflow","workflow":"publish"}]}`,
	}
	with := func(scope string, m map[string]string) {
		for k, v := range m {
			base[scope+"|"+k] = v
		}
	}
	with("teams/a", team)
	idx := mustIndex(t, base)

	// A type entry is replaced whole: the team's entry sets an icon only, so
	// below it the type has no name, HID, colour or extra property from the root.
	eff := idx.Effective("req", "teams/a/sub")
	if eff == nil || eff.DisplayName != "req" || eff.HID != nil {
		t.Fatalf("effective %+v", eff)
	}
	root := idx.Effective("req", "")
	if root.DisplayName != "Requirement" || root.HID.Prefix != "REQ" || root.Presentation["icon"] != "a" || root.Presentation["color"] != "red" {
		t.Fatalf("root entry %+v", root)
	}
	if ids := fieldIDs(eff); ids != "prio,owner,status,cost,release" {
		t.Fatalf("field order/merge: %s", ids)
	}
	if eff.Field("prio").Name != "Prio" || len(eff.Field("prio").Options) != 1 {
		t.Fatal("nearest field definition must replace completely")
	}
	if wf := eff.WorkflowFields(); len(wf) != 2 || wf[0].ID != "status" || wf[0].Workflow != "dev" || wf[1].ID != "release" || wf[1].Workflow != "publish" {
		t.Fatalf("workflow fields %+v", wf)
	}
	if eff.Presentation["icon"] != "b" || eff.Presentation["color"] != nil || eff.Extra["x-custom"] != nil {
		t.Fatalf("the nearer entry must replace the root's as a whole: %+v %+v", eff.Presentation, eff.Extra)
	}
	if root.Extra["x-custom"] == nil {
		t.Fatal("extra properties must pass through")
	}
	if len(eff.Sources) != 2 {
		t.Fatalf("sources %v", eff.Sources)
	}
	// Root scope sees only the root definition.
	if fieldIDs(root) != "prio,owner,status" {
		t.Fatal("root leaks subtree definitions")
	}
	// A kind's inheritance switch severs everything above.
	with("iso", map[string]string{
		"entries/types.json":      `{"inheritance":"off","types":[{"id":"req"}]}`,
		"entries/req-fields.json": `{"fields":[{"id":"only","type":"text"}]}`,
	})
	with("iso/deep", team)
	e2 := mustIndex(t, base).Effective("req", "iso/deep/x")
	if fieldIDs(e2) != "only,prio,cost,release" || e2.HID != nil || len(e2.Sources) != 2 {
		t.Fatalf("severed: %s hid=%v sources=%v", fieldIDs(e2), e2.HID, e2.Sources)
	}
	if idx.Effective("nope", "") != nil {
		t.Fatal("unknown type must resolve to nil")
	}
	b, _ := json.Marshal(root)
	if !strings.Contains(string(b), `"x-custom":1`) {
		t.Fatalf("marshal lost extras: %s", b)
	}
}

func fieldIDs(s *Schema) string {
	var ids []string
	for _, f := range s.Fields {
		ids = append(ids, f.ID)
	}
	return strings.Join(ids, ",")
}

func TestLinkSchemas(t *testing.T) {
	idx := mustIndex(t, map[string]string{
		"|entries/types.json":   `{"types":[{"id":"req"},{"id":"tc"}]}`,
		"|documents/types.json": `{"types":[{"id":"spec"}]}`,
		"|links/types.json": `{"types":[{"id":"verifies","sourceTypes":["tc"],"targetTypes":["req"],"cardinality":"many-to-one"},
		  {"id":"related"},
		  {"id":"describes","sourceTypes":["document/*"],"targetTypes":["entries/*"]},
		  {"id":"free","sourceTypes":["*"],"targetTypes":["*"]}]}`,
	})
	src, tgt := idx.LinkTypesFor(KindEntry, "req", "x")
	if got := typeIDs(src); got != "free,related" || len(tgt) != 4 {
		t.Fatalf("link types for req: %v %v", got, typeIDs(tgt))
	}
	src, tgt = idx.LinkTypesFor(KindDocument, "spec", "x")
	if typeIDs(src) != "describes,free,related" || typeIDs(tgt) != "free,related" {
		t.Fatalf("link types for spec: %v %v", typeIDs(src), typeIDs(tgt))
	}
	for _, c := range []struct {
		allowed []string
		kind    Kind
		typ     string
		want    bool
	}{
		{nil, KindDocument, "spec", true},
		{[]string{"*"}, KindComment, "note", true},
		{[]string{"document/*"}, KindDocument, "spec", true},
		{[]string{"documents/*"}, KindDocument, "spec", true},
		{[]string{"document/*"}, KindEntry, "req", false},
		{[]string{"req", "document/*"}, KindEntry, "req", true},
	} {
		if got := AllowsEndpoint(c.allowed, c.kind, c.typ); got != c.want {
			t.Errorf("AllowsEndpoint(%v, %s, %s) = %v", c.allowed, c.kind, c.typ, got)
		}
	}
	for _, bad := range []string{`{"type":"l","kind":"link","sourceTypes":["blob/*"]}`, `{"type":"l","kind":"link","targetTypes":["a b"]}`} {
		if _, err := ParseSchema([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := ParseSchema([]byte(`{"type":"x","cardinality":"lots"}`)); err == nil {
		t.Fatal("bad cardinality accepted")
	}
	for _, bad := range []string{`{"type":""}`, `{"type":"a b"}`, `{"type":"x","kind":"blob"}`, `{"type":"x","fields":[{"id":"f","type":"nope"}]}`,
		`{"type":"x","fields":[{"id":"f","type":"text"},{"id":"f","type":"text"}]}`, `{"type":"x","hid":{"prefix":""}}`, `{"type":"x","fields":[{"id":"e","type":"enum"}]}`} {
		if _, err := ParseSchema([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestFieldValidation(t *testing.T) {
	num := func(s string) any { return ojson.Number(s) }
	cases := []struct {
		f  Field
		v  any
		ok bool
	}{
		{Field{ID: "b", Type: FieldBoolean}, true, true},
		{Field{ID: "b", Type: FieldBoolean}, "true", false},
		{Field{ID: "i", Type: FieldInteger}, num("42"), true},
		{Field{ID: "i", Type: FieldInteger}, num("4.2"), false},
		{Field{ID: "f", Type: FieldFloat}, num("4.2"), true},
		{Field{ID: "d", Type: FieldDate}, "2026-09-19", true},
		{Field{ID: "d", Type: FieldDate}, "19.09.2026", false},
		{Field{ID: "t", Type: FieldTime}, "13:45", true},
		{Field{ID: "dt", Type: FieldDateTime}, "2026-09-19T10:00:00Z", true},
		{Field{ID: "e", Type: FieldEnum, Options: []EnumOption{{Value: "a"}}}, "a", true},
		{Field{ID: "e", Type: FieldEnum, Options: []EnumOption{{Value: "a"}}}, "z", false},
		{Field{ID: "e", Type: FieldEnum, Options: []EnumOption{{Value: "a"}}, Extendable: true}, "z", true},
		{Field{ID: "e", Type: FieldEnum, Multiple: true, Options: []EnumOption{{Value: "a"}}}, []any{"a"}, true},
		{Field{ID: "e", Type: FieldEnum, Multiple: true, Options: []EnumOption{{Value: "a"}}}, "a", false},
		{Field{ID: "u", Type: FieldHyperlink}, "https://x.y", true},
		{Field{ID: "u", Type: FieldHyperlink}, "x.y", false},
		{Field{ID: "u", Type: FieldHyperlink}, "javascript:alert(1)", false},
		{Field{ID: "u", Type: FieldHyperlink}, "data:text/html,x", false},
		{Field{ID: "u", Type: FieldHyperlink}, "mailto:a@b.c", true},
		{Field{ID: "t", Type: FieldText}, "nul\x00", false},
		{Field{ID: "t", Type: FieldMultiline}, "tabs\tand\nnewlines are fine", true},
		{Field{ID: "r", Type: FieldReference}, NewGUID(), true},
		{Field{ID: "r", Type: FieldReference}, "REQ-1", false},
		{Field{ID: "rs", Type: FieldReferences}, []any{NewGUID()}, true},
		{Field{ID: "j", Type: FieldJSON}, ojson.NewObject(), true},
		{Field{ID: "n", Type: FieldText}, nil, true},
	}
	for i, c := range cases {
		err := c.f.ValidateValue(c.v)
		if (err == nil) != c.ok {
			t.Errorf("case %d (%s=%v): err=%v want ok=%v", i, c.f.Type, c.v, err, c.ok)
		}
	}
	g := NewGUID()
	if refs := (&Field{ID: "r", Type: FieldReferences}).ReferencedGUIDs([]any{g}); len(refs) != 1 || refs[0] != g {
		t.Fatal("ReferencedGUIDs")
	}
}

func TestWorkflow(t *testing.T) {
	w, err := ParseWorkflow([]byte(`{"id":"dev","initial":"open","states":["open",{"id":"review","name":"In review"},"done"],
	  "transitions":[{"id":"submit","from":"open","to":"review"},{"id":"approve","from":["review"],"to":"done"},{"id":"wave","from":"review","to":"done"},{"id":"reset","from":"*","to":"open"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Available("open")) != 2 || len(w.Available("done")) != 1 {
		t.Fatalf("available %v", w.Available("open"))
	}
	if _, ok := w.Find("open", "review"); ok {
		t.Fatal("a transition is named by its id, not by the state it leads to")
	}
	if tr, ok := w.Find("open", "submit"); !ok || tr.To != "review" {
		t.Fatal("find by id")
	}
	if _, ok := w.Find("open", "approve"); ok {
		t.Fatal("illegal transition allowed")
	}
	// two transitions may lead from the same state to the same state
	a, okA := w.Find("review", "approve")
	b, okB := w.Find("review", "wave")
	if !okA || !okB || a.To != "done" || b.To != "done" {
		t.Fatalf("two ways to done: %+v %+v", a, b)
	}
	if !w.HasState("review") || w.IsFinal("done") {
		t.Fatal("states")
	}
	for _, bad := range []string{`{"id":"x","states":[]}`, `{"id":"x","initial":"z","states":["a"]}`, `{"id":"x","states":["a"],"transitions":[{"id":"t","from":"a","to":"q"}]}`, `{"id":"x","states":["a","a"]}`,
		`{"id":"x","states":["a","b"],"transitions":[{"from":"a","to":"b"}]}`,                                         // a transition needs an id
		`{"id":"x","states":["a","b"],"transitions":[{"id":"t","from":"a","to":"b"},{"id":"t","from":"b","to":"a"}]}`, // unique in the workflow
		`{"id":"x","states":["a","b"],"transitions":[{"id":"no good","from":"a","to":"b"}]}`} {
		if _, err := ParseWorkflow([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestArtifactAndOverlay(t *testing.T) {
	g1, g2, g3 := NewGUID(), NewGUID(), NewGUID()
	mk := func(guid, base string, fields string) *Artifact {
		doc := NewDoc(KindEntry, guid, "req")
		doc.Set("title", "t")
		if base != "" {
			doc.Set("base", base)
		}
		f, _ := ojson.ParseObject([]byte(fields))
		doc.Set("fields", f)
		a, err := ArtifactFromDoc(doc, KindEntry)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Validate(); err != nil {
			t.Fatal(err)
		}
		return a
	}
	all := map[string]*Artifact{
		g1: mk(g1, "", `{"a":1,"b":"base"}`),
		g2: mk(g2, g1, `{"b":"mid","c":true}`),
		g3: mk(g3, g2, `{"c":false}`),
	}
	lookup := func(guid string) (*Artifact, error) {
		if a, ok := all[guid]; ok {
			return a, nil
		}
		return nil, ErrNotFound
	}
	ov, err := ResolveOverlay(all[g3], lookup)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Chain) != 3 || ov.Chain[0].GUID != g1 || ov.Chain[2].GUID != g3 {
		t.Fatalf("chain %+v", ov.Chain)
	}
	out, _ := ov.Fields.MarshalJSON()
	if string(out) != `{"a":1,"b":"mid","c":false}` {
		t.Fatalf("fields %s", out)
	}
	if ov.Origin["a"] != g1 || ov.Origin["b"] != g2 || ov.Origin["c"] != g3 {
		t.Fatalf("origin %v", ov.Origin)
	}
	// cycle
	all[g1].Doc.Set("base", g3)
	all[g1], _ = ArtifactFromDoc(all[g1].Doc, KindEntry)
	if _, err := ResolveOverlay(all[g3], lookup); !errors.Is(err, ErrValidation) {
		t.Fatalf("cycle not detected: %v", err)
	}
	// dangling
	all[g1].Doc.Set("base", NewGUID())
	all[g1], _ = ArtifactFromDoc(all[g1].Doc, KindEntry)
	if _, err := ResolveOverlay(all[g3], lookup); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dangling base: %v", err)
	}
	// self base rejected
	self := NewDoc(KindEntry, g1, "req")
	self.Set("title", "x")
	self.Set("base", g1)
	a, _ := ArtifactFromDoc(self, KindEntry)
	if err := a.Validate(); err == nil {
		t.Fatal("self base accepted")
	}
	if _, err := ParseArtifact([]byte(`{"guid":"nope"}`), KindEntry); err == nil {
		t.Fatal("bad guid accepted")
	}
	// a workflow field's value round-trips through the document
	a2 := all[g2]
	a2.SetWorkflowValue("status", WorkflowValue{State: "review", Transition: "submit", Previous: "open"})
	stored, _ := FieldsObject(a2.Doc).Get("status")
	if v, ok := a2.WorkflowValue("status"); !ok || v.State != "review" || v.Transition != "submit" || v.Previous != "open" || WorkflowStateOf(stored) != "review" {
		t.Fatalf("workflow value %+v", v)
	}
	a2.SetWorkflowValue("status", WorkflowValue{State: "open"})
	if s, _ := json.Marshal(FieldsObject(a2.Doc).Object("status")); string(s) != `{"state":"open"}` {
		t.Fatalf("a new artifact stores only the state: %s", s)
	}
	for _, bad := range []any{"open", map[string]any{}, map[string]any{"state": 1}, map[string]any{"state": "open", "extra": "x"}} {
		if _, ok := ParseWorkflowValue(bad); ok {
			t.Errorf("accepted %v as a workflow value", bad)
		}
	}
}

func TestContent(t *testing.T) {
	g, g2, d := NewGUID(), NewGUID(), NewGUID()
	blocks, _ := ojson.Parse([]byte(`[{"text":"intro"},{"entry":"` + g2 + `","view":"card"},{"toc":"sections","depth":2},
		{"section":"k3v9q2xa","title":"Scope","children":[
			{"text":[{"text":"hello "},{"text":"there","ref":"` + d + `#p0m4z8re"},{"text":"1.1 Start-up","ref":"` + d + `#p0m4z8re","xref":true}]},{"text":"one","list":"ol"},{"text":"two","list":"ol"},
			{"entry":"` + g + `","pin":"0123456789abcdef0123456789abcdef01234567"},
			{"section":"p0m4z8re","title":"Start-up","children":[{"table":[["a","b"]]}]}]}]`))
	if err := ValidateContent(blocks.([]any)); err != nil {
		t.Fatal(err)
	}
	if refs := ContentRefs(blocks.([]any)); len(refs) != 2 || refs[0] != g2 || refs[1] != g {
		t.Fatalf("refs %v", refs)
	}
	if links := ContentLinks(blocks.([]any)); len(links) != 1 || links[0] != d {
		t.Fatalf("links %v", links)
	}
	txt := ContentText(blocks.([]any))
	for _, want := range []string{"intro", "Scope", "hello there1.1 Start-up", "1. one", "2. two", "Start-up", "a | b"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text %q lacks %q", txt, want)
		}
	}
	for _, bad := range []string{
		`[{"type":"paragraph","text":"old format"}]`, `[1]`, `[{"text":5}]`, `[{"blob":1}]`,
		`[{"entry":"x"}]`, `[{"entry":"` + g + `"},{"entry":"` + g + `"}]`, `[{"entry":"` + g + `","view":"a b"}]`,
		`[{"entry":"` + g + `","pin":"main"}]`, `[{"entry":"` + g + `","extra":1}]`,
		`[{"section":"k3v9q2xa","title":"S","children":[{"entry":"` + g + `"}]},{"entry":"` + g + `"}]`,
		`[{"section":"short","title":"S","children":[]}]`, `[{"section":"k3v9q2xa","title":"a\nb","children":[]}]`,
		`[{"section":"k3v9q2xa","title":"S","children":[]},{"section":"k3v9q2xa","title":"T","children":[]}]`,
		`[{"section":"k3v9q2xa","title":"S","children":[]},{"text":"after a section"}]`,
		`[{"section":"k3v9q2xa","title":"S","children":[],"style":"h1"}]`,
		`[{"text":[{"text":"x","ref":"` + d + `#BAD"}]}]`, `[{"text":[{"text":"x","xref":true}]}]`,
		`[{"toc":"pages"}]`, `[{"toc":"sections","depth":0}]`, `[{"toc":"sections","depth":1.5}]`, `[{"toc":"sections","depth":99}]`} {
		v, err := ojson.Parse([]byte(bad))
		if err != nil {
			t.Fatalf("%s: %v", bad, err)
		}
		if err := ValidateContent(v.([]any)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	deep := "[]"
	for i := 0; i < 17; i++ {
		deep = fmt.Sprintf(`[{"section":"s%07d","title":"S","children":%s}]`, i, deep)
	}
	v, _ := ojson.Parse([]byte(deep))
	if err := ValidateContent(v.([]any)); err == nil {
		t.Error("accepted over-deep nesting")
	}
}
