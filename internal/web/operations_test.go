package web

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// specOperation is what the contract says of an operation that the
// workspace's inventory is held to.
type specOperation struct {
	ID                string            `yaml:"operationId"`
	Permission        string            `yaml:"x-permission"`
	Agent             *bool             `yaml:"x-agent"`
	ObjectPermissions map[string]string `yaml:"x-object-permissions"`
	ProblemCodes      []string          `yaml:"x-problem-codes"`
	Tags              []string          `yaml:"tags"`
	Summary           string            `yaml:"summary"`
	Path              string            `yaml:"-"` // the operation's path in the contract
	Method            string            `yaml:"-"` // and its method, in upper case
}

// contract reads the operations of api/openapi.yaml by operationId, and
// the codes the request pipeline may answer on any of them.
func contract(t *testing.T) (map[string]specOperation, []string) {
	t.Helper()
	var doc struct {
		Codes []string                        `yaml:"x-problem-codes"`
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(api.Spec(), &doc); err != nil {
		t.Fatal(err)
	}
	ops := map[string]specOperation{}
	for path, methods := range doc.Paths {
		for method, node := range methods {
			var op specOperation
			if err := node.Decode(&op); err == nil && op.ID != "" {
				op.Path, op.Method = path, strings.ToUpper(method)
				ops[op.ID] = op
			}
		}
	}
	if len(ops) < 100 || len(doc.Codes) == 0 {
		t.Fatalf("contract: %d operations and %d document codes read, too few to judge", len(ops), len(doc.Codes))
	}
	return ops, doc.Codes
}

// TestNavigationAgainstTheContract: every permission a row of the
// navigation table (ui.Navigation) is shown by is the x-permission of an
// operation of the contract, so a mistyped one, which would hide the
// screen from everyone, fails here; a row is public, or names a
// permission, or is a module's placeholder without a path. The table
// changes under the screens' lighter gates; this file takes the full ones.
func TestNavigationAgainstTheContract(t *testing.T) {
	ops, _ := contract(t)
	known := map[string]bool{}
	for _, op := range ops {
		known[op.Permission] = true
	}
	delete(known, "")
	for i, row := range ui.Navigation {
		t.Run(string(row.Label), func(t *testing.T) {
			for _, p := range row.Any {
				if !known[p] {
					t.Errorf("row %d: got the permission %q, want an operation's x-permission", i, p)
				}
			}
			if open := row.Public || row.Path == ""; open != (len(row.Any) == 0) {
				t.Errorf("row %d (%s): public or placeholder %v with %d permissions, want a permission exactly on a screen that is not public", i, row.Path, open, len(row.Any))
			}
		})
	}
}

// TestScreensAgainstTheContract is ADR-0052 §10's contract-drift test:
// every operation a screen calls is in the contract, the permission a
// screen hides an action by is that operation's x-permission, an x-agent:
// false operation is called only from a human-only route, the decisions'
// approval permissions are their x-object-permissions, every route in the
// inventory is the workspace's, and every problem code the catalog
// explains is one the screens' operations can answer.
func TestScreensAgainstTheContract(t *testing.T) {
	ops, codes := contract(t)
	s, _ := testServer(t)
	mux := s.mux()
	answerable := map[string]bool{}
	for _, c := range codes {
		answerable[c] = true
	}
	for route, calls := range Screens {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			r := httptest.NewRequest(method, strings.NewReplacer("{$}", "", "{id}", "0192", "{rec}", "0193").Replace(path), nil)
			if _, pattern := mux.Handler(r); pattern != route {
				t.Errorf("the workspace serves %s %s as %q, want the inventory's %q", method, r.URL.Path, pattern, route)
			}
			// ADR-0052 §10: at most six API calls render a page; a form's
			// own write comes first and is not one of them, nor is a
			// write it makes besides (Operation.Write).
			reads := calls
			if method == "POST" && len(calls) > 1 {
				reads = slices.DeleteFunc(slices.Clone(calls[1:]), func(op Operation) bool { return op.Write })
			}
			// Nor are the lookups that turn a form's codes into the
			// write's ids (T73h): a page of each list, and at most
			// maxCodeLookups codes one by one, so a send with its page's
			// reads stays well within the API's 50 calls a second for a
			// principal (04 §4.11).
			lookups := slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return !op.Lookup })
			reads = slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return op.Lookup })
			if n := len(reads) + len(lookups) + maxCodeLookups; len(lookups) > 0 && n > 40 {
				t.Errorf("%d calls at most for a send with its lookups, want at most 40 of the API's 50 a second", n)
			}
			// A download (T73j) reads its report's pages, at most
			// maxExportPages of them, within the API's burst of a
			// principal's calls (100 at 50 a second): its other reads and
			// its pages stay at 40 at most, as a send's lookups do.
			if exports := slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return !op.Export }); len(exports) > 0 {
				if n := len(reads) - len(exports) + len(exports)*maxExportPages; n > 40 {
					t.Errorf("%d calls at most for a download, want at most 40", n)
				}
				if !strings.HasSuffix(path, ui.CSVSuffix) {
					t.Errorf("a route reading pages for a download: %s, want a CSV's path", path)
				}
				reads = slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return op.Export })
			}
			// A request's page reads its object by the operation of its
			// type (T73d2): one read, whichever type.
			if objects := slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return !op.PerObject }); len(objects) > 0 {
				reads = append(slices.DeleteFunc(slices.Clone(reads), func(op Operation) bool { return op.PerObject }), objects[0])
			}
			if len(reads) > 6 {
				t.Errorf("%d calls to render the page, want at most six", len(reads))
			}
			for _, call := range calls {
				op, ok := ops[call.ID]
				if !ok {
					t.Errorf("%s: no such operation in the contract", call.ID)
					continue
				}
				if call.HiddenBy != "" && call.HiddenBy != op.Permission {
					t.Errorf("%s: hidden by %s, want its x-permission %s", call.ID, call.HiddenBy, op.Permission)
				}
				if op.Agent != nil && !*op.Agent && !call.HumanOnly {
					t.Errorf("%s: x-agent: false, called from a route not marked human-only", call.ID)
				}
				for _, c := range op.ProblemCodes {
					answerable[c] = true
				}
			}
		})
	}
	for _, id := range []string{"approveApprovalRequest", "rejectApprovalRequest"} {
		if got := ops[id].ObjectPermissions; !maps.Equal(got, objectApprovers) {
			t.Errorf("%s: x-object-permissions %v, want the workspace's %v", id, got, objectApprovers)
		}
	}
	for _, explained := range []map[string]i18n.Key{i18n.Problems, i18n.ObjectProblems, i18n.InvoiceProblems, i18n.BankProblems, i18n.PaymentProblems,
		i18n.PeriodProblems, i18n.RevaluationProblems, i18n.EntryProblems, i18n.DownPaymentProblems,
		i18n.TaxProblems, i18n.YearEndProblems, i18n.SupplierProblems, i18n.ClosingProblems, i18n.MasterProblems,
		i18n.CashProblems, i18n.ClearingProblems, i18n.ConsolProblems,
		i18n.POProblems, i18n.POFormProblems, i18n.POChangeProblems, i18n.GRProblems, i18n.RequisitionProblems,
		i18n.RfqProblems, i18n.ContractProblems, i18n.SpendProblems, i18n.SpendDeliveryProblems,
		i18n.CustomerProblems, i18n.QuotationProblems, i18n.SalesOrderProblems, i18n.OrderEntryProblems,
		i18n.BillingProblems, i18n.ArInvoiceProblems, i18n.ArReceiptProblems, i18n.ReceivableProblems,
		i18n.CollectionProblems,
		i18n.OutboundProblems, i18n.MaterialProblems, i18n.MaterialFormProblems, i18n.MovementProblems,
		i18n.InvCountProblems, i18n.ValuationProblems, i18n.MrpProblems, i18n.SopProblems,
		i18n.CenterProblems, i18n.HierProblems, i18n.IntOrderProblems, i18n.CoReportProblems,
		i18n.ProfitCtrProblems, i18n.CostPlanProblems, i18n.SettleProblems, i18n.AllocProblems,
		i18n.UserProblems, i18n.AccessRoleProblems, i18n.OrgUnitProblems, i18n.AgentAdminProblems,
		i18n.ConnProblems, i18n.HookProblems, i18n.ChangeReqProblems,
		i18n.RecordsProblems, i18n.GrcControlProblems, i18n.RiskProblems, i18n.OversightProblems,
		i18n.FixedAssetProblems, i18n.AssetPostProblems, i18n.DeprRunProblems, i18n.LeaseProblems,
		i18n.SavedRepProblems, i18n.RevRecProblems, i18n.AssetRetProblems, i18n.MetricProblems,
		i18n.ExploreProblems, i18n.ExploreDrillProblems, i18n.ExploreForecastProblems,
		i18n.ExploreProcessProblems, i18n.BankFileProblems, i18n.GapProblems, i18n.PayablesScrProblems, i18n.EInvoiceProblems} {
		for _, code := range slices.Sorted(maps.Keys(explained)) {
			if !answerable[code] {
				t.Errorf("problem %s: explained by the catalog, but no operation the screens call answers it", code)
			}
		}
	}
	for kind := range objectApprovers {
		if _, ok := objectKinds[kind]; !ok {
			t.Errorf("object type %s: no name in the catalog", kind)
		}
	}
	// Every object type has its summary but the two no operation reads by
	// the request's object id alone (approval_object.go).
	for kind := range objectApprovers {
		if _, ok := objectReads[kind]; !ok && kind != "order_change" && kind != "bank_clearing" {
			t.Errorf("object type %s: no summary read", kind)
		}
	}
}

