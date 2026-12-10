package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// rfqComponents are the lane rfqs's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func rfqComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Rfqs":                   Rfqs(signedIn(), rfqList()),
		"rfqs plain":             rfqsPage(RfqList{}),
		"rfqs invalid":           rfqsPage(RfqList{Invalid: true}),
		"rfqs refused":           rfqsPage(RfqList{Refusal: &r}),
		"Rfq":                    Rfq(signedIn(), rfqPage(true)),
		"rfq plain":              rfqDocument(rfqPage(false)),
		"NewRfq":                 NewRfq(signedIn(), rfqFormOf(true)),
		"new rfq plain":          rfqFormPage(rfqFormOf(false)),
		"new rfq barred":         rfqFormPage(RfqForm{Barred: true}),
		"NewRfqQuotation":        NewRfqQuotation(signedIn(), rfqQuoteFormOf(true)),
		"rfq quotation plain":    rfqQuotePage(rfqQuoteFormOf(false)),
		"rfq quotation barred":   rfqQuotePage(RfqQuoteForm{Barred: true}),
		"rfq quotation closed":   rfqQuotePage(RfqQuoteForm{Closed: true, Number: "RQ100000", Back: "/purchasing/rfqs/1", Refusal: &r}),
		"rfq quotation no more":  rfqQuotePage(RfqQuoteForm{Closed: true, Number: "RQ100000", Back: "/purchasing/rfqs/1"}),
		"RfqCompare":             RfqCompare(signedIn(), rfqComparisonOf(true)),
		"rfq comparison plain":   rfqComparison(rfqComparisonOf(false)),
		"rfq comparison nothing": rfqComparison(RfqComparisonPage{Number: "RQ100000", Back: "/purchasing/rfqs/1", Status: Label{Raw: "frozen"}}),
	}
}

// rfqList is the list: a published request and one in a status the
// workspace does not know, a next page, and the way to a new request.
func rfqList() RfqList {
	return RfqList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: RfqsPath, Current: true}, {Label: i18n.RfqStatusDraft, Path: RfqsPath + "?status=draft"}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: RfqsPath + "?page=t2", New: NewRfqPath,
		Rows: []RfqRow{
			{Path: RfqPath("1"), Number: "RQ100000", Company: "Acme GmbH", Due: day, Currency: "EUR", Items: 2, Suppliers: 3, Status: Label{Key: i18n.RfqStatusPublished}},
			{Path: RfqPath("2"), Number: "RQ100001", Due: day, Currency: "USD", Items: 1, Suppliers: 1, Status: Label{Key: i18n.RfqStatusAwarded}},
			{Path: RfqPath("3"), Number: "RQ100002", Due: day, Currency: "USD", Items: 1, Suppliers: 1, Status: Label{Key: i18n.RfqStatusOrderCancelled}},
			{Path: RfqPath("4"), Number: "RQ100003", Due: day, Currency: "USD", Items: 1, Suppliers: 1, Status: Label{Raw: "frozen"}}}}
}

// rfqItemsOf are two items, the second without a delivery date.
func rfqItemsOf() []RfqItem {
	return []RfqItem{{No: 1, Key: "CHAIR-ERGO-01", Description: "Office chairs, ergonomic", Quantity: "40", Unit: "EA", Account: "520000 Office equipment", Delivery: &day},
		{No: 2, Key: "DESK-01", Description: "Desks", Quantity: "12.5", Unit: "EA", Account: "520000 Office equipment"}}
}

