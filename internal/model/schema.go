package model

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Cardinality of a link type (design guide §4.8).
type Cardinality string

const (
	OneToOne   Cardinality = "one-to-one"
	OneToMany  Cardinality = "one-to-many"
	ManyToOne  Cardinality = "many-to-one"
	ManyToMany Cardinality = "many-to-many"
)

// HIDConfig drives automatic HID generation for a type.
type HIDConfig struct {
	Prefix    string `json:"prefix" doc:"The letters in front of the number: \"REQ\" gives REQ-1." required:"true"`
	Separator string `json:"separator,omitempty" doc:"Between the prefix and the number. Default: \"-\"."`       // default "-"
	Digits    int    `json:"digits,omitempty" doc:"Zero padding of the number: 3 gives REQ-001. Default: none."` // zero padding, 0 = none
}

// Schema is one schema definition file, or the effective (composed) schema
// of an artifact type at a location. Any native kind can be typed: entry and
// document types describe folder artifacts, link types describe
// relationships (with endpoint constraints and cardinality), comment types
// describe annotations.
type Schema struct {
	Type        string      `json:"type"`
	Kind        Kind        `json:"kind"`
	Inheritance string      `json:"inheritance,omitempty"` // "off" severs composition
	DisplayName string      `json:"displayName,omitempty" doc:"The name shown to users. Default: the id."`
	Description string      `json:"description,omitempty" doc:"What the type is for."`
	HID         *HIDConfig  `json:"hid,omitempty" doc:"Readable ids for the artifacts of the type, such as REQ-12. Absent: the type has none." only:"entry,document"`
	Fields      []Field     `json:"fields,omitempty"`
	SourceTypes []string    `json:"sourceTypes,omitempty" doc:"The artifact types a link of this type may start from: a type id, \"*\" for any, or \"entry/*\" for every type of a kind. Absent: any." only:"link"` // links: allowed source types ("*" = any)
	TargetTypes []string    `json:"targetTypes,omitempty" doc:"The artifact types a link of this type may lead to: a type id, \"*\" for any, or \"entry/*\" for every type of a kind. Absent: any." only:"link"`    // links: allowed target types
	Cardinality Cardinality `json:"cardinality,omitempty" doc:"How many links of this type a source and a target may have. Default: many-to-many." only:"link"`                                                     // links
	// ReverseName reads a link from its target ("verified by"); empty falls back to DisplayName.
	ReverseName string `json:"reverseName,omitempty" doc:"How the link reads from its target, such as \"verified by\". Default: displayName." only:"link"`
	// EntryTypes are the entry types a document of this type makes (from its
	// text); absent: every entry type allowed in the document's folder.
	EntryTypes []string `json:"entryTypes,omitempty" doc:"The entry types a document of this type makes from its text. Absent: every entry type of the document's folder." only:"document"`
	// DefaultFolder is where new artifacts of the type are saved unless the
	// user picks another folder. In a definition: as configured, relative to
	// the project or absolute with a leading "/". In an effective schema: the
	// folder resolved for the place asked about, from the repository root
	// with a leading "/" ("/" is the root itself).
	DefaultFolder string         `json:"defaultFolder,omitempty" doc:"Where new artifacts of the type are saved unless the user picks a folder: relative to the project (\"docs\"), or from the repository root with a leading \"/\" (\"/archive\")." only:"entry,document"`
	Presentation  map[string]any `json:"presentation,omitempty" doc:"How the type looks."`
	Extra         map[string]any `json:"-"` // unknown top-level properties, passed through

	// Sources lists the scopes whose definitions were composed (effective schemas only).
	Sources []string `json:"sources,omitempty"`
}

// knownSchemaKeys are consumed by the typed struct; everything else is kept in Extra.
var knownSchemaKeys = map[string]bool{"type": true, "kind": true, "inheritance": true, "displayName": true,
	"description": true, "hid": true, "fields": true, "sourceTypes": true,
	"targetTypes": true, "cardinality": true, "reverseName": true, "presentation": true, "sources": true,
	"entryTypes": true, "defaultFolder": true}