// updateCoverage rewrites docs/design/screen-coverage.md from the contract
// and the two inventories in place of checking it.
var updateCoverage = flag.Bool("update", false, "rewrite docs/design/screen-coverage.md from the contract, Screens and unscreened")

const coveragePage = "../../docs/design/screen-coverage.md"

// screened lists, for each operation a screen calls, the routes calling it.
func screened(screens map[string][]Operation) map[string][]string {
	routes := map[string][]string{}
	for route, calls := range screens {
		for _, call := range calls {
			if !slices.Contains(routes[call.ID], route) {
				routes[call.ID] = append(routes[call.ID], route)
			}
		}
	}
	for _, r := range routes {
		slices.SortFunc(r, compareRoutes)
	}
	return routes
}

// compareRoutes orders routes by path, then method.
func compareRoutes(a, b string) int {
	am, ap, _ := strings.Cut(a, " ")
	bm, bp, _ := strings.Cut(b, " ")
	if c := strings.Compare(ap, bp); c != 0 {
		return c
	}
	return strings.Compare(am, bm)
}

// openLeaf is a leaf of docs/tracker.json not done yet.
type openLeaf struct{ title, ref string }

// openLeaves reads the tracker's leaves that are not done (07 §7.5).
func openLeaves(t *testing.T) []openLeaf {
	t.Helper()
	raw, err := os.ReadFile("../../docs/tracker.json")
	if err != nil {
		t.Fatal(err)
	}
	type item struct {
		Status   string `json:"s"`
		Title    string `json:"t"`
		Ref      string `json:"r"`
		Children []item `json:"c"`
	}
	var items []item
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	var open []openLeaf
	var walk func([]item)
	walk = func(items []item) {
		for _, it := range items {
			if len(it.Children) > 0 {
				walk(it.Children)
			} else if it.Status != "D" {
				open = append(open, openLeaf{it.Title, it.Ref})
			}
		}
	}
	walk(items)
	if len(open) < 10 {
		t.Fatalf("tracker: %d open leaves read, too few to judge", len(open))
	}
	return open
}

