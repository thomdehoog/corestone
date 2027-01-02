package model

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Repository configuration (docs/CONFIGURATION.md). Every folder may hold
// <folder>/.corestone/config/ with one directory per artifact kind:
//
//	<kind>/types.json                          types of the kind, inheritance switch
//	<kind>/fields.json                         shared fields
//	<kind>/<type_id>-fields.json               fields of one type
//	<kind>/enums/[<type_id>-]<id>-enum.json    enumerations
//	<kind>/workflows/[<type_id>-]<id>-workflow.json
//	icons/<name>.svg                           icons, shared by all kinds
//
// File names are constructed from identifiers and never split: a lookup of
// enumeration "priority" for type "task" tries "task-priority" before
// "priority". Enumeration and workflow files may state "id" and "type" to
// disambiguate; when present they must match the lookup.

// ConfigDir is the configuration directory below a folder.
const ConfigDir = MetadataDir + "/config"

// ConfigKinds lists the kind directories in resolution order.
var ConfigKinds = []struct {
	Dir  string
	Kind Kind
}{{"entries", KindEntry}, {"documents", KindDocument}, {"links", KindLink}, {"comments", KindComment}}

// ConfigRole says what a configuration file defines.
type ConfigRole string

const (
	RoleTypes    ConfigRole = "types"
	RoleFields   ConfigRole = "fields"
	RoleEnum     ConfigRole = "enum"
	RoleWorkflow ConfigRole = "workflow"
	RoleIcon     ConfigRole = "icon"
)

// ConfigName is what a configuration file's path says about it.
type ConfigName struct {
	Kind Kind
	Role ConfigRole
	// Name is the type id of a fields file ("" = shared), the file name of
	// an enumeration or workflow without its suffix, or an icon's name.
	Name string
}

// ConfigPath is the repository path of a file below scope's config directory.
func ConfigPath(scope, rel string) string {
	return path.Join(scope, ConfigDir, rel)
}

// ClassifyConfig interprets a path relative to a config directory, such as
// "entries/enums/task-priority-enum.json" or "icons/testcase.svg".
func ClassifyConfig(rel string) (ConfigName, bool) {
	parts := strings.Split(rel, "/")
	if len(parts) == 2 && parts[0] == "icons" {
		name := strings.TrimSuffix(parts[1], ".svg")
		if name != parts[1] && ValidIconName(name) {
			return ConfigName{Role: RoleIcon, Name: name}, true
		}
		return ConfigName{}, false
	}
	var kind Kind
	for _, k := range ConfigKinds {
		if k.Dir == parts[0] {
			kind = k.Kind
		}
	}
	if kind == "" {
		return ConfigName{}, false
	}
	stem := func(file, suffix string) (string, bool) {
		if !strings.HasSuffix(file, suffix) || len(file) == len(suffix) {
			return "", false
		}
		return strings.TrimSuffix(file, suffix), true
	}
	switch {
	case len(parts) == 2 && parts[1] == "types.json":
		return ConfigName{kind, RoleTypes, ""}, true
	case len(parts) == 2 && parts[1] == "fields.json":
		return ConfigName{kind, RoleFields, ""}, true
	case len(parts) == 2:
		if n, ok := stem(parts[1], "-fields.json"); ok {
			return ConfigName{kind, RoleFields, n}, true
		}
	case len(parts) == 3 && parts[1] == "enums":
		if n, ok := stem(parts[2], "-enum.json"); ok {
			return ConfigName{kind, RoleEnum, n}, true
		}
	case len(parts) == 3 && parts[1] == "workflows":
		if n, ok := stem(parts[2], "-workflow.json"); ok {
			return ConfigName{kind, RoleWorkflow, n}, true
		}
	}
	return ConfigName{}, false
}

// ---- files ----------------------------------------------------------------

// TypesFile is a kind's types.json.
type TypesFile struct {
	Inheritance string // "off" ignores this kind's configuration above the folder
	// DefaultFolder is where new artifacts of the kind are saved by default
	// (see Schema.DefaultFolder); a type entry may set its own.
	DefaultFolder string
	Types         []*TypeDef
}

// TypeDef is one type in a types.json: the type's own properties. Its
// fields are not listed there: the universal fields of the kind (fields.json)
// apply to every type, and a type's own fields are in <type>-fields.json.
type TypeDef struct {
	Schema *Schema // Type and Kind set, no Fields
	// Removed marks a removal marker ({"id": ..., "type": null}): the entry
	// removes the inherited type of its id for the folder and below.
	Removed bool
}

