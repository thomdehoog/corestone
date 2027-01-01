package model

import "fmt"

// reservedFieldIDs are the names the query language owns (query language
// specification, section 4.6): the built-in fields in use and the names kept
// free for later. A configured field with such an id could not be asked for,
// because the built-in name wins, so the configuration refuses it. A name is
// only ever added here, never given back.
var reservedFieldIDs = map[string]bool{
	// built-in fields
	"kind": true, "type": true, "title": true, "hid": true, "guid": true, "folder": true,
	"author": true, "created": true, "modified": true, "modified_by": true,
	"valid": true, "finished": true, "base": true,
	"source": true, "target": true, "subject": true, "parent": true, "has_link": true,
	// kept free for later
	"defined": true, "link_count": true, "comment_count": true, "reply_count": true, "base_of": true,
	"id": true, "text": true,
	// words of the grammar (reserved in capitals only)
	"AND": true, "OR": true, "NOT": true, "XOR": true, "NULL": true,
}

// ReservedFieldID reports whether a field id is a name of the query language.
func ReservedFieldID(id string) bool { return reservedFieldIDs[id] }

// fieldIDProblem says why an id cannot be a configured field's ("" when it can).
func fieldIDProblem(id string) string {
	switch {
	case !validFieldID(id):
		return fmt.Sprintf("field id %q is invalid", id)
	case ReservedFieldID(id):
		return fmt.Sprintf("field id %q is a reserved name of the query language; choose another id", id)
	}
	return ""
}
