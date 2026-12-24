package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scr142Components are batch 142's screens (lane scr142) with the
// variants their branches need: customer refunds, a lease's
// modifications and the margin by levels; components() takes them in, so
// TestComponentsRender runs every branch. The refund and dispute offers
// on the payment and credit memo pages, and the run's payments, are in
// those pages' own fixtures.
func scr142Components() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"CustomerRefunds":        CustomerRefunds(signedIn(), refundListOf(true)),
		"refunds none":           CustomerRefunds(signedIn(), CustomerRefundList{}),
		"refunds refused":        CustomerRefunds(signedIn(), CustomerRefundList{Refusal: &r}),
		"CustomerRefund":         CustomerRefund(signedIn(), refundPageOf(true)),
		"refund paid":            CustomerRefund(signedIn(), refundPageOf(false)),
		"LeaseModifyPage":        LeaseModifyPage(signedIn(), leaseModFormOf(true)),
		"lease modify fresh":     LeaseModifyPage(signedIn(), leaseModFormOf(false)),
		"lease modify barred":    LeaseModifyPage(signedIn(), LeaseModifyForm{Number: "LC1", Barred: true}),
		"LeaseModificationsPage": LeaseModificationsPage(signedIn(), leaseModListOf(true)),
		"lease mods none":        LeaseModificationsPage(signedIn(), leaseModListOf(false)),
		"lease mods refused":     LeaseModificationsPage(signedIn(), LeaseModificationList{Number: "LC1", Refusal: &r}),
		"CoSegmentLevels":        CoSegmentLevels(signedIn(), coLevelsPageOf(false, true)),
		"segment levels unnamed": CoSegmentLevels(signedIn(), coLevelsPageOf(false, false)),
		"segment levels error":   CoSegmentLevels(signedIn(), CoLevelsPage{Filters: CoReportFilters{CustomerError: i18n.CustomerTypedUnknown}}),
		"CoNodeLevels":           CoNodeLevels(signedIn(), coLevelsPageOf(true, true)),
		"node levels more":       CoNodeLevels(signedIn(), coLevelsMore(coLevelsPageOf(true, false))),
		"node levels none":       CoNodeLevels(signedIn(), CoLevelsPage{Hierarchies: []Option{}}),
		"node levels refused":    CoNodeLevels(signedIn(), CoLevelsPage{State: CoReportState{Refusal: &r}}),
	}
	return out
}

// refundListOf is a page of refunds, one of each status, with a next
// page; or an empty list.
func refundListOf(full bool) CustomerRefundList {
	if !full {
		return CustomerRefundList{}
	}
	return CustomerRefundList{Tabs: []StatusTab{{Label: i18n.RefundStatusRequested, Path: CustomerRefundsPath, Current: true}}, Status: "requested",
		Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, More: "/customer-refunds?page=t2",
		Rows: []CustomerRefundRow{{Path: "/customer-refunds/f1", Number: "RF1", Requested: day, Company: "2000", Customer: PartyName{Number: "BP1",
			Name: "Northwind"}, Memo: "CI2", Amount: Money{"40.00", "EUR"}, Status: Label{Key: i18n.RefundStatusRequested, Raw: "requested"}},
			{Path: "/customer-refunds/f2", Number: "RF2", Requested: day, Amount: Money{"5.00", "EUR"}, Status: Label{Raw: "paid"}}}}
}

// refundPageOf is a refund waiting for its run, with its cancellation
// wrongly typed, its memo linked and the API's refusal; or one paid by a
// run, its method and reference named.
func refundPageOf(requested bool) CustomerRefundPage {
	rp := CustomerRefundPage{Number: "RF1", Company: "2000 Acme GmbH", Customer: PartyName{Number: "BP1", Name: "Northwind"}, CustomerPath: "/customers/1",
		Amount: Money{"40.00", "EUR"}, Requested: day, Memo: "CI2", MemoPath: "/customer-invoices/2",
		Items: []CustomerRefundItem{{Entry: "/journal/entries/2", Number: "100000002", Line: 2, Posted: day, Amount: Money{"40.00", "EUR"}}}}
	if requested {
		r := refusal()
		rp.Status, rp.Done, rp.Refusal = Label{Key: i18n.RefundStatusRequested, Raw: "requested"}, i18n.RefundDoneRequested, &r
		rp.Cancel = &RefundCancelForm{Action: "/customer-refunds/f1/cancel", CSRF: "c", ETag: `"1"`, Key: "k", Reason: " ", ReasonError: i18n.ActionReasonNeeded}
		return rp
	}
	paid := day
	rp.Status, rp.Method, rp.Reference, rp.Paid = Label{Raw: "paid"}, "T", "CI2", &paid
	rp.Run, rp.RunPath, rp.Entry, rp.EntryPath, rp.CancelReason = "PR1", "/payment-runs/1", "100000009", "/journal/entries/9", "Typed twice"
	return rp
}

