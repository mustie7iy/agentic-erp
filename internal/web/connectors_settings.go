package web

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/go-faster/jx"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A connector's settings as its forms type them (ui/connectors_settings.go
// names each kind's): read from the API's JSON into a field each, and
// written back from what was typed. Settings that the fields cannot hold
// exactly (a key or a shape the form does not know, a value that would
// not be written back the same, a kind without fields) are typed as
// JSON, so an edit never drops or changes what it does not show. The
// workspace checks only what it must to write JSON (a whole number, a
// "code = value" line, a JSON object); every rule of the settings is the
// API's.

// connValuesOf are the settings as the kind's fields hold them, by field
// name; fits is false when they do not fit the fields exactly, or the
// kind has none.
func connValuesOf(kind string, settings map[string]jx.Raw) (values map[string]string, fits bool) {
	spec := ui.ConnSettingsOf(kind)
	if spec == nil {
		return nil, false
	}
	values = map[string]string{}
	for key, raw := range settings {
		i := slices.IndexFunc(spec, func(s ui.ConnSetting) bool { return s.Key == key })
		if i < 0 {
			return nil, false
		}
		values[ui.FieldConnSetting+key] = connValueOf(spec[i], raw)
	}
	back, errs := connSettingsFrom(spec, values)
	return values, len(errs) == 0 && connSame(back, settings)
}

// connValueOf is one setting's value as its field writes it, "" when it
// is not of the field's shape (which connValuesOf's round trip then
// finds).
func connValueOf(s ui.ConnSetting, raw jx.Raw) string {
	switch s.Shape {
	case ui.ConnNumber:
		var n int64
		_ = json.Unmarshal(raw, &n) // not a whole number: 0, which the round trip tells from what was stored
		return strconv.FormatInt(n, 10)
	case ui.ConnCodes:
		var list []string
		_ = json.Unmarshal(raw, &list) // not a list of strings: none, as above
		return strings.Join(list, ", ")
	case ui.ConnPairs:
		var pairs map[string]string
		_ = json.Unmarshal(raw, &pairs) // not codes with a string each: none, as above
		return connLines(pairs, func(v string) string { return v })
	case ui.ConnLists:
		var lists map[string][]string
		_ = json.Unmarshal(raw, &lists) // not codes with a list each: none, as above
		return connLines(lists, func(v []string) string { return strings.Join(v, ", ") })
	}
	var text string
	_ = json.Unmarshal(raw, &text) // not a string: "", as above
	return text
}

// connLines are codes with a value each as the form writes them: one
// "code = value" a line, by code.
func connLines[V any](m map[string]V, text func(V) string) string {
	lines := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		lines = append(lines, k+" = "+text(m[k]))
	}
	return strings.Join(lines, "\n")
}

// connSame is whether two settings hold the same JSON values, whatever
// their spacing and order.
func connSame(a, b map[string]jx.Raw) bool {
	return reflect.DeepEqual(connDecoded(a), connDecoded(b))
}

// connDecoded are settings decoded, each value as encoding/json reads it.
func connDecoded(m map[string]jx.Raw) map[string]any {
	out := make(map[string]any, len(m))
	for k, raw := range m {
		var v any
		_ = json.Unmarshal(raw, &v) // the API's JSON, or the workspace's own: valid either way
		out[k] = v
	}
	return out
}

// connSettingsFrom are the settings typed in the kind's fields, a field
// left empty left out; errs says what could not be written, by field.
func connSettingsFrom(spec []ui.ConnSetting, values map[string]string) (map[string]jx.Raw, map[string]ui.ConnSaid) {
	settings, errs := map[string]jx.Raw{}, map[string]ui.ConnSaid{}
	for _, s := range spec {
		name := ui.FieldConnSetting + s.Key
		typed := strings.TrimSpace(values[name])
		if typed == "" {
			continue
		}
		v, wrong := connTypedValue(s.Shape, typed)
		if wrong != "" {
			errs[name] = ui.ConnSaid{Key: wrong}
			continue
		}
		raw, _ := json.Marshal(v) // a string, an integer, a list or a map of strings: always encodes
		settings[s.Key] = raw
	}
	return settings, errs
}

// connTypedValue is a typed value as its shape writes it in JSON, or
// what is wrong with it.
func connTypedValue(shape int, typed string) (any, i18n.Key) {
	switch shape {
	case ui.ConnNumber:
		n, err := strconv.ParseInt(typed, 10, 64)
		if err != nil {
			return nil, i18n.ConnNumberInvalid
		}
		return n, ""
	case ui.ConnCodes:
		return connCodes(typed), ""
	case ui.ConnPairs:
		return connPairs(typed, func(v string) (string, bool) { return v, true })
	case ui.ConnLists:
		return connPairs(typed, func(v string) ([]string, bool) { list := connCodes(v); return list, len(list) > 0 })
	}
	return typed, ""
}

// connCodes are codes typed apart by commas or spaces.
func connCodes(typed string) []string {
	return strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
}

// connPairs are codes with a value each, one "code = value" a line (a
// blank line left out), the value read by value; a line that is not one,
// or a code typed twice, is what is wrong.
func connPairs[V any](typed string, value func(string) (V, bool)) (any, i18n.Key) {
	out := map[string]V{}
	for line := range strings.Lines(typed) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, cut := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		val, ok := value(v)
		if _, twice := out[k]; !cut || k == "" || v == "" || !ok || twice {
			return nil, i18n.ConnPairsInvalid
		}
		out[k] = val
	}
	return out, ""
}

// connJSONFrom are the settings typed as JSON: an object, {} when nothing
// was typed; otherwise what is wrong.
func connJSONFrom(typed string) (map[string]jx.Raw, i18n.Key) {
	if strings.TrimSpace(typed) == "" {
		return map[string]jx.Raw{}, ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(typed), &m) != nil || m == nil {
		return nil, i18n.ConnJSONInvalid
	}
	out := make(map[string]jx.Raw, len(m))
	for k, v := range m {
		out[k] = jx.Raw(v)
	}
	return out, ""
}

// connJSONOf are settings as JSON, their keys in order: on one line for
// the connector's page, indented for its form.
func connJSONOf(settings map[string]jx.Raw, indented bool) string {
	m := make(map[string]json.RawMessage, len(settings))
	for k, v := range settings {
		m[k] = json.RawMessage(v)
	}
	b, _ := json.Marshal(m) // the API's JSON values: always encode
	if indented {
		b, _ = json.MarshalIndent(m, "", "  ") // as above
	}
	return string(b)
}

// connShownOf are the settings as the connector's page shows them: a
// fact each where the kind's fields hold them, else their JSON on one
// line.
func connShownOf(kind string, settings map[string]jx.Raw) ([]ui.ConnShown, string) {
	values, fits := connValuesOf(kind, settings)
	if !fits {
		return nil, connJSONOf(settings, false)
	}
	var out []ui.ConnShown
	for _, s := range ui.ConnSettingsOf(kind) {
		if v, ok := values[ui.FieldConnSetting+s.Key]; ok {
			out = append(out, ui.ConnShown{Label: s.Label, Value: strings.ReplaceAll(v, "\n", "; ")})
		}
	}
	return out, ""
}
