package model

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/thomdehoog/corestone/internal/ojson"
)

// JSON Schemas of the configuration files, generated from the definitions
// the server parses them with: the keys are the json tags of the structs,
// and their descriptions, required marks and kind limits the doc, required
// and only tags next to them. A key added to a struct is therefore in the
// schema, and the tests refuse one without a description. Rules between
// files (a named enumeration exists, an icon is defined) are no part of a
// schema; the server reports those when a file is saved or previewed.

// FieldTypeDocs says what each field type holds.
var FieldTypeDocs = map[FieldType]string{
	FieldText:       "One line of text.",
	FieldMultiline:  "Plain text over several lines.",
	FieldRichText:   "Formatted text: headings, lists, tables, images, diagrams, formulas.",
	FieldBoolean:    "Yes or no.",
	FieldInteger:    "A whole number.",
	FieldFloat:      "A number with decimals.",
	FieldCurrency:   "An amount of money; \"currency\" gives the ISO code.",
	FieldDate:       "A day.",
	FieldTime:       "A time of day.",
	FieldDateTime:   "A day and time.",
	FieldEnum:       "One of a set of values, from \"options\", \"enum\" or \"source\".",
	FieldHyperlink:  "A web address.",
	FieldReference:  "One other artifact.",
	FieldReferences: "Several other artifacts.",
	FieldAttachment: "A file.",
	FieldJSON:       "Any JSON value, stored as it is.",
	FieldWorkflow:   "The state of a workflow; \"workflow\" names it.",
	FieldHID:        "A readable id, such as REQ-12.",
}

type jobj = *ojson.Object

func obj(kv ...any) jobj {
	o := ojson.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func strs(v ...string) []any {
	out := make([]any, len(v))
	for i, s := range v {
		out[i] = s
	}
	return out
}

const idRule = "1 to 64 letters, digits, \"_\", \"-\" and \".\"; not starting with \".\"."

// presentationSchema describes the "presentation" object of a type, an
// option or a state. Unknown keys are kept and passed on to clients.
func presentationSchema(description string, forType bool) jobj {
	props := obj(
		"icon", obj("type", "string", "pattern", "^[A-Za-z0-9_-]{1,255}$",
			"description", "The name of an icon: the file icons/<name>.svg of this folder or a folder above. Not a file name or address."),
		"color", obj("type", "string", "minLength", ojson.Number("1"), "description", "The foreground colour, as a CSS colour: \"#d6455d\", \"rebeccapurple\", \"rgb(10 20 30)\"."),
		"backgroundColor", obj("type", "string", "minLength", ojson.Number("1"),
			"description", "The colour behind the icon, as a CSS colour. Without an icon, a square of this colour is shown."),
	)
	if forType {
		props.Set("columns", obj("type", "array", "items", obj("type", "string"),
			"description", "The field ids shown as columns when artifacts of the type are listed."))
	}
	return obj("type", "object", "description", description, "properties", props)
}

var (
	typeOfString = reflect.TypeOf("")
	typeOfAnyMap = reflect.TypeOf(map[string]any{})
)

// structSchema builds the schema of a struct from its tags. kind limits
// the keys to those of that kind ("" = all); skip leaves keys out.
func structSchema(t reflect.Type, kind Kind, skip ...string) jobj {
	props := ojson.NewObject()
	var required []any
next:
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if key == "" || key == "-" {
			continue
		}
		for _, s := range skip {
			if s == key {
				continue next
			}
		}
		if only := f.Tag.Get("only"); only != "" && kind != "" && !strings.Contains(","+only+",", ","+string(kind)+",") {
			continue
		}
		doc := f.Tag.Get("doc")
		if doc == "" {
			// Caught by the tests: every key of a configuration file is described.
			panic(fmt.Sprintf("model: %s.%s (%q) has no doc tag", t.Name(), f.Name, key))
		}
		props.Set(key, valueSchema(f.Type, key, doc, t))
		if f.Tag.Get("required") == "true" {
			required = append(required, key)
		}
	}
	o := obj("type", "object", "properties", props)
	if len(required) > 0 {
		o.Set("required", required)
	}
	return o
}

