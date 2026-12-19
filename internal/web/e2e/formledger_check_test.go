package e2e

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// tables is the form ledger's three tables, passed so that their check
// can be tried on tables of a test's own.
type tables struct {
	ledger map[string]evidence
	waived map[string]waiver
	notYet []string
	most   int
}

// ledgerProblems is everything wrong with the tables against the screens'
// POST routes and the suite's test functions: each route round-tripped or
// on the list of those not yet, never both; no row, waiver or listed
// route a route no longer registered; every test named one that exists;
// a waiver with its reason and never beside evidence of its side; and the
// list's length its recorded most, which only goes down.
func ledgerProblems(routes []string, tests map[string]facts, tb tables) []string {
	var out []string
	posts := map[string]bool{}
	for _, r := range routes {
		if strings.HasPrefix(r, "POST ") {
			posts[r] = true
		}
	}
	listed := map[string]bool{}
	for _, r := range tb.notYet {
		if listed[r] {
			out = append(out, fmt.Sprintf("%s: listed twice as not yet round-tripped", r))
		}
		listed[r] = true
	}
	for _, r := range slices.Sorted(maps.Keys(posts)) {
		done := complete(tb.ledger[r], tb.waived[r])
		switch {
		case done && listed[r]:
			out = append(out, fmt.Sprintf("%s: round-tripped, still listed as not yet: take it off notYet and lower notYetMost", r))
		case !done && !listed[r]:
			out = append(out, fmt.Sprintf("%s: neither round-tripped nor listed as not yet: a form needs its round trip (roundTrip, formledger_test.go)", r))
		}
	}
	for _, r := range slices.Sorted(maps.Keys(listed)) {
		if !posts[r] {
			out = append(out, fmt.Sprintf("%s: listed as not yet, but no screen registers it", r))
		}
	}
	for _, r := range slices.Sorted(maps.Keys(tb.ledger)) {
		out = append(out, rowProblems(r, posts[r], tests, tb.ledger[r], tb.waived[r])...)
	}
	for _, r := range slices.Sorted(maps.Keys(tb.waived)) {
		out = append(out, waiverProblems(r, posts[r], tb.waived[r])...)
	}
	if len(tb.notYet) != tb.most {
		out = append(out, fmt.Sprintf("notYet holds %d routes, notYetMost says %d: the list only shrinks; lower notYetMost with each route taken off", len(tb.notYet), tb.most))
	}
	return out
}

// complete says whether a route is round-tripped: each side shown by a
// round trip or waived, and at least one shown.
func complete(ev evidence, w waiver) bool {
	accepted := ev.trip && ev.accepted != ""
	refused := ev.trip && ev.refused != ""
	return (accepted || refused) && (accepted || w.accepted != "") && (refused || w.refused != "")
}

func rowProblems(r string, registered bool, tests map[string]facts, ev evidence, w waiver) []string {
	var out []string
	if !registered {
		out = append(out, fmt.Sprintf("%s: in the ledger, but no screen registers it", r))
	}
	if ev.accepted == "" && ev.refused == "" {
		out = append(out, fmt.Sprintf("%s: a ledger row naming no test", r))
	}
	if ev.answered && !ev.trip {
		// The watch takes any 200 as accepted on an answered row; only
		// roundTrip's checks of the result make that 200 evidence.
		out = append(out, fmt.Sprintf("%s: answered without a round trip: a 200 alone shows nothing accepted", r))
	}
	for i, name := range []string{ev.accepted, ev.refused} {
		if name == "" || (i == 1 && name == ev.accepted) {
			continue
		}
		fc, ok := tests[name]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s: names %s, which is no test of the suite", r, name))
		case ev.trip && !fc.trips[r]:
			out = append(out, fmt.Sprintf("%s: names %s for a round trip, which runs no roundTrip of it", r, name))
		case !fc.stack:
			out = append(out, fmt.Sprintf("%s: names %s, which builds no stack, so nothing it sends is watched", r, name))
		}
	}
	if (ev.accepted != "" && w.accepted != "") || (ev.refused != "" && w.refused != "") {
		out = append(out, fmt.Sprintf("%s: a side both shown and waived", r))
	}
	return out
}

func waiverProblems(r string, registered bool, w waiver) []string {
	var out []string
	if !registered {
		out = append(out, fmt.Sprintf("%s: waived, but no screen registers it", r))
	}
	if w.accepted == "" && w.refused == "" {
		out = append(out, fmt.Sprintf("%s: a waiver with no reason", r))
	}
	if w.accepted != "" && w.refused != "" {
		out = append(out, fmt.Sprintf("%s: both sides waived; a form with no answer to show is no form", r))
	}
	return out
}

// facts are what a test function's source shows: the routes of the
// round trips it runs (roundTrip with a trip literal naming the route)
// and whether it builds a stack (calls a new… or stack… function, which
// every stack of the suite comes from), without which the watch never
// checks the rows naming it.
type facts struct {
	trips map[string]bool
	stack bool
}

