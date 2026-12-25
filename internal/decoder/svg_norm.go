package decoder

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	svgMaxNodes     = 200_000
	svgMaxNestDepth = 256
)

// validateSVGLimits streams the XML token structure of an SVG and rejects pathological
// DoS payloads exceeding svgMaxNodes elements or svgMaxNestDepth nesting depth BEFORE
// full DOM construction or vector rasterization.
func validateSVGLimits(data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	nodes := 0
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return nil // let ui.ParseSVG report syntax errors normally
		}
		switch tok.(type) {
		case xml.StartElement:
			nodes++
			depth++
			if nodes > svgMaxNodes {
				return fmt.Errorf("svg: element count exceeds safe limit (%d)", svgMaxNodes)
			}
			if depth > svgMaxNestDepth {
				return fmt.Errorf("svg: XML nesting depth exceeds safe limit (%d)", svgMaxNestDepth)
			}
		case xml.EndElement:
			if depth > 0 {
				depth--
			}
		}
	}
}

type svgNormNode struct {
	name    string
	attrs   [][2]string
	kids    []*svgNormNode
	text    string
	isText  bool
	hasText bool
}

var svgTextOnlyUnsupportedProps = map[string]bool{
	"text-decoration": true,
	"word-spacing":    true,
	"writing-mode":    true,
	"baseline-shift":  true,
	"font-variant":    true,
	"font-stretch":    true,
	"textlength":      true,
	"lengthadjust":    true,
}

var svgIgnorableMetaElems = map[string]bool{
	"metadata":  true,
	"namedview": true,
	"grid":      true,
	"guide":     true,
	"perspective": true,
}

// normalizeSVGData preprocesses real-world Inkscape / Illustrator / Figma SVGs so that:
//  1. Benign editor metadata (<sodipodi:namedview>, <metadata>) and dead text CSS on path-only groups
//     (e.g. Inkscape's `word-spacing:0px` on path-converted label groups) never trigger false unsupported warnings.
//  2. Zero-unit CSS defaults (`0px`, `0pt`, `0em`, `0%`, `100%`) are normalized to canonical SVG values.
//  3. Inline CSS `style="transform: ..."` declarations are lifted to SVG `transform="..."` attributes so they render.
func normalizeSVGData(data []byte) []byte {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(charset)) {
		case "iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252":
			raw, err := io.ReadAll(input)
			if err != nil {
				return nil, err
			}
			var sb strings.Builder
			sb.Grow(len(raw))
			for _, b := range raw {
				sb.WriteRune(rune(b))
			}
			return strings.NewReader(sb.String()), nil
		default:
			return input, nil
		}
	}

	var root *svgNormNode
	var stack []*svgNormNode
	skipDepth := 0
	inTextDepth := 0
	nodeCount := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return data
		}
		switch t := tok.(type) {
		case xml.StartElement:
			nodeCount++
			if nodeCount > svgMaxNodes || len(stack)+skipDepth >= svgMaxNestDepth {
				return data
			}
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			local := t.Name.Local
			if (t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" && local != "svg") || svgIgnorableMetaElems[strings.ToLower(local)] {
				skipDepth = 1
				continue
			}

			node := &svgNormNode{
				name:  local,
				attrs: make([][2]string, 0, len(t.Attr)),
			}
			seenHref := false
			var xlinkHref string
			for _, a := range t.Attr {
				if a.Name.Local == "xmlns" || a.Name.Space == "xmlns" {
					continue
				}
				if a.Name.Space == "xml" || a.Name.Space == "http://www.w3.org/XML/1998/namespace" {
					if a.Name.Local == "space" {
						node.attrs = append(node.attrs, [2]string{"xml:space", a.Value})
					}
					continue
				}
				if a.Name.Space != "" {
					if a.Name.Local == "href" {
						xlinkHref = a.Value
					}
					continue
				}
				if a.Name.Local == "href" {
					seenHref = true
				}
				node.attrs = append(node.attrs, [2]string{a.Name.Local, a.Value})
			}
			if !seenHref && xlinkHref != "" {
				node.attrs = append(node.attrs, [2]string{"href", xlinkHref})
			}

			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.kids = append(parent.kids, node)
			} else {
				root = node
			}
			stack = append(stack, node)
			if inTextDepth > 0 || local == "text" || local == "tspan" || local == "textPath" {
				inTextDepth++
			}
		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if inTextDepth > 0 {
				inTextDepth--
			}
			if len(stack) == 0 && root != nil {
				goto parsed
			}
		case xml.CharData:
			if skipDepth > 0 || len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			if top.name == "style" {
				top.text += string(t)
			} else if inTextDepth > 0 {
				top.kids = append(top.kids, &svgNormNode{isText: true, text: string(t)})
			}
		}
	}

