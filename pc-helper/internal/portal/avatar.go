package portal

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Avatar is a verified image for a single profile, never a browser URL.
type Avatar struct {
	Name string `json:"name"`
	SVG  []byte `json:"svg"`
}

var avatarName = regexp.MustCompile(`^[!-~]{1,16}$`)
var avatarPath = regexp.MustCompile(`^/portraits/v1/[a-f0-9]{64}\.svg$`)

// Avatar is optional. The five /assets/worm-*.svg defaults already ship with
// the desktop. Only the metadata request carries the session credential.
func (c *Client) Avatar(ctx context.Context, token, name string) *Avatar {
	if token == "" || !avatarName.MatchString(name) || strings.Trim(name, ".") == "" {
		return nil
	}
	var meta struct {
		Version int    `json:"avatarApi"`
		Name    string `json:"name"`
		Src     string `json:"src"`
	}
	query := url.Values{"name": {name}}
	if err := c.callQuery(ctx, http.MethodGet, "/api/client/avatar", query, token, nil, &meta); err != nil ||
		meta.Version != 1 || meta.Name != name || !avatarPath.MatchString(meta.Src) {
		return nil
	}
	address := *c.base
	address.Path = meta.Src
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "image/svg+xml")
	res, err := c.http.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	const limit = 64 << 10
	kind, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || kind != "image/svg+xml" || res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || !avatarDrawing(data) {
		return nil
	}
	return &Avatar{Name: name, SVG: data}
}

var avatarPaint = regexp.MustCompile(`^(none|#[a-fA-F0-9]{3,4}|#[a-fA-F0-9]{6}([a-fA-F0-9]{2})?)$`)
var avatarNumber = regexp.MustCompile(`^[-0-9. ]+$`)
var avatarTransform = regexp.MustCompile(`^((translate|scale|rotate)\([-0-9., ]+\) ?)+$`)
var avatarCurve = regexp.MustCompile(`^[MmZzLlHhVvCcSsQqTtAa0-9., -]+$`)

// Only the static geometry emitted by avatar/art.js v1. No scripts, styles,
// links, references, foreign namespaces, instructions or embedded resources.
func avatarDrawing(data []byte) bool {
	const svg = "http://www.w3.org/2000/svg"
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, elements, paths := 0, 0, 0
	for {
		token, err := d.Token()
		if err != nil {
			return err == io.EOF && depth == 0 && paths > 0
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Space != svg || depth >= 16 || elements >= 512 || len(t.Attr) > 16 {
				return false
			}
			if depth == 0 {
				if elements != 0 || t.Name.Local != "svg" {
					return false
				}
			} else {
				switch t.Name.Local {
				case "g", "rect", "ellipse":
				case "path":
					paths++
				default:
					return false
				}
			}
			for _, a := range t.Attr {
				if a.Name.Space != "" {
					return false
				}
				valid := false
				switch a.Name.Local {
				case "xmlns":
					valid = depth == 0 && a.Value == svg
				case "stroke-linejoin", "stroke-linecap":
					valid = a.Value == "round"
				case "fill", "stroke":
					valid = avatarPaint.MatchString(a.Value)
				case "width", "height", "viewBox", "x", "y", "cx", "cy", "rx", "ry", "stroke-width", "stroke-dasharray":
					valid = avatarNumber.MatchString(a.Value)
					if depth == 0 && (a.Name.Local == "width" || a.Name.Local == "height") {
						valid = a.Value == "512"
					}
				case "transform":
					valid = avatarTransform.MatchString(a.Value)
				case "d":
					valid = avatarCurve.MatchString(a.Value)
				}
				if !valid {
					return false
				}
			}
			depth++
			elements++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return false
			}
		default:
			return false
		}
	}
}
