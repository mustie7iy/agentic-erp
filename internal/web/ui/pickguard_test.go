package ui

import (
	"bufio"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The guard of the pick lists (product owner 2026-12-27: "User is not
// expected to type fixed fields"; ADR-0087). A field that holds the code
// of something the company keeps a list of is a pick list (ds.Pick), not
// a field to type the code in from memory. The fields typed when the
// rule was made are listed in testdata/typed_fields.txt; the list only
// shrinks, a screen at a time, and no new field joins it.

// typedFieldsFile lists the typed fields still to convert: a line a
// field, the form, the field's name and its kind, tab-separated.
const typedFieldsFile = "testdata/typed_fields.txt"

// typedFieldsCeiling is how many fields the list held when it was last
// shortened. Lower it with the list; it is never raised.
const typedFieldsCeiling = 211

// pickKinds is the kind of list behind a field, by the field's name (a
// numbered line's without its number). A name that means a list on one
// form and free words on another (reason, category, kind, type) is not
// here: the guard cannot tell those apart.
var pickKinds = map[string]string{
	"currency": LookupCurrency, "budget_currency": LookupCurrency, "from_currency": LookupCurrency, "to_currency": LookupCurrency,
	"local_currency": LookupCurrency, "exp_currency": LookupCurrency,
	"cost_center": LookupCostCenter, "exp_center": LookupCostCenter, "default_item_cost_center": LookupCostCenter, "item_cost_center": LookupCostCenter,
	"line_cost_center": LookupCostCenter, "new_cost_center": LookupCostCenter, "pr_cost_center": LookupCostCenter, "sender": LookupCostCenter,
	"receiver":      LookupCostCenter,
	"profit_center": LookupProfitCenter, "item_profit_center": LookupProfitCenter, "line_profit_center": LookupProfitCenter,
	"account": LookupAccount, "assessment_account": LookupAccount, "basis_accounts": LookupAccount, "offset_account": LookupAccount,
	"default_item_account": LookupAccount, "item_account": LookupAccount, "line_account": LookupAccount, "new_account": LookupAccount,
	"pr_account": LookupAccount, "reconciliation_account": LookupAccount,
	"tax_code": LookupTaxCode, "exp_tax": LookupInputTaxCode, "default_item_tax_code": LookupTaxCode, "item_tax_code": LookupTaxCode,
	"line_tax_code": LookupTaxCode, "new_item_tax_code": LookupTaxCode,
	"tax_jurisdiction": "tax-jurisdiction", "item_tax_jurisdiction": "tax-jurisdiction", "line_tax_jurisdiction": "tax-jurisdiction", "region": "tax-jurisdiction",
	"customer": LookupCustomer, "bill_to": LookupCustomer, "payer": LookupCustomer,
	"supplier": LookupSupplier, "lessor": LookupSupplier,
	"employee": LookupEmployee, "partner": "partner", "partner_number": "partner", "line_partner": "partner",
	"material": LookupMaterial, "item_material": LookupMaterial, "item_key": "item-key",
	"unit": LookupUnit, "base_unit": LookupUnit, "item_unit": LookupUnit, "line_unit": LookupUnit, "new_unit": LookupUnit, "pr_unit": LookupUnit,
	"unit_code": LookupUnit, "base_weight_unit": LookupUnit, "base_volume_unit": LookupUnit, "base_dimension_unit": LookupUnit,
	"unit_weight_unit": LookupUnit, "unit_volume_unit": LookupUnit, "unit_dimension_unit": LookupUnit,
	"plant": LookupPlant, "to_plant": LookupPlant, "supplying_plant": LookupPlant, "receiving_plant": LookupPlant, "default_item_plant": LookupPlant,
	"item_plant":  LookupPlant,
	"to_location": LookupStorageLocation, "issue_location": LookupStorageLocation, "item_from_location": LookupStorageLocation,
	"item_to_location": LookupStorageLocation, "item_location": LookupStorageLocation, "default_item_storage_location": LookupStorageLocation,
	"item_storage_location": LookupStorageLocation,
	"country":               LookupCountry, "country_code": LookupCountry, "bank_country_code": LookupCountry,
	"language": LookupLanguage, "description_language": LookupLanguage, "text_language": LookupLanguage,
	"exp_type":          LookupExpenseType,
	"payment_term_code": "payment-term", "payment_method": "payment-method",
	"fiscal_year": "fiscal-period", "fiscal_period": "fiscal-period", "period": "fiscal-period", "budget_year": "fiscal-period", "line_period": "fiscal-period",
	"period_from": "fiscal-period", "period_to": "fiscal-period", "from_year": "fiscal-period", "from_period": "fiscal-period", "year": "fiscal-period",
	"liquidity_item": "liquidity-item", "material_group": "material-group", "valuation_class": "valuation-class", "price_group": "price-group",
	"condition_type": "condition-type", "delivery_block_code": "delivery-block", "order_type": "internal-order-type", "document_type": "document-type",
	"permission_code": "permission", "permission_a": "permission", "permission_b": "permission", "purchasing_org": "purchasing-organization",
	"asset_number": "fixed-asset", "to_asset_number": "fixed-asset", "batch_number": "batch-serial", "serial_numbers": "batch-serial",
	"plant_status": "material-status", "tax_scheme": "tax-number-scheme", "line_segment": "segment", "receiving_order": "internal-order",
	"plan_category": "plan-version", "model": "model-alias", "metric": "analytics-metric", "authority": "tax-authority", "class": "asset-class",
	"outcome": "contact-outcome", "group_account": "group-account", "reason_code": "reason-code",
}

// numbered is the number a line's field carries after its name.
var numbered = regexp.MustCompile(`_[0-9]+$`)

// formOf names the form a control stands in: its id, without one the
// path it is sent to, and "-" for a form with neither and for a part
// drawn without its form.
func formOf(n *html.Node) string {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type != html.ElementNode || p.Data != "form" {
			continue
		}
		if id, _ := attr(p, "id"); id != "" {
			return id
		}
		action, _ := attr(p, "action")
		if path, _, _ := strings.Cut(action, "?"); path != "" {
			return path
		}
		break
	}
	return "-"
}

// typedFields are the fields of a known kind in every component drawn:
// "form, name, kind" of each, whether it is a plain typed field (true)
// or a pick list (false). A field is a pick list when any drawing of it
// is one: a form drawn without its lists, as the samples of other tests
// draw it, shows the field typed. A field nobody can change and a hidden
// one are no fields to type.
//
// The fields drawn outside a form (formOf's "-": a filter bar, a part
// drawn alone) share one key by their name, so one of them drawn as a
// pick list would hide every other part's typed field of that name
// (batch 152, lane lf2's finding). They are told apart by the control's
// id (a line's without its number): the key is typed while any of its
// controls is drawn typed and never as a pick list, in or outside a
// form (a part drawn alone is its page's own control).
func typedFields(t *testing.T) map[string]bool {
	t.Helper()
	plain, picked, anywhere := map[string]map[string]bool{}, map[string]map[string]bool{}, map[string]bool{}
	for name, c := range components() {
		doc, err := html.Parse(strings.NewReader(markup(t, c)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		walkAll(doc, func(n *html.Node) {
			key, pick, counted := pickField(n)
			if !counted {
				return
			}
			if plain[key] == nil {
				plain[key], picked[key] = map[string]bool{}, map[string]bool{}
			}
			control := controlOf(n, key)
			plain[key][control], picked[key][control] = plain[key][control] || !pick, picked[key][control] || pick
			if id := controlID(n); id != "" && pick {
				_, field, _ := strings.Cut(key, "\t")
				anywhere[field+"\t"+id] = true
			}
		})
	}
	typed := map[string]bool{}
	for key, controls := range plain {
		_, field, _ := strings.Cut(key, "\t")
		typed[key] = false
		for control := range controls {
			typed[key] = typed[key] || !picked[key][control] && (control == "" || !anywhere[field+"\t"+control])
		}
	}
	return typed
}

// digits are the numbers in a control's id: a line's own.
var digits = regexp.MustCompile(`[0-9]+`)

// controlOf tells a key's controls apart: by nothing in a form, whose
// key names it; by the control's id, a line's without its number,
// outside one.
func controlOf(n *html.Node, key string) string {
	if !strings.HasPrefix(key, "-\t") {
		return ""
	}
	return controlID(n)
}

// controlID is the control's id, a line's without its number.
func controlID(n *html.Node) string { return digits.ReplaceAllString(attrValue(n, "id"), "") }

// pickField is the control's key when it is a field of a known kind: a
// pick list's drop-down or field (pick), or a text field a person types.
func pickField(n *html.Node) (key string, pick, counted bool) {
	if n.Type != html.ElementNode || (n.Data != "input" && n.Data != "select") {
		return "", false, false
	}
	name := numbered.ReplaceAllString(attrValue(n, "name"), "")
	kind, known := pickKinds[name]
	_, pick = attr(n, ds.PickAttr)
	_, fixed := attr(n, "readonly")
	typ := attrValue(n, "type")
	text := n.Data == "input" && (typ == "" || typ == "text") && !fixed
	return formOf(n) + "\t" + name + "\t" + kind, pick, known && (pick || text)
}

// attrValue is the element's attribute, empty without it.
func attrValue(n *html.Node, key string) string {
	v, _ := attr(n, key)
	return v
}

// listedTyped are the lines of the list of typed fields.
func listedTyped(t *testing.T) map[string]bool {
	t.Helper()
	f, err := os.Open(typedFieldsFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read only: nothing to lose at close
	out := map[string]bool{}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		if line := lines.Text(); line != "" && !strings.HasPrefix(line, "#") {
			out[line] = true
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFixedFieldsArePickLists: no component draws a plain typed field
// for the code of a known list unless the field is one of those typed
// when the rule was made; a listed field that is a pick list now, or is
// gone, leaves the list; and the list never grows.
func TestFixedFieldsArePickLists(t *testing.T) {
	t.Parallel()
	listed, drawn := listedTyped(t), typedFields(t)
	var problems []string
	for key, typed := range drawn {
		if typed && !listed[key] {
			problems = append(problems, "a typed field of a known list, make it a pick list (ds.Pick): "+strings.ReplaceAll(key, "\t", " "))
		}
	}
	for key := range listed {
		if !drawn[key] {
			problems = append(problems, "no longer a typed field, take its line out of "+typedFieldsFile+": "+strings.ReplaceAll(key, "\t", " "))
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
	if len(listed) > typedFieldsCeiling {
		t.Errorf("%s: got %d fields, want at most %d: the list only shrinks", typedFieldsFile, len(listed), typedFieldsCeiling)
	}
	if len(listed) < typedFieldsCeiling && len(problems) == 0 {
		t.Errorf("typedFieldsCeiling: got %d, want %d, the fields left in %s", typedFieldsCeiling, len(listed), typedFieldsFile)
	}
	for _, converted := range []string{"expense\temployee\t" + LookupEmployee, "expense\tcurrency\t" + LookupCurrency,
		"expense\texp_currency\t" + LookupCurrency, "expense\texp_center\t" + LookupCostCenter} {
		if typed, found := drawn[converted]; !found || typed {
			t.Errorf("%s: got typed %v, drawn %v, want the expense forms' pick list", strings.ReplaceAll(converted, "\t", " "), typed, found)
		}
	}
}
