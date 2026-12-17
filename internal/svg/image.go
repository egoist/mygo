package svg

import (
	"encoding/base64"
	"net/url"
	"strings"
)

// embeddedSVGs compiles each distinct SVG data URL once. Each image is
// a separate document. Its own image references remain unsupported.
func embeddedSVGs(root *elem, ext *extras) map[*elem]*Doc {
	const maxImageURLBytes = 4 << 20
	bytesLeft, nodesLeft := maxImageURLBytes, maxCompiledNodes
	var images map[*elem]*Doc
	var cache map[string]*Doc
	walk(root, func(e *elem) {
		if e.name != "image" {
			return
		}
		href := strings.TrimSpace(e.attrs["href"])
		d, known := cache[href]
		if !known {
			if len(href) > bytesLeft || nodesLeft <= 0 {
				return
			}
			meta, payload, ok := strings.Cut(href, ",")
			media, params, _ := strings.Cut(meta, ";")
			if !ok || !strings.EqualFold(media, "data:image/svg+xml") {
				return
			}
			bytesLeft -= len(href)
			d = decodeSVGImage(params, payload, ext, nodesLeft)
			if cache == nil {
				cache = make(map[string]*Doc)
			}
			cache[href] = d
			if d != nil {
				nodesLeft -= d.cost
			}
		}
		if d != nil {
			if images == nil {
				images = make(map[*elem]*Doc)
			}
			images[e] = d
		}
	})
	return images
}

func decodeSVGImage(params, payload string, ext *extras, budget int) *Doc {
	// PathUnescape preserves literal '+' in XML and base64 data.
	decoded, err := url.PathUnescape(payload)
	if err != nil {
		return nil
	}
	var data []byte
	encoding := params[strings.LastIndexByte(params, ';')+1:]
	if strings.EqualFold(encoding, "base64") {
		data, err = base64.StdEncoding.DecodeString(decoded)
		if err != nil {
			return nil
		}
	} else {
		data = []byte(decoded)
	}
	root, err := parseXML(data)
	if err != nil {
		return nil
	}
	// SVGs need an intrinsic ratio for this image fitting path.
	_, hasViewBox := parseViewBox(root.attrs["viewBox"])
	w, hasWidth := absLength(root.attrs["width"])
	h, hasHeight := absLength(root.attrs["height"])
	if (hasWidth && w <= 0) || (hasHeight && h <= 0) || (!hasViewBox && !(hasWidth && hasHeight)) {
		return nil
	}
	return compileStyled(root, ext, nil, budget, true)
}
