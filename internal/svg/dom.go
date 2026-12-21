package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Limits on what a document may hold.
const (
	maxElems = 1 << 18
	maxDepth = 256
)

// elem is an element of the document.
type elem struct {
	name   string
	attrs  []attr
	kids   []*elem
	parent *elem
	// text is the text of a style element, or of a run of characters of
	// a text element, which is an elem named "#text".
	text string
	// props are the declarations of its properties, in the order they
	// apply: attributes, style sheets, then the style attribute.
	props []decl
	// vars are the custom properties it has, its own and those it
	// inherits, with the var() functions in them substituted.
	vars map[string]string
}

type attr struct{ name, value string }

func (e *elem) attr(name string) string {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			return e.attrs[i].value
		}
	}
	return ""
}

func (e *elem) lookupAttr(name string) (string, bool) {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			return e.attrs[i].value, true
		}
	}
	return "", false
}

func (e *elem) setAttr(name, value string, keepExisting bool) {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			if !keepExisting {
				e.attrs[i].value = value
			}
			return
		}
	}
	e.attrs = append(e.attrs, attr{name, value})
}

type decl struct{ name, value string }

// parseXML parses the document's elements.
func parseXML(data []byte) (*elem, error) {
	if root, ok := parseXMLFast(data); ok {
		return finishDOM(root)
	}
	return parseXMLSlow(data)
}

// parseXMLFast parses well-formed UTF-8 SVG documents without encoding/xml's
// per-token allocations. It returns ok=false on anything it does not handle
// (entities, CDATA, DOCTYPE, non-UTF-8 declarations, malformed syntax),
// letting parseXMLSlow handle it with encoding/xml.
func parseXMLFast(data []byte) (*elem, bool) {
	// Skip UTF-8 BOM if present.
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	s := string(data)
	n := len(s)
	var root *elem
	var stack []*elem
	var attrBuf []attr
	count, skip, inText := 0, 0, 0
	i := 0
	for i < n {
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			if len(stack) > 0 {
				return nil, false // unclosed element
			}
			break
		}
		if lt > 0 && skip == 0 && len(stack) > 0 {
			txt := s[i : i+lt]
			if strings.IndexByte(txt, '&') >= 0 || strings.IndexByte(txt, '\r') >= 0 {
				return nil, false
			}
			top := stack[len(stack)-1]
			if top.name == "style" {
				top.text += txt
			} else if inText > 0 {
				if count++; count > maxElems {
					return nil, false
				}
				top.kids = append(top.kids, &elem{name: "#text", text: txt, parent: top})
			}
		}
		i += lt + 1
		if i >= n {
			return nil, false
		}
		switch s[i] {
		case '?':
			// Processing instruction (e.g. <?xml version="1.0" encoding="UTF-8"?>).
			end := strings.Index(s[i+1:], "?>")
			if end < 0 {
				return nil, false
			}
			pi := s[i+1 : i+1+end]
			if strings.Contains(strings.ToLower(pi), "encoding") &&
				!strings.Contains(pi, `encoding="UTF-8"`) && !strings.Contains(pi, `encoding="utf-8"`) &&
				!strings.Contains(pi, `encoding='UTF-8'`) && !strings.Contains(pi, `encoding='utf-8'`) {
				// Let encoding/xml validate and apply charsetReader.
				return nil, false
			}
			i += 1 + end + 2
			continue
		case '!':
			if strings.HasPrefix(s[i+1:], "--") {
				end := strings.Index(s[i+3:], "-->")
				if end < 0 {
					return nil, false
				}
				i += 3 + end + 3
				continue
			}
			// DOCTYPE, CDATA, etc.
			return nil, false
		case '/':
			// End tag </name>.
			i++
			nameStart := i
			for i < n && !isXMLSpace(s[i]) && s[i] != '>' {
				i++
			}
			endName := s[nameStart:i]
			for i < n && isXMLSpace(s[i]) {
				i++
			}
			if i >= n || s[i] != '>' || endName == "" || strings.IndexByte(endName, ':') >= 0 {
				return nil, false
			}
			i++
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) == 0 || stack[len(stack)-1].name != endName {
				return nil, false
			}
			stack = stack[:len(stack)-1]
			if inText > 0 {
				inText--
			}
			if len(stack) == 0 {
				return root, true
			}
			continue
		}
		// Start tag <name ...> or <name .../>.
		nameStart := i
		for i < n && !isXMLSpace(s[i]) && s[i] != '>' && s[i] != '/' {
			i++
		}
		rawName := s[nameStart:i]
		if rawName == "" || !isXMLNameStart(rawName[0]) || strings.IndexByte(rawName, ':') >= 0 {
			return nil, false
		}
		localName := rawName
		aStart := len(attrBuf)
		selfClose := false
		for {
			for i < n && isXMLSpace(s[i]) {
				i++
			}
			if i >= n {
				return nil, false
			}
			if s[i] == '>' {
				i++
				break
			}
			if s[i] == '/' {
				if i+1 >= n || s[i+1] != '>' {
					return nil, false
				}
				selfClose = true
				i += 2
				break
			}
			kStart := i
			for i < n && !isXMLSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
				i++
			}
			rawKey := s[kStart:i]
			if rawKey == "" || !isXMLNameStart(rawKey[0]) {
				return nil, false
			}
			for i < n && isXMLSpace(s[i]) {
				i++
			}
			if i >= n || s[i] != '=' {
				return nil, false
			}
			i++
			for i < n && isXMLSpace(s[i]) {
				i++
			}
			if i >= n || (s[i] != '"' && s[i] != '\'') {
				return nil, false
			}
			quote := s[i]
			i++
			vStart := i
			qEnd := strings.IndexByte(s[i:], quote)
			if qEnd < 0 {
				return nil, false
			}
			val := s[vStart : vStart+qEnd]
			i += qEnd + 1
			if strings.IndexByte(val, '&') >= 0 || strings.IndexByte(val, '\r') >= 0 {
				return nil, false
			}
			if skip > 0 || len(stack) >= maxDepth {
				continue
			}
			// Match encoding/xml's namespace filtering in parseXMLSlow.
			if rawKey == "xmlns" || strings.HasPrefix(rawKey, "xmlns:") {
				continue
			}
			key := rawKey
			namespaced := false
			if ns, loc, ok := strings.Cut(rawKey, ":"); ok {
				if ns == "xml" {
					if loc == "space" {
						key = "xml:space"
					} else {
						continue
					}
				} else if loc == "href" {
					key = "href"
					namespaced = true
				} else {
					continue
				}
			}
			// Deduplicate within current element's attributes.
			dup := false
			for k := aStart; k < len(attrBuf); k++ {
				if attrBuf[k].name == key {
					if !namespaced {
						attrBuf[k].value = val
					}
					dup = true
					break
				}
			}
			if !dup {
				attrBuf = append(attrBuf, attr{key, val})
			}
		}
		if skip > 0 || len(stack) >= maxDepth {
			attrBuf = attrBuf[:aStart]
			if !selfClose {
				skip++
			}
			continue
		}
		if count++; count > maxElems {
			return nil, false
		}
		var attrs []attr
		if len(attrBuf) > aStart {
			attrs = attrBuf[aStart:len(attrBuf):len(attrBuf)]
		}
		e := &elem{name: localName, attrs: attrs}
		if len(stack) > 0 {
			e.parent = stack[len(stack)-1]
			e.parent.kids = append(e.parent.kids, e)
		} else {
			root = e
		}
		if !selfClose {
			stack = append(stack, e)
			if inText > 0 || e.name == "text" {
				inText++
			}
		} else if len(stack) == 0 {
			return root, true
		}
	}
	if len(stack) > 0 {
		return nil, false
	}
	return root, true
}

func isXMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func isXMLNameStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80
}

// parseXMLSlow parses the document's elements using encoding/xml.
func parseXMLSlow(data []byte) (*elem, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.CharsetReader = charsetReader
	var root *elem
	var stack []*elem
	count, skip := 0, 0
	// inText counts the elements open in a text element, which keep the
	// characters in them.
	inText := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 || len(stack) >= maxDepth {
				skip++
				continue
			}
			if count++; count > maxElems {
				return nil, errors.New("svg: too many elements")
			}
			e := &elem{name: t.Name.Local}
			if len(t.Attr) > 0 {
				e.attrs = make([]attr, 0, len(t.Attr))
			}
			for _, a := range t.Attr {
				// Namespaced attributes belong to editors, but for
				// xlink:href, which href takes precedence over, and
				// xml:space.
				if a.Name.Space == "xml" || a.Name.Space == "http://www.w3.org/XML/1998/namespace" {
					if a.Name.Local == "space" {
						e.setAttr("xml:space", a.Value, false)
					}
					continue
				}
				if a.Name.Space != "" && a.Name.Local != "href" {
					continue
				}
				e.setAttr(a.Name.Local, a.Value, a.Name.Space != "")
			}
			if n := len(stack); n > 0 {
				e.parent = stack[n-1]
				e.parent.kids = append(e.parent.kids, e)
			} else {
				root = e
			}
			stack = append(stack, e)
			if inText > 0 || e.name == "text" {
				inText++
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if inText > 0 {
				inText--
			}
			if len(stack) == 0 {
				return finishDOM(root)
			}
		case xml.CharData:
			n := len(stack)
			switch {
			case skip > 0 || n == 0:
			case stack[n-1].name == "style":
				stack[n-1].text += string(t)
			case inText > 0:
				if count++; count > maxElems {
					return nil, errors.New("svg: too many elements")
				}
				p := stack[n-1]
				p.kids = append(p.kids, &elem{name: "#text", text: string(t), parent: p})
			}
		}
	}
	return finishDOM(root)
}

func finishDOM(root *elem) (*elem, error) {
	if root == nil || root.name != "svg" {
		return nil, errors.New("svg: no svg element")
	}
	return root, nil
}

// charsetReader reads the single-byte encodings old editors declare; other
// encodings are read as UTF-8.
func charsetReader(label string, r io.Reader) (io.Reader, error) {
	switch strings.ToLower(label) {
	case "iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252":
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		return strings.NewReader(b.String()), nil
	}
	return r, nil
}

func walk(e *elem, fn func(*elem)) {
	fn(e)
	for _, k := range e.kids {
		walk(k, fn)
	}
}

// unsupportedElems are the elements whose drawing MyGo leaves out, of
// those that draw where they are. Patterns and filters draw where
// something refers to them: the compiler reports them there.
var unsupportedElems = map[string]bool{
	"image": true, "foreignObject": true, "textPath": true, "video": true, "canvas": true, "iframe": true,
	"animate": true, "animateMotion": true, "animateTransform": true, "animateColor": true, "set": true,
}

// reportElems reports the elements of a document MyGo does not draw.
func reportElems(root *elem, rep *report, images map[*elem]*Doc) {
	walk(root, func(e *elem) {
		if !unsupportedElems[e.name] {
			return
		}
		if d := images[e]; d != nil {
			for _, item := range d.unsupported {
				rep.add(item)
			}
		} else {
			rep.add("<" + e.name + ">")
		}
	})
}