// rfqPage is a request: published, with every decision of that status, a
// refusal, a reason typed that is not valid, what an award created and
// two quotations; or a draft without quotations whose suppliers are not
// linked. In between (TestRfqStates): the quotations unread.
func rfqPage(full bool) RfqPage {
	action := func(verb string) *RfqAction {
		return &RfqAction{Action: RfqActionPath("1", verb), CSRF: "c", ETag: `"3"`, Key: "k-" + verb}
	}
	rp := RfqPage{Number: "RQ100000", Status: Label{Key: i18n.RfqStatusDraft}, Company: "Acme GmbH", Currency: "EUR", Due: day, Items: rfqItemsOf(),
		Suppliers: []RfqLink{{Number: "BP90000001", Name: "Tyrell Office Products"}}, Comparison: RfqComparisonPath("1"),
		Publish: action(RfqPublish), Cancel: action(RfqCancel)}
	if full {
		r := refusal()
		rp.Status, rp.Publish, rp.Close, rp.NewQuotation = Label{Key: i18n.RfqStatusPublished}, nil, action(RfqClose), NewRfqQuotationPath("1")
		rp.Close.Reason, rp.Close.ReasonError = "", i18n.RfqReasonNeeded
		rp.Suppliers[0].Path = "/suppliers/7"
		rp.ClosingReason, rp.AwardReason, rp.Done, rp.Refusal = "Far above the estimate", "Delivers sooner", i18n.RfqDonePublished, &r
		rp.Contract, rp.Order = &RfqLink{Number: "CT100002", Path: ContractPath("8")}, &RfqLink{Number: "PO100004"}
		rp.Requisition = &RfqLink{Number: "PR100001", Path: RequisitionPath("9")}
		rp.Quotations = []RfqQuotation{
			{Supplier: "BP90000001 Tyrell Office Products", Reference: "Q-2026-0457", Until: day, Status: Label{Key: i18n.RfqQuoteAwarded}, Total: Money{Amount: "16500.00", Currency: "EUR"}},
			{Supplier: "BP90000002 Cabot Components", Reference: "C-9", Until: day, Status: Label{Raw: "held"}, Unquoted: []int32{2, 3}, Total: Money{Amount: "900.00", Currency: "USD"}}}
	}
	return rp
}

// rfqFormOf is a new request's form: refused, with what is wrong with
// every field, a supplier not known and three lines; or fresh, from a
// requisition.
func rfqFormOf(full bool) RfqForm {
	f := RfqForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Requisition: "0192-r"}
	if full {
		r := refusal()
		f.Requisition, f.Currency, f.Due, f.Suppliers, f.Wrong, f.CanAdd, f.Refusal = "", "EURO", "2026-13-01", "BP1\nBP9", "BP9", true, &r
		f.Accounts = []Option{{Value: "520000", Text: "520000 Office equipment"}}
		f.Errors = map[string]i18n.Key{FieldCompany: i18n.RfqCompanyNeeded, FieldCurrency: i18n.ProposeCurrencyInvalid, FieldDueDate: i18n.ActionDateInvalid,
			FieldSuppliers: i18n.RfqSupplierUnknown, FieldRfqItemKey: i18n.RfqItemsNeeded}
		f.Lines = []RfqLine{
			{No: 1, Key: "CHAIR-ERGO-01", Description: "Office chairs", Quantity: "40", Unit: "EA", Account: "520000", Delivery: "2026-12-31"},
			{No: 2, Key: "DESK-01", Quantity: "x", Errors: map[string]i18n.Key{FieldItemDescription: i18n.RfqNeeded, FieldItemQuantity: i18n.EntryQuantityInvalid}},
			{No: 3}}
	}
	return f
}

// rfqQuoteFormOf is a quotation's form for a request of two items:
// refused, with what is wrong with every field; or fresh.
func rfqQuoteFormOf(full bool) RfqQuoteForm {
	f := RfqQuoteForm{Number: "RQ100000", Back: RfqPath("1"), Action: NewRfqQuotationPath("1"), CSRF: "c", Key: "k", Currency: "EUR", Items: rfqItemsOf(),
		Suppliers: []Option{{Value: "s1", Text: "BP90000001 Tyrell Office Products"}}, Lines: []RfqPriceLine{{No: 1, Key: "CHAIR-ERGO-01"}, {No: 2, Key: "DESK-01"}}}
	if full {
		r := refusal()
		f.Suppliers[0].Selected, f.Reference, f.Until, f.Refusal = true, "Q-2026-0457", "2027-01-31", &r
		f.Errors = map[string]i18n.Key{FieldRfqSupplier: i18n.RfqQuoteSupplierNeeded, FieldSupplierReference: i18n.RfqNeeded, FieldRfqValidUntil: i18n.ActionDateInvalid,
			FieldCurrency: i18n.ProposeCurrencyInvalid, FieldRfqPrice: i18n.RfqQuotePricesNeeded}
		f.Lines[0].Price, f.Lines[0].PriceUnit = "412,5x", "0"
		f.Lines[0].Errors = map[string]i18n.Key{FieldRfqPrice: i18n.RfqQuotePriceInvalid, FieldRfqPriceUnit: i18n.RfqQuotePriceUnitInvalid}
	}
	return f
}

