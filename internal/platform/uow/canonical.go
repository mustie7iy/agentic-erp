package uow

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// canonicalJSON is body with its insignificant whitespace removed and each
// object's members in the byte order of their keys as sent, so that two
// encodings of one JSON value differing only in those compare equal
// (ADR-0008, as built: a free-form object encoded from a map). Nothing
// else is normalised: a string or a number keeps its bytes as sent (no
// unescaping, no float64 round trip), so "1" and "1.0", or two large
// integers a float64 cannot tell apart, stay different. It answers false
// for a body that is not JSON and for one with an object that names a key
// twice, which a decoder reads as its last member: such a body is compared
// by its bytes, as before.
func canonicalJSON(body []byte) ([]byte, bool) {
	if !json.Valid(body) { // an empty body is not JSON either
		return nil, false
	}
	c := canonical{in: body}
	out := c.value(make([]byte, 0, len(body)))
	return out, !c.twice
}

// canonicalOf is the canonical form of a body sent as JSON (a JSON or
// +json media type); false for any other.
func canonicalOf(contentType string, body []byte) ([]byte, bool) {
	if !jsonMedia(contentType) {
		return nil, false
	}
	return canonicalJSON(body)
}

// canonical reads a body json.Valid has accepted, so it checks no syntax:
// every byte it expects is there.
type canonical struct {
	in    []byte
	at    int
	twice bool // an object named a key twice
}

// member is an object's member: its key's bytes as sent (quotes
// included) and its value, canonical.
type member struct {
	key, value []byte
}

func (c *canonical) space() {
	for c.at < len(c.in) && strings.IndexByte(" \t\r\n", c.in[c.at]) >= 0 {
		c.at++
	}
}

// value appends the value at c.at, canonical, to out.
func (c *canonical) value(out []byte) []byte {
	c.space()
	switch c.in[c.at] {
	case '{':
		return c.object(out)
	case '[':
		return c.array(out)
	case '"':
		return append(out, c.str()...)
	}
	start := c.at // a number, true, false or null: up to the next delimiter
	for c.at < len(c.in) && strings.IndexByte(",]} \t\r\n", c.in[c.at]) < 0 {
		c.at++
	}
	return append(out, c.in[start:c.at]...)
}

// str is the string at c.at as sent, quotes included.
func (c *canonical) str() []byte {
	start := c.at
	for c.at++; c.in[c.at] != '"'; c.at++ {
		if c.in[c.at] == '\\' {
			c.at++ // the escaped byte, which may be a quote
		}
	}
	c.at++
	return c.in[start:c.at]
}

func (c *canonical) array(out []byte) []byte {
	out = append(out, '[')
	c.at++
	c.space()
	for first := true; c.in[c.at] != ']'; first = false {
		if !first {
			out = append(out, ',')
			c.at++ // the comma
		}
		out = c.value(out)
		c.space()
	}
	c.at++
	return append(out, ']')
}

func (c *canonical) object(out []byte) []byte {
	var members []member
	names := map[string]bool{}
	c.at++
	c.space()
	for c.in[c.at] != '}' {
		if len(members) > 0 {
			c.at++ // the comma
			c.space()
		}
		key := c.str()
		name := keyName(key)
		c.twice = c.twice || names[name]
		names[name] = true
		c.space()
		c.at++ // the colon
		members = append(members, member{key: key, value: c.value(nil)})
		c.space()
	}
	c.at++
	slices.SortFunc(members, func(a, b member) int { return bytes.Compare(a.key, b.key) })
	out = append(out, '{')
	for i, m := range members {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(append(append(out, m.key...), ':'), m.value...)
	}
	return append(out, '}')
}

// keyName is the key a decoder reads from its bytes as sent: "a" and
// "\u0061" name one key.
func keyName(key []byte) string {
	if bytes.IndexByte(key, '\\') < 0 {
		return string(key[1 : len(key)-1])
	}
	var name string
	_ = json.Unmarshal(key, &name) // a string json.Valid accepted always decodes
	return name
}