var stepID = regexp.MustCompile(`^T\d+[a-z0-9]*$`)

// leafProblem says why leaf names no open leaf of the tracker, or "": a
// T-number names the one open leaf whose reference starts with it (its own
// number; open leaves mention other, done leaves' numbers in their text), the
// start of a title the one open leaf whose title starts with it.
func leafProblem(leaf string, open []openLeaf) string {
	if leaf == "" {
		return "names no leaf of docs/tracker.json"
	}
	own := regexp.MustCompile(`^` + regexp.QuoteMeta(leaf) + `\b`)
	isStep, n := stepID.MatchString(leaf), 0
	for _, l := range open {
		if isStep && own.MatchString(l.ref) || !isStep && strings.HasPrefix(l.title, leaf) {
			n++
		}
	}
	if n == 1 {
		return ""
	}
	return fmt.Sprintf("names %q, which %d open leaves of docs/tracker.json carry (as the start of their reference, a T-number, or of their title), want exactly one", leaf, n)
}

// coverageProblems lists the operations the contract, the screens'
// inventory and unscreened disagree on: each operation is in exactly one of
// screens and unscreened, unscreened names only the contract's operations,
// each with a category of the fixed set and a reason, and an operation
// left for later names an open tracker leaf (no other category names one).
func coverageProblems(ops map[string]specOperation, screens map[string][]string, uns map[string]noScreen, open []openLeaf) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(ops)) {
		_, onScreen := screens[id]
		_, listed := uns[id]
		switch {
		case onScreen && listed:
			out = append(out, fmt.Sprintf("%s: a screen calls it (%s), and unscreened lists it: want it in one of them, so remove it from unscreened.go", id, screens[id][0]))
		case !onScreen && !listed:
			out = append(out, fmt.Sprintf("%s: no screen calls it and unscreened does not list it: want a screen, or an entry in unscreened.go saying why it has none", id))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(uns)) {
		n := uns[id]
		if _, ok := ops[id]; !ok {
			out = append(out, fmt.Sprintf("%s: in unscreened, but no such operation in the contract", id))
		}
		if !slices.ContainsFunc(categoryMeanings, func(m categoryMeaning) bool { return m.category == n.category }) {
			out = append(out, fmt.Sprintf("%s: category %q, want machine, operator, later or undecided", id, n.category))
		}
		if strings.TrimSpace(n.reason) == "" {
			out = append(out, id+": no reason, want why it has no screen")
		}
		switch {
		case n.category == catLater:
			if why := leafProblem(n.leaf, open); why != "" {
				out = append(out, id+": left for later, but "+why)
			}
		case n.leaf != "":
			out = append(out, fmt.Sprintf("%s: %s names the leaf %q, want a leaf for later alone", id, n.category, n.leaf))
		}
	}
	return out
}

