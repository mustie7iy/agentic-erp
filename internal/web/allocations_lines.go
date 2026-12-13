package web

import (
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The lines of the lane's two forms with lines, a new cycle's receivers and
// a key figure's values: read in their order, those ticked to be left out
// dropped, blank ones dropped before a send, numbered again, and drawn back
// with what is wrong with each.

// blankAllocLines is how many empty lines a new form starts with.
const blankAllocLines = 3

// allocLine is one line as typed: its number in the form, its fields by
// name, what is wrong with each, and whether it takes the focus.
type allocLine struct {
	no    int
	v     map[string]string
	errs  map[string]ui.FormSaid
	focus bool
}

// fail records what is wrong with the line's field.
func (l *allocLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]ui.FormSaid{}
	}
	l.errs[field] = ui.FormSaid{Key: k}
}

// blank reports whether the line holds nothing.
func (l allocLine) blank() bool {
	for _, v := range l.v {
		if v != "" {
			return false
		}
	}
	return true
}

// readAllocLines reads a form's lines by their fields (names, the first
// field counting them), at most ui.MaxFormLines.
func readAllocLines(f url.Values, names []string) []allocLine {
	left := map[string]bool{}
	for _, v := range f[ui.FieldLineRemove] {
		left[v] = true
	}
	var lines []allocLine
	for i := range min(len(f[names[0]]), ui.MaxFormLines) {
		if left[strconv.Itoa(i+1)] {
			continue
		}
		l := allocLine{no: len(lines) + 1, v: map[string]string{}}
		for _, name := range names {
			l.v[name] = strings.TrimSpace(nth(f[name], i))
		}
		lines = append(lines, l)
	}
	return lines
}

// allocPad gives lines at least n lines, the new ones empty.
func allocPad(lines []allocLine, n int) []allocLine {
	for len(lines) < n {
		lines = append(lines, allocLine{no: len(lines) + 1, v: map[string]string{}})
	}
	return lines
}

// allocAddLine is lines with one more, empty and taking the focus, while
// the form takes another.
func allocAddLine(lines []allocLine) []allocLine {
	if len(lines) >= ui.MaxFormLines {
		return lines
	}
	return append(lines, allocLine{no: len(lines) + 1, v: map[string]string{}, focus: true})
}

// allocFilled are the lines that hold anything, numbered again.
func allocFilled(lines []allocLine) []allocLine {
	lines = slices.DeleteFunc(lines, allocLine.blank)
	for i := range lines {
		lines[i].no = i + 1
	}
	return lines
}

// allocLinesWrong reports whether any line is wrong.
func allocLinesWrong(lines []allocLine) bool {
	return slices.ContainsFunc(lines, func(l allocLine) bool { return len(l.errs) > 0 })
}

// allocFormLines are the lines as the form draws them.
func allocFormLines(lines []allocLine) []ui.AllocFormLine {
	out := make([]ui.AllocFormLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, ui.AllocFormLine{No: l.no, Values: l.v, Errors: l.errs, Focus: l.focus})
	}
	return out
}

// allocLineField is a line's field the API names in a refusal
// (`receivers[2].percentage`, `lines[0].value`): its list, its index and
// its field.
var allocLineField = regexp.MustCompile(`^([a-z_]+)\[(\d+)\]\.([a-z_]+)`)

// allocLineErrors places the API's field errors of a refusal on the lines
// they name: list is the body's list (receivers, lines), fields maps the
// API's field to the form's. The index is the line's place in the body,
// which sends the filled lines in their order.
func allocLineErrors(lines []allocLine, why ui.FormSaid, errs []string, list string, fields map[string]string) {
	for _, field := range errs {
		m := allocLineField.FindStringSubmatch(field)
		if m == nil || m[1] != list {
			continue
		}
		i, _ := strconv.Atoi(m[2]) // the pattern holds digits alone
		name, ok := fields[m[3]]
		if !ok || i >= len(lines) {
			continue
		}
		if lines[i].errs == nil {
			lines[i].errs = map[string]ui.FormSaid{}
		}
		lines[i].errs[name] = why
	}
}

// allocCodeOptions are a book's codes as a form suggests them, in order.
func allocCodeOptions(b book) []ui.Option {
	out := make([]ui.Option, 0, len(b.ids))
	for code := range b.ids {
		out = append(out, ui.Option{Value: code, Text: code})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return out
}