func valueSchema(t reflect.Type, key, doc string, owner reflect.Type) jobj {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var o jobj
	switch {
	case key == "presentation" && t == typeOfAnyMap:
		return presentationSchema(doc, owner == reflect.TypeOf(Schema{}))
	case t == reflect.TypeOf(FieldType("")):
		var names, docs []any
		for _, ft := range FieldTypes {
			names, docs = append(names, string(ft)), append(docs, FieldTypeDocs[ft])
		}
		o = obj("type", "string", "enum", names, "enumDescriptions", docs)
	case t == reflect.TypeOf(Cardinality("")):
		o = obj("type", "string", "enum", strs(string(OneToOne), string(OneToMany), string(ManyToOne), string(ManyToMany)))
	case t == reflect.TypeOf(Kind("")):
		o = obj("type", "string", "enum", strs(string(KindEntry), string(KindDocument)))
	case key == "from" && owner == reflect.TypeOf(Transition{}):
		o = obj("anyOf", []any{obj("type", "string"), obj("type", "array", "items", obj("type", "string"), "minItems", ojson.Number("1"))})
	case t.Kind() == reflect.String:
		o = obj("type", "string")
	case t.Kind() == reflect.Bool:
		o = obj("type", "boolean")
	case t.Kind() == reflect.Int:
		o = obj("type", "integer", "minimum", ojson.Number("0"))
	case t.Kind() == reflect.Slice && t.Elem() == typeOfString:
		o = obj("type", "array", "items", obj("type", "string"))
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Struct:
		o = obj("type", "array", "items", structSchema(t.Elem(), ""))
	case t.Kind() == reflect.Struct:
		o = structSchema(t, "")
	case t.Kind() == reflect.Interface:
		o = obj() // any value
	default:
		panic(fmt.Sprintf("model: no schema for %s (%q)", t, key))
	}
	// the description first, as a reader expects it
	out := obj("description", doc)
	for _, k := range o.Keys() {
		v, _ := o.Get(k)
		out.Set(k, v)
	}
	return out
}

// removalSchema describes the entry that removes an inherited entry.
func removalSchema(what string) jobj {
	return obj(
		"title", "Remove an inherited "+what,
		"description", "Removes the "+what+" of this id that the folders above define, for this folder and below. Takes no other key.",
		"type", "object",
		"properties", obj(
			"id", obj("type", "string", "description", "The id of the "+what+" to remove."),
			"type", obj("const", nil, "description", "null marks the removal."),
		),
		"required", strs("id", "type"),
		"additionalProperties", false,
	)
}

// ConfigSchemaFiles lists the schemas by the file names they are published
// under (docs/schemas): one per kind for the types, since the keys of a type
// depend on its kind, and one each for fields, enumerations and workflows,
// which are the same for every kind.
func ConfigSchemaFiles() map[string]*ojson.Object {
	out := map[string]*ojson.Object{}
	for _, k := range ConfigKinds {
		out[k.Dir+"-types.schema.json"], _ = ConfigSchema(ConfigName{Kind: k.Kind, Role: RoleTypes})
	}
	for file, role := range map[string]ConfigRole{"fields": RoleFields, "enum": RoleEnum, "workflow": RoleWorkflow} {
		s, _ := ConfigSchema(ConfigName{Kind: KindEntry, Role: role})
		// the same for every kind: say so instead of naming entries
		s.Set("title", strings.Replace(s.String("title"), "entries/", "<kind>/", 1))
		out[file+".schema.json"] = s
	}
	return out
}

