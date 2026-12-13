package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// intOrderComponents are the lane intorders's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func intOrderComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"IntOrders":                   IntOrders(signedIn(), intOrderListOf(true)),
		"int orders plain":            intOrdersPage(intOrderListOf(false)),
		"int orders invalid":          intOrdersPage(IntOrderList{Invalid: true}),
		"int orders refused":          intOrdersPage(IntOrderList{Refusal: &r}),
		"IntOrder":                    IntOrder(signedIn(), intOrderPageOf(true)),
		"int order plain":             intOrderDocument(intOrderPageOf(false)),
		"int order refused parts":     intOrderDocument(IntOrderPage{Code: "IO-1", BudgetError: &r, RuleError: &r, BalancesError: &r, ChangesError: &r}),
		"int order year wrong":        intOrderDocument(IntOrderPage{Code: "IO-1", Year: "x", YearError: i18n.IntOrderYearInvalid}),
		"int order status unknown":    intOrderStatus(Label{Raw: "archived"}, "archived"),
		"int order availability new":  intOrderAvailability(Label{Raw: "blocked"}, "blocked"),
		"NewIntOrder":                 NewIntOrder(signedIn(), intOrderNewOf(true)),
		"new int order fresh":         newIntOrderPage(intOrderNewOf(false)),
		"new int order barred":        newIntOrderPage(IntOrderNew{Barred: true}),
		"IntOrderSetBudget":           IntOrderSetBudget(signedIn(), intOrderFormOf(true)),
		"int order budget fresh":      IntOrderSetBudget(signedIn(), intOrderFormOf(false)),
		"int order budget barred":     IntOrderSetBudget(signedIn(), IntOrderForm{Order: "/internal-orders/o1", Barred: true}),
		"int order budget lines only": IntOrderSetBudget(signedIn(), IntOrderForm{Errors: map[string]i18n.Key{FieldIntOrderLineYear: i18n.IntOrderYearsWrong}}),
		"IntOrderChangeBudget":        IntOrderChangeBudget(signedIn(), intOrderFormOf(true)),
		"int order return":            IntOrderChangeBudget(signedIn(), IntOrderForm{Values: map[string]string{FieldIntOrderKind: IntOrderReturn}}),
		"IntOrderTransferBudget":      IntOrderTransferBudget(signedIn(), intOrderFormOf(true)),
		"IntOrderSetRule":             IntOrderSetRule(signedIn(), intOrderFormOf(false)),
	}
}

// intOrderListOf is the list: two orders, one of a type and one of a
// status the workspace does not know, filtered by company and cost
// center, for a person who may create one, with a next page; or a page
// without filters to choose and no order.
func intOrderListOf(full bool) IntOrderList {
	if !full {
		return IntOrderList{}
	}
	return IntOrderList{Tabs: []StatusTab{{Label: i18n.IntOrderStatusReleased, Path: InternalOrdersPath, Current: true}}, New: NewInternalOrderPath,
		More: "/internal-orders?page=t2", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		Centers: []Option{{Value: "k1", Text: "1000", Selected: true}}, Filters: IntOrderFilters{Company: "c1", Center: "k1", Code: "IO", Type: "FAIR"},
		Rows: []IntOrderRow{{Path: "/internal-orders/o1", Code: "IO-1", Name: "Trade fair", Company: "Acme GmbH", Type: "FAIR", Center: "1000",
			Status: Label{Key: i18n.IntOrderStatusReleased}, State: "released"},
			{Path: "/internal-orders/o2", Code: "IO-2", Name: "Stand", Center: "2000", Status: Label{Raw: "archived"}, State: "archived"}}}
}