// leaseModFormOf is the modification's form, sent with a field wrong in
// the screen's words, another in the API's code, and the API's refusal;
// or fresh.
func leaseModFormOf(sent bool) LeaseModifyForm {
	f := LeaseModifyForm{Number: "LC000001", Back: "/leases/l1", Action: "/leases/l1/modify", CSRF: "c", ETag: `"g3"`, Key: "k", Currency: "EUR",
		Values: map[string]string{FieldLeaseKind: "modification"}}
	if sent {
		r := refusal()
		f.Errors, f.Refusal = map[string]FormSaid{FieldLeaseEffective: {Key: i18n.LeaseModEffectiveNeeded}, FieldLeaseRate: {Code: "leases.revised_rate_required"}}, &r
	}
	return f
}

// leaseModListOf is a contract's modifications with the way to modify
// it, one with its entry and a next page; or none, for a person who may
// not modify.
func leaseModListOf(full bool) LeaseModificationList {
	l := LeaseModificationList{Number: "LC000001", Back: "/leases/l1"}
	if !full {
		return l
	}
	eur := func(a string) Money { return Money{a, "EUR"} }
	l.Modify, l.More, l.Done = "/leases/l1/modify", "/leases/l1/modifications?page=t2", i18n.LeaseModDone
	l.Rows = []LeaseModificationRow{{Version: 2, Kind: Label{Key: i18n.LeaseModKindModification}, Effective: day, ChangesFrom: day, TermBefore: 36,
		TermAfter: 48, PaymentBefore: eur("1000.00"), PaymentAfter: eur("900.00"), RateBefore: "5", RateAfter: "6", LiabilityBefore: eur("30000.00"),
		LiabilityAfter: eur("36000.00"), RightOfUseBefore: eur("29000.00"), RightOfUseAfter: eur("35000.00"), ProfitOrLoss: eur("0.00"), Reason: "Extended",
		Entry: &LeaseEntry{Number: "100004", Year: 2026, Path: "/journal/e4"}},
		{Version: 3, Kind: Label{Raw: "reassessment"}, Effective: day, ChangesFrom: day, PaymentBefore: eur("900.00"), PaymentAfter: eur("900.00"),
			ProfitOrLoss: eur("-10.00")}}
	return l
}

// coLevelsPageOf is a layout's page: the segments' (a customer linked,
// a row without a customer) or the nodes' (the root, a child linked and
// one two levels down, what the node does not hold), its groups named or
// not.
func coLevelsPageOf(nodes, named bool) CoLevelsPage {
	eur := func(a string) Money { return Money{a, "EUR"} }
	l := &CoLevels{Currency: "EUR", Named: named, Lines: []CoLevelLine{{Code: "REV", Name: "Revenue"}, {Code: "CM1", Name: "Contribution I", Level: true}},
		Totals: CoLevelRow{Amounts: []Money{eur("900.00"), eur("500.00")}, NotGrouped: eur("10.00"), Result: eur("510.00")}}
	pg := CoLevelsPage{Filters: coReportFilters(""), Levels: l}
	if !nodes {
		l.Rows = []CoLevelRow{{Code: "BP1", Name: "Northwind", Path: "/customers/1", Detail: "K-1 · DE", Amounts: []Money{eur("900.00"), eur("500.00")},
			NotGrouped: eur("10.00"), Result: eur("510.00")}, {Unassigned: true, Amounts: []Money{eur("0.00"), {}}, NotGrouped: eur("0.00"),
			Result: eur("0.00")}}
		return pg
	}
	pg.Hierarchies = []Option{{Value: "h1", Text: "REGIONS Regions", Selected: true}}
	l.Hierarchy = "REGIONS Regions"
	l.Rows = []CoLevelRow{{Code: "ROOT", Name: "All", Indent: 1, Amounts: []Money{eur("900.00"), eur("500.00")}, NotGrouped: eur("10.00"), Result: eur("510.00")},
		{Code: "EU", Name: "Europe", Indent: 2, Path: "/margin-report/nodes?hierarchy_node_id=n2", Amounts: []Money{eur("900.00"), eur("500.00")},
			NotGrouped: eur("10.00"), Result: eur("510.00")}}
	l.Outside = &CoLevelRow{Amounts: []Money{eur("-5.00"), eur("-5.00")}, NotGrouped: eur("0.00"), Result: eur("-5.00")}
	return pg
}

