package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkflowPresentation(t *testing.T) {
	data := []byte(`{"id":"dev","initial":"open","states":[{"id":"open","presentation":{"icon":"task","color":"rebeccapurple","backgroundColor":"#abc"}},"done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`)
	workflow, err := ParseWorkflow(data)
	if err != nil {
		t.Fatal(err)
	}
	p := workflow.States[0].Presentation
	if p["icon"] != "task" || p["color"] != "rebeccapurple" || p["backgroundColor"] != "#abc" {
		t.Fatalf("lost workflow presentation: %+v", p)
	}
	encoded, err := json.Marshal(workflow)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := ParseWorkflow(encoded)
	if err != nil || roundTrip.States[0].Presentation["color"] != "rebeccapurple" {
		t.Fatalf("workflow presentation did not round-trip: %s, %v", encoded, err)
	}
	for _, presentation := range []string{`{"color":17}`, `{"backgroundColor":""}`, `{"icon":"bad.svg"}`} {
		_, err := ParseWorkflow([]byte(`{"id":"dev","states":[{"id":"open","presentation":` + presentation + `}]}`))
		if err == nil {
			t.Errorf("accepted invalid workflow presentation: %s", presentation)
		}
	}
}

func TestIconPresentation(t *testing.T) {
	for _, color := range []string{"#abc", "#abcdef", "rebeccapurple", "rgb(10 20 30 / 50%)", "hsl(120 50% 50%)"} {
		t.Run(color, func(t *testing.T) {
			idx := mustIndex(t, map[string]string{
				"|entries/types.json":               `{"types":[{"id":"task","presentation":{"backgroundColor":"` + color + `"}}]}`,
				"|entries/fields.json":              `{"fields":[{"id":"priority","type":"enum","enum":"priority"}]}`,
				"|entries/enums/priority-enum.json": `{"options":[{"value":"high","presentation":{"color":"red","icon":"risk","backgroundColor":"` + color + `"}}]}`,
			})
			s := idx.Effective("task", "child")
			if s == nil || s.Presentation["backgroundColor"] != color {
				t.Fatalf("type background was lost: %+v", s)
			}
			if len(s.Fields) != 1 || len(s.Fields[0].Options) != 1 {
				t.Fatalf("enum options were lost: %+v", s)
			}
			option := s.Fields[0].Options[0]
			if option.Presentation["icon"] != "risk" || option.Presentation["backgroundColor"] != color || option.Presentation["color"] != "red" {
				t.Fatalf("enum presentation was lost: %+v", option)
			}
		})
	}
	for _, value := range []string{`{"icon":"bad.svg"}`, `{"icon":17}`, `{"backgroundColor":17}`, `{"backgroundColor":""}`, `{"color":17}`, `{"color":""}`} {
		if _, err := ParseTypesFile([]byte(`{"types":[{"id":"task","presentation":`+value+`}]}`), KindEntry); err == nil {
			t.Errorf("accepted invalid type presentation %s", value)
		}
		if _, err := ParseEnum([]byte(`{"options":[{"value":"high","presentation":` + value + `}]}`)); err == nil {
			t.Errorf("accepted invalid enum presentation %s", value)
		}
		if _, err := ParseFieldsFile([]byte(`{"fields":[{"id":"priority","type":"enum","options":[{"value":"high","presentation":` + value + `}]}]}`)); err == nil {
			t.Errorf("accepted invalid inline option presentation %s", value)
		}
	}
}

// files builds config files from "scope|path" keys.
func files(m map[string]string) []ConfigFile {
	var out []ConfigFile
	for k, v := range m {
		scope, rel, _ := strings.Cut(k, "|")
		out = append(out, ConfigFile{Scope: scope, Path: rel, Data: []byte(v)})
	}
	return out
}

func mustIndex(t *testing.T, m map[string]string) *ConfigIndex {
	t.Helper()
	idx, problems := NewConfigIndex(files(m))
	if len(problems) > 0 {
		t.Fatalf("file problems: %+v", problems)
	}
	return idx
}

func typeIDs(list []*Schema) string {
	var ids []string
	for _, s := range list {
		ids = append(ids, s.Type)
	}
	return strings.Join(ids, ",")
}

func options(f *Field) string {
	var v []string
	for _, o := range f.Options {
		v = append(v, o.Value)
	}
	return strings.Join(v, ",")
}

func TestClassifyConfig(t *testing.T) {
	for rel, want := range map[string]ConfigName{
		"entries/types.json":                          {KindEntry, RoleTypes, ""},
		"documents/fields.json":                       {KindDocument, RoleFields, ""},
		"entries/task-fields.json":                    {KindEntry, RoleFields, "task"},
		"links/enums/priority-enum.json":              {KindLink, RoleEnum, "priority"},
		"entries/enums/task-priority-enum.json":       {KindEntry, RoleEnum, "task-priority"},
		"comments/workflows/review-workflow.json":     {KindComment, RoleWorkflow, "review"},
		"entries/workflows/task-dev-workflow.json":    {KindEntry, RoleWorkflow, "task-dev"},
		"entries/workflows/my-task-dev-workflow.json": {KindEntry, RoleWorkflow, "my-task-dev"},
	} {
		if got, ok := ClassifyConfig(rel); !ok || got != want {
			t.Errorf("%s: %+v %v", rel, got, ok)
		}
	}
	for _, rel := range []string{"docs/types.json", "entries/schema.json", "entries/-fields.json", "entries/enums/priority.json",
		"entries/enums/-enum.json", "entries/workflows/dev.json", "entries/x/types.json", "types.json"} {
		if n, ok := ClassifyConfig(rel); ok {
			t.Errorf("%s classified as %+v", rel, n)
		}
	}
}