// removalMarker reports whether a configuration entry is a removal marker:
// an explicit "type": null. A marker removes the inherited entry with its
// id and carries nothing else, so any other property is an error.
func removalMarker(m map[string]json.RawMessage, what, id string) (bool, error) {
	if t, ok := m["type"]; !ok || strings.TrimSpace(string(t)) != "null" {
		return false, nil
	}
	for k := range m {
		if k != "id" && k != "type" {
			return false, Invalid("%s %q: \"type\": null removes the inherited %s and takes no other property (found %q)", what, id, what, k)
		}
	}
	return true, nil
}

// checkDefaultFolder validates a configured default folder of a kind.
func checkDefaultFolder(v string, kind Kind) error {
	if kind != KindEntry && kind != KindDocument {
		return Invalid("defaultFolder is for entries and documents; links and comments are stored with the artifacts they belong to")
	}
	_, _, err := CleanDefaultFolder(v)
	return err
}

// typeKeysReserved are set by the layout, not by a type entry.
var typeKeysReserved = []string{"type", "kind", "inheritance"}

// ParseTypesFile decodes and validates a kind's types.json.
func ParseTypesFile(data []byte, kind Kind) (*TypesFile, error) {
	var raw struct {
		Inheritance   string            `json:"inheritance"`
		DefaultFolder *string           `json:"defaultFolder"`
		Types         []json.RawMessage `json:"types"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, Invalid("types file is not valid JSON: %v", err)
	}
	if raw.Inheritance != "" && raw.Inheritance != "on" && raw.Inheritance != "off" {
		return nil, Invalid("inheritance must be \"on\" or \"off\"")
	}
	tf := &TypesFile{Inheritance: raw.Inheritance}
	if raw.DefaultFolder != nil {
		if err := checkDefaultFolder(*raw.DefaultFolder, kind); err != nil {
			return nil, err
		}
		tf.DefaultFolder = *raw.DefaultFolder
	}
	seen := map[string]bool{}
	for i, t := range raw.Types {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(t, &m); err != nil {
			return nil, Invalid("type %d is not an object", i)
		}
		var id string
		_ = json.Unmarshal(m["id"], &id)
		if err := ValidateTypeID(id); err != nil {
			return nil, fmt.Errorf("type %d id: %w", i, err)
		}
		if seen[id] {
			return nil, Invalid("type %q is defined twice", id)
		}
		seen[id] = true
		if removed, err := removalMarker(m, "type", id); err != nil {
			return nil, err
		} else if removed {
			tf.Types = append(tf.Types, &TypeDef{Schema: &Schema{Type: id, Kind: kind}, Removed: true})
			continue
		}
		for _, k := range typeKeysReserved {
			if _, ok := m[k]; ok {
				return nil, Invalid("type %q: %q is not set per type", id, k)
			}
		}
		if _, ok := m["workflows"]; ok {
			return nil, Invalid("type %q: a type has no list of workflows; give it a field of type \"workflow\" instead", id)
		}
		if v, ok := m["defaultFolder"]; ok {
			var folder string
			if err := json.Unmarshal(v, &folder); err != nil {
				return nil, Invalid("type %q: defaultFolder must be a folder path", id)
			}
			if err := checkDefaultFolder(folder, kind); err != nil {
				return nil, fmt.Errorf("type %q: %w", id, err)
			}
		}
		if _, ok := m["fields"]; ok {
			return nil, Invalid("type %q: a type has no list of fields; the fields of fields.json apply to every type, and the type's own fields belong in %s-fields.json", id, id)
		}
		delete(m, "id")
		m["type"], _ = json.Marshal(id)
		m["kind"], _ = json.Marshal(kind)
		b, _ := json.Marshal(m)
		s, err := ParseSchema(b)
		if err != nil {
			return nil, fmt.Errorf("type %q: %w", id, err)
		}
		if err := validateIconPresentation(s.Presentation); err != nil {
			return nil, fmt.Errorf("type %q: %w", id, err)
		}
		tf.Types = append(tf.Types, &TypeDef{Schema: s})
	}
	return tf, nil
}

func validateIconPresentation(p map[string]any) error {
	if icon, ok := p["icon"]; ok {
		if name, _ := icon.(string); !ValidIconName(name) {
			return Invalid("presentation icon must be an icon name of letters, digits, \"_\" and \"-\"")
		}
	}
	for _, key := range []string{"color", "backgroundColor"} {
		if value, ok := p[key]; ok {
			color, valid := value.(string)
			if !valid || strings.TrimSpace(color) == "" {
				return Invalid("presentation %s must be a non-empty CSS color string", key)
			}
		}
	}
	return nil
}

func validFieldID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsAny(id, " \t\n/.")
}

var iconNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)

// ValidIconName reports whether name can name an icon (icons/<name>.svg).
func ValidIconName(name string) bool { return iconNameRe.MatchString(name) }

// MaxIconSize bounds an icon file.
const MaxIconSize = 64 << 10

// ParseIcon validates an icon file: a well-formed SVG document without
// scripts, event handlers, embedded HTML or references to other files.
// Icons are only ever displayed as images, where none of this would run;
// the check keeps the files harmless when opened directly as well.
func ParseIcon(data []byte) error {
	if len(data) == 0 || len(data) > MaxIconSize {
		return Invalid("icon must be an SVG file of at most %d KiB", MaxIconSize>>10)
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	root := true
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Invalid("icon is not well-formed SVG: %v", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return Invalid("icon must not contain a DOCTYPE or other directives")
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if root && name != "svg" {
				return Invalid("icon must be an SVG document, found <%s>", t.Name.Local)
			}
			root = false
			if name == "script" || name == "foreignobject" {
				return Invalid("icon must not contain <%s>", t.Name.Local)
			}
			for _, a := range t.Attr {
				an := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(an, "on") {
					return Invalid("icon must not contain event handler %q", a.Name.Local)
				}
				if an == "href" && !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
					return Invalid("icon must not reference other files (%s=%q)", a.Name.Local, a.Value)
				}
			}
		}
	}
	if root {
		return Invalid("icon must be an SVG document")
	}
	return nil
}

// ParseFieldsFile decodes and validates a fields.json or <type>-fields.json.
func ParseFieldsFile(data []byte) ([]Field, error) {
	var raw struct {
		Fields []json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, Invalid("fields file is not valid JSON: %v", err)
	}
	fields := make([]Field, len(raw.Fields))
	seen := map[string]bool{}
	for i, entry := range raw.Fields {
		f := &fields[i]
		if err := json.Unmarshal(entry, f); err != nil {
			return nil, Invalid("fields file is not valid JSON: %v", err)
		}
		var m map[string]json.RawMessage
		_ = json.Unmarshal(entry, &m)
		removed, err := removalMarker(m, "field", f.ID)
		if err != nil {
			return nil, err
		}
		if removed {
			// Only the id counts; it is checked like that of a definition.
			if problem := fieldIDProblem(f.ID); problem != "" {
				return nil, Invalid("%s", problem)
			}
			*f = Field{ID: f.ID, Removed: true}
		} else {
			if err := f.ValidateDefinition(); err != nil {
				return nil, err
			}
			if ReservedFieldID(f.ID) {
				return nil, Invalid("%s", fieldIDProblem(f.ID))
			}
		}
		if seen[f.ID] {
			return nil, Invalid("duplicate field id %q", f.ID)
		}
		seen[f.ID] = true
	}
	return fields, nil
}

// Enum is an enumeration file: the options of enum fields referencing it.
type Enum struct {
	ID          string       `json:"id,omitempty" doc:"Optional. Given, it must be the id in the file name."`         // optional: must match the lookup when set
	Type        string       `json:"type,omitempty" doc:"Optional: the type a type-specific enumeration belongs to."` // optional: the type a type-specific file belongs to
	Name        string       `json:"name,omitempty" doc:"The name shown to users."`
	Description string       `json:"description,omitempty" doc:"What the enumeration is for."`
	Extendable  bool         `json:"extendable,omitempty" doc:"Users may enter values that are not among the options."` // values outside the options are allowed
	Options     []EnumOption `json:"options" doc:"The values to choose from. At least one, unless the enumeration is extendable."`
}

// ParseEnum decodes and validates an enumeration file.
func ParseEnum(data []byte) (*Enum, error) {
	var e Enum
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, Invalid("enumeration is not valid JSON: %v", err)
	}
	for _, id := range []string{e.ID, e.Type} {
		if id != "" {
			if err := ValidateTypeID(id); err != nil {
				return nil, err
			}
		}
	}
	if len(e.Options) == 0 && !e.Extendable {
		return nil, Invalid("enumeration has no options")
	}
	seen := map[string]bool{}
	for _, o := range e.Options {
		if o.Value == "" || seen[o.Value] {
			return nil, Invalid("enumeration has an empty or duplicate value %q", o.Value)
		}
		if err := validateIconPresentation(o.Presentation); err != nil {
			return nil, fmt.Errorf("enumeration option %q: %w", o.Value, err)
		}
		seen[o.Value] = true
	}
	return &e, nil
}

// ParseWorkflowFile decodes and validates a workflow file of the
// configuration layout, where "id" is optional (the lookup supplies it).
func ParseWorkflowFile(data []byte, name string) (*Workflow, error) {
	var w Workflow
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, Invalid("workflow is not valid JSON: %v", err)
	}
	declared := w.ID
	if w.ID == "" {
		w.ID = name // only for the messages of Validate
	}
	if err := w.Validate(); err != nil {
		return nil, err
	}
	if w.Type != "" {
		if err := ValidateTypeID(w.Type); err != nil {
			return nil, fmt.Errorf("workflow type: %w", err)
		}
	}
	w.ID = declared
	return &w, nil
}

// ParseConfigFile classifies and validates one file below a config
// directory. References to other files are checked by ConfigIndex.Problems.
func ParseConfigFile(rel string, data []byte) (ConfigName, any, error) {
	n, ok := ClassifyConfig(rel)
	if !ok {
		return n, nil, Invalid("not a configuration file: expected <kind>/types.json, <kind>/[<type>-]fields.json, <kind>/enums/<name>-enum.json, <kind>/workflows/<name>-workflow.json or icons/<name>.svg")
	}
	var v any
	var err error
	switch n.Role {
	case RoleTypes:
		v, err = ParseTypesFile(data, n.Kind)
	case RoleFields:
		v, err = ParseFieldsFile(data)
	case RoleEnum:
		v, err = ParseEnum(data)
	case RoleWorkflow:
		v, err = ParseWorkflowFile(data, n.Name)
	case RoleIcon:
		err = ParseIcon(data)
	}
	return n, v, err
}

// ---- index ----------------------------------------------------------------

// ConfigFile is one file below a folder's config directory.
type ConfigFile struct {
	Scope string // the folder holding the .corestone directory
	Path  string // relative to <scope>/.corestone/config
	Data  []byte
}

// ConfigProblem is an unusable file or a reference that does not resolve.
type ConfigProblem struct {
	Path    string `json:"path"` // repository path of the file concerned
	Message string `json:"message"`
}

// kindConfig is one kind's configuration in one folder.
type kindConfig struct {
	types      *TypesFile
	typeByID   map[string]*TypeDef
	shared     map[string]*Field // universal fields: fields.json
	sharedIDs  []string          // their ids in file order
	typeFields map[string]map[string]*Field
	typeOrder  map[string][]string // field ids of <type>-fields.json in file order
	enums      map[string]*Enum
	workflows  map[string]*Workflow
}

func newKindConfig() *kindConfig {
	return &kindConfig{typeByID: map[string]*TypeDef{}, shared: map[string]*Field{}, typeFields: map[string]map[string]*Field{},
		typeOrder: map[string][]string{}, enums: map[string]*Enum{}, workflows: map[string]*Workflow{}}
}

// ConfigIndex resolves types, fields, enumerations and workflows for any
// folder from the configuration files of a repository.
type ConfigIndex struct {
	scopes map[string]map[Kind]*kindConfig
	icons  map[string]map[string]bool // scope -> icon names defined there
}

// NewConfigIndex builds an index; files that do not parse are left out and
// returned as problems. Icons are indexed by name only: their content is
// validated when written and when projected, and is read from Git on use.
func NewConfigIndex(files []ConfigFile) (*ConfigIndex, []ConfigProblem) {
	idx := &ConfigIndex{scopes: map[string]map[Kind]*kindConfig{}, icons: map[string]map[string]bool{}}
	var problems []ConfigProblem
	for _, f := range files {
		if n, ok := ClassifyConfig(f.Path); ok && n.Role == RoleIcon {
			if idx.icons[f.Scope] == nil {
				idx.icons[f.Scope] = map[string]bool{}
			}
			idx.icons[f.Scope][n.Name] = true
			continue
		}
		n, v, err := ParseConfigFile(f.Path, f.Data)
		if err != nil {
			problems = append(problems, ConfigProblem{ConfigPath(f.Scope, f.Path), err.Error()})
			continue
		}
		if idx.scopes[f.Scope] == nil {
			idx.scopes[f.Scope] = map[Kind]*kindConfig{}
		}
		kc := idx.scopes[f.Scope][n.Kind]
		if kc == nil {
			kc = newKindConfig()
			idx.scopes[f.Scope][n.Kind] = kc
		}
		switch v := v.(type) {
		case *TypesFile:
			kc.types = v
			for _, t := range v.Types {
				kc.typeByID[t.Schema.Type] = t
			}
		case []Field:
			m := map[string]*Field{}
			for i := range v {
				m[v[i].ID] = &v[i]
				if n.Name != "" {
					kc.typeOrder[n.Name] = append(kc.typeOrder[n.Name], v[i].ID)
				} else {
					kc.sharedIDs = append(kc.sharedIDs, v[i].ID)
				}
			}
			if n.Name == "" {
				kc.shared = m
			} else {
				kc.typeFields[n.Name] = m
			}
		case *Enum:
			kc.enums[n.Name] = v
		case *Workflow:
			kc.workflows[n.Name] = v
		}
	}
	return idx, problems
}

// scoped is one folder's configuration of a kind on a resolution chain.
type scoped struct {
	scope string
	kc    *kindConfig
}

// chain lists the configuration of kind visible from folder, nearest folder
// first, ending at the first types.json that switches inheritance off.
func (idx *ConfigIndex) chain(kind Kind, folder string) []scoped {
	var out []scoped
	for _, scope := range Ancestors(folder) {
		kc := idx.scopes[scope][kind]
		if kc == nil {
			continue
		}
		out = append(out, scoped{scope, kc})
		if kc.types != nil && kc.types.Inheritance == "off" {
			break
		}
	}
	return out
}

// IconScope finds the folder whose configuration defines icon name for
// folder, nearest first. Icons are always inherited: "inheritance": "off"
// in a types.json does not apply to them.
func (idx *ConfigIndex) IconScope(name, folder string) (string, bool) {
	for _, scope := range Ancestors(folder) {
		if idx.icons[scope][name] {
			return scope, true
		}
	}
	return "", false
}

// kindOf finds the kind defining typ at folder, in ConfigKinds order.
func (idx *ConfigIndex) kindOf(typ, folder string) (Kind, []scoped, bool) {
	for _, k := range ConfigKinds {
		ch := idx.chain(k.Kind, folder)
		if definesIn(ch, typ) {
			return k.Kind, ch, true
		}
	}
	return "", nil, false
}

// typeEntry finds the entry for typ that applies on a chain: the nearest
// one, which may be a removal marker. Nil when no folder has one.
func typeEntry(ch []scoped, typ string) *TypeDef {
	for _, sc := range ch {
		if td := sc.kc.typeByID[typ]; td != nil {
			return td
		}
	}
	return nil
}

// Effective resolves the effective schema of typ for an artifact in folder,
// with fields resolved and enumeration options inlined. Nil when the type
// is not defined there.
func (idx *ConfigIndex) Effective(typ, folder string) *Schema {
	kind, ch, ok := idx.kindOf(typ, folder)
	if !ok {
		return nil
	}
	eff, _ := idx.compose(typ, kind, ch)
	if target, ok := idx.defaultFolder(ch, typ, folder); ok {
		eff.DefaultFolder = "/" + target
	}
	return eff
}

// Project returns the project a folder belongs to: the nearest folder at or
// above it that holds any configuration; the root when none does.
func (idx *ConfigIndex) Project(folder string) string {
	for _, scope := range Ancestors(folder) {
		if idx.scopes[scope] != nil || idx.icons[scope] != nil {
			return scope
		}
	}
	return ""
}

// defaultFolderSetting finds the default folder configured for typ on a
// chain and the folder whose types.json sets it: nearest folder first, and
// within a folder the type's entry before the kind's setting. Only the type
// entry in effect counts; an entry it replaces says nothing any more.
func defaultFolderSetting(ch []scoped, typ string) (setting, scope string) {
	entry := typeEntry(ch, typ)
	for _, sc := range ch {
		if td := sc.kc.typeByID[typ]; td != nil && td == entry && td.Schema.DefaultFolder != "" {
			return td.Schema.DefaultFolder, sc.scope
		}
		if sc.kc.types != nil && sc.kc.types.DefaultFolder != "" {
			return sc.kc.types.DefaultFolder, sc.scope
		}
	}
	return "", ""
}

// defaultFolder resolves where a new artifact of typ is saved by default
// when it is created in folder. A relative setting is resolved against the
// project the artifact is created in, also when the setting is inherited
// from a project above; a setting with a leading "/" is taken from the root.
func (idx *ConfigIndex) defaultFolder(ch []scoped, typ, folder string) (string, bool) {
	setting, _ := defaultFolderSetting(ch, typ)
	if setting == "" {
		return "", false
	}
	target, absolute, err := CleanDefaultFolder(setting)
	if err != nil {
		return "", false
	}
	if !absolute {
		target = path.Join(idx.Project(folder), target)
	}
	return target, true
}

func (idx *ConfigIndex) compose(typ string, kind Kind, ch []scoped) (*Schema, []string) {
	// A type entry is replaced whole: the nearest folder defining the type
	// gives all of its properties, nothing is merged in from above.
	eff := typeEntry(ch, typ).Schema.clone()
	eff.Kind, eff.Fields, eff.Inheritance, eff.DefaultFolder = kind, nil, "", ""
	if eff.DisplayName == "" {
		eff.DisplayName = eff.Type
	}
	// Every type has the universal fields of its kind, then its own: each
	// group in the order its ids were introduced (fieldLayers, Fold).
	folded, universalFile := fieldLayers(kind, ch, typ)
	defs := folded.Value
	var ids, own []string
	for _, id := range folded.Order {
		if universalFile[folded.Intro[id]] {
			ids = append(ids, id)
		} else {
			own = append(own, id)
		}
	}
	ids = append(ids, own...)
	// The folders the type comes from: those with an entry for it or with
	// fields it gets, root first.
	eff.Sources = nil
	for i := len(ch) - 1; i >= 0; i-- {
		if kc := ch[i].kc; kc.typeByID[typ] != nil || len(kc.sharedIDs) > 0 || len(kc.typeOrder[typ]) > 0 {
			eff.Sources = append(eff.Sources, ch[i].scope)
		}
	}
	var problems []string
	for _, id := range ids {
		def := defs[id]
		f := *def
		f.Options = append([]EnumOption(nil), def.Options...)
		if f.Type == FieldEnum && f.Enum != "" {
			e, _, _ := lookup(ch, typ, f.Enum, func(kc *kindConfig) map[string]*Enum { return kc.enums },
				func(e *Enum) (string, string) { return e.ID, e.Type })
			if e == nil {
				problems = append(problems, fmt.Sprintf("field %q of type %q uses enumeration %q, which is not defined", id, typ, f.Enum))
				continue
			}
			f.Options = append([]EnumOption(nil), e.Options...)
			f.Extendable = f.Extendable || e.Extendable
		}
		if f.Type == FieldWorkflow && workflowDef(ch, typ, f.Workflow) == nil {
			problems = append(problems, fmt.Sprintf("field %q of type %q uses workflow %q, which is not defined", id, typ, f.Workflow))
		}
		eff.Fields = append(eff.Fields, f)
	}
	return eff, problems
}

// without returns list without id.
func without(list []string, id string) []string {
	for i, x := range list {
		if x == id {
			return append(list[:i:i], list[i+1:]...)
		}
	}
	return list
}

// lookup finds a definition by constructed file name, nearest folder first;
// within a folder "<typ>-<id>" before "<id>". Declared ids and types must
// match the lookup.
func lookup[T any](ch []scoped, typ, id string, files func(*kindConfig) map[string]T, declared func(T) (string, string)) (T, string, string) {
	for _, sc := range ch {
		m := files(sc.kc)
		for _, name := range []string{typ + "-" + id, id} {
			v, ok := m[name]
			if !ok {
				continue
			}
			if dID, dType := declared(v); (dID == "" || dID == id) && (dType == "" || dType == typ) {
				return v, sc.scope, name
			}
		}
	}
	var zero T
	return zero, "", ""
}

// kindDir names the configuration directory of a kind.
func kindDir(kind Kind) string {
	for _, k := range ConfigKinds {
		if k.Kind == kind {
			return k.Dir
		}
	}
	return ""
}

// fieldLayers folds the fields typ gets on a chain. The levels are the
// fields files, named by their repository path, from the root down; within
// a folder the universal file comes before the type's own, so the type's
// own entry wins. The second result tells which levels are universal files.
func fieldLayers(kind Kind, ch []scoped, typ string) (*Layered[*Field], map[string]bool) {
	dir := kindDir(kind)
	universal := map[string]bool{}
	var layers []Layer[*Field]
	add := func(file string, ids []string, defs map[string]*Field) {
		if len(ids) == 0 {
			return
		}
		l := Layer[*Field]{Level: file}
		for _, id := range ids {
			l.Entries = append(l.Entries, LayerEntry[*Field]{ID: id, Value: defs[id], Removed: defs[id].Removed})
		}
		layers = append(layers, l)
	}
	for i := len(ch) - 1; i >= 0; i-- {
		kc := ch[i].kc
		file := ConfigPath(ch[i].scope, dir+"/fields.json")
		universal[file] = true
		add(file, kc.sharedIDs, kc.shared)
		add(ConfigPath(ch[i].scope, dir+"/"+typ+"-fields.json"), kc.typeOrder[typ], kc.typeFields[typ])
	}
	return Fold(layers), universal
}

// typeLayers folds the type entries of a kind on a chain; the levels are
// the types.json files, named by their repository path.
func typeLayers(kind Kind, ch []scoped) *Layered[*TypeDef] {
	dir := kindDir(kind)
	var layers []Layer[*TypeDef]
	for i := len(ch) - 1; i >= 0; i-- {
		if ch[i].kc.types == nil {
			continue
		}
		l := Layer[*TypeDef]{Level: ConfigPath(ch[i].scope, dir+"/types.json")}
		for _, t := range ch[i].kc.types.Types {
			l.Entries = append(l.Entries, LayerEntry[*TypeDef]{ID: t.Schema.Type, Value: t, Removed: t.Removed})
		}
		layers = append(layers, l)
	}
	return Fold(layers)
}

func workflowDef(ch []scoped, typ, id string) *Workflow {
	w, scope, _ := lookup(ch, typ, id, func(kc *kindConfig) map[string]*Workflow { return kc.workflows },
		func(w *Workflow) (string, string) { return w.ID, w.Type })
	if w == nil {
		return nil
	}
	c := *w
	c.ID, c.Scope = id, scope
	return &c
}

// Workflow resolves workflow id for an artifact of typ in folder.
func (idx *ConfigIndex) Workflow(typ, id, folder string) *Workflow {
	_, ch, ok := idx.kindOf(typ, folder)
	if !ok {
		return nil
	}
	return workflowDef(ch, typ, id)
}

// TypesVisible lists the effective schemas of every type defined at folder,
// sorted by type id. A kind without types is not available there.
func (idx *ConfigIndex) TypesVisible(folder string) []*Schema {
	var out []*Schema
	seen := map[string]bool{}
	for _, k := range ConfigKinds {
		for _, sc := range idx.chain(k.Kind, folder) {
			if sc.kc.types == nil {
				continue
			}
			for _, t := range sc.kc.types.Types {
				if id := t.Schema.Type; !seen[id] {
					seen[id] = true
					if eff := idx.Effective(id, folder); eff != nil {
						out = append(out, eff)
					}
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// LinkTypesFor lists link types visible from folder that allow an artifact
// of kind and typ as source or target.
func (idx *ConfigIndex) LinkTypesFor(kind Kind, typ, folder string) (asSource, asTarget []*Schema) {
	for _, s := range idx.TypesVisible(folder) {
		if s.Kind != KindLink {
			continue
		}
		if AllowsEndpoint(s.SourceTypes, kind, typ) {
			asSource = append(asSource, s)
		}
		if AllowsEndpoint(s.TargetTypes, kind, typ) {
			asTarget = append(asTarget, s)
		}
	}
	return
}

// Problems reports references that do not resolve and type ids defined for
// more than one kind. Each folder holding configuration is checked as an
// artifact location, and a problem is reported at the file of that folder
// that introduces it, so it appears once rather than in every subfolder.
func (idx *ConfigIndex) Problems() []ConfigProblem {
	scopes := make([]string, 0, len(idx.scopes))
	for s := range idx.scopes {
		scopes = append(scopes, s)
	}
	sort.Strings(scopes)
	var out []ConfigProblem
	seen := map[ConfigProblem]bool{}
	report := func(p ConfigProblem) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, scope := range scopes {
		kinds := map[string][]string{}  // type id -> kind dirs where it is visible here
		localDir := map[string]string{} // type id -> kind dir of this folder defining it
		for _, k := range ConfigKinds {
			ch := idx.chain(k.Kind, scope)
			local := idx.scopes[scope][k.Kind]
			for _, sc := range ch {
				if sc.kc.types == nil {
					continue
				}
				for _, t := range sc.kc.types.Types {
					if definesIn(ch, t.Schema.Type) {
						kinds[t.Schema.Type] = appendOnce(kinds[t.Schema.Type], k.Dir)
					}
				}
			}
			if local == nil {
				continue
			}
			for name, workflow := range local.workflows {
				for _, state := range workflow.States {
					if icon, _ := state.Presentation["icon"].(string); icon != "" {
						if _, ok := idx.IconScope(icon, scope); !ok {
							report(ConfigProblem{ConfigPath(scope, k.Dir+"/workflows/"+name+"-workflow.json"), fmt.Sprintf("workflow state %q uses icon %q, which is not defined", state.ID, icon)})
						}
					}
				}
			}
			for name, enum := range local.enums {
				for _, option := range enum.Options {
					if icon, _ := option.Presentation["icon"].(string); icon != "" {
						if _, ok := idx.IconScope(icon, scope); !ok {
							report(ConfigProblem{
								ConfigPath(scope, k.Dir+"/enums/"+name+"-enum.json"),
								fmt.Sprintf("enumeration option %q uses icon %q, which is not defined", option.Value, icon),
							})
						}
					}
				}
			}
			// Types this folder defines or adds fields to.
			// Removal markers that remove nothing: what they name may come
			// later from above, so this is reported, not refused.
			var above []scoped
			if len(ch) > 0 && ch[0].kc == local {
				above = ch[1:]
			}
			inherited := func(typ, id string) bool { // a field of id reaches this folder from above
				for _, sc := range above {
					if f := sc.kc.shared[id]; f != nil && !f.Removed {
						return true
					}
					for t, m := range sc.kc.typeFields {
						if f := m[id]; f != nil && !f.Removed && (typ == "" || t == typ) {
							return true
						}
					}
				}
				return false
			}
			for _, id := range local.sharedIDs {
				if local.shared[id].Removed && !inherited("", id) {
					report(ConfigProblem{ConfigPath(scope, k.Dir+"/fields.json"), fmt.Sprintf("removes field %q, which is not inherited here", id)})
				}
			}
			for typ, ids := range local.typeOrder {
				for _, id := range ids {
					if f := local.shared[id]; local.typeFields[typ][id].Removed && !inherited(typ, id) && (f == nil || f.Removed) {
						report(ConfigProblem{ConfigPath(scope, k.Dir+"/"+typ+"-fields.json"), fmt.Sprintf("removes field %q, which is not inherited here", id)})
					}
				}
			}
			// A default folder this folder sets must take the types it is
			// for: its own and the ones it inherits.
			for _, typ := range typeLayers(k.Kind, ch).Order {
				if setting, by := defaultFolderSetting(ch, typ); by == scope && setting != "" {
					if target, ok := idx.defaultFolder(ch, typ, scope); ok && idx.Effective(typ, target) == nil {
						report(ConfigProblem{ConfigPath(scope, k.Dir+"/types.json"), fmt.Sprintf(
							"default folder %q: type %q is not available in %s, so creating it there would be refused", setting, typ, folderLabel(target))})
					}
				}
			}
			var types []string
			for id, td := range local.typeByID {
				if td.Removed {
					if !definesIn(above, id) {
						report(ConfigProblem{ConfigPath(scope, k.Dir+"/types.json"), fmt.Sprintf("removes type %q, which is not inherited here", id)})
					}
					if local.typeOrder[id] != nil {
						report(ConfigProblem{ConfigPath(scope, k.Dir+"/"+id+"-fields.json"), fmt.Sprintf("fields for type %q, which is not defined here", id)})
					}
					continue
				}
				types = append(types, id)
				localDir[id] = k.Dir
			}
			for id := range local.typeOrder {
				if local.typeByID[id] == nil {
					types = append(types, id)
				}
			}
			// Its universal fields reach every type visible here.
			universal := map[string]bool{}
			if len(local.sharedIDs) > 0 {
				for _, sc := range ch {
					for id := range sc.kc.typeByID {
						if local.typeByID[id] == nil && local.typeOrder[id] == nil && !universal[id] && definesIn(ch, id) {
							universal[id] = true
							types = append(types, id)
						}
					}
				}
			}
			sort.Strings(types)
			for _, typ := range types {
				file := ConfigPath(scope, k.Dir+"/types.json")
				if universal[typ] {
					file = ConfigPath(scope, k.Dir+"/fields.json")
				} else if local.typeByID[typ] == nil {
					file = ConfigPath(scope, k.Dir+"/"+typ+"-fields.json")
				}
				if !definesIn(ch, typ) {
					report(ConfigProblem{file, fmt.Sprintf("fields for type %q, which is not defined here", typ)})
					continue
				}
				_, msgs := idx.compose(typ, k.Kind, ch)
				for _, m := range msgs {
					report(ConfigProblem{file, m})
				}
				if td := local.typeByID[typ]; td != nil {
					for _, et := range td.Schema.EntryTypes {
						if kind, _, ok := idx.kindOf(et, scope); !ok || kind != KindEntry {
							report(ConfigProblem{file, fmt.Sprintf("document type %q makes entry type %q, which is not an entry type here", typ, et)})
						}
					}
					if icon, _ := td.Schema.Presentation["icon"].(string); icon != "" {
						if _, ok := idx.IconScope(icon, scope); !ok {
							report(ConfigProblem{file, fmt.Sprintf("type %q uses icon %q, which is not defined", typ, icon)})
						}
					}
				}
			}
		}
		for typ, dirs := range kinds {
			if len(dirs) > 1 && localDir[typ] != "" {
				report(ConfigProblem{ConfigPath(scope, localDir[typ]+"/types.json"), fmt.Sprintf("type %q is defined for several kinds (%s); type ids must be unique", typ, strings.Join(dirs, ", "))})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Message < out[j].Message
	})
	return out
}

// definesIn reports whether typ is defined on a chain: its nearest entry is
// a definition, not a removal marker.
func definesIn(ch []scoped, typ string) bool {
	td := typeEntry(ch, typ)
	return td != nil && !td.Removed
}

// folderLabel names a folder in a message; the root has no path.
func folderLabel(folder string) string {
	if folder == "" {
		return "the repository root"
	}
	return folder
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