// ParseSchema decodes and validates a schema definition file.
func ParseSchema(data []byte) (*Schema, error) {
	var s Schema
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, Invalid("schema is not valid JSON: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err == nil {
		for k, v := range raw {
			if !knownSchemaKeys[k] {
				if s.Extra == nil {
					s.Extra = map[string]any{}
				}
				var any_ any
				_ = json.Unmarshal(v, &any_)
				s.Extra[k] = any_
			}
		}
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// MarshalJSON emits the schema with pass-through properties.
func (s *Schema) MarshalJSON() ([]byte, error) {
	type alias Schema
	b, err := json.Marshal((*alias)(s))
	if err != nil || len(s.Extra) == 0 {
		return b, err
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for k, v := range s.Extra {
		if _, taken := m[k]; !taken {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

// CleanDefaultFolder checks a configured default folder and returns it
// cleaned: relative to the project ("docs"), or absolute from the repository
// root with a leading "/" ("/archive", "/" for the root itself).
func CleanDefaultFolder(v string) (folder string, absolute bool, err error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false, Invalid("defaultFolder must name a folder; leave it out to save in the current folder")
	}
	absolute = strings.HasPrefix(v, "/")
	if folder, err = CleanFolder(v); err != nil {
		return "", false, fmt.Errorf("defaultFolder: %w", err)
	}
	if folder == "" && !absolute {
		return "", false, Invalid("defaultFolder must name a folder; leave it out to save in the current folder")
	}
	return folder, absolute, nil
}

// Validate checks a single definition.
func (s *Schema) Validate() error {
	if err := ValidateTypeID(s.Type); err != nil {
		return fmt.Errorf("schema type: %w", err)
	}
	if s.Kind == "" {
		s.Kind = KindEntry
	}
	if _, err := ParseKind(string(s.Kind)); err != nil {
		return err
	}
	if s.Inheritance != "" && s.Inheritance != "off" && s.Inheritance != "on" {
		return Invalid("inheritance must be \"on\" or \"off\"")
	}
	seen := map[string]bool{}
	for i := range s.Fields {
		if err := s.Fields[i].ValidateDefinition(); err != nil {
			return err
		}
		if seen[s.Fields[i].ID] {
			return Invalid("duplicate field id %q", s.Fields[i].ID)
		}
		seen[s.Fields[i].ID] = true
	}
	if err := validateEndpoints("sourceTypes", s.SourceTypes); err != nil {
		return err
	}
	if err := validateEndpoints("targetTypes", s.TargetTypes); err != nil {
		return err
	}
	if s.ReverseName != "" && s.Kind != KindLink {
		return Invalid("reverseName applies to link types only")
	}
	if s.EntryTypes != nil && s.Kind != KindDocument {
		return Invalid("entryTypes applies to document types only")
	}
	for _, t := range s.EntryTypes {
		if err := ValidateTypeID(t); err != nil {
			return fmt.Errorf("entryTypes: %w", err)
		}
	}
	switch s.Cardinality {
	case "", OneToOne, OneToMany, ManyToOne, ManyToMany:
	default:
		return Invalid("unknown cardinality %q", s.Cardinality)
	}
	if s.HID != nil && s.HID.Prefix == "" {
		return Invalid("hid.prefix must not be empty")
	}
	if s.HID != nil {
		if err := ValidateHID(s.HID.Prefix + "1"); err != nil {
			return err
		}
	}
	return nil
}

// Field returns the definition of a field id.
func (s *Schema) Field(id string) *Field {
	for i := range s.Fields {
		if s.Fields[i].ID == id {
			return &s.Fields[i]
		}
	}
	return nil
}

// WorkflowFields returns the fields of type workflow, in their order.
func (s *Schema) WorkflowFields() []Field {
	var out []Field
	for _, f := range s.Fields {
		if f.Type == FieldWorkflow {
			out = append(out, f)
		}
	}
	return out
}

// EndpointKind reports the kind of a "<kind>/*" endpoint pattern. The kind
// may be written as the kind ("document") or its config directory ("documents").
func EndpointKind(pattern string) (Kind, bool) {
	name, ok := strings.CutSuffix(pattern, "/*")
	if !ok {
		return "", false
	}
	for _, k := range ConfigKinds {
		if name == string(k.Kind) || name == k.Dir {
			return k.Kind, true
		}
	}
	return "", false
}

// validateEndpoints checks sourceTypes/targetTypes entries: "*", "<kind>/*" or a type id.
func validateEndpoints(name string, allowed []string) error {
	for _, a := range allowed {
		if a == "*" {
			continue
		}
		if strings.HasSuffix(a, "/*") {
			if _, ok := EndpointKind(a); !ok {
				return Invalid("%s: unknown kind in %q", name, a)
			}
			continue
		}
		if err := ValidateTypeID(a); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// AllowsEndpoint reports whether a link schema accepts an artifact of the
// given kind and type as source/target. No list or "*" allows anything;
// "<kind>/*" allows every type of that kind.
func AllowsEndpoint(allowed []string, kind Kind, typ string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == "*" || a == typ {
			return true
		}
		if k, ok := EndpointKind(a); ok && k == kind {
			return true
		}
	}
	return false
}

// clone copies a definition so that the copy can be changed freely.
func (s *Schema) clone() *Schema {
	c := *s
	if s.HID != nil {
		h := *s.HID
		c.HID = &h
	}
	c.Fields = append([]Field(nil), s.Fields...)
	c.Sources = append([]string(nil), s.Sources...)
	if s.SourceTypes != nil {
		c.SourceTypes = append([]string{}, s.SourceTypes...)
	}
	if s.TargetTypes != nil {
		c.TargetTypes = append([]string{}, s.TargetTypes...)
	}
	if s.EntryTypes != nil {
		c.EntryTypes = append([]string{}, s.EntryTypes...)
	}
	if s.Presentation != nil {
		c.Presentation = make(map[string]any, len(s.Presentation))
		for k, v := range s.Presentation {
			c.Presentation[k] = v
		}
	}
	if s.Extra != nil {
		c.Extra = make(map[string]any, len(s.Extra))
		for k, v := range s.Extra {
			c.Extra[k] = v
		}
	}
	return &c
}