func TestParseConfigFiles(t *testing.T) {
	tf, err := ParseTypesFile([]byte(`{"inheritance":"off","types":[{"id":"task","displayName":"Task","hid":{"prefix":"TSK"},"x-app":1}]}`), KindEntry)
	if err != nil {
		t.Fatal(err)
	}
	td := tf.Types[0]
	if tf.Inheritance != "off" || td.Schema.Type != "task" || td.Schema.Kind != KindEntry || td.Schema.HID.Prefix != "TSK" ||
		td.Schema.Extra["x-app"] == nil {
		t.Fatalf("types file %+v / %+v", tf, td.Schema)
	}
	// A type does not list its fields: the universal ones apply to every type.
	if _, err := ParseTypesFile([]byte(`{"types":[{"id":"task","fields":["effort"]}]}`), KindEntry); err == nil ||
		!strings.Contains(err.Error(), "a type has no list of fields") || !strings.Contains(err.Error(), "task-fields.json") {
		t.Fatalf("a field list in a type: %v", err)
	}
	lf, err := ParseTypesFile([]byte(`{"types":[{"id":"verifies","displayName":"verifies","reverseName":"verified by"}]}`), KindLink)
	if err != nil || lf.Types[0].Schema.ReverseName != "verified by" || lf.Types[0].Schema.Extra["reverseName"] != nil {
		t.Fatalf("link reverse name %+v %v", lf, err)
	}
	for _, bad := range []string{
		`{"types":[{"id":"a"},{"id":"a"}]}`,              // duplicate type
		`{"types":[{"id":"a","kind":"link"}]}`,           // kind comes from the directory
		`{"types":[{"id":"a","inheritance":"off"}]}`,     // inheritance is per file
		`{"types":[{"id":"a","type":"b"}]}`,              // "id", not "type"
		`{"types":[{"id":"a","fields":["x","x"]}]}`,      // field listed twice
		`{"types":[{"id":"a","fields":["a.b"]}]}`,        // invalid field id
		`{"types":[{"id":"a","fields":["parent"]}]}`,     // a name of the query language
		`{"types":[{"id":""}]}`,                          // missing id
		`{"types":[{"id":"a","reverseName":"a of"}]}`,    // reverse names are for link types
		`{"inheritance":"maybe","types":[]}`,             // bad switch
		`{"types":[{"id":"a"}`,                           // not JSON
		`{"types":[{"id":"a","cardinality":"several"}]}`, // schema validation applies
	} {
		if _, err := ParseTypesFile([]byte(bad), KindEntry); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	// the names of the query language cannot be field ids: built-in fields, names kept free, words of the grammar
	for _, id := range []string{"kind", "title", "modified_by", "parent", "base", "has_link", "link_count", "reply_count", "base_of", "text", "id", "NULL"} {
		_, err := ParseFieldsFile([]byte(`{"fields":[{"id":"` + id + `","type":"text"}]}`))
		if err == nil || !strings.Contains(err.Error(), "reserved name of the query language") {
			t.Errorf("field id %q: %v", id, err)
		}
	}
	for _, id := range []string{"null", "parents", "modifiedBy", "status", "description"} { // only the exact names are reserved
		if _, err := ParseFieldsFile([]byte(`{"fields":[{"id":"` + id + `","type":"text"}]}`)); err != nil {
			t.Errorf("field id %q: %v", id, err)
		}
	}
	if _, err := ParseFieldsFile([]byte(`{"fields":[{"id":"p","type":"enum","enum":"priority"}]}`)); err != nil {
		t.Fatalf("enum field by reference: %v", err)
	}
	for _, bad := range []string{
		`{"fields":[{"id":"p","type":"text","enum":"priority"}]}`, // only enum fields reference enums
		`{"fields":[{"id":"p","type":"enum"}]}`,                   // no options, no reference
		`{"fields":[{"id":"p","type":"text"},{"id":"p","type":"text"}]}`,
	} {
		if _, err := ParseFieldsFile([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := ParseEnum([]byte(`{"extendable":true,"options":[]}`)); err != nil {
		t.Fatalf("extendable enum without options: %v", err)
	}
	for _, bad := range []string{`{"options":[]}`, `{"options":[{"value":"a"},{"value":"a"}]}`, `{"options":[{"value":""}]}`} {
		if _, err := ParseEnum([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	w, err := ParseWorkflowFile([]byte(`{"states":["open","done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`), "task-dev")
	if err != nil || w.ID != "" || w.Initial != "open" {
		t.Fatalf("workflow without id: %+v %v", w, err)
	}
	if _, _, err := ParseConfigFile("entries/schemas/task.json", []byte(`{}`)); err == nil {
		t.Fatal("unknown file name accepted")
	}
}

// The dogfooding layout: a root domain, and a task tracker whose entry
// types are cut off from the root while links and comments still inherit.
var trackerConfig = map[string]string{
	"|entries/types.json": `{"types":[
		{"id":"requirement","displayName":"Requirement","hid":{"prefix":"REQ"}},
		{"id":"component"}]}`,
	"|entries/fields.json":                 `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority"}]}`,
	"|entries/requirement-fields.json":     `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority","required":true},{"id":"rationale","type":"multiline"},{"id":"verified","type":"boolean"},{"id":"status","type":"workflow","workflow":"dev"}]}`,
	"|entries/enums/priority-enum.json":    `{"options":[{"value":"low"},{"value":"high"}]}`,
	"|entries/workflows/dev-workflow.json": `{"states":["open","done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`,
	"|links/types.json":                    `{"types":[{"id":"related","sourceTypes":["*"],"targetTypes":["*"]}]}`,
	"|comments/types.json":                 `{"types":[{"id":"comment"}]}`,
	"tasks|entries/types.json": `{"inheritance":"off","types":[
		{"id":"task","displayName":"Task","hid":{"prefix":"TSK"}}]}`,
	"tasks|entries/fields.json": `{"fields":[{"id":"priority","name":"Priority","type":"enum","enum":"priority","required":true},
		{"id":"effort","type":"integer"},{"id":"tags","type":"enum","enum":"tags","multiple":true},{"id":"status","name":"Status","type":"workflow","workflow":"task"}]}`,
	"tasks|entries/enums/priority-enum.json":      `{"options":[{"value":"low"},{"value":"medium"}]}`,
	"tasks|entries/enums/task-priority-enum.json": `{"options":[{"value":"low"},{"value":"medium"},{"value":"urgent"}]}`,
	"tasks|entries/enums/tags-enum.json":          `{"extendable":true,"options":[{"value":"ux"}]}`,
	"tasks|entries/workflows/task-workflow.json":  `{"states":["open","done"],"transitions":[{"id":"finish","from":"open","to":"done"}]}`,
}

func TestConfigResolution(t *testing.T) {
	idx := mustIndex(t, trackerConfig)
	if p := idx.Problems(); len(p) > 0 {
		t.Fatalf("problems: %+v", p)
	}

	// Root: the root types of every kind.
	if got := typeIDs(idx.TypesVisible("specs")); got != "comment,component,related,requirement" {
		t.Fatalf("root types %s", got)
	}
	// The task folder cuts off the root's entry types only.
	if got := typeIDs(idx.TypesVisible("tasks/sprint-1")); got != "comment,related,task" {
		t.Fatalf("task folder types %s", got)
	}
	if idx.Effective("requirement", "tasks") != nil || idx.Effective("task", "specs") != nil {
		t.Fatal("a type leaked across the cut-off")
	}

	req := idx.Effective("requirement", "specs/boot")
	if req.Kind != KindEntry || req.HID.Prefix != "REQ" || fieldIDs(req) != "priority,rationale,verified,status" {
		t.Fatalf("requirement %+v fields %s", req, fieldIDs(req))
	}
	if f := req.Field("priority"); !f.Required || options(f) != "low,high" {
		t.Fatalf("requirement priority %+v", f)
	}
	// Universal fields reach every type; required for one type is a full
	// copy of the field among the type's own.
	if comp := idx.Effective("component", ""); fieldIDs(comp) != "priority" || comp.Field("priority").Required {
		t.Fatalf("component gets the universal field as defined: %s %+v", fieldIDs(comp), comp.Field("priority"))
	}

	task := idx.Effective("task", "tasks/sprint-1")
	if fieldIDs(task) != "priority,effort,tags,status" || task.Sources[0] != "tasks" {
		t.Fatalf("task %s sources %v", fieldIDs(task), task.Sources)
	}
	// The type-specific enumeration wins over the shared one in the same folder.
	if f := task.Field("priority"); !f.Required || options(f) != "low,medium,urgent" {
		t.Fatalf("task priority %+v", f)
	}
	if f := task.Field("tags"); !f.Multiple || !f.Extendable || options(f) != "ux" {
		t.Fatalf("task tags %+v", f)
	}

	if w := idx.Workflow("task", "task", "tasks/sprint-1"); w == nil || w.ID != "task" || w.Scope != "tasks" {
		t.Fatalf("task workflow %+v", w)
	}
	if idx.Workflow("requirement", "dev", "tasks") != nil || idx.Workflow("task", "dev", "tasks") != nil {
		t.Fatal("root workflow visible below the cut-off")
	}
	if w := idx.Workflow("requirement", "dev", "specs"); w == nil || w.Scope != "" {
		t.Fatalf("dev workflow %+v", w)
	}

	// Links are still inherited in the task folder.
	if src, tgt := idx.LinkTypesFor(KindEntry, "task", "tasks"); len(src) != 1 || len(tgt) != 1 || src[0].Type != "related" {
		t.Fatalf("link types for task: %v %v", typeIDs(src), typeIDs(tgt))
	}
}

func TestConfigPrecedence(t *testing.T) {
	idx := mustIndex(t, map[string]string{
		"|entries/types.json":                    `{"types":[{"id":"task"}]}`,
		"|entries/fields.json":                   `{"fields":[{"id":"priority","type":"enum","enum":"priority"},{"id":"size","type":"integer"}]}`,
		"|entries/enums/task-priority-enum.json": `{"options":[{"value":"root-task"}]}`,
		"|entries/enums/priority-enum.json":      `{"options":[{"value":"root"}]}`,
		// A nearer folder wins even with a shared definition over a farther type-specific one.
		"team|entries/enums/priority-enum.json": `{"options":[{"value":"team"}]}`,
		// A nearer folder refines the type: adds a field and redefines another.
		"team|entries/types.json":       `{"types":[{"id":"task","displayName":"Team task"}]}`,
		"team|entries/task-fields.json": `{"fields":[{"id":"size","type":"float","required":true},{"id":"owner","type":"text"}]}`,
	})
	if f := idx.Effective("task", "").Field("priority"); options(f) != "root-task" {
		t.Fatalf("root: type-specific before shared: %s", options(f))
	}
	team := idx.Effective("task", "team/x")
	if options(team.Field("priority")) != "team" {
		t.Fatalf("nearest folder first: %s", options(team.Field("priority")))
	}
	if fieldIDs(team) != "priority,size,owner" || team.Field("size").Type != FieldFloat || !team.Field("size").Required || team.DisplayName != "Team task" {
		t.Fatalf("refined type %s %+v %q", fieldIDs(team), team.Field("size"), team.DisplayName)
	}
	if root := idx.Effective("task", ""); root.Field("size").Type != FieldInteger || root.Field("size").Required || fieldIDs(root) != "priority,size" {
		t.Fatal("refinement leaked to the root")
	}
}

// Universal fields (fields.json) apply to every type of the kind without
// being listed: first the universal ones, then the type's own, each in file
// order from the root down.
func TestUniversalFields(t *testing.T) {
	idx, _ := NewConfigIndex(files(map[string]string{
		"|entries/types.json":       `{"types":[{"id":"task"},{"id":"bug"}]}`,
		"|entries/fields.json":      `{"fields":[{"id":"owner","type":"text"},{"id":"size","type":"integer"}]}`,
		"|entries/task-fields.json": `{"fields":[{"id":"due","type":"date"},{"id":"size","type":"float","required":true}]}`,
		"|documents/types.json":     `{"types":[{"id":"spec"}]}`,
		// A folder below adds a universal field and a field of its own type.
		"team|entries/types.json":      `{"types":[{"id":"story"}]}`,
		"team|entries/fields.json":     `{"fields":[{"id":"sprint","type":"text"},{"id":"broken","type":"enum","enum":"absent"}]}`,
		"team|entries/bug-fields.json": `{"fields":[{"id":"severity","type":"text"}]}`,
	}))
	for typ, want := range map[string]string{"task": "owner,size,due", "bug": "owner,size"} {
		if got := fieldIDs(idx.Effective(typ, "")); got != want {
			t.Errorf("%s at the root: %s, want %s", typ, got, want)
		}
	}
	// The type's own definition of a universal field wins for that type only.
	if f := idx.Effective("task", "").Field("size"); f.Type != FieldFloat || !f.Required {
		t.Errorf("task size %+v", f)
	}
	if f := idx.Effective("bug", "").Field("size"); f.Type != FieldInteger || f.Required {
		t.Errorf("bug size %+v", f)
	}
	for typ, want := range map[string]string{"task": "owner,size,sprint,due", "bug": "owner,size,sprint,severity", "story": "owner,size,sprint"} {
		if got := fieldIDs(idx.Effective(typ, "team")); got != want {
			t.Errorf("%s in team: %s, want %s", typ, got, want)
		}
	}
	// A folder that only adds fields is a source of the type as well.
	if got := strings.Join(idx.Effective("bug", "team").Sources, ","); got != ",team" {
		t.Errorf("sources of bug in team: %q", got)
	}
	// Universal fields belong to their kind.
	if got := fieldIDs(idx.Effective("spec", "team")); got != "" {
		t.Errorf("a document type got entry fields: %s", got)
	}
	// A universal field that does not resolve is reported for the types it
	// reaches: at the file that brings it to an inherited type.
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{
		`team/.corestone/config/entries/fields.json: field "broken" of type "task" uses enumeration "absent", which is not defined`,
		`team/.corestone/config/entries/types.json: field "broken" of type "story" uses enumeration "absent", which is not defined`,
		`team/.corestone/config/entries/bug-fields.json: field "broken" of type "bug" uses enumeration "absent", which is not defined`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in\n%s", want, all)
		}
	}
	if len(msgs) != 3 {
		t.Errorf("problems:\n%s", all)
	}
}

// A removal marker is an entry with "type": null: it removes the inherited
// entry of its id for the folder and below, and a folder further down may
// define the id again.
func TestRemovalMarkers(t *testing.T) {
	idx, fileProblems := NewConfigIndex(files(map[string]string{
		"|entries/types.json":       `{"types":[{"id":"task"},{"id":"bug"}]}`,
		"|entries/fields.json":      `{"fields":[{"id":"owner","type":"text"},{"id":"tags","type":"text"},{"id":"size","type":"integer"}]}`,
		"|entries/task-fields.json": `{"fields":[{"id":"due","type":"date"},{"id":"points","type":"integer"}]}`,
		"|links/types.json":         `{"types":[{"id":"related"}]}`,
		// team: no bugs, no tags for anybody, no size and no due for tasks.
		"team|entries/types.json":       `{"types":[{"id":"bug","type":null},{"id":"story"}]}`,
		"team|entries/fields.json":      `{"fields":[{"id":"tags","type":null},{"id":"sprint","type":"text"}]}`,
		"team|entries/task-fields.json": `{"fields":[{"id":"size","type":null},{"id":"due","type":null}]}`,
		// Further down both come back, defined anew.
		"team/x|entries/types.json":       `{"types":[{"id":"bug","displayName":"Defect"}]}`,
		"team/x|entries/task-fields.json": `{"fields":[{"id":"tags","type":"enum","options":[{"value":"a"}]},{"id":"due","type":"datetime"}]}`,
		// Markers that remove nothing.
		"lab|entries/types.json":       `{"types":[{"id":"ghost","type":null},{"id":"related","type":null}]}`,
		"lab|entries/fields.json":      `{"fields":[{"id":"nothing","type":null}]}`,
		"lab|entries/task-fields.json": `{"fields":[{"id":"points","type":null},{"id":"absent","type":null}]}`,
	}))
	if len(fileProblems) > 0 {
		t.Fatalf("file problems %+v", fileProblems)
	}
	if got := typeIDs(idx.TypesVisible("")); got != "bug,related,task" {
		t.Errorf("root types %s", got)
	}
	if got := typeIDs(idx.TypesVisible("team/sub")); got != "related,story,task" {
		t.Errorf("team types %s", got)
	}
	if idx.Effective("bug", "team") != nil || idx.Workflow("bug", "any", "team") != nil {
		t.Error("the removed type still resolves in team")
	}
	for at, want := range map[string]string{"": "owner,tags,size,due,points", "team": "owner,sprint,points", "team/x": "owner,sprint,points,tags,due"} {
		if got := fieldIDs(idx.Effective("task", at)); got != want {
			t.Errorf("task in %q: %s, want %s", at, got, want)
		}
	}
	// A type's marker removes the field for that type only.
	if got := fieldIDs(idx.Effective("story", "team")); got != "owner,size,sprint" {
		t.Errorf("story in team: %s", got)
	}
	if f := idx.Effective("task", "team/x").Field("due"); f.Type != FieldDateTime {
		t.Errorf("due defined anew: %+v", f)
	}
	if bug := idx.Effective("bug", "team/x"); bug == nil || bug.DisplayName != "Defect" || fieldIDs(bug) != "owner,size,sprint" {
		t.Errorf("bug defined anew: %+v", bug)
	}
	// The link type of the same id is another kind's: the entries marker does not touch it.
	if related := idx.Effective("related", "lab"); related == nil || related.Kind != KindLink {
		t.Errorf("related in lab: %+v", related)
	}
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	all := strings.Join(msgs, "\n")
	want := []string{
		`lab/.corestone/config/entries/fields.json: removes field "nothing", which is not inherited here`,
		`lab/.corestone/config/entries/task-fields.json: removes field "absent", which is not inherited here`,
		`lab/.corestone/config/entries/types.json: removes type "ghost", which is not inherited here`,
		`lab/.corestone/config/entries/types.json: removes type "related", which is not inherited here`,
	}
	if all != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", all, strings.Join(want, "\n"))
	}

	// Only an explicit null removes, and a marker takes nothing else.
	for body, want := range map[string]string{
		`{"fields":[{"id":"a"}]}`:                                      "unknown type",
		`{"fields":[{"id":"a","type":null,"name":"A"}]}`:               `takes no other property (found "name")`,
		`{"fields":[{"id":"a","type":null},{"id":"a","type":"text"}]}`: "duplicate field id",
		`{"fields":[{"id":"title","type":null}]}`:                      "reserved name",
	} {
		if _, err := ParseFieldsFile([]byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
	for body, want := range map[string]string{
		`{"types":[{"id":"a","type":null,"displayName":"A"}]}`: `takes no other property (found "displayName")`,
		`{"types":[{"id":"a","type":"x"}]}`:                    "is not set per type",
		`{"types":[{"id":"a","type":null},{"id":"a"}]}`:        "defined twice",
	} {
		if _, err := ParseTypesFile([]byte(body), KindEntry); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

// The analysis tells, for a folder, what is in effect and where each entry
// comes from: the file providing it, the files it replaces, the removals.
func TestConfigAnalysis(t *testing.T) {
	idx := mustIndex(t, map[string]string{
		"|entries/types.json":                        `{"types":[{"id":"task"},{"id":"bug"}]}`,
		"|entries/fields.json":                       `{"fields":[{"id":"owner","type":"text"},{"id":"tags","type":"text"}]}`,
		"|entries/task-fields.json":                  `{"fields":[{"id":"priority","type":"enum","enum":"priority"},{"id":"status","type":"workflow","workflow":"flow"}]}`,
		"|entries/enums/priority-enum.json":          `{"options":[{"value":"low"}]}`,
		"|entries/workflows/flow-workflow.json":      `{"states":["open"],"transitions":[]}`,
		"|comments/types.json":                       `{"types":[{"id":"comment"}]}`,
		"team|entries/types.json":                    `{"types":[{"id":"bug","type":null},{"id":"task","displayName":"Team task"}]}`,
		"team|entries/fields.json":                   `{"fields":[{"id":"tags","type":null},{"id":"priority","type":"enum","enum":"priority"},{"id":"owner","type":"multiline"}]}`,
		"team|entries/enums/task-priority-enum.json": `{"options":[{"value":"urgent"}]}`,
		"solo|comments/types.json":                   `{"inheritance":"off","types":[{"id":"note"}]}`,
	})
	a := idx.Analysis("team/x")
	if a.Folder != "team/x" || len(a.Kinds) != 4 || a.Kinds[0].Dir != "entries" || a.Kinds[0].InheritanceOff != nil {
		t.Fatalf("analysis %+v", a)
	}
	entries := a.Kinds[0]
	if len(entries.Types) != 1 || len(entries.RemovedTypes) != 1 {
		t.Fatalf("types %+v removed %+v", entries.Types, entries.RemovedTypes)
	}
	steps := func(o EntryOrigin) string {
		var parts []string
		for _, s := range o.History {
			p := s.Folder + ":" + s.File[strings.LastIndex(s.File, "/")+1:]
			if s.Removed {
				p += "(removed)"
			}
			parts = append(parts, p)
		}
		return o.ID + "@" + o.Folder + " " + strings.Join(parts, " > ")
	}
	if got := steps(entries.RemovedTypes[0]); got != "bug@team :types.json > team:types.json(removed)" {
		t.Errorf("removed type: %s", got)
	}
	task := entries.Types[0]
	if got := steps(task.EntryOrigin); got != "task@team :types.json > team:types.json" || task.File != "team/.corestone/config/entries/types.json" {
		t.Errorf("task: %s (%s)", got, task.File)
	}
	var fields []string
	for _, f := range task.Fields {
		s := steps(f.EntryOrigin)
		if f.Universal {
			s += " universal"
		}
		if f.Enum != nil {
			s += " enum=" + f.Enum.File
		}
		if f.Workflow != nil {
			s += " workflow=" + f.Workflow.File
		}
		fields = append(fields, s)
	}
	want := []string{
		"owner@team :fields.json > team:fields.json universal",
		// The nearer universal field replaces the type's own from the root and keeps its place.
		"priority@team :task-fields.json > team:fields.json universal enum=team/.corestone/config/entries/enums/task-priority-enum.json",
		"status@ :task-fields.json workflow=.corestone/config/entries/workflows/flow-workflow.json",
	}
	if strings.Join(fields, "\n") != strings.Join(want, "\n") {
		t.Errorf("fields:\n%s\nwant:\n%s", strings.Join(fields, "\n"), strings.Join(want, "\n"))
	}
	if len(task.RemovedFields) != 1 || steps(task.RemovedFields[0]) != "tags@team :fields.json > team:fields.json(removed)" {
		t.Errorf("removed fields %+v", task.RemovedFields)
	}
	// The same order as the effective schema.
	if got := fieldIDs(idx.Effective("task", "team/x")); got != "owner,priority,status" {
		t.Errorf("effective fields %s", got)
	}
	if off := idx.Analysis("solo").Kinds[3]; off.InheritanceOff == nil || *off.InheritanceOff != "solo" || len(off.Types) != 1 || off.Types[0].ID != "note" {
		t.Errorf("cut-off kind %+v", off)
	}

	// Saving team's fields.json is told what it shadows: priority, not owner
	// (universal over universal) and not the removal.
	sh := idx.Shadowing("team", KindEntry)
	if len(sh) != 1 || sh[0].Path != "team/.corestone/config/entries/fields.json" ||
		sh[0].Message != `universal field "priority" replaces type-specific definitions from higher up for: task` {
		t.Errorf("shadowing %+v", sh)
	}
	if sh := idx.Shadowing("", KindEntry); len(sh) != 0 {
		t.Errorf("shadowing at the root %+v", sh)
	}
}

// A default folder is where new artifacts of a kind or type are saved
// unless the user picks another: set per kind or per type, inherited, and
// resolved against the project the artifact is created in.
func TestDefaultFolder(t *testing.T) {
	idx, fileProblems := NewConfigIndex(files(map[string]string{
		"|entries/types.json":   `{"defaultFolder":"items","types":[{"id":"task"},{"id":"bug","defaultFolder":"/triage"},{"id":"note"}]}`,
		"|documents/types.json": `{"types":[{"id":"spec","defaultFolder":"docs"},{"id":"memo"}]}`,
		// projectA is a project: it has configuration (an icon is enough).
		"projectA|icons/a.svg": `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		// projectB sets its own: nearer wins over the root's type setting,
		// and its own entry for note wins within the folder.
		"projectB|entries/types.json": `{"defaultFolder":"work","types":[{"id":"note","defaultFolder":"notes"}]}`,
		// projectC sends its tasks where they are not available.
		"projectC|entries/types.json":        `{"defaultFolder":"closed","types":[{"id":"story"}]}`,
		"projectC/closed|entries/types.json": `{"inheritance":"off","types":[{"id":"story"}]}`,
	}))
	if len(fileProblems) > 0 {
		t.Fatalf("file problems %+v", fileProblems)
	}
	for _, c := range []struct{ typ, at, want string }{
		{"task", "", "/items"},
		{"task", "projectA", "/projectA/items"},
		{"task", "projectA/deep/er", "/projectA/items"}, // folders without configuration belong to the project above
		{"task", "plain/folder", "/items"},
		{"bug", "projectA/deep", "/triage"}, // absolute: from the repository root
		{"spec", "projectA", "/projectA/docs"},
		{"memo", "projectA", ""}, // no default: saved where it is created
		{"task", "projectB/x", "/projectB/work"},
		{"bug", "projectB", "/projectB/work"}, // the nearer kind setting wins over the root's type setting
		{"note", "projectB", "/projectB/notes"},
		{"note", "projectA", "/projectA/items"},
	} {
		s := idx.Effective(c.typ, c.at)
		if s == nil || s.DefaultFolder != c.want {
			t.Errorf("%s created in %q: %+v, want %q", c.typ, c.at, s, c.want)
		}
	}
	if idx.Project("projectA/deep") != "projectA" || idx.Project("plain/folder") != "" {
		t.Errorf("projects %q %q", idx.Project("projectA/deep"), idx.Project("plain/folder"))
	}
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	// story is defined in closed as well; the inherited types are cut off there.
	want := []string{
		`projectC/.corestone/config/entries/types.json: default folder "closed": type "bug" is not available in projectC/closed, so creating it there would be refused`,
		`projectC/.corestone/config/entries/types.json: default folder "closed": type "note" is not available in projectC/closed, so creating it there would be refused`,
		`projectC/.corestone/config/entries/types.json: default folder "closed": type "task" is not available in projectC/closed, so creating it there would be refused`,
	}
	if strings.Join(msgs, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(msgs, "\n"), strings.Join(want, "\n"))
	}
	for body, want := range map[string]string{
		`{"defaultFolder":"","types":[]}`:            "must name a folder",
		`{"defaultFolder":"a/../b","types":[]}`:      "defaultFolder",
		`{"types":[{"id":"a","defaultFolder":7}]}`:   "must be a folder path",
		`{"types":[{"id":"a","defaultFolder":" "}]}`: "must name a folder",
	} {
		if _, err := ParseTypesFile([]byte(body), KindEntry); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
	if _, err := ParseTypesFile([]byte(`{"defaultFolder":"/","types":[]}`), KindDocument); err != nil {
		t.Errorf("the root as default folder: %v", err)
	}
	if _, err := ParseTypesFile([]byte(`{"defaultFolder":"x","types":[]}`), KindLink); err == nil || !strings.Contains(err.Error(), "entries and documents") {
		t.Errorf("a default folder for links: %v", err)
	}
}

func TestConfigDeclaredIdentity(t *testing.T) {
	idx := mustIndex(t, map[string]string{
		"|entries/types.json":  `{"types":[{"id":"task"},{"id":"bug"}]}`,
		"|entries/fields.json": `{"fields":[{"id":"priority","type":"enum","enum":"priority"}]}`,
		// A shared enumeration that merely happens to be called task-priority.
		"|entries/enums/task-priority-enum.json": `{"id":"task-priority","options":[{"value":"other"}]}`,
		"|entries/enums/priority-enum.json":      `{"options":[{"value":"shared"}]}`,
		// A file declaring its type only serves that type.
		"|entries/workflows/flow-workflow.json": `{"type":"bug","states":["open"],"transitions":[]}`,
	})
	if got := options(idx.Effective("task", "").Field("priority")); got != "shared" {
		t.Fatalf("declared id must stop the name match: %s", got)
	}
	if idx.Workflow("bug", "flow", "") == nil || idx.Workflow("task", "flow", "") != nil {
		t.Fatal("declared type must restrict the workflow")
	}
}

func TestConfigProblems(t *testing.T) {
	idx, fileProblems := NewConfigIndex(files(map[string]string{
		"|entries/types.json":             `{"types":[{"id":"task"},{"id":"related"}]}`,
		"|entries/fields.json":            `{"fields":[{"id":"priority","type":"enum","enum":"absent"},{"id":"flow","type":"workflow","workflow":"gone"}]}`,
		"|entries/ghost-fields.json":      `{"fields":[{"id":"x","type":"text"}]}`,
		"|links/types.json":               `{"types":[{"id":"related"}]}`,
		"|entries/enums/broken-enum.json": `{"options":[`,
		"|entries/schemas/old.json":       `{}`,
		"sub|entries/types.json":          `{"types":[{"id":"sub"}]}`,
	}))
	paths := map[string]bool{}
	for _, p := range fileProblems {
		paths[p.Path] = true
	}
	if len(fileProblems) != 2 || !paths[".corestone/config/entries/enums/broken-enum.json"] || !paths[".corestone/config/entries/schemas/old.json"] {
		t.Fatalf("file problems %+v", fileProblems)
	}
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{
		`entries/types.json: field "priority" of type "task" uses enumeration "absent", which is not defined`,
		`entries/types.json: field "flow" of type "task" uses workflow "gone", which is not defined`,
		`entries/ghost-fields.json: fields for type "ghost", which is not defined here`,
		`type "related" is defined for several kinds (entries, links)`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in\n%s", want, all)
		}
	}
	// Reported where introduced, not again for the subfolder that inherits
	// them. The subfolder's own type gets the broken universal fields too,
	// which is a problem of its own.
	for _, m := range msgs {
		if strings.HasPrefix(m, "sub/") && !strings.Contains(m, `of type "sub"`) {
			t.Fatalf("inherited problems repeated in a subfolder:\n%s", all)
		}
	}
	if !strings.Contains(all, `sub/.corestone/config/entries/types.json: field "priority" of type "sub" uses enumeration "absent"`) {
		t.Errorf("the subfolder's type inherits the broken universal field:\n%s", all)
	}
}

func TestIcons(t *testing.T) {
	for rel, want := range map[string]ConfigName{
		"icons/testcase.svg":   {"", RoleIcon, "testcase"},
		"icons/doc_spec-2.svg": {"", RoleIcon, "doc_spec-2"},
	} {
		if got, ok := ClassifyConfig(rel); !ok || got != want {
			t.Errorf("%s: %+v %v", rel, got, ok)
		}
	}
	for _, rel := range []string{"icons/.svg", "icons/a b.svg", "icons/x.png", "icons/sub/x.svg", "entries/icons/x.svg", "icons/x.svg.svg"} {
		if n, ok := ClassifyConfig(rel); ok {
			t.Errorf("%s classified as %+v", rel, n)
		}
	}

	good := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><defs><path id="p" d="M0 0h4"/></defs><use href="#p"/><circle cx="8" cy="8" r="6"/></svg>`
	if err := ParseIcon([]byte(good)); err != nil {
		t.Fatalf("valid icon refused: %v", err)
	}
	for name, bad := range map[string]string{
		"empty":     ``,
		"not xml":   `<svg><circle></svg>`,
		"not svg":   `<html><body/></html>`,
		"script":    `<svg><script>alert(1)</script></svg>`,
		"handler":   `<svg><circle onload="alert(1)"/></svg>`,
		"html":      `<svg><foreignObject><div/></foreignObject></svg>`,
		"external":  `<svg><image href="https://example.com/x.png"/></svg>`,
		"xlink":     `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="other.svg#a"/></svg>`,
		"doctype":   `<!DOCTYPE svg [<!ENTITY x "y">]><svg/>`,
		"too large": `<svg>` + strings.Repeat(" ", MaxIconSize) + `</svg>`,
	} {
		if err := ParseIcon([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	// Icons are inherited, nearest folder first, also across "inheritance": "off".
	idx, problems := NewConfigIndex(files(map[string]string{
		"|icons/testcase.svg":         good,
		"|icons/task.svg":             good,
		"|entries/types.json":         `{"types":[{"id":"task","presentation":{"icon":"task"}},{"id":"testcase","presentation":{"icon":"missing"}}]}`,
		"lab|icons/task.svg":          good,
		"lab/deep|entries/types.json": `{"inheritance":"off","types":[{"id":"probe","presentation":{"icon":"testcase"}}]}`,
	}))
	if len(problems) != 0 {
		t.Fatalf("file problems %+v", problems)
	}
	for _, c := range []struct{ name, folder, scope string }{
		{"testcase", "lab/deep", ""}, {"task", "lab/deep/x", "lab"}, {"task", "other", ""},
	} {
		if scope, ok := idx.IconScope(c.name, c.folder); !ok || scope != c.scope {
			t.Errorf("icon %s at %s: %q %v, want %q", c.name, c.folder, scope, ok, c.scope)
		}
	}
	if _, ok := idx.IconScope("nope", "lab"); ok {
		t.Error("undefined icon resolved")
	}
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Path+": "+p.Message)
	}
	if want := `.corestone/config/entries/types.json: type "testcase" uses icon "missing", which is not defined`; len(msgs) != 1 || msgs[0] != want {
		t.Errorf("problems %q, want %q", msgs, want)
	}

	if _, err := ParseTypesFile([]byte(`{"types":[{"id":"t","presentation":{"icon":"../x"}}]}`), KindEntry); err == nil {
		t.Error("invalid icon name accepted")
	}
	if _, err := ParseTypesFile([]byte(`{"types":[{"id":"t","presentation":{"icon":3}}]}`), KindEntry); err == nil {
		t.Error("non-string icon accepted")
	}
}

// entryTypes: the entry types a document type makes; checked as a document
// type's setting, composed like the other settings, and warned about when
// it names something that is not an entry type.
func TestDocumentEntryTypes(t *testing.T) {
	idx, _ := NewConfigIndex(files(map[string]string{
		"|entries/types.json":      `{"types":[{"id":"req"},{"id":"tc"}]}`,
		"|links/types.json":        `{"types":[{"id":"verifies"}]}`,
		"|documents/types.json":    `{"types":[{"id":"spec","entryTypes":["req","tc"]},{"id":"bad","entryTypes":["verifies","nothing"]}]}`,
		"sub|documents/types.json": `{"types":[{"id":"spec","entryTypes":["tc"]}]}`,
	}))
	if got := idx.Effective("spec", "").EntryTypes; strings.Join(got, ",") != "req,tc" {
		t.Fatalf("root spec: %v", got)
	}
	if got := idx.Effective("spec", "sub").EntryTypes; strings.Join(got, ",") != "tc" {
		t.Fatalf("sub spec (nearer wins): %v", got)
	}
	var msgs []string
	for _, p := range idx.Problems() {
		msgs = append(msgs, p.Message)
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{`document type "bad" makes entry type "verifies", which is not an entry type here`,
		`document type "bad" makes entry type "nothing", which is not an entry type here`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in\n%s", want, all)
		}
	}
	if strings.Contains(all, `"spec"`) {
		t.Errorf("a valid setting reported:\n%s", all)
	}
	for _, bad := range []string{`{"type":"x","kind":"entry","entryTypes":["req"]}`, `{"type":"x","kind":"document","entryTypes":["no spaces"]}`} {
		if _, err := ParseSchema([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestFormatIcon(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"one line", `<svg xmlns="http://www.w3.org/2000/svg" width="16" viewBox="0 0 16 16"><g fill="red"><circle cx="8" cy="8" r="6"/><path d="M1 2L3 4"></path></g></svg>`,
			"<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"16\" viewBox=\"0 0 16 16\">\n  <g fill=\"red\">\n    <circle cx=\"8\" cy=\"8\" r=\"6\"/>\n    <path d=\"M1 2L3 4\"/>\n  </g>\n</svg>\n"},
		{"another layout", "<?xml version=\"1.0\"?>\n<!-- a dot -->\n<svg\n\txmlns='http://www.w3.org/2000/svg'\n\txmlns:xlink=\"http://www.w3.org/1999/xlink\">\n\n   <use xlink:href=\"#a\" />\n</svg>",
			"<?xml version=\"1.0\"?>\n<!-- a dot -->\n<svg xmlns=\"http://www.w3.org/2000/svg\" xmlns:xlink=\"http://www.w3.org/1999/xlink\">\n  <use xlink:href=\"#a\"/>\n</svg>\n"},
		// text is kept exactly, with the elements inside it
		{"text", `<svg xmlns="http://www.w3.org/2000/svg"><title>A &amp; B</title><text x="1">a <tspan>b</tspan>  c</text></svg>`,
			"<svg xmlns=\"http://www.w3.org/2000/svg\">\n  <title>A &amp; B</title>\n  <text x=\"1\">a <tspan>b</tspan>  c</text>\n</svg>\n"},
		{"escapes", `<svg xmlns="http://www.w3.org/2000/svg"><g id="a&amp;b&lt;&quot;c&#10;d"/></svg>`,
			"<svg xmlns=\"http://www.w3.org/2000/svg\">\n  <g id=\"a&amp;b&lt;&quot;c&#10;d\"/>\n</svg>\n"},
	} {
		if err := ParseIcon([]byte(c.in)); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := FormatIcon([]byte(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %v\n got %q\nwant %q", c.name, err, got, c.want)
			continue
		}
		// formatted stays as it is, and is still a valid icon
		again, err := FormatIcon(got)
		if err != nil || string(again) != c.want || ParseIcon(got) != nil {
			t.Errorf("%s: not stable: %q %v", c.name, again, err)
		}
	}
}
