package app

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxAvatarSourceBytes = 200 << 10
	maxAvatarBytes       = 60 << 10
	maxAvatarElements    = 1200
	maxAvatarDepth       = 24
)

var (
	avatarURLValueRE = regexp.MustCompile(`(?i)^url\(\s*#[A-Za-z_][A-Za-z0-9_-]*\s*\)$`)
	avatarIDRE       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,64}$`)
	avatarStyleRE    = regexp.MustCompile(`^[A-Za-z0-9#%.,()\s:;-]+$`)
	avatarNumberRE   = regexp.MustCompile(`^-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)
)

var avatarTagNames = map[string]string{
	"svg":            "svg",
	"g":              "g",
	"defs":           "defs",
	"clippath":       "clipPath",
	"mask":           "mask",
	"lineargradient": "linearGradient",
	"radialgradient": "radialGradient",
	"stop":           "stop",
	"circle":         "circle",
	"ellipse":        "ellipse",
	"rect":           "rect",
	"path":           "path",
	"polygon":        "polygon",
	"polyline":       "polyline",
	"line":           "line",
	"title":          "title",
	"desc":           "desc",
}

var avatarAttrNames = map[string]string{
	"viewbox":           "viewBox",
	"width":             "width",
	"height":            "height",
	"fill":              "fill",
	"fill-opacity":      "fill-opacity",
	"fill-rule":         "fill-rule",
	"stroke":            "stroke",
	"stroke-width":      "stroke-width",
	"stroke-linecap":    "stroke-linecap",
	"stroke-linejoin":   "stroke-linejoin",
	"stroke-opacity":    "stroke-opacity",
	"stroke-dasharray":  "stroke-dasharray",
	"stroke-dashoffset": "stroke-dashoffset",
	"stroke-miterlimit": "stroke-miterlimit",
	"opacity":           "opacity",
	"transform":         "transform",
	"cx":                "cx",
	"cy":                "cy",
	"r":                 "r",
	"rx":                "rx",
	"ry":                "ry",
	"x":                 "x",
	"y":                 "y",
	"x1":                "x1",
	"y1":                "y1",
	"x2":                "x2",
	"y2":                "y2",
	"d":                 "d",
	"points":            "points",
	"offset":            "offset",
	"stop-color":        "stop-color",
	"stop-opacity":      "stop-opacity",
	"clip-path":         "clip-path",
	"clip-rule":         "clip-rule",
	"clippathunits":     "clipPathUnits",
	"mask":              "mask",
	"maskunits":         "maskUnits",
	"maskcontentunits":  "maskContentUnits",
	"id":                "id",
	"gradientunits":     "gradientUnits",
	"gradienttransform": "gradientTransform",
	"spreadmethod":      "spreadMethod",
	"fx":                "fx",
	"fy":                "fy",
	"fr":                "fr",
	"style":             "style",
}

func normalizeAvatarViewBox(raw string) (string, bool) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ','
	})
	if len(fields) != 4 {
		return "", false
	}
	values := make([]string, 4)
	numbers := make([]float64, 4)
	for i, field := range fields {
		if !avatarNumberRE.MatchString(field) {
			return "", false
		}
		value, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return "", false
		}
		numbers[i] = value
		values[i] = strconv.FormatFloat(value, 'f', -1, 64)
	}
	if numbers[2] <= 0 || numbers[3] <= 0 || numbers[2] > 10000 || numbers[3] > 10000 {
		return "", false
	}
	return strings.Join(values, " "), true
}

func parseAvatarDimension(raw string) (float64, bool) {
	value := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), "px")
	if value == "" || !avatarNumberRE.MatchString(value) {
		return 0, false
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || number <= 0 || number > 10000 {
		return 0, false
	}
	return number, true
}

func sanitizeAvatarAttr(name, raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" || !utf8.ValidString(value) {
		return "", false
	}
	limit := 1000
	switch name {
	case "d", "points":
		limit = 20000
	case "style":
		limit = 500
	}
	if len(value) > limit {
		return "", false
	}
	for _, r := range value {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return "", false
		}
	}
	switch name {
	case "viewBox":
		return normalizeAvatarViewBox(value)
	case "id":
		if !avatarIDRE.MatchString(value) {
			return "", false
		}
		return value, true
	case "style":
		if !avatarStyleRE.MatchString(value) {
			return "", false
		}
	}
	compact := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r':
			return -1
		default:
			return r
		}
	}, strings.ToLower(value))
	for _, blocked := range []string{"javascript:", "vbscript:", "data:", "@import", "expression", "behavior", "-moz-binding", "<", ">"} {
		if strings.Contains(compact, blocked) {
			return "", false
		}
	}
	if strings.Contains(compact, "url(") && !avatarURLValueRE.MatchString(value) {
		return "", false
	}
	return value, true
}

func sanitizeAvatarSVG(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxAvatarSourceBytes || !utf8.ValidString(raw) {
		return "", false
	}
	decoder := xml.NewDecoder(strings.NewReader(raw))
	var out bytes.Buffer
	encoder := xml.NewEncoder(&out)
	rootSeen := false
	rootClosed := false
	skipDepth := 0
	elements := 0
	var stack []string
	rootViewBox := ""
	rootWidth, rootHeight := 0.0, 0.0

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", false
		}
		switch token := token.(type) {
		case xml.StartElement:
			if rootClosed {
				return "", false
			}
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			tag, ok := avatarTagNames[strings.ToLower(token.Name.Local)]
			if !ok {
				if !rootSeen {
					return "", false
				}
				skipDepth = 1
				continue
			}
			if rootSeen && tag == "svg" {
				skipDepth = 1
				continue
			}
			elements++
			if elements > maxAvatarElements || len(stack)+1 > maxAvatarDepth {
				return "", false
			}
			if !rootSeen {
				if tag != "svg" {
					return "", false
				}
				rootSeen = true
				var attrs []xml.Attr
				for _, attr := range token.Attr {
					if attr.Name.Space == "xmlns" || strings.EqualFold(attr.Name.Local, "xmlns") {
						continue
					}
					name, ok := avatarAttrNames[strings.ToLower(attr.Name.Local)]
					if !ok {
						continue
					}
					value, ok := sanitizeAvatarAttr(name, attr.Value)
					if !ok {
						continue
					}
					switch name {
					case "viewBox":
						rootViewBox = value
					case "width":
						if number, ok := parseAvatarDimension(value); ok {
							rootWidth = number
						}
					case "height":
						if number, ok := parseAvatarDimension(value); ok {
							rootHeight = number
						}
					default:
						attrs = append(attrs, xml.Attr{Name: xml.Name{Local: name}, Value: value})
					}
				}
				if rootViewBox == "" && rootWidth > 0 && rootHeight > 0 {
					rootViewBox = fmt.Sprintf("0 0 %s %s", strconv.FormatFloat(rootWidth, 'f', -1, 64), strconv.FormatFloat(rootHeight, 'f', -1, 64))
				}
				if rootViewBox == "" {
					rootViewBox = "0 0 120 120"
				}
				rootAttrs := []xml.Attr{
					{Name: xml.Name{Local: "xmlns"}, Value: "http://www.w3.org/2000/svg"},
					{Name: xml.Name{Local: "viewBox"}, Value: rootViewBox},
					{Name: xml.Name{Local: "width"}, Value: "120"},
					{Name: xml.Name{Local: "height"}, Value: "120"},
				}
				rootAttrs = append(rootAttrs, attrs...)
				if err := encoder.EncodeToken(xml.StartElement{Name: xml.Name{Local: "svg"}, Attr: rootAttrs}); err != nil {
					return "", false
				}
				stack = append(stack, "svg")
				continue
			}
			var attrs []xml.Attr
			for _, attr := range token.Attr {
				if attr.Name.Space == "xmlns" || strings.EqualFold(attr.Name.Local, "xmlns") {
					continue
				}
				name, ok := avatarAttrNames[strings.ToLower(attr.Name.Local)]
				if !ok {
					continue
				}
				value, ok := sanitizeAvatarAttr(name, attr.Value)
				if !ok {
					continue
				}
				attrs = append(attrs, xml.Attr{Name: xml.Name{Local: name}, Value: value})
			}
			if err := encoder.EncodeToken(xml.StartElement{Name: xml.Name{Local: tag}, Attr: attrs}); err != nil {
				return "", false
			}
			stack = append(stack, tag)
		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if len(stack) == 0 {
				return "", false
			}
			tag := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if err := encoder.EncodeToken(xml.EndElement{Name: xml.Name{Local: tag}}); err != nil {
				return "", false
			}
			if len(stack) == 0 {
				rootClosed = true
			}
		case xml.CharData:
			if skipDepth > 0 || len(stack) == 0 {
				continue
			}
			current := stack[len(stack)-1]
			if current != "title" && current != "desc" {
				continue
			}
			text := strings.TrimSpace(string(token))
			if text == "" {
				continue
			}
			runes := []rune(text)
			if len(runes) > 160 {
				runes = runes[:160]
			}
			if err := encoder.EncodeToken(xml.CharData(string(runes))); err != nil {
				return "", false
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
		}
	}
	if !rootSeen || !rootClosed || len(stack) != 0 || skipDepth != 0 {
		return "", false
	}
	if err := encoder.Flush(); err != nil {
		return "", false
	}
	result := strings.TrimSpace(out.String())
	if result == "" || len(result) > maxAvatarBytes {
		return "", false
	}
	return result, true
}

func (a *app) updateAvatar(r *http.Request, u actor) (any, error) {
	var in struct {
		Avatar string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	avatar := ""
	if strings.TrimSpace(in.Avatar) != "" {
		var ok bool
		avatar, ok = sanitizeAvatarSVG(in.Avatar)
		if !ok {
			return nil, bad("头像 SVG 无效，请重新生成")
		}
	}
	if err := a.db.Model(&User{}).Where("id = ?", u.ID).Update("avatar", avatar).Error; err != nil {
		return nil, err
	}
	return object{"avatar": avatar}, nil
}
