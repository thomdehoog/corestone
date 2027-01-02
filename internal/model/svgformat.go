package model

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// FormatIcon writes an SVG icon in the repository's one format: an element
// per line, indented by two spaces per level, attributes in their order on
// the element's line, and a newline at the end. A change to an icon then
// shows in the history as the lines that changed.
//
// What is drawn stays the same. An element that holds text (<text>,
// <title>, <style>) is written on one line exactly as it was, children
// included, since line breaks inside it could change the text. Comments
// are kept. Formatting a formatted icon changes nothing.
//
// data must have passed ParseIcon.
func FormatIcon(data []byte) ([]byte, error) {
	type node struct {
		start    xml.StartElement
		raw      []byte // the element's source, from its start tag to its end tag
		children []any  // *node, xml.Comment
		text     bool   // holds character data that is not just whitespace
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		top   []any // what precedes and follows the root: comments, the XML declaration
		stack []*node
		from  []int64
	)
	for {
		at := dec.InputOffset()
		tok, err := dec.RawToken() // raw: prefixes such as xlink: stay as written
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, Invalid("icon is not well-formed SVG: %v", err)
		}
		add := func(v any) {
			if len(stack) == 0 {
				top = append(top, v)
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, v)
			}
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{start: t.Copy()}
			add(n)
			stack = append(stack, n)
			from = append(from, at)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, Invalid("icon is not well-formed SVG")
			}
			n := stack[len(stack)-1]
			n.raw = data[from[len(from)-1]:dec.InputOffset()]
			stack, from = stack[:len(stack)-1], from[:len(from)-1]
		case xml.CharData:
			if len(stack) > 0 && len(bytes.TrimSpace(t)) > 0 {
				stack[len(stack)-1].text = true
			}
		case xml.Comment:
			add(t.Copy())
		case xml.ProcInst:
			add(t.Copy())
		}
	}
	if len(stack) != 0 {
		return nil, Invalid("icon is not well-formed SVG")
	}
	var b bytes.Buffer
	name := func(n xml.Name) string {
		if n.Space != "" {
			return n.Space + ":" + n.Local
		}
		return n.Local
	}
	var write func(v any, depth int)
	write = func(v any, depth int) {
		pad := strings.Repeat("  ", depth)
		switch t := v.(type) {
		case xml.ProcInst:
			b.WriteString(pad + "<?" + t.Target)
			if len(t.Inst) > 0 {
				b.WriteString(" " + string(t.Inst))
			}
			b.WriteString("?>\n")
		case xml.Comment:
			b.WriteString(pad + "<!--" + string(t) + "-->\n")
		case *node:
			if t.text {
				b.WriteString(pad)
				b.Write(bytes.TrimSpace(t.raw))
				b.WriteByte('\n')
				return
			}
			b.WriteString(pad + "<" + name(t.start.Name))
			for _, a := range t.start.Attr {
				b.WriteString(" " + name(a.Name) + `="`)
				// as in the source, with what must be escaped inside quotes
				b.WriteString(strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;", "\n", "&#10;", "\r", "&#13;", "\t", "&#9;").Replace(a.Value))
				b.WriteByte('"')
			}
			if len(t.children) == 0 {
				b.WriteString("/>\n")
				return
			}
			b.WriteString(">\n")
			for _, c := range t.children {
				write(c, depth+1)
			}
			b.WriteString(pad + "</" + name(t.start.Name) + ">\n")
		}
	}
	for _, v := range top {
		write(v, 0)
	}
	return b.Bytes(), nil
}