// rfqComparisonOf is a comparison of two items among five suppliers: one
// ranked in the company's currency, one ranked in another with its rate,
// one that leaves an item out, one expired and one that has not answered,
// with the award's form refused; or the same without an award.
func rfqComparisonOf(full bool) RfqComparisonPage {
	eur := func(amount string) *Money { return &Money{Amount: amount, Currency: "EUR"} }
	c := RfqComparisonPage{Number: "RQ100000", Back: RfqPath("1"), Status: Label{Key: i18n.RfqStatusPublished}, Company: "Acme GmbH", Currency: "EUR",
		ComparisonCurrency: "EUR", RateType: "average", AsOf: day, Invited: 5, Answered: 4, Ranked: 2,
		Suppliers: []RfqCompared{
			{Rank: 1, Supplier: "BP1 Tyrell", Reference: "Q-1", Until: &day, Total: eur("5000.00"), Converted: eur("5000.00")},
			{Rank: 2, Supplier: "BP2 Cabot", Reference: "Q-2", Until: &day, Total: &Money{Amount: "6000.00", Currency: "USD"}, Converted: eur("5520.00"),
				Rate: &RfqRate{From: "USD", To: "EUR", Rate: "0.920000000000", ValidFrom: day}},
			{Supplier: "BP3 Soylent", Reference: "Q-3", Until: &day, Why: i18n.RfqStateIncomplete, Unquoted: []int32{2}, Total: eur("2800.00"), Converted: eur("2800.00")},
			{Supplier: "BP4 Initech", Reference: "Q-4", Until: &day, Why: i18n.RfqStateExpired, Total: eur("100.00")},
			{Supplier: "BP5 Umbrella", Why: i18n.RfqStateUnanswered}},
		Columns: []string{"BP1 Tyrell", "BP2 Cabot", "BP3 Soylent"},
		Items: []RfqComparedItem{
			{RfqItem: rfqItemsOf()[0], Lowest: eur("2800.00"), Prices: []*RfqPrice{{Amount: *eur("4000.00"), Converted: eur("4000.00")},
				{Amount: Money{Amount: "4500.00", Currency: "USD"}, Converted: eur("4140.00")}, {Amount: *eur("2800.00"), Converted: eur("2800.00"), Lowest: true}}},
			{RfqItem: rfqItemsOf()[1], Prices: []*RfqPrice{{Amount: *eur("1000.00")}, {Amount: Money{Amount: "1500.00", Currency: "USD"}}, nil}}}}
	if full {
		r := refusal()
		c.Refusal = &r
		c.Award = &RfqAwardForm{Action: RfqActionPath("1", RfqAward), CSRF: "c", ETag: `"3"`, Key: "k", ValidFrom: "2027-01-01", ValidTo: "2027-13-01", Reason: "Delivers sooner",
			Quotations: []Option{{Value: "q1", Text: "1 · BP1 Tyrell"}, {Value: "q2", Text: "2 · BP2 Cabot", Selected: true}},
			Targets:    []LabelOption{{Value: RfqToContract, Label: Label{Key: i18n.RfqAwardToContract}}, {Value: RfqToOrder, Label: Label{Key: i18n.RfqAwardToOrder}, Selected: true}},
			Errors:     map[string]i18n.Key{FieldRfqValidTo: i18n.ActionDateInvalid}}
	}
	return c
}

