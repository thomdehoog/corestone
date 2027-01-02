package model

import (
	"fmt"
	"sort"
	"strings"
)

// The analysis of a folder's configuration: what is in effect there, and
// for every entry which file provides it, which files it replaces and where
// it was removed. It is the same resolution the server applies, told with
// its reasons, for administration tools.

// ConfigStep is one file's say about an entry, on the way down from the root.
type ConfigStep struct {
	File    string `json:"file"`   // repository path of the configuration file
	Folder  string `json:"folder"` // the folder it configures ("" is the root)
	Removed bool   `json:"removed,omitempty"`
}

// EntryOrigin tells where a configuration entry comes from.
type EntryOrigin struct {
	ID string `json:"id"`
	// File and Folder name the definition in effect; for a removed entry,
	// the removal.
	File   string `json:"file"`
	Folder string `json:"folder"`
	// History lists every file with an entry for the id, root first. The
	// last one decides; the ones before it are replaced by it.
	History []ConfigStep `json:"history"`
}

// RefOrigin tells which file provides an enumeration or workflow a field
// names. File is empty when the reference does not resolve.
type RefOrigin struct {
	ID     string `json:"id"`
	File   string `json:"file,omitempty"`
	Folder string `json:"folder"`
}

// FieldAnalysis is a field in effect for a type.
type FieldAnalysis struct {
	EntryOrigin
	Universal bool       `json:"universal"` // from a fields.json, not the type's own file
	Enum      *RefOrigin `json:"enum,omitempty"`
	Workflow  *RefOrigin `json:"workflow,omitempty"`
}

// TypeAnalysis is a type in effect in a folder.
type TypeAnalysis struct {
	EntryOrigin
	Fields        []FieldAnalysis `json:"fields"`
	RemovedFields []EntryOrigin   `json:"removedFields"`
}

// KindAnalysis is one kind's configuration in effect in a folder.
type KindAnalysis struct {
	Kind Kind   `json:"kind"`
	Dir  string `json:"dir"`
	// InheritanceOff names the folder whose types.json cuts off everything
	// above it for this kind; nil when the kind inherits up to the root.
	InheritanceOff *string        `json:"inheritanceOff"`
	Types          []TypeAnalysis `json:"types"`
	RemovedTypes   []EntryOrigin  `json:"removedTypes"`
}

// ConfigAnalysis is the configuration in effect in a folder, with origins.
type ConfigAnalysis struct {
	Folder string         `json:"folder"`
	Kinds  []KindAnalysis `json:"kinds"`
}

// configFolder returns the folder a configuration file path configures.
func configFolder(file string) string {
	if i := strings.Index("/"+file, "/"+ConfigDir+"/"); i > 0 {
		return file[:i-1]
	}
	return ""
}

func originOf(id string, history []Contribution) EntryOrigin {
	o := EntryOrigin{ID: id, History: make([]ConfigStep, len(history))}
	for i, c := range history {
		o.History[i] = ConfigStep{File: c.Level, Folder: configFolder(c.Level), Removed: c.Removed}
	}
	last := o.History[len(o.History)-1]
	o.File, o.Folder = last.File, last.Folder
	return o
}

// origins splits the ids a fold mentions into those in effect, in their
// order, and those removed, sorted by id.
func origins[T any](l *Layered[T], order []string) (effective, removed []EntryOrigin) {
	effective, removed = []EntryOrigin{}, []EntryOrigin{}
	for _, id := range order {
		effective = append(effective, originOf(id, l.History[id]))
	}
	for id, h := range l.History {
		if h[len(h)-1].Removed {
			removed = append(removed, originOf(id, h))
		}
	}
	sort.Slice(removed, func(i, j int) bool { return removed[i].ID < removed[j].ID })
	return
}