// intOrderPageOf is an order: created, with its release and every form,
// a budget with its control, years and changes, a receiver, costs with
// their totals and the API's refusal; or released and read by a person
// who may only close it, its budget never set, no rule, no costs and no
// change.
func intOrderPageOf(full bool) IntOrderPage {
	act := &IntOrderAction{Action: "/internal-orders/o1/release", CSRF: "c", ETag: `"g3"`, Key: "k"}
	if !full {
		return IntOrderPage{Code: "IO-2", Name: "Stand", Center: "2000", Status: Label{Key: i18n.IntOrderStatusReleased}, State: "released",
			Created: day, Close: act, Settle: "/internal-orders/o2/settle", Settlements: "/internal-orders/o2/settlements", Path: "/internal-orders/o2",
			Year: "2026", Budget: &IntOrderFigures{Actual: Money{Amount: "0.00", Currency: "EUR"}}, Totals: []Money{{}, {}, {}}, Done: i18n.IntOrderDoneClosed}
	}
	r := refusal()
	eur := func(a string) *Money { return &Money{Amount: a, Currency: "EUR"} }
	within := Label{Key: i18n.IntOrderWithin}
	return IntOrderPage{Code: "IO-1", Name: "Trade fair", Center: "1000", Type: "FAIR", Status: Label{Key: i18n.IntOrderStatusCreated},
		State: "created", Created: day, Release: act, SetBudget: "/internal-orders/o1/budget", ChangeBudget: "/internal-orders/o1/budget-change",
		Transfer: "/internal-orders/o1/budget-transfer", SetRule: "/internal-orders/o1/settlement-rule", Settlements: "/internal-orders/o1/settlements",
		Budget: &IntOrderFigures{Budget: eur("20000.00"), Original: eur("18000.00"), Supplements: eur("2500.00"), Returns: eur("500.00"),
			TransfersIn: eur("0.00"), TransfersOut: eur("0.00"), Remaining: eur("-500.00"), Actual: *eur("20500.00"), Consumed: "102.50", Exceeded: true,
			Warn: "90", Availability: &Label{Key: i18n.IntOrderAboveWarning}, State: "above_warning",
			Years: []IntOrderYear{{Year: 2026, Budget: *eur("12000.00"), Actual: *eur("1500.00"), Remaining: *eur("10500.00"), Consumed: "12.50",
				Availability: &within, State: "within"}, {Year: 2027, Budget: *eur("0.00"), Actual: *eur("10.00"), Remaining: *eur("-10.00"), Exceeded: true}}},
		Receiver: "2000", Path: "/internal-orders/o1", Year: "2026",
		Balances: []IntOrderBalance{{Account: "6100", Name: "Marketing", Period: 11, Debit: *eur("1500.00"), Credit: *eur("0.00"), Balance: *eur("1500.00")}},
		Totals:   []Money{*eur("1500.00"), *eur("0.00"), *eur("1500.00")}, BalancesMore: "/internal-orders/o1?balances_page=b2",
		Changes: []IntOrderChange{{Version: 3, Kind: Label{Key: i18n.IntOrderKindTransferOut}, Change: *eur("-1500.00"), Budget: *eur("21000.00"),
			Before: eur("22500.00"), Counterpart: "IO-2", CounterpartPath: "/internal-orders/o2", Text: "Stand moved", At: day},
			{Version: 2, Kind: Label{Key: i18n.IntOrderKindSupplement}, Year: 2026, Change: *eur("2500.00"), Budget: *eur("22500.00"), At: day}},
		ChangesMore: "/internal-orders/o1?changes_page=c2", Refusal: &r}
}

// intOrderNewOf is the new order's form: sent with everything wrong and
// the API's refusal, or fresh.
func intOrderNewOf(sent bool) IntOrderNew {
	f := IntOrderNew{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		Values: map[string]string{FieldCompany: "c1", FieldIntOrderName: "Trade fair", FieldIntOrderCenter: "1000"}}
	if sent {
		r := refusal()
		f.Refusal, f.Errors = &r, map[string]i18n.Key{FieldIntOrderCenter: i18n.IntOrderCenterUnknown, FieldIntOrderName: i18n.IntOrderNameNeeded}
	}
	return f
}