// ConfigSchema returns the JSON Schema of the configuration file of a name
// (as ClassifyConfig reads it from a path), with an example. Icons are SVG
// and have none.
func ConfigSchema(n ConfigName) (*ojson.Object, bool) {
	var dir string
	for _, k := range ConfigKinds {
		if k.Kind == n.Kind {
			dir = k.Dir
		}
	}
	if dir == "" {
		return nil, false
	}
	folders := n.Kind == KindEntry || n.Kind == KindDocument
	var s jobj
	var file, example string
	switch n.Role {
	case RoleTypes:
		file = dir + "/types.json"
		entry := structSchema(reflect.TypeOf(Schema{}), n.Kind, append([]string{"fields", "sources"}, typeKeysReserved...)...)
		// a type entry names itself by "id"; unknown keys are kept and passed on to clients
		props := obj("id", obj("description", "The type's id, stored in every artifact of the type. "+idRule, "type", "string"))
		old, _ := entry.Get("properties")
		for _, k := range old.(jobj).Keys() {
			v, _ := old.(jobj).Get(k)
			props.Set(k, v)
		}
		entry = obj("title", "A type",
			"description", "Defines a type, or replaces the type of this id from the folders above as a whole: nothing of the inherited entry is kept.",
			"type", "object", "properties", props, "required", strs("id"))
		top := obj("inheritance", obj("description", "\"off\": nothing the folders above define for "+dir+" applies here and below — types, fields, enumerations and workflows. Default: \"on\".",
			"type", "string", "enum", strs("on", "off")))
		if folders {
			top.Set("defaultFolder", obj("description", "Where new "+dir+" are saved unless the type says otherwise or the user picks a folder: relative to the project (\"docs\"), or from the repository root with a leading \"/\".", "type", "string"))
		}
		top.Set("types", obj("description", "The types of "+dir+" this folder defines, in the order they are offered.",
			"type", "array", "items", obj("anyOf", []any{entry, removalSchema("type")})))
		s = obj("type", "object", "properties", top)
		switch n.Kind {
		case KindLink:
			example = `{"types":[{"id":"verifies","displayName":"verifies","reverseName":"verified by","sourceTypes":["testcase"],"targetTypes":["requirement"],"cardinality":"many-to-many"}]}`
		case KindComment:
			example = `{"types":[{"id":"comment","displayName":"Comment","presentation":{"icon":"note"}}]}`
		case KindDocument:
			example = `{"types":[{"id":"spec","displayName":"Specification","hid":{"prefix":"SPEC"},"presentation":{"icon":"doc-spec"}}]}`
		default:
			example = `{"types":[{"id":"requirement","displayName":"Requirement","description":"A single verifiable statement of need","hid":{"prefix":"REQ","digits":3},"presentation":{"icon":"requirement","columns":["priority","status"]}},{"id":"obsolete-type","type":null}]}`
		}
	case RoleFields:
		what := "every type of the kind in this folder and below"
		file = dir + "/fields.json"
		if n.Name != "" {
			what, file = "the type \""+n.Name+"\" only, after the fields of fields.json", dir+"/<type>-fields.json"
		}
		field := obj("title", "A field")
		def := structSchema(reflect.TypeOf(Field{}), "")
		for _, k := range def.Keys() {
			v, _ := def.Get(k)
			field.Set(k, v)
		}
		s = obj("type", "object", "properties", obj("fields", obj(
			"description", "The fields of "+what+", in the order they are shown. A field of an id the folders above define replaces that one as a whole.",
			"type", "array", "items", obj("anyOf", []any{field, removalSchema("field")}))),
			"required", strs("fields"))
		example = `{"fields":[{"id":"summary","name":"Summary","type":"text","required":true},{"id":"priority","name":"Priority","type":"enum","enum":"priority"},{"id":"status","name":"Status","type":"workflow","workflow":"task"},{"id":"owner","name":"Owner","type":"enum","options":[{"value":"team-a","label":"Team A"},{"value":"team-b","label":"Team B"}]},{"id":"obsolete-field","type":null}]}`
	case RoleEnum:
		file = dir + "/enums/<id>-enum.json"
		s = structSchema(reflect.TypeOf(Enum{}), "")
		example = `{"name":"Priority","options":[{"value":"low","presentation":{"icon":"status-green"}},{"value":"medium"},{"value":"high","label":"High!","presentation":{"color":"#d6455d"}}]}`
	case RoleWorkflow:
		file = dir + "/workflows/<id>-workflow.json"
		s = structSchema(reflect.TypeOf(Workflow{}), "", "scope")
		// a state may be written as just its id
		props, _ := s.Get("properties")
		states, _ := props.(jobj).Get("states")
		item, _ := states.(jobj).Get("items")
		states.(jobj).Set("items", obj("anyOf", []any{obj("type", "string", "description", "Just the state's id."), item}))
		states.(jobj).Set("minItems", ojson.Number("1"))
		example = `{"name":"Task","initial":"open","states":[{"id":"open","name":"Open"},{"id":"review","name":"In review","presentation":{"color":"#b7791f"}},{"id":"done","name":"Done","final":true}],"transitions":[{"id":"submit","name":"Submit for review","from":"open","to":"review"},{"id":"approve","name":"Approve","from":"review","to":"done"},{"id":"reopen","name":"Reopen","from":["review","done"],"to":"open"}]}`
	default:
		return nil, false
	}
	out := obj(
		"$schema", "https://json-schema.org/draft/2020-12/schema",
		"title", file,
	)
	ex, err := ojson.ParseBody([]byte(example))
	if err != nil {
		panic(err)
	}
	for _, k := range s.Keys() {
		v, _ := s.Get(k)
		out.Set(k, v)
	}
	out.Set("examples", []any{ex})
	return out, true
}