// coLevelsMore is the page with a next one: what the node does not hold
// waits for the last page.
func coLevelsMore(pg CoLevelsPage) CoLevelsPage {
	pg.More = "/margin-report/nodes?page=t2"
	return pg
}

// TestScr142Screens: each screen shows what it was given in its words,
// keeps the CSRF token, the version and the idempotency key on its forms,
// and offers its links.
func TestScr142Screens(t *testing.T) {
	ctx := locale(t)
	render := func(c templ.Component) string {
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
		not  []string
	}{
		"refunds": {CustomerRefunds(signedIn(), refundListOf(true)), []string{`href="/customer-refunds/f1"`, "Northwind", "40.00"}, nil},
		"refund": {CustomerRefund(signedIn(), refundPageOf(true)), []string{`action="/customer-refunds/f1/cancel"`, `name="csrf_token"`,
			`name="if_match"`, `name="idempotency_key"`, `href="/customer-invoices/2"`, `href="/customers/1"`}, nil},
		"refund paid": {CustomerRefund(signedIn(), refundPageOf(false)), []string{`href="/payment-runs/1"`, "Typed twice"},
			[]string{`/cancel"`}},
		"modify": {LeaseModifyPage(signedIn(), leaseModFormOf(true)), []string{`action="/leases/l1/modify"`, `name="if_match"`,
			`name="idempotency_key"`, `name="effective_date"`, `name="reason"`, "leases.revised_rate_required"}, nil},
		"mods": {LeaseModificationsPage(signedIn(), leaseModListOf(true)), []string{`href="/leases/l1/modify"`, "36,000.00", `href="/journal/e4"`},
			nil},
		"mods read only": {LeaseModificationsPage(signedIn(), leaseModListOf(false)), nil, []string{`id="lease-modify"`}},
		"segments": {CoSegmentLevels(signedIn(), coLevelsPageOf(false, true)), []string{"Contribution I", `href="/customers/1"`, "K-1 · DE",
			"510.00"}, []string{"No account groups configured"}},
		"nodes": {CoNodeLevels(signedIn(), coLevelsPageOf(true, true)), []string{"REGIONS Regions", "Outside the node", "(5.00)",
			`href="/margin-report/nodes?hierarchy_node_id=n2"`, `name="hierarchy_id"`}, nil},
		"nodes more": {CoNodeLevels(signedIn(), coLevelsMore(coLevelsPageOf(true, false))), []string{"No account groups configured"},
			[]string{"Outside the node"}},
		"no hierarchy": {CoNodeLevels(signedIn(), CoLevelsPage{Hierarchies: []Option{}}), []string{"No profit center hierarchy"}, nil},
		"payment":      {arReceiptDocument(arReceiptPageOf(true)), []string{`action="/receipts/1/refund"`, `action="/receipts/1/dispute"`}, nil},
		"memo":         {arInvoiceDocument(arInvoicePage(true)), []string{`action="/customer-invoices/1/refund"`}, nil},
		"lease":        {leaseDocument(leasePageOf(false)), []string{`href="/leases/l1/modify"`, `href="/leases/l1/modifications"`}, nil},
		"run":          {leaseRunDocument(leaseRunOf(true)), []string{"100003", `href="/lease-runs/r1?payments_from=26"`}, nil},
	} {
		got := render(tc.c)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
		for _, not := range tc.not {
			if strings.Contains(got, not) {
				t.Errorf("%s: got %q, want it absent", name, not)
			}
		}
	}
}
