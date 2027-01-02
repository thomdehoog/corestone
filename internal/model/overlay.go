package model

import (
	"github.com/thomdehoog/corestone/internal/ojson"
)

// MaxOverlayDepth bounds base chains.
const MaxOverlayDepth = 32

// OverlayLevel is one entry in a resolved base chain, root base first.
type OverlayLevel struct {
	GUID   string   `json:"guid"`
	Title  string   `json:"title,omitempty"`
	HID    string   `json:"hid,omitempty"`
	Fields []string `json:"fields"` // fields this level defines explicitly
}

// Overlay is the analysis of an entry's composition (design guide §2.3.1).
type Overlay struct {
	Chain  []OverlayLevel    `json:"chain"`  // root base first, the entry itself last
	Fields *ojson.Object     `json:"fields"` // effective values
	Origin map[string]string `json:"origin"` // field -> GUID that provides the value
}

// ResolveOverlay composes the effective fields of an entry from its base
// chain. lookup fetches an entry by GUID; it returns ErrNotFound for a
// dangling base. Cycles and over-deep chains are validation errors.
func ResolveOverlay(entry *Artifact, lookup func(guid string) (*Artifact, error)) (*Overlay, error) {
	chain := []*Artifact{entry}
	seen := map[string]bool{entry.GUID: true}
	cur := entry
	for cur.Base != "" {
		if seen[cur.Base] {
			return nil, Invalid("overlay cycle through %s", cur.Base)
		}
		if len(chain) >= MaxOverlayDepth {
			return nil, Invalid("overlay chain deeper than %d", MaxOverlayDepth)
		}
		base, err := lookup(cur.Base)
		if err != nil {
			return nil, err
		}
		if base.Kind != KindEntry {
			return nil, Invalid("base %s is not an entry", cur.Base)
		}
		seen[base.GUID] = true
		chain = append(chain, base)
		cur = base
	}
	// The shared fold (layering.go): base first, a nearer value replaces the
	// inherited one whole, and the entry providing each value is its origin.
	ov := &Overlay{Fields: ojson.NewObject()}
	layers := make([]Layer[any], 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		lvl := OverlayLevel{GUID: a.GUID, Title: a.Title, HID: a.HID, Fields: []string{}}
		l := Layer[any]{Level: a.GUID}
		if a.Fields != nil {
			for _, k := range a.Fields.Keys() {
				v, _ := a.Fields.Get(k)
				lvl.Fields = append(lvl.Fields, k)
				l.Entries = append(l.Entries, LayerEntry[any]{ID: k, Value: v})
			}
		}
		layers = append(layers, l)
		ov.Chain = append(ov.Chain, lvl)
	}
	folded := Fold(layers)
	for _, k := range folded.Order {
		ov.Fields.Set(k, ojson.Clone(folded.Value[k]))
	}
	ov.Origin = folded.Origin
	return ov, nil
}

// WithoutWorkflows leaves the schema's workflow fields out of the analysis:
// a state is no value an overlay inherits or overrides, every entry has its
// own. A nil overlay or schema is left as it is.
func (o *Overlay) WithoutWorkflows(s *Schema) *Overlay {
	if o == nil || s == nil {
		return o
	}
	for _, f := range s.WorkflowFields() {
		o.Fields.Delete(f.ID)
		delete(o.Origin, f.ID)
		for i := range o.Chain {
			kept := o.Chain[i].Fields[:0]
			for _, id := range o.Chain[i].Fields {
				if id != f.ID {
					kept = append(kept, id)
				}
			}
			o.Chain[i].Fields = kept
		}
	}
	return o
}
