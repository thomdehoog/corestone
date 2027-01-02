package model

// Layering is what entry overlays and configuration inheritance have in
// common: levels are walked root first, each level sets entries by id, a
// nearer entry replaces the one it finds as a whole, and the level that
// provides each entry in effect is recorded. Configuration adds removal: an
// entry that takes its id out again. Overlays never send one.

// LayerEntry is one level's entry for an id.
type LayerEntry[T any] struct {
	ID      string
	Value   T
	Removed bool // a removal marker: Value is not used
}

// Layer is the entries of one level, in their order.
type Layer[T any] struct {
	Level   string // names the level: a folder, a file, a GUID
	Entries []LayerEntry[T]
}

// Contribution is one level's say about an id.
type Contribution struct {
	Level   string `json:"level"`
	Removed bool   `json:"removed,omitempty"`
}

// Layered is the result of folding layers.
type Layered[T any] struct {
	// Order lists the ids in effect. An id takes its place when a level
	// introduces it and keeps it while nearer levels replace it; removed and
	// defined again, it is introduced anew at the end.
	Order []string
	Value map[string]T
	// Origin names the level providing the value in effect.
	Origin map[string]string
	// Intro names the level that gave the id its place.
	Intro map[string]string
	// History lists, for every id any level mentions, the levels that
	// mention it, root first. The last one decides: it provides the value,
	// or removed the id. The ones before it are replaced (shadowed).
	History map[string][]Contribution
}

// Fold walks layers root first and returns what is in effect after the last.
func Fold[T any](layers []Layer[T]) *Layered[T] {
	r := &Layered[T]{Value: map[string]T{}, Origin: map[string]string{}, Intro: map[string]string{}, History: map[string][]Contribution{}}
	for _, l := range layers {
		for _, e := range l.Entries {
			r.History[e.ID] = append(r.History[e.ID], Contribution{Level: l.Level, Removed: e.Removed})
			_, present := r.Value[e.ID]
			if e.Removed {
				if present {
					r.Order = without(r.Order, e.ID)
					delete(r.Value, e.ID)
					delete(r.Origin, e.ID)
					delete(r.Intro, e.ID)
				}
				continue
			}
			if !present {
				r.Order = append(r.Order, e.ID)
				r.Intro[e.ID] = l.Level
			}
			r.Value[e.ID] = e.Value
			r.Origin[e.ID] = l.Level
		}
	}
	return r
}