// intOrderFormOf is one of an order's forms: sent with what is wrong, a
// year's line among it, and the API's refusal; or fresh with a year.
func intOrderFormOf(sent bool) IntOrderForm {
	f := IntOrderForm{Order: "/internal-orders/o1", Code: "IO-1", Name: "Trade fair", Action: "/internal-orders/o1/budget", CSRF: "c", ETag: `"g3"`,
		Key: "k", Currency: "EUR", Values: map[string]string{FieldIntOrderAmount: "20,000.00"}, Lines: []IntOrderYearLine{{Year: "2026", Amount: "12,000.00"}, {}}}
	if sent {
		r := refusal()
		f.Refusal = &r
		f.Errors = map[string]i18n.Key{FieldIntOrderAmount: i18n.IntOrderAmountInvalid, FieldIntOrderLineYear: i18n.IntOrderYearsWrong}
		f.Lines[1] = IntOrderYearLine{Year: "x", Amount: "y", YearError: i18n.IntOrderYearInvalid, AmountError: i18n.IntOrderAmountInvalid}
	}
	return f
}

// TestIntOrderForms: the lane's writes are real forms that post the CSRF
// token and an idempotency key, an order's the version read as If-Match
// besides; a budget's years are lines named by their place; a person who
// may not use a form gets none.
func TestIntOrderForms(t *testing.T) {
	doc := intOrderPageOf(true)
	fresh := intOrderFormOf(false)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":      {newIntOrderPage(intOrderNewOf(false)), NewInternalOrderPath, "csrf_token idempotency_key legal_entity_id name cost_center order_type code"},
		"release":  {intOrderReleaseForm(*doc.Release), "/internal-orders/o1/release", "csrf_token if_match idempotency_key"},
		"close":    {intOrderCloseForm(*doc.Release), "/internal-orders/o1/release", "csrf_token if_match idempotency_key"},
		"budget":   {IntOrderSetBudget(signedIn(), fresh), "/internal-orders/o1/budget", "csrf_token if_match idempotency_key amount warn_percent refuse_percent year_1 budget_1 year_2 budget_2"},
		"change":   {IntOrderChangeBudget(signedIn(), fresh), "/internal-orders/o1/budget", "csrf_token if_match idempotency_key kind amount budget_year text"},
		"transfer": {IntOrderTransferBudget(signedIn(), fresh), "/internal-orders/o1/budget", "csrf_token if_match idempotency_key receiving_order amount budget_year text"},
		"rule":     {IntOrderSetRule(signedIn(), fresh), "/internal-orders/o1/budget", "csrf_token if_match idempotency_key cost_center"},
	} {
		t.Run(name, func(t *testing.T) {
			form := intOrderWrite(parse(t, locale(t), tc.form))
			if form == nil {
				t.Fatal("got no form")
			}
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"g3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
	for name, page := range map[string]templ.Component{"new": newIntOrderPage(IntOrderNew{Barred: true, CSRF: "c", Key: "k"}),
		"budget": IntOrderSetBudget(signedIn(), IntOrderForm{Barred: true, CSRF: "c", Key: "k"})} {
		if form := intOrderWrite(parse(t, locale(t), page)); form != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
}

// intOrderWrite is the page's first form that sends an idempotency key:
// the shell's own forms send none.
func intOrderWrite(doc *html.Node) *html.Node {
	for _, form := range elements(doc, "form") {
		if _, values := formFields(form); values[FieldIdempotency] != "" {
			return form
		}
	}
	return nil
}

// TestIntOrderPaths: an order's pages are its own path's segments; a
// year's line is named by its place.
func TestIntOrderPaths(t *testing.T) {
	if got, want := IntOrderPart("o1", IntOrderBudget), "/internal-orders/o1/budget"; got != want {
		t.Errorf("IntOrderPart: got %q, want %q", got, want)
	}
	if got := IntOrderLineField(FieldIntOrderLineYear, 3); got != "year_3" {
		t.Errorf("IntOrderLineField: got %q, want year_3", got)
	}
}
