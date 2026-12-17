package svg

import (
	"encoding/base64"
	"strings"
)

const (
	maxImageDepth       = 4
	maxEmbeddedSVGBytes = 2 << 20
)

// image compiles an <image> element whose href is a self-contained
// data:image/svg+xml URI into a clipped viewport. External and raster
// images are left out and reported in Unsupported.
func (c *compiler) image(e *elem, st *style) []*node {
	href := strings.TrimSpace(e.attrs["href"])
	if !isSVGDataURI(href) {
		return nil
	}
	if !st.visible {
		return nil
	}
	data, ok := decodeSVGDataURI(href)
	if !ok || c.imgDepth >= maxImageDepth {
		c.rep.add("<image>")
		return nil
	}
	subRoot, err := parseXML(data)
	if err != nil {
		c.rep.add("<image>")
		return nil
	}
	subSheet := parseSheets(subRoot, c.rep)
	if subSheet.scheme {
		c.scheme = true
	}
	cascade(subRoot, subSheet, c.dark, c.rep)
	sub := newCompiler(subRoot, c.rep, c.ext)
	sub.budget = c.budget
	sub.dark = c.dark
	sub.imgDepth = c.imgDepth + 1
	// An embedded <image> SVG is a standalone document whose initial
	// color is black, isolated from the host document's currentColor.
	sub.base.color, sub.base.colorSet = black, true
	subDoc := sub.doc()
	c.budget = sub.budget
	c.scheme = c.scheme || sub.scheme
	reportElems(subRoot, c.rep, true)
	if subDoc.root == nil {
		return nil
	}

	x, y := c.length(e, "x", c.vw, 0), c.length(e, "y", c.vh, 0)
	w, wok := parseImageDim(e, "width", c.vw)
	h, hok := parseImageDim(e, "height", c.vh)
	switch {
	case wok && hok:
	case wok && subDoc.w > 0 && subDoc.h > 0:
		h = w * subDoc.h / subDoc.w
	case hok && subDoc.w > 0 && subDoc.h > 0:
		w = h * subDoc.w / subDoc.h
	case !wok && !hok:
		w, h = subDoc.w, subDoc.h
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	parAttr := e.attrs["preserveAspectRatio"]
	par := parseAspect(parAttr)
	if f := strings.Fields(parAttr); len(f) > 0 && f[0] == "defer" && strings.TrimSpace(subRoot.attrs["preserveAspectRatio"]) != "" {
		par = subDoc.par
	}
	inner := &node{
		m:    viewBoxTransform(subDoc.view, par, w, h),
		kids: []*node{subDoc.root},
	}
	c.finish(inner, &c.base)
	var r path
	r.rect(0, 0, w, h, 0, 0)
	clipped := &node{m: translate(x, y), kids: []*node{inner}}
	cs := c.base
	c.finish(clipped, &cs)
	clipped.clip = &clipDef{m: identity, kids: []*node{{m: identity, shape: &shape{path: r}}}}
	clipped.flat = true
	return []*node{clipped}
}

func parseImageDim(e *elem, name string, base float64) (float64, bool) {
	v, ok := e.attrs[name]
	if !ok {
		return 0, false
	}
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "auto") {
		return 0, false
	}
	return parseLength(v, base)
}

// decodeSVGDataURI decodes a data:image/svg+xml URI (base64 or percent-encoded).
func decodeSVGDataURI(uri string) ([]byte, bool) {
	if len(uri) < len("data:") || !strings.EqualFold(uri[:5], "data:") {
		return nil, false
	}
	meta, payload, ok := strings.Cut(uri[5:], ",")
	if !ok {
		return nil, false
	}
	isSVG := false
	isBase64 := false
	i := 0
	for part := range strings.SplitSeq(meta, ";") {
		p := strings.ToLower(strings.TrimSpace(part))
		if i == 0 {
			if p != "image/svg+xml" {
				return nil, false
			}
			isSVG = true
		} else if p == "base64" {
			isBase64 = true
		}
		i++
	}
	if !isSVG {
		return nil, false
	}
	if isBase64 {
		if len(payload) > maxEmbeddedSVGBytes*2 {
			return nil, false
		}
		if strings.IndexByte(payload, '%') >= 0 {
			dec, ok := percentDecode(payload, maxEmbeddedSVGBytes*2)
			if !ok {
				return nil, false
			}
			payload = string(dec)
		}
		var clean strings.Builder
		clean.Grow(len(payload))
		for i := range len(payload) {
			if !isSpace(payload[i]) {
				clean.WriteByte(payload[i])
			}
		}
		s := clean.String()
		if len(s) == 0 {
			return nil, false
		}
		enc := base64.StdEncoding
		if !strings.ContainsRune(s, '=') {
			enc = base64.RawStdEncoding
		}
		out, err := enc.DecodeString(s)
		if err != nil || len(out) == 0 || len(out) > maxEmbeddedSVGBytes {
			return nil, false
		}
		return out, true
	}
	if len(payload) > maxEmbeddedSVGBytes*3 {
		return nil, false
	}
	out, ok := percentDecode(payload, maxEmbeddedSVGBytes)
	if !ok || len(out) == 0 {
		return nil, false
	}
	return out, true
}

func percentDecode(s string, limit int) ([]byte, bool) {
	out := make([]byte, 0, min(len(s), limit))
	for i := 0; i < len(s); i++ {
		if len(out) >= limit {
			return nil, false
		}
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := hexVal(s[i+1])
			lo, ok2 := hexVal(s[i+2])
			if ok1 && ok2 {
				out = append(out, hi<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return out, true
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
