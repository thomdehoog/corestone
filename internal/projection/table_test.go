package projection

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/thomdehoog/corestone/internal/gitx"
	"github.com/thomdehoog/corestone/internal/model"
)

func TestTableQueryOrder(t *testing.T) {
	p, repo := testDB(t)
	ctx := context.Background()
	e1, e2, e3, e4, e5, e6 := model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID()
	l1, l2, c1, c2, c3 := model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID()
	name := map[string]string{e1: "e1", e2: "e2", e3: "e3", e4: "e4", e5: "e5", e6: "e6", l1: "l1", l2: "l2", c1: "c1", c2: "c2", c3: "c3"}
	entry := func(dir, guid, typ, title, hid, extra string) gitx.Op {
		return gitx.Op{Path: dir + "/" + guid + "/.corestone.json", Content: entryJSON(guid, typ, title, hid, extra)}
	}
	commit(t, repo, "config",
		gitx.Op{Path: ".corestone/config/entries/types.json", Content: []byte(`{"types":[
			{"id":"req","displayName":"Requirement","fields":["prio","tags","n","stage"]},
			{"id":"zz","displayName":"Alpha"}]}`)},
		gitx.Op{Path: ".corestone/config/entries/fields.json", Content: []byte(`{"fields":[
			{"id":"prio","type":"enum","options":[{"value":"low"},{"value":"medium"},{"value":"high"}]},
			{"id":"tags","type":"enum","multiple":true,"options":[{"value":"a"},{"value":"b"},{"value":"c"}]},
			{"id":"n","type":"integer"},
			{"id":"stage","type":"workflow","workflow":"dev"}]}`)},
		gitx.Op{Path: ".corestone/config/entries/workflows/dev-workflow.json", Content: []byte(`{"states":["open","review","done"],"transitions":[{"id":"submit","from":"open","to":"review"}]}`)},
		gitx.Op{Path: ".corestone/config/links/types.json", Content: []byte(`{"types":[{"id":"refines","displayName":"Refines"}]}`)},
		gitx.Op{Path: ".corestone/config/comments/types.json", Content: []byte(`{"types":[{"id":"comment"}]}`)})
	commit(t, repo, "entries",
		entry("specs", e1, "req", "item 10", "REQ-10", `"fields":{"prio":"high","n":10,"tags":["a"],"stage":{"state":"done","transition":"approve","previous":"review"}}`),
		entry("specs", e2, "req", "Item 2", "REQ-2", `"fields":{"prio":"low","n":2,"tags":["c","a"],"stage":{"state":"open"}}`),
		entry("specs", e3, "req", "", "TASKDOC", `"fields":{"prio":"weird","n":30,"stage":{"state":"review","transition":"submit","previous":"open"}}`),
		entry("specs", e4, "req", "zeta", "", ""),
		entry("specs", e5, "req", "beta", "REQ-9", `"fields":{"prio":"","stage":{"state":"bogus"}}`),
		entry("other", e6, "zz", "other", "", ""))
	commit(t, repo, "links and comments",
		gitx.Op{Path: "specs/.corestone/links/" + l1 + ".json", Content: []byte(fmt.Sprintf(`{"guid":%q,"kind":"link","type":"refines","source":%q,"target":%q}`, l1, e2, e1))},
		gitx.Op{Path: "specs/.corestone/links/" + l2 + ".json", Content: []byte(fmt.Sprintf(`{"guid":%q,"kind":"link","type":"refines","source":%q,"target":%q}`, l2, e1, e2))},
		gitx.Op{Path: "specs/.corestone/comments/" + c1 + ".json", Content: []byte(fmt.Sprintf(`{"guid":%q,"kind":"comment","type":"comment","subject":%q,"text":"x","author":"a"}`, c1, l1))},
		gitx.Op{Path: "specs/.corestone/comments/" + c2 + ".json", Content: []byte(fmt.Sprintf(`{"guid":%q,"kind":"comment","type":"comment","subject":%q,"text":"y","author":"b"}`, c2, e3))},
		gitx.Op{Path: "specs/.corestone/comments/" + c3 + ".json", Content: []byte(fmt.Sprintf(`{"guid":%q,"kind":"comment","type":"comment","subject":%q,"parent":%q,"text":"z","author":"c"}`, c3, l1, c1))})
	if err := p.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	entries := Query{Kinds: []model.Kind{model.KindEntry}, Folder: "specs", Subtree: true}
	check := func(label string, q Query, levels []string, want string) {
		t.Helper()
		res, err := p.QueryIDs(ctx, q, levels, 0)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		var got []string
		for _, id := range res.IDs {
			got = append(got, name[id])
		}
		if strings.Join(got, " ") != want || res.Total != len(got) || res.Truncated {
			t.Errorf("%s: got %v (total %d, truncated %v), want %s", label, got, res.Total, res.Truncated, want)
		}
	}
	// field values carry a number where they are one, and a word index (for the query language)
	var numbers, words, textAsNumber int
	if err := p.sql.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM artifact_fields WHERE field = 'n' AND num > 5),
		(SELECT count(*) FROM artifact_field_text WHERE field = 'prio' AND tsv @@ plainto_tsquery('simple', 'HIGH')),
		(SELECT count(*) FROM artifact_fields WHERE field = 'prio' AND num IS NOT NULL)`).Scan(&numbers, &words, &textAsNumber); err != nil {
		t.Fatal(err)
	}
	if numbers != 2 || words != 1 || textAsNumber != 0 { // n: 10, 2, 30; prio: one "high"
		t.Fatalf("typed field values: %d numbers above 5, %d with the word, %d texts as numbers", numbers, words, textAsNumber)
	}
	asc := func(col string) string { return col }
	desc := func(col string) string { return "~" + col }
	hid := asc("$hid")

	check("hid natural", entries, []string{hid}, "e2 e5 e1 e3 e4")
	check("hid desc keeps missing last", entries, []string{desc("$hid")}, "e3 e1 e5 e2 e4")
	check("title natural", entries, []string{asc("$title")}, "e5 e3 e2 e1 e4")
	check("enum rank, unlisted then empty", entries, []string{asc("prio"), hid}, "e2 e1 e3 e5 e4")
	check("enum rank desc", entries, []string{desc("prio"), hid}, "e1 e2 e3 e5 e4")
	check("multi-valued enum by highest", entries, []string{asc("tags"), hid}, "e1 e2 e5 e3 e4")
	check("numbers", entries, []string{asc("n"), hid}, "e2 e1 e3 e5 e4")
	check("numbers desc", entries, []string{desc("n"), hid}, "e3 e1 e2 e5 e4")
	check("workflow field by its states' order", entries, []string{asc("stage"), hid}, "e2 e3 e1 e5 e4")
	check("workflow field desc", entries, []string{desc("stage"), hid}, "e1 e3 e2 e5 e4")
	check("workflow states", entries, []string{asc("$state"), hid}, "e2 e3 e1 e5 e4")
	check("workflow states desc", entries, []string{desc("$state"), hid}, "e1 e3 e2 e5 e4")
	check("type display name", Query{Kinds: []model.Kind{model.KindEntry}, Subtree: true}, []string{asc("$type"), hid}, "e6 e2 e5 e1 e3 e4")
	check("link endpoints", Query{Kinds: []model.Kind{model.KindLink}, Subtree: true}, []string{asc("$source")}, "l1 l2")
	check("link endpoints desc", Query{Kinds: []model.Kind{model.KindLink}, Subtree: true}, []string{desc("$target")}, "l1 l2")
	comments := Query{Kinds: []model.Kind{model.KindComment}, Subtree: true}
	check("comment subject label", comments, []string{asc("$subject"), asc("$author")}, "c1 c3 c2")
	check("comment parent, replies first", comments, []string{asc("$parent"), asc("$author")}, "c3 c1 c2")
	check("comment author", comments, []string{desc("$author")}, "c3 c2 c1")
	check("kind", Query{Folder: "specs", Subtree: true, Kinds: []model.Kind{model.KindComment, model.KindLink}}, []string{desc("$kind"), asc("$source"), asc("$author")}, "l1 l2 c1 c2 c3")
	check("links counted", entries, []string{desc("$link_count"), hid}, "e2 e1 e5 e3 e4")
	check("comments counted", entries, []string{desc("$comment_count"), hid}, "e3 e2 e5 e1 e4")
	check("comments of links counted", Query{Kinds: []model.Kind{model.KindLink}, Subtree: true}, []string{desc("$comment_count")}, "l1 l2")
	check("replies counted, unanswered first", comments, []string{asc("$reply_count"), asc("$author")}, "c2 c3 c1")
	// parent: the comment a reply answers; ~parent reads it the other way round
	for q, want := range map[string]string{
		"kind:comment AND parent:NULL": "c1 c2", "NOT parent:NULL": "c3", "parent:" + c1: "c3", "parent:" + strings.ToUpper(c1): "c3",
		"~parent:" + c3: "c1", "kind:comment AND ~parent:NULL": "c2 c3", "NOT ~parent:NULL": "c1", "parent:" + c2: "",
	} {
		check(q, Query{Lang: q, Subtree: true}, []string{asc("$author")}, want)
	}

	res, err := p.QueryIDs(ctx, entries, []string{hid}, 2)
	if err != nil || res.Total != 5 || len(res.IDs) != 2 || !res.Truncated {
		t.Fatalf("limit: %+v, %v", res, err)
	}
	for _, bad := range [][]string{{"$nope"}, {""}, {"~"}, {"~~$hid"}, {hid, hid, hid, hid}} {
		if _, err := p.QueryIDs(ctx, entries, bad, 0); err == nil || !strings.Contains(err.Error(), "validation") {
			t.Errorf("sort %+v: err = %v, want validation error", bad, err)
		}
	}

	rows, err := p.Details(ctx, []string{e3, "missing", model.NewGUID(), e1, e3})
	if err != nil || len(rows) != 2 || rows[0].GUID != e3 || rows[1].GUID != e1 {
		t.Fatalf("details: %+v, %v", rows, err)
	}
}

// Each row ranks by the definitions effective at its own folder.
func TestTableQueryScopedRanks(t *testing.T) {
	p, repo := testDB(t)
	ctx := context.Background()
	r1, r2, s1, s2 := model.NewGUID(), model.NewGUID(), model.NewGUID(), model.NewGUID()
	name := map[string]string{r1: "r1", r2: "r2", s1: "s1", s2: "s2"}
	entry := func(dir, guid, prio string) gitx.Op {
		return gitx.Op{Path: dir + "/" + guid + "/.corestone.json", Content: entryJSON(guid, "req", guid, "", `"fields":{"prio":"`+prio+`"}`)}
	}
	commit(t, repo, "config",
		gitx.Op{Path: ".corestone/config/entries/types.json", Content: []byte(`{"types":[{"id":"req","fields":["prio"]}]}`)},
		gitx.Op{Path: ".corestone/config/entries/fields.json", Content: []byte(`{"fields":[{"id":"prio","type":"enum","options":[{"value":"low"},{"value":"high"}]}]}`)},
		gitx.Op{Path: "scoped/.corestone/config/entries/types.json", Content: []byte(`{"types":[{"id":"req","fields":["prio"]}]}`)},
		gitx.Op{Path: "scoped/.corestone/config/entries/fields.json", Content: []byte(`{"fields":[{"id":"prio","type":"enum","options":[{"value":"high"},{"value":"low"}]}]}`)})
	commit(t, repo, "entries", entry("root", r1, "high"), entry("root", r2, "low"), entry("scoped", s1, "low"), entry("scoped", s2, "high"))
	if err := p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		folder, want string
	}{{"root", "r2 r1"}, {"scoped", "s2 s1"}} {
		res, err := p.QueryIDs(ctx, Query{Kinds: []model.Kind{model.KindEntry}, Folder: c.folder, Subtree: true}, []string{"prio"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, id := range res.IDs {
			got = append(got, name[id])
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %v, want %s", c.folder, got, c.want)
		}
	}
}
