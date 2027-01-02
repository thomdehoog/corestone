package model

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/thomdehoog/corestone/internal/ojson"
)

// Every schema is generated without a gap (a key without a description
// panics), its example is a file the server accepts, and the copies
// published in docs/schemas are the generated ones. After a change to the
// configuration format: UPDATE_SCHEMAS=1 go test ./internal/model -run TestConfigSchemas
func TestConfigSchemas(t *testing.T) {
	for _, ft := range FieldTypes {
		if FieldTypeDocs[ft] == "" {
			t.Errorf("field type %q is not described", ft)
		}
	}
	paths := map[string]string{"types": "%s/types.json", "fields": "%s/fields.json", "enum": "%s/enums/x-enum.json", "workflow": "%s/workflows/x-workflow.json"}
	for _, k := range ConfigKinds {
		for role, pattern := range paths {
			rel := strings.Replace(pattern, "%s", k.Dir, 1)
			n, ok := ClassifyConfig(rel)
			if !ok {
				t.Fatalf("%s is no configuration file", rel)
			}
			s, ok := ConfigSchema(n)
			if !ok {
				t.Fatalf("%s has no schema", rel)
			}
			examples := s.Array("examples")
			if len(examples) != 1 {
				t.Fatalf("%s: examples %v", rel, examples)
			}
			if _, _, err := ParseConfigFile(rel, ojson.MustEncode(examples[0], ojson.DefaultStyle)); err != nil {
				t.Errorf("%s (%s): the server refuses the schema's example: %v", rel, role, err)
			}
		}
	}
	if n, _ := ClassifyConfig("icons/x.svg"); n.Role != RoleIcon {
		t.Fatal("icons changed")
	} else if _, ok := ConfigSchema(n); ok {
		t.Error("an icon has a schema")
	}

	// what depends on the kind
	props := func(kind Kind) []string {
		s, _ := ConfigSchema(ConfigName{Kind: kind, Role: RoleTypes})
		alts := s.Object("properties").Object("types").Object("items").Array("anyOf")
		return alts[0].(*ojson.Object).Object("properties").Keys()
	}
	if got := strings.Join(props(KindLink), ","); got != "id,displayName,description,sourceTypes,targetTypes,cardinality,reverseName,presentation" {
		t.Errorf("keys of a link type: %s", got)
	}
	if got := strings.Join(props(KindEntry), ","); got != "id,displayName,description,hid,defaultFolder,presentation" {
		t.Errorf("keys of an entry type: %s", got)
	}
	if got := strings.Join(props(KindDocument), ","); !strings.Contains(got, "entryTypes") {
		t.Errorf("keys of a document type: %s", got)
	}
	// a fields file describes the field types
	fs, _ := ConfigSchema(ConfigName{Kind: KindEntry, Role: RoleFields})
	field := fs.Object("properties").Object("fields").Object("items").Array("anyOf")[0].(*ojson.Object)
	typ := field.Object("properties").Object("type")
	if len(typ.Array("enum")) != len(FieldTypes) || len(typ.Array("enumDescriptions")) != len(FieldTypes) || field.Array("required")[1] != "type" {
		t.Errorf("field type: %v, required %v", typ.Array("enum"), field.Array("required"))
	}

	// the published copies
	dir := filepath.Join("..", "..", "docs", "schemas")
	files := ConfigSchemaFiles()
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) != 7 {
		t.Fatalf("schema files %v", names)
	}
	for _, name := range names {
		want := ojson.MustEncode(files[name], ojson.DefaultStyle)
		if !json.Valid(want) {
			t.Fatalf("%s is not JSON", name)
		}
		path := filepath.Join(dir, name)
		if os.Getenv("UPDATE_SCHEMAS") != "" {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is not the generated schema (%v); run: UPDATE_SCHEMAS=1 go test ./internal/model -run TestConfigSchemas", path, err)
		}
	}
}