parsed:
	if root == nil || root.name != "svg" {
		return data
	}

	markHasTextSubtree(root)
	normalizeSVGNodeTree(root)

	var out bytes.Buffer
	out.Grow(len(data))
	writeSVGNodeXML(&out, root, true)
	return out.Bytes()
}

func markHasTextSubtree(n *svgNormNode) bool {
	if n == nil {
		return false
	}
	if n.isText {
		return strings.TrimSpace(n.text) != ""
	}
	has := n.name == "text" || n.name == "tspan" || n.name == "textPath"
	for _, k := range n.kids {
		if markHasTextSubtree(k) {
			has = true
		}
	}
	n.hasText = has
	return has
}

func normalizeSVGNodeTree(n *svgNormNode) {
	if n == nil || n.isText {
		return
	}
	if n.name == "style" && n.text != "" {
		n.text = normalizeCSSStyleSheet(n.text)
	}

	var liftedTransform string
	filtered := n.attrs[:0]
	for _, kv := range n.attrs {
		k, v := kv[0], kv[1]
		kl := strings.ToLower(k)
		if !n.hasText && svgTextOnlyUnsupportedProps[kl] {
			continue
		}
		if nv, drop := normalizeSingleSVGProp(kl, v, n.hasText); drop {
			continue
		} else {
			v = nv
		}
		if kl == "style" {
			var cleanStyle string
			cleanStyle, liftedTransform = normalizeInlineStyleAttr(v, n.hasText, true)
			if cleanStyle == "" {
				continue
			}
			v = cleanStyle
		}
		filtered = append(filtered, [2]string{k, v})
	}
	n.attrs = filtered

	if liftedTransform != "" {
		merged := false
		for i := range n.attrs {
			if n.attrs[i][0] == "transform" {
				existing := strings.TrimSpace(n.attrs[i][1])
				if existing == "" {
					n.attrs[i][1] = liftedTransform
				} else {
					n.attrs[i][1] = existing + " " + liftedTransform
				}
				merged = true
				break
			}
		}
		if !merged {
			n.attrs = append(n.attrs, [2]string{"transform", liftedTransform})
		}
	}

	for _, k := range n.kids {
		normalizeSVGNodeTree(k)
	}
}

func normalizeInlineStyleAttr(style string, hasText, liftTransform bool) (cleaned string, liftedTransform string) {
	parts := splitCSSDecls(style)
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		colon := strings.IndexByte(part, ':')
		if colon <= 0 {
			continue
		}
		name := strings.TrimSpace(part[:colon])
		val := strings.TrimSpace(part[colon+1:])
		if len(val) >= len("!important") {
			// Scan case-insensitively on raw ASCII bytes so non-ASCII runes whose lowercase
			// UTF-8 length differs never shift the slice index.
			for i := 0; i+len("!important") <= len(val); i++ {
				if strings.EqualFold(val[i:i+len("!important")], "!important") {
					val = strings.TrimSpace(val[:i])
					break
				}
			}
		}
		nl := strings.ToLower(name)
		if strings.HasPrefix(nl, "-inkscape-") || strings.HasPrefix(nl, "-sodipodi-") {
			continue
		}
		if nl == "transform" {
			tf := cssTransformToSVG(val)
			if liftTransform {
				if tf != "" {
					if liftedTransform == "" {
						liftedTransform = tf
					} else {
						liftedTransform += " " + tf
					}
				}
				continue
			}
			if tf != "" {
				kept = append(kept, name+":"+tf)
			} else if strings.EqualFold(strings.TrimSpace(val), "none") {
				kept = append(kept, name+":none")
			}
			continue
		}
		nv, drop := normalizeSingleSVGProp(nl, val, hasText)
		if drop {
			continue
		}
		kept = append(kept, name+":"+nv)
	}
	return strings.Join(kept, ";"), liftedTransform
}