// Analysis resolves the configuration in effect in folder, kind by kind.
func (idx *ConfigIndex) Analysis(folder string) *ConfigAnalysis {
	out := &ConfigAnalysis{Folder: folder}
	for _, k := range ConfigKinds {
		ch := idx.chain(k.Kind, folder)
		ka := KindAnalysis{Kind: k.Kind, Dir: k.Dir, Types: []TypeAnalysis{}}
		if n := len(ch); n > 0 && ch[n-1].kc.types != nil && ch[n-1].kc.types.Inheritance == "off" {
			scope := ch[n-1].scope
			ka.InheritanceOff = &scope
		}
		types := typeLayers(k.Kind, ch)
		ids := append([]string(nil), types.Order...)
		sort.Strings(ids)
		effective, removed := origins(types, ids)
		ka.RemovedTypes = removed
		for _, o := range effective {
			ta := TypeAnalysis{EntryOrigin: o, Fields: []FieldAnalysis{}}
			fields, universalFile := fieldLayers(k.Kind, ch, o.ID)
			var universal, own []string
			for _, id := range fields.Order {
				if universalFile[fields.Intro[id]] {
					universal = append(universal, id)
				} else {
					own = append(own, id)
				}
			}
			inEffect, gone := origins(fields, append(universal, own...))
			ta.RemovedFields = gone
			for _, fo := range inEffect {
				def := fields.Value[fo.ID]
				fa := FieldAnalysis{EntryOrigin: fo, Universal: universalFile[fo.File]}
				if def.Type == FieldEnum && def.Enum != "" {
					_, scope, name := lookup(ch, o.ID, def.Enum, func(kc *kindConfig) map[string]*Enum { return kc.enums },
						func(e *Enum) (string, string) { return e.ID, e.Type })
					fa.Enum = refOrigin(def.Enum, scope, name, k.Dir+"/enums/%s-enum.json")
				}
				if def.Type == FieldWorkflow {
					_, scope, name := lookup(ch, o.ID, def.Workflow, func(kc *kindConfig) map[string]*Workflow { return kc.workflows },
						func(w *Workflow) (string, string) { return w.ID, w.Type })
					fa.Workflow = refOrigin(def.Workflow, scope, name, k.Dir+"/workflows/%s-workflow.json")
				}
				ta.Fields = append(ta.Fields, fa)
			}
			ka.Types = append(ka.Types, ta)
		}
		out.Kinds = append(out.Kinds, ka)
	}
	return out
}

func refOrigin(id, scope, name, pattern string) *RefOrigin {
	r := &RefOrigin{ID: id}
	if name != "" {
		r.Folder, r.File = scope, ConfigPath(scope, fmt.Sprintf(pattern, name))
	}
	return r
}

// Shadowing reports, for the universal fields file of kind in scope, the
// fields that replace a type's own definition from a folder above: nearer
// wins over more specific, which the author of a universal field may not
// expect. These are hints for the moment of saving, not problems.
func (idx *ConfigIndex) Shadowing(scope string, kind Kind) []ConfigProblem {
	local := idx.scopes[scope][kind]
	if local == nil {
		return nil
	}
	ch := idx.chain(kind, scope)
	file := ConfigPath(scope, kindDir(kind)+"/fields.json")
	types := typeLayers(kind, ch)
	typeIDs := append([]string(nil), types.Order...)
	sort.Strings(typeIDs)
	var out []ConfigProblem
	for _, id := range local.sharedIDs {
		if local.shared[id].Removed {
			continue
		}
		var hit []string
		for _, typ := range typeIDs {
			fields, universalFile := fieldLayers(kind, ch, typ)
			h := fields.History[id]
			// In effect for the type from this file, directly over a type's own definition.
			if fields.Origin[id] != file || len(h) < 2 {
				continue
			}
			if prev := h[len(h)-2]; !prev.Removed && !universalFile[prev.Level] {
				hit = append(hit, typ)
			}
		}
		if len(hit) > 0 {
			out = append(out, ConfigProblem{Path: file, Message: fmt.Sprintf(
				"universal field %q replaces type-specific definitions from higher up for: %s", id, strings.Join(hit, ", "))})
		}
	}
	return out
}