// suiteTests are the package's test functions with their facts, read from
// its source, so the check does not depend on which tests this run holds
// (the suite runs in parts, scripts/screens-race.sh).
func suiteTests(t *testing.T) map[string]facts {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]facts{}
	fset := token.NewFileSet()
	for _, file := range files {
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				tests[fn.Name.Name] = factsOf(fn)
			}
		}
	}
	return tests
}

// factsOf reads a test function's facts from its body.
func factsOf(fn *ast.FuncDecl) facts {
	fc := facts{trips: map[string]bool{}}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok {
			// The builtin new makes no stack.
			fc.stack = fc.stack || (id.Name != "new" && (strings.HasPrefix(id.Name, "new") || strings.HasPrefix(id.Name, "stack")))
			if id.Name == "roundTrip" {
				for _, arg := range call.Args {
					if route := tripRoute(arg); route != "" {
						fc.trips[route] = true
					}
				}
			}
		}
		return true
	})
	return fc
}

// tripRoute is the route a trip literal names, "" for any other argument.
func tripRoute(arg ast.Expr) string {
	lit, ok := arg.(*ast.CompositeLit)
	if !ok {
		return ""
	}
	if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "trip" {
		return ""
	}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "route" {
			if v, ok := kv.Value.(*ast.BasicLit); ok && v.Kind == token.STRING {
				route, err := strconv.Unquote(v.Value)
				if err == nil {
					return route
				}
			}
		}
	}
	return ""
}