// TestEveryOperationScreenedOrClassified holds the workspace to the
// contract in the direction TestScreensAgainstTheContract does not (product
// owner 2026-12-16): every operation of api/openapi.yaml is called by a
// screen or listed in unscreened with why it has none, never both, so an
// operation nobody screens cannot go unseen.
func TestEveryOperationScreenedOrClassified(t *testing.T) {
	ops, _ := contract(t)
	for _, p := range coverageProblems(ops, screened(Screens), unscreened, openLeaves(t)) {
		t.Error(p)
	}
}

// TestCoverageProblems: each way the contract and the inventories can
// disagree is found (the tamper cases), and agreement is not refused.
func TestCoverageProblems(t *testing.T) {
	ops := map[string]specOperation{"getA": {ID: "getA"}, "getB": {ID: "getB"}}
	screens := map[string][]string{"getA": {"GET /a"}}
	open := []openLeaf{{"Purchasing screens left for later (batch 118's plan): the catalog", ""}, {"Master data screens", "T73k"},
		{"Split leaf", "T2 (split from T1, done) · after T73k"}}
	for name, c := range map[string]struct {
		uns  map[string]noScreen
		ops  map[string]specOperation
		want string // a part of the one problem wanted, "" for none
	}{
		"agreement":                     {map[string]noScreen{"getB": {catMachine, "consumers", ""}}, ops, ""},
		"later by T-number":             {map[string]noScreen{"getB": {catLater, "planned", "T73k"}}, ops, ""},
		"later by title":                {map[string]noScreen{"getB": {catLater, "planned", "Purchasing screens left"}}, ops, ""},
		"an operation in neither":       {map[string]noScreen{}, ops, "getB: no screen calls it"},
		"an operation in both":          {map[string]noScreen{"getA": {catMachine, "x", ""}, "getB": {catMachine, "x", ""}}, ops, "getA: a screen calls it"},
		"an operation gone":             {map[string]noScreen{"getB": {catMachine, "x", ""}, "getC": {catMachine, "x", ""}}, ops, "getC: in unscreened, but no such operation"},
		"an unknown category":           {map[string]noScreen{"getB": {"someday", "x", ""}}, ops, `category "someday"`},
		"no reason":                     {map[string]noScreen{"getB": {catMachine, " ", ""}}, ops, "getB: no reason"},
		"later without a leaf":          {map[string]noScreen{"getB": {catLater, "x", ""}}, ops, "names no leaf"},
		"later naming a done leaf":      {map[string]noScreen{"getB": {catLater, "x", "T1"}}, ops, `names "T1", which 0 open leaves`},
		"later naming an unknown title": {map[string]noScreen{"getB": {catLater, "x", "Sales screens"}}, ops, `names "Sales screens"`},
		"a leaf on another category":    {map[string]noScreen{"getB": {catUndecided, "x", "T73k"}}, ops, "undecided names the leaf"},
	} {
		t.Run(name, func(t *testing.T) {
			got := coverageProblems(c.ops, screens, c.uns, open)
			switch {
			case c.want == "" && len(got) > 0:
				t.Errorf("got %q, want no problem", got)
			case c.want != "" && (len(got) != 1 || !strings.Contains(got[0], c.want)):
				t.Errorf("got %q, want one problem containing %q", got, c.want)
			}
		})
	}
	if got := leafProblem("P", []openLeaf{{"Purchasing a", ""}, {"Purchasing b", ""}}); !strings.Contains(got, "2 open leaves") {
		t.Errorf("a title's start two leaves share: got %q, want it refused", got)
	}
}