func normalizeCSSStyleSheet(sheet string) string {
	// Normalize zero-unit defaults inside `{ ... }` blocks without disturbing selectors or media rules.
	var out strings.Builder
	out.Grow(len(sheet))
	i := 0
	for i < len(sheet) {
		open := strings.IndexByte(sheet[i:], '{')
		if open < 0 {
			out.WriteString(sheet[i:])
			break
		}
		open += i
		out.WriteString(sheet[i : open+1])
		depth := 1
		j := open + 1
		hasNested := false
		for j < len(sheet) && depth > 0 {
			switch sheet[j] {
			case '{':
				depth++
				hasNested = true
			case '}':
				depth--
			}
			j++
		}
		inner := sheet[open+1 : max(j-1, open+1)]
		if hasNested {
			out.WriteString(normalizeCSSStyleSheet(inner))
		} else {
			cleaned, _ := normalizeInlineStyleAttr(inner, true, false)
			out.WriteString(cleaned)
		}
		if j <= len(sheet) && depth == 0 {
			out.WriteByte('}')
		}
		i = j
	}
	return out.String()
}

func normalizeSingleSVGProp(nameLower, val string, hasText bool) (newVal string, drop bool) {
	v := strings.TrimSpace(val)
	if v == "" {
		return "", true
	}
	if !hasText && svgTextOnlyUnsupportedProps[nameLower] {
		return "", true
	}
	switch nameLower {
	case "word-spacing", "baseline-shift":
		if isCSSZeroLength(v) {
			return "0", false
		}
	case "font-stretch":
		vl := strings.ToLower(v)
		if vl == "100%" || vl == "normal" {
			return "normal", false
		}
	}
	return v, false
}

func isCSSZeroLength(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	for _, unit := range []string{"px", "pt", "pc", "mm", "cm", "in", "em", "rem", "ex", "ch", "%"} {
		if strings.HasSuffix(s, unit) {
			s = strings.TrimSpace(strings.TrimSuffix(s, unit))
			break
		}
	}
	if s == "" {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && f == 0
}

func cssTransformToSVG(val string) string {
	s := strings.TrimSpace(val)
	sl := strings.ToLower(s)
	if s == "" || sl == "none" || sl == "initial" || sl == "unset" {
		return ""
	}
	// Strip CSS length/angle units (`px`, `deg`) inside transform function argument lists for SVG 1.1 compatibility.
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	for i < len(s) {
		if (s[i] >= '0' && s[i] <= '9') || s[i] == '.' {
			j := i
			for j < len(s) && ((s[j] >= '0' && s[j] <= '9') || s[j] == '.' || s[j] == 'e' || s[j] == 'E' || ((s[j] == '+' || s[j] == '-') && (s[j-1] == 'e' || s[j-1] == 'E'))) {
				j++
			}
			out.WriteString(s[i:j])
			rest := strings.ToLower(s[j:])
			switch {
			case strings.HasPrefix(rest, "deg"):
				j += 3
			case strings.HasPrefix(rest, "px"):
				j += 2
			}
			i = j
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return strings.TrimSpace(out.String())
}

func splitCSSDecls(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func writeSVGNodeXML(buf *bytes.Buffer, n *svgNormNode, isRoot bool) {
	if n == nil {
		return
	}
	if n.isText {
		_ = xml.EscapeText(buf, []byte(n.text))
		return
	}
	buf.WriteByte('<')
	buf.WriteString(n.name)
	if isRoot {
		buf.WriteString(` xmlns="http://www.w3.org/2000/svg"`)
	}
	for _, kv := range n.attrs {
		buf.WriteByte(' ')
		buf.WriteString(kv[0])
		buf.WriteString(`="`)
		writeEscapedAttr(buf, kv[1])
		buf.WriteByte('"')
	}
	if len(n.kids) == 0 && n.text == "" {
		buf.WriteString("/>")
		return
	}
	buf.WriteByte('>')
	if n.text != "" {
		_ = xml.EscapeText(buf, []byte(n.text))
	}
	for _, k := range n.kids {
		writeSVGNodeXML(buf, k, false)
	}
	buf.WriteString("</")
	buf.WriteString(n.name)
	buf.WriteByte('>')
}

func writeEscapedAttr(buf *bytes.Buffer, v string) {
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '"':
			buf.WriteString("&quot;")
		default:
			buf.WriteByte(v[i])
		}
	}
}