// TestRfqPaths: the lane's addresses, as its routes and other lanes'
// links name them.
func TestRfqPaths(t *testing.T) {
	for got, want := range map[string]string{
		RfqPath("7"):                 "/purchasing/rfqs/7",
		RfqActionPath("7", RfqAward): "/purchasing/rfqs/7/award",
		RfqComparisonPath("7"):       "/purchasing/rfqs/7/comparison",
		NewRfqQuotationPath("7"):     "/purchasing/rfqs/7/quotations/new",
		NewRfqFor("r1", "c1"):        "/purchasing/rfqs/new?legal_entity_id=c1&requisition=r1",
		NewRfqFor("", ""):            "/purchasing/rfqs/new",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestRfqForms: the lane's writes are real forms that post the CSRF
// token, an idempotency key and, on a request, its ETag as If-Match; a
// quotation's form sends each item's number with its price.
func TestRfqForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	const line = " item_key item_description item_quantity item_unit item_account item_delivery"
	full, draft, compared := rfqPage(true), rfqPage(false), rfqComparisonOf(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"create":             {rfqForm(rfqFormOf(true)), NewRfqPath, "csrf_token idempotency_key requisition legal_entity_id currency due_date suppliers" + line + line + line},
		"from a requisition": {rfqForm(rfqFormOf(false)), NewRfqPath, "csrf_token idempotency_key requisition legal_entity_id due_date suppliers"},
		"quote": {rfqQuoteForm(rfqQuoteFormOf(true)), "/purchasing/rfqs/1/quotations/new",
			"csrf_token idempotency_key item_no item_no supplier_id supplier_reference valid_until currency price price_unit price price_unit"},
		"publish": {rfqActions(draft)[0], "/purchasing/rfqs/1/publish", decide},
		"close":   {rfqActions(full)[0], "/purchasing/rfqs/1/close", decide + " comment"},
		"cancel":  {rfqActions(full)[1], "/purchasing/rfqs/1/cancel", decide + " comment"},
		"award":   {rfqAwardForm(*compared.Award), "/purchasing/rfqs/1/award", decide + " quotation_id award_to valid_from valid_to comment"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] == "" {
				t.Errorf("hidden fields: got %v, want the token and a key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestRfqStates: a request's page offers what its status takes and no
// more, shows the refusal in place of quotations that could not be
// listed, and links what its award created only where the person may
// read it; the comparison shows the API's amounts as they are, a
// converted amount only beside one in another currency, and why a
// quotation is not ranked.
func TestRfqStates(t *testing.T) {
	draft := plain(t, rfqDocument(rfqPage(false)))
	for _, want := range []string{"RQ100000", "Draft", "Publish the request", "Cancel the request", "No quotation is recorded yet.", "CHAIR-ERGO-01", "12.5"} {
		if !strings.Contains(draft, want) {
			t.Errorf("a draft: got %q, want it to hold %q", draft, want)
		}
	}
	for _, not := range []string{"Record a quotation", "Close without an award", "Origin and award"} {
		if strings.Contains(draft, not) {
			t.Errorf("a draft: got %q, want it without %q", draft, not)
		}
	}
	unread := rfqPage(true)
	unread.Unread = &Refusal{ID: "rfq-quotations-refusal", Title: i18n.RfqQuotationsRefusedTitle, Code: "x.y"}
	published := plain(t, rfqDocument(unread))
	for _, want := range []string{"Published", "The quotations could not be shown", "CT100002", "PO100004", "PR100001", "Delivers sooner", "Far above the estimate",
		"Give the reason.", "The request is published."} {
		if !strings.Contains(published, want) {
			t.Errorf("a published request: got %q, want it to hold %q", published, want)
		}
	}
	listed := plain(t, rfqDocument(rfqPage(true)))
	for _, want := range []string{"Q-2026-0457", "Every item", "16,500.00 EUR", "Without items 2, 3", "900.00 USD", "held"} {
		if !strings.Contains(listed, want) {
			t.Errorf("the quotations: got %q, want them to hold %q", listed, want)
		}
	}
	compared := plain(t, rfqComparison(rfqComparisonOf(true)))
	for _, want := range []string{"6,000.00 USD", "5,520.00 EUR", "1 USD = 0.920000000000 EUR, valid from 2026-10-22", "Without items 2", "Expired", "No quotation",
		"4,500.00 USD 4,140.00 EUR", "2,800.00 EUR Lowest", "1,500.00 USD", "Award the request"} {
		if !strings.Contains(compared, want) {
			t.Errorf("the comparison: got %q, want it to hold %q", compared, want)
		}
	}
	if strings.Contains(compared, "4,000.00 EUR 4,000.00 EUR") {
		t.Errorf("the comparison: got %q, want an amount in the company's currency once", compared)
	}
	if strings.Contains(plain(t, rfqComparison(rfqComparisonOf(false))), "Award the request") {
		t.Error("a comparison without an award: got its form, want none")
	}
}
