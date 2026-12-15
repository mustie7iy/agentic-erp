package web

import (
	"maps"
	"net/http/httptest"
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
	Path              string            `yaml:"-"` // the operation's path in the contract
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
		for _, node := range methods {
			var op specOperation
			if err := node.Decode(&op); err == nil && op.ID != "" {
				op.Path = path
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
		i18n.FixedAssetProblems, i18n.AssetPostProblems, i18n.DeprRunProblems, i18n.LeaseProblems,
		i18n.SavedRepProblems, i18n.RevRecProblems, i18n.AssetRetProblems, i18n.MetricProblems,
		i18n.ExploreProblems, i18n.ExploreDrillProblems, i18n.ExploreForecastProblems,
		i18n.ExploreProcessProblems} {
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