// TestScreenCoverage: docs/design/screen-coverage.md is the page the
// contract, Screens and unscreened give (product owner 2026-12-16), so the
// product owner reads what is screened and why the rest is not as it
// stands. -update rewrites it.
func TestScreenCoverage(t *testing.T) {
	ops, _ := contract(t)
	page := coverageMarkdown(ops, screened(Screens), unscreened)
	if *updateCoverage {
		if err := os.WriteFile(coveragePage, []byte(page), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(coveragePage)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != page {
		t.Error("docs/design/screen-coverage.md differs from what the contract, Screens and unscreened give: run go test ./internal/web -run TestScreenCoverage -update and commit the page")
	}
}

// categoryMeanings are the categories in the page's order, with what each
// means to its reader.
type categoryMeaning struct {
	category category
	meaning  string
}

var categoryMeanings = []categoryMeaning{
	{catMachine, "used by other systems, agents, webhooks or connectors: no screen by design"},
	{catOperator, "run by operators or the implementation team from the command line"},
	{catLater, "approved, not built yet: the tracker leaf that plans its screen is named"},
	{catUndecided, "no screen and no plan for one: for the product owner to decide"},
}

// coverageCounts counts a module's operations: all, with a screen, and
// without one by category.
type coverageCounts struct {
	all, screened int
	by            map[category]int
}

func (c coverageCounts) row(name string) string {
	cells := []string{name, fmt.Sprint(c.all), fmt.Sprint(c.screened)}
	for _, m := range categoryMeanings {
		cells = append(cells, fmt.Sprint(c.by[m.category]))
	}
	return "| " + strings.Join(cells, " | ") + " |\n"
}

// module is an operation's module: the contract's first tag.
func module(op specOperation) string {
	if len(op.Tags) == 0 {
		return "untagged"
	}
	return op.Tags[0]
}

// cell makes text safe in a Markdown table's cell.
func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", `\|`), "\n", " ")
}

// shownRoutes names up to three of the routes calling an operation.
func shownRoutes(routes []string) string {
	var named []string
	for _, r := range routes[:min(3, len(routes))] {
		named = append(named, "`"+r+"`")
	}
	if more := len(routes) - len(named); more > 0 {
		named = append(named, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(named, ", ")
}

// coverageMarkdown is docs/design/screen-coverage.md: the totals, then per
// module the operations with a screen and the routes calling them, and those
// without one with why.
func coverageMarkdown(ops map[string]specOperation, screens map[string][]string, uns map[string]noScreen) string {
	byModule := map[string][]specOperation{}
	total := coverageCounts{by: map[category]int{}}
	counts := map[string]coverageCounts{}
	for _, op := range ops {
		m := module(op)
		byModule[m] = append(byModule[m], op)
		c, ok := counts[m]
		if !ok {
			c = coverageCounts{by: map[category]int{}}
		}
		c.all++
		total.all++
		if _, ok := screens[op.ID]; ok {
			c.screened++
			total.screened++
		} else {
			c.by[uns[op.ID].category]++
			total.by[uns[op.ID].category]++
		}
		counts[m] = c
	}
	var b strings.Builder
	b.WriteString("# Screen coverage of the API\n\n" +
		"Generated by `go test ./internal/web -run TestScreenCoverage -update`; do not edit by hand. " +
		"It is built from the API contract (`api/openapi.yaml`), the operations each screen of the web workspace calls " +
		"(`Screens` in `internal/web/operations.go`) and the operations without a screen with why " +
		"(`internal/web/unscreened.go`); `TestScreenCoverage` fails when this page differs from them, and " +
		"`TestEveryOperationScreenedOrClassified` fails when an operation of the API is in neither or in both " +
		"(product owner 2026-12-16; ADR-0052 §10, As built).\n\n" +
		"An operation without a screen is in one of four categories:\n\n| Category | Meaning |\n|---|---|\n")
	for _, m := range categoryMeanings {
		fmt.Fprintf(&b, "| %s | %s |\n", m.category, m.meaning)
	}
	b.WriteString("\n## Totals by module\n\n| Module | Operations | With a screen | Machine | Operator | Later | Undecided |\n|---|---|---|---|---|---|---|\n")
	modules := slices.Sorted(maps.Keys(byModule))
	for _, m := range modules {
		b.WriteString(counts[m].row(m))
	}
	b.WriteString(total.row("**All**"))
	for _, m := range modules {
		writeModule(&b, m, byModule[m], screens, uns)
	}
	return b.String()
}

// writeModule writes one module's operations, sorted by path and method.
func writeModule(b *strings.Builder, m string, ops []specOperation, screens map[string][]string, uns map[string]noScreen) {
	slices.SortFunc(ops, func(x, y specOperation) int { return compareRoutes(x.Method+" "+x.Path, y.Method+" "+y.Path) })
	var with, without []string
	for _, op := range ops {
		if routes, ok := screens[op.ID]; ok {
			with = append(with, fmt.Sprintf("| `%s` | %s | %s |\n", op.ID, cell(op.Summary), shownRoutes(routes)))
			continue
		}
		n := uns[op.ID]
		why := n.reason
		if n.leaf != "" {
			why += " Tracker: " + n.leaf + "."
		}
		without = append(without, fmt.Sprintf("| `%s` | %s | %s | %s |\n", op.ID, cell(op.Summary), n.category, cell(why)))
	}
	fmt.Fprintf(b, "\n## %s\n", m)
	if len(with) > 0 {
		fmt.Fprintf(b, "\n### With a screen (%d)\n\n| Operation | What it does | Screens calling it |\n|---|---|---|\n%s", len(with), strings.Join(with, ""))
	}
	if len(without) > 0 {
		fmt.Fprintf(b, "\n### Without a screen (%d)\n\n| Operation | What it does | Category | Why |\n|---|---|---|---|\n%s", len(without), strings.Join(without, ""))
	}
}