// TestFormLedger: every form the screens send (a POST route of
// routes.go's screenRoutes) is round-tripped against the real API, or on
// the list of those not yet, which only shrinks (PO 2026-12-16: every
// screen has its input and its output). It writes the ledger's summary,
// per module, to the file ERP_FORM_LEDGER names, and logs it.
func TestFormLedger(t *testing.T) {
	for _, p := range ledgerProblems(web.ScreenRoutes(), suiteTests(t), tables{formLedger, waived, notYet, notYetMost}) {
		t.Error(p)
	}
	sum := summary(web.ScreenRoutes())
	t.Log("\n" + sum)
	if path := os.Getenv("ERP_FORM_LEDGER"); path != "" {
		if err := os.WriteFile(path, []byte(sum), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// state is where a route stands in the ledger, for the summary.
func state(r string) string {
	ev, w := formLedger[r], waived[r]
	switch {
	case complete(ev, w):
		return "round-tripped"
	case ev.accepted != "" && ev.refused != "":
		return "sent both, not a round trip"
	case ev.accepted != "":
		return "accepted only"
	case ev.refused != "":
		return "refused only"
	}
	return "not yet"
}

var states = []string{"round-tripped", "sent both, not a round trip", "accepted only", "refused only", "not yet"}

// placed are the routes under no navigation row's path, by the path's
// first segment: the module and group of the screens that link them.
var placed = map[string]string{
	"/approvals":         "approvals",
	"/asset-impairments": "finance / fixed_assets",
	"/carry-forwards":    "finance / close",
	"/company-access":    "administration / access",
	"/material-changes":  "stock / stock_master",
	"/role-assignments":  "administration / access",
}

// moduleOf is the module and group of the navigation row whose path is
// the longest prefix of the route's, "-" for a route under none.
func moduleOf(route string) string {
	_, path, _ := strings.Cut(route, " ")
	first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if m, ok := placed["/"+first]; ok {
		return m
	}
	best, at := "-", 0
	for _, row := range ui.Navigation {
		p := row.Path
		if p == "/" || len(p) <= at || (path != p && !strings.HasPrefix(path, p+"/")) {
			continue
		}
		best, at = strings.TrimPrefix(string(row.Module), "module."), len(p)
		if row.Group != "" {
			best += " / " + strings.TrimPrefix(string(row.Group), "nav.group.")
		}
	}
	return best
}

// summary is the ledger per module and group, then route by route.
func summary(routes []string) string {
	counts := map[string]map[string]int{}
	type line struct{ module, route, state, accepted, refused string }
	var lines []line
	for _, r := range routes {
		if !strings.HasPrefix(r, "POST ") {
			continue
		}
		m, s := moduleOf(r), state(r)
		for _, key := range []string{m, "all"} {
			if counts[key] == nil {
				counts[key] = map[string]int{}
			}
			counts[key][s]++
		}
		lines = append(lines, line{m, r, s, formLedger[r].accepted, formLedger[r].refused})
	}
	var b strings.Builder
	b.WriteString("| module / group | " + strings.Join(states, " | ") + " |\n|---|---|---|---|---|---|\n")
	for _, m := range append(slices.DeleteFunc(slices.Sorted(maps.Keys(counts)), func(m string) bool { return m == "all" }), "all") {
		fmt.Fprintf(&b, "| %s |", m)
		for _, s := range states {
			fmt.Fprintf(&b, " %d |", counts[m][s])
		}
		b.WriteString("\n")
	}
	b.WriteString("\n| module / group | route | state | accepted by | refused by |\n|---|---|---|---|---|\n")
	slices.SortFunc(lines, func(a, b line) int { return cmp.Or(cmp.Compare(a.module, b.module), cmp.Compare(a.route, b.route)) })
	for _, l := range lines {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", l.module, l.route, l.state, l.accepted, l.refused)
	}
	return b.String()
}

// TestFormLedgerCheck: the ledger's check fails both ways, and on every
// other inconsistency, on tables of its own: a form neither
// round-tripped nor listed, one round-tripped and still listed, a list
// grown past its most, and rows, waivers or listed routes that name no
// registered form or no test of the suite.
func TestFormLedgerCheck(t *testing.T) {
	routes := []string{"GET /a", "POST /a", "POST /b"}
	tests := map[string]facts{"TestA": {trips: map[string]bool{"POST /a": true, "POST /gone": true}, stack: true}, "TestQuiet": {}, "TestBrowser": {stack: true}}
	trip := evidence{accepted: "TestA", refused: "TestA", trip: true}
	for _, c := range []struct {
		name string
		tb   tables
		want []string
	}{
		{"every form round-tripped or listed", tables{ledger: map[string]evidence{"POST /a": trip}, notYet: []string{"POST /b"}, most: 1}, nil},
		{"a refusal waived", tables{ledger: map[string]evidence{"POST /a": {accepted: "TestA", trip: true}},
			waived: map[string]waiver{"POST /a": {refused: "a button: nothing typed"}}, notYet: []string{"POST /b"}, most: 1}, nil},
		{"a form neither round-tripped nor listed", tables{ledger: map[string]evidence{"POST /a": trip}},
			[]string{"POST /b: neither round-tripped nor listed"}},
		{"a form sent, not round-tripped, and not listed", tables{ledger: map[string]evidence{"POST /a": trip, "POST /b": {accepted: "TestA", refused: "TestA"}}},
			[]string{"POST /b: neither round-tripped nor listed"}},
		{"a form round-tripped and still listed", tables{ledger: map[string]evidence{"POST /a": trip}, notYet: []string{"POST /a", "POST /b"}, most: 2},
			[]string{"POST /a: round-tripped, still listed as not yet"}},
		{"the list grown past its most", tables{ledger: map[string]evidence{"POST /a": trip}, notYet: []string{"POST /b"}},
			[]string{"notYet holds 1 routes, notYetMost says 0"}},
		{"a route listed twice", tables{notYet: []string{"POST /a", "POST /b", "POST /b"}, most: 3},
			[]string{"POST /b: listed twice"}},
		{"stale rows", tables{ledger: map[string]evidence{"POST /a": trip, "POST /gone": trip}, waived: map[string]waiver{"POST /old": {refused: "r"}},
			notYet: []string{"POST /b", "POST /x"}, most: 2},
			[]string{"POST /x: listed as not yet, but no screen", "POST /gone: in the ledger, but no screen", "POST /old: waived, but no screen"}},
		{"a test that does not exist", tables{ledger: map[string]evidence{"POST /a": {accepted: "TestGone", refused: "TestA", trip: true}}, notYet: []string{"POST /b"}, most: 1},
			[]string{"POST /a: names TestGone, which is no test"}},
		{"a round trip named of a test that runs none of it", tables{ledger: map[string]evidence{"POST /a": trip, "POST /b": {accepted: "TestBrowser", refused: "TestBrowser", trip: true}}},
			[]string{"POST /b: names TestBrowser for a round trip, which runs no roundTrip"}},
		{"a test that sends nothing", tables{ledger: map[string]evidence{"POST /a": trip, "POST /b": {accepted: "TestQuiet"}}, notYet: []string{"POST /b"}, most: 1},
			[]string{"POST /b: names TestQuiet, which builds no stack"}},
		{"an answered row without a round trip", tables{ledger: map[string]evidence{"POST /a": trip, "POST /b": {accepted: "TestA", answered: true}}, notYet: []string{"POST /b"}, most: 1},
			[]string{"POST /b: answered without a round trip"}},
		{"bad rows and waivers", tables{ledger: map[string]evidence{"POST /a": {refused: "TestA", trip: true}, "POST /b": {}},
			waived: map[string]waiver{"POST /a": {refused: "r", accepted: "s"}, "POST /b": {}}, notYet: []string{"POST /b"}, most: 1},
			[]string{"POST /a: a side both shown and waived", "POST /a: both sides waived", "POST /b: a ledger row naming no test", "POST /b: a waiver with no reason"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ledgerProblems(routes, tests, c.tb)
			for _, want := range c.want {
				if !slices.ContainsFunc(got, func(p string) bool { return strings.HasPrefix(p, want) }) {
					t.Errorf("got %q, want a problem beginning %q", got, want)
				}
			}
			if len(got) != len(c.want) {
				t.Errorf("got %d problems %q, want %d", len(got), got, len(c.want))
			}
		})
	}
}
