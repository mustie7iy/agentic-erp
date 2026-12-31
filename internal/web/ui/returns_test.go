package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// returnsComponents are the lane scrsales's returns orders' and credit
// memo requests' screens and their parts, with the variants their
// branches need: components() takes them in, so TestComponentsRender
// runs every write's error path.
func returnsComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Returns":                 Returns(signedIn(), returnsList()),
		"returns plain":           returnsListPage(ReturnsList{}),
		"returns, new":            returnsListPage(ReturnsList{Billing: BillingPath, New: NewReturnsPath}),
		"returns invalid":         returnsListPage(ReturnsList{Invalid: true}),
		"returns refused":         returnsListPage(ReturnsList{Refusal: &r}),
		"ReturnsOrder":            ReturnsOrder(signedIn(), returnsPageOf(true)),
		"returns order plain":     returnsDocument(returnsPageOf(false)),
		"returns order refused":   returnsDocument(ReturnsPage{ReceiptsRefusal: &r, Refusal: &r, Done: i18n.ReturnsDoneConfirmed}),
		"NewReturns":              NewReturns(signedIn(), returnsFormOf(true)),
		"new returns plain":       returnsFormPage(returnsFormOf(false)),
		"new returns barred":      returnsFormPage(ReturnsForm{Barred: true}),
		"new returns none":        returnsFormPage(ReturnsForm{NoBilling: true}),
		"new returns invalid":     returnsFormPage(ReturnsForm{Invalid: true}),
		"new returns refused":     returnsFormPage(ReturnsForm{BillingID: "b1", BillingRefusal: &r, Refusal: &r}),
		"Credits":                 Credits(signedIn(), memoRequestsList()),
		"credits plain":           memoRequestsListPage(MemoRequestsList{}),
		"credits, new":            memoRequestsListPage(MemoRequestsList{Billing: BillingPath, New: NewMemoRequestsPath}),
		"credits invalid":         memoRequestsListPage(MemoRequestsList{Invalid: true}),
		"credits refused":         memoRequestsListPage(MemoRequestsList{Refusal: &r}),
		"CreditRequest":           CreditRequest(signedIn(), memoRequestsPageOf(true)),
		"credit request plain":    memoRequestsDocument(memoRequestsPageOf(false)),
		"credit request rejected": memoRequestsDocument(MemoRequestsPage{Status: Label{Key: i18n.MemoRequestsStatusRejected}, Rejection: "Not ours"}),
		"debit request cancelled": memoRequestsDocument(debitRequestPage()),
		"returns receive, no locations": returnsReceiveForm(ReturnsReceiveForm{Action: "/r", CSRF: "c", Key: "k", WithoutLocations: true,
			Lines: []ReturnsReceiveLine{{No: 1, Description: "Bracket", Unit: "KG", Open: "1"}}}),
		"credit request refused": memoRequestsDocument(MemoRequestsPage{Refusal: &r, Why: i18n.MemoRequestsNotApprover, Status: Label{Raw: "odd"}}),
		"NewMemoRequests":        NewMemoRequests(signedIn(), memoRequestsFormOf(true)),
		"new credits plain":      memoRequestsFormPage(memoRequestsFormOf(false)),
		"new credits barred":     memoRequestsFormPage(MemoRequestsForm{Barred: true}),
		"new credits none":       memoRequestsFormPage(MemoRequestsForm{NoBilling: true}),
		"new credits invalid":    memoRequestsFormPage(MemoRequestsForm{Invalid: true}),
		"new credits refused":    memoRequestsFormPage(MemoRequestsForm{BillingID: "b1", BillingRefusal: &r, Refusal: &r}),
		"CustomerSalesData": CustomerSalesData(signedIn(), SalesDataForm{Number: "BP7", CustomerPath: "/c", Action: "/a", CSRF: "c", Key: "k",
			Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Partial: "allowed", CompanyError: i18n.SalesDataCompanyNeeded,
			GroupError: i18n.SalesDataGroupTooLong, PartialE: i18n.SalesDataPartialNeeded}),
		"sales data change": salesDataPage(SalesDataForm{Number: "BP7", SalesDataID: "s1", Company: "2000 Acme", ETag: `"1"`, PriceGroup: "02",
			WasPriceGroup: "02", Partial: "complete_item", WasPartial: "complete_item", Nothing: i18n.SalesDataNothing}),
		"sales data refused": salesDataPage(SalesDataForm{SalesDataID: "s1", Refusal: &r}),
		"sales data barred":  salesDataPage(SalesDataForm{Barred: true}),
		"sales data none":    salesDataPage(SalesDataForm{None: true}),
		"orders blocked": SalesOrders(signedIn(), SalesOrderList{Filters: SalesOrderFilters{Customer: "c1",
			Blocked: []LabelOption{{Value: "true", Label: Label{Key: i18n.SalesOrderBlockedFilter}, Selected: true}}}}),
		"order entry blocked": OrderEntryPage(signedIn(), OrderEntryForm{Edit: true, Values: map[string]string{FieldOrderEntryBlock: "CR"}}),
		"ICBilling":           ICBilling(signedIn(), ICBillingPage{Number: "9001", Audit: "/a", Items: []ICBillingItem{{No: 1, PriceUnit: 10}, {No: 2, PriceUnit: 1}}}),
		"billing list links":  billingListPage(BillingList{Order: "/o", Intercompany: ICBillingsPath}),
		"SalesCapture": SalesCapture(signedIn(), SalesCaptureForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "a", Text: "1000"}, {Value: "b", Text: "2000"}},
			Errors: map[string]i18n.Key{FieldFile: i18n.CaptureFileNeeded}, Refusal: &r, SentBefore: "/sales-orders/o1", Again: true}),
		"sales capture sent":         salesCapturePage(SalesCaptureForm{Companies: []Option{}, SentBefore: SalesCapturePath}),
		"sales capture no companies": salesCapturePage(SalesCaptureForm{}),
		"orders capture":             SalesOrders(signedIn(), SalesOrderList{Capture: true, New: true}),
		"order withdrawal": SalesOrder(signedIn(), SalesOrderPage{Header: SalesOrderHeader{ID: "o1", DeliveryBlock: "01 Credit check",
			Partial: Label{Key: i18n.SalesDataPartialComplete}, Status: Label{Key: i18n.SalesOrderStatusConfirmed}},
			Items:   []SalesOrderItem{{No: 1, Withdrawn: true, Rejected: true, ByOrder: true}, {No: 2, Rejected: true}},
			Actions: []SalesOrderAction{{Verb: SalesOrderWithdraw, Action: "/w", CSRF: "c", ETag: `"1"`, Key: "k", Item: 2, ReasonError: i18n.ActionReasonNeeded}}}),
		"PersonalData": PersonalData(signedIn(), PersonalDataPage{Number: "BP7", Name: "Northwind", Base: SuppliersPath, Back: "/s",
			Status: Label{Key: i18n.SupplierStatusActive}, Done: i18n.PrivacyDoneUnblocked,
			Action: &SupplierAction{Verb: PersonalDataBlock, Action: "/b", CSRF: "c", ETag: `"1"`, Key: "k", Text: " ", TextError: i18n.ActionReasonNeeded}}),
		"personal data blocked": personalDataPage(PersonalDataPage{Base: CustomersPath, Blocked: &day, Deleted: &day, Why: i18n.PrivacyNotAllowed,
			Refusal: &r, Action: &SupplierAction{Verb: PersonalDataUnblock, Action: "/u"}}),
		"NewBankAccount": NewBankAccount(signedIn(), PartnerChangeForm{Number: "BP7", Partner: "p1", SupplierForm: SupplierForm{CSRF: "c", Key: "k",
			PartnerLists: PartnerLists{Country: Lookup{Kind: LookupCountry, Listed: true, Entries: []ds.Entry{{Code: "DE", Name: "Germany"}}}},
			Values:       map[string]string{FieldSupplierBankNumber: "DE89", FieldBankPurpose: "collections"},
			Errors:       map[string]i18n.Key{FieldSupplierBankNumber: i18n.SupplierFieldRefused}, Refusal: &r}}),
		"bank account barred": partnerChangePage(PartnerChangeForm{Number: "BP7", Partner: "p1", SupplierForm: SupplierForm{Barred: true}},
			i18n.BankChangeTitle, i18n.BankChangeLead, partnerForm{back: "/s"}),
		"MasterDataChange": MasterDataChange(signedIn(), PartnerChangeForm{Number: "BP7", Partner: "p1", Nothing: true,
			SupplierForm: SupplierForm{TaxNumbers: heldTaxNumbersView(), Values: map[string]string{FieldSupplierFullName: "Northwind"},
				PartnerLists: PartnerLists{Language: Lookup{Kind: LookupLanguage, Listed: true, Entries: []ds.Entry{{Code: "en", Name: "English"}}}}}}),
		"BankAccount": BankAccount(signedIn(), BankAccountPage{Number: "BP7", Partner: "p1", Account: SupplierAccount{Purpose: Label{Key: i18n.SupplierAccountPayments},
			Scheme: Label{Key: i18n.SupplierSchemeIBAN}, Last4: "1234", Country: "DE", Holder: "Northwind", From: day, To: &day}, EndDate: "x",
			EndDateError: i18n.ActionDateInvalid, Refusal: &r, End: &SupplierAction{Verb: BankAccountEnd, Action: "/e", CSRF: "c", ETag: `"1"`, Key: "k"}}),
		"bank account ended": bankAccountPage(BankAccountPage{Ended: &day, Why: i18n.BankEndEnded}),
	}
}

// returnsList is the list: an order in each status and one in a status
// and of a reason the workspace does not know, a next page and the way
// to the posted billing documents.
func returnsList() ReturnsList {
	row := func(number string, reason, status Label) ReturnsRow {
		return ReturnsRow{Path: ReturnsOrderPath(number), Number: number, Company: "2000 Acme GmbH", BillingDoc: "BD1", Order: "SO1",
			Customer: PartyName{Number: "BP7", Name: "Northwind"}, Date: day, Reason: reason, Status: status}
	}
	return ReturnsList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: ReturnsPath, Current: true}}, Status: "draft",
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: ReturnsPath + "?page=t2", Billing: "/sales/billing?status=posted",
		Rows: []ReturnsRow{row("RO1", Label{Key: i18n.ReturnsReasonDefective}, Label{Key: i18n.ReturnsStatusDraft}),
			row("RO2", Label{Key: i18n.ReturnsReasonOther}, Label{Key: i18n.ReturnsStatusConfirmed}), row("RO3", Label{Raw: "damaged"}, Label{Raw: "closed"})}}
}

// returnsPageOf is an order: a confirmed one with everything (its links,
// a standing receipt and a reversed one, the forms), or a draft with its
// confirmation alone.
func returnsPageOf(full bool) ReturnsPage {
	rp := ReturnsPage{ID: "r1", Number: "RO1", Company: "2000 Acme GmbH", Customer: "BP7 Northwind", BillingDoc: "BD1", Order: "SO1", Date: day,
		Reason: Label{Key: i18n.ReturnsReasonDefective}, Status: Label{Key: i18n.ReturnsStatusDraft},
		Items:   []ReturnsItem{{No: 1, BillingItem: 1, OrderItem: 1, Description: "Bracket", Unit: "KG", Billed: "2.5", Returned: "1", Received: "0", Pending: "1"}},
		Confirm: &ReturnsAction{Action: "/returns-orders/r1/confirm", CSRF: "c", ETag: `"1"`, Key: "k"}}
	if !full {
		return rp
	}
	reversed := day
	rp.Confirm, rp.Status, rp.ReasonText, rp.Done = nil, Label{Key: i18n.ReturnsStatusConfirmed}, "Cracked", i18n.ReturnsDoneReceived
	rp.Items[0].Key = "BRACKET-M8"
	rp.Links = ReturnsLinks{BillingDoc: "/b", Order: "/o", Customer: "/c", Credits: "/cr", NewCredit: "/ncr", Audit: "/a"}
	rp.Receipts = []ReturnsReceiptRow{{Receipt: 1, Date: day, Item: 1, Key: "BRACKET-M8", Description: "Bracket", Quantity: "0.5", Unit: "KG",
		Cost: &Money{Amount: "3.00", Currency: "EUR"}, Delivery: 1, Document: "4900000001", DocumentPath: "/m1"},
		{Receipt: 2, Date: day, Item: 1, Description: "Bracket", Quantity: "0.5", Unit: "KG", Document: "4900000002", Reversed: &reversed,
			Reversal: "4900000003", ReversalPath: "/m3"}}
	rp.Reverse = []ReturnsAction{{Action: "/returns-orders/r1/receipts/x/reverse", CSRF: "c", ETag: `"2"`, Key: "k", Receipt: 1}}
	rp.Receive = &ReturnsReceiveForm{Action: "/returns-orders/r1/receipts", CSRF: "c", Key: "k", Date: "2026-11-20", DateError: i18n.ActionDateInvalid,
		LinesError: i18n.ReturnsLinesNone, Locations: []Option{{Value: "l1", Text: "0001 Main"}},
		Serials: SerialPicks{List: listedOf(LookupSerialNumber), Company: "c1", Open: true},
		Lines: []ReturnsReceiveLine{{No: 1, Description: "Bracket", Unit: "KG", Open: "0.5", Quantity: "x", Location: "l1", Batch: "B1",
			Serials: []Picked{{Value: "S1"}, {Value: "SX"}},
			Sent:    "d1", Deliveries: []Option{{Value: "d1", Text: "1 · 2026-11-20 · 2.5 KG"}}, Error: i18n.ReturnsQuantityInvalid}}}
	return rp
}

// returnsFormOf is the form of a document with its lines, a value typed
// in error and a refusal, or with nothing typed and no location to read.
func returnsFormOf(full bool) ReturnsForm {
	f := ReturnsForm{BillingID: "b1", CSRF: "c", Key: "k", Reason: "defective", Billing: &ReturnsBillingView{Number: "BD1", Customer: "BP7 Northwind",
		Company: "2000 Acme GmbH"}, Lines: []ReturnsFormLine{{No: 1, Description: "Bracket", Unit: "KG", Billed: "2.5"}}}
	if full {
		r := refusal()
		f.Billing.Path, f.Text, f.ReasonError, f.TextError, f.LinesError, f.Refusal = "/b", "Cracked", i18n.ReturnsReasonNeeded, i18n.BillingReasonTooLong,
			i18n.ReturnsLinesNone, &r
		f.Lines[0].Key, f.Lines[0].Quantity, f.Lines[0].Error = "BRACKET-M8", "lots", i18n.ReturnsQuantityInvalid
	}
	return f
}

// memoRequestsList is the list: a request in each status and one in a status
// the workspace does not know.
func memoRequestsList() MemoRequestsList {
	row := func(number, memo string, status Label) MemoRequestsRow {
		return MemoRequestsRow{Path: CreditRequestPath(number), Number: number, Company: "2000 Acme GmbH", BillingDoc: "BD1", Memo: memo,
			Customer: PartyName{Number: "BP7", Name: "Northwind"}, Date: day, Amount: Money{Amount: "10.00", Currency: "EUR"}, Status: status,
			Kind: Label{Key: i18n.MemoRequestsKindCM}}
	}
	rows := []MemoRequestsRow{row("CR1", "", Label{Key: i18n.MemoRequestsStatusOpen}), row("CR2", "", Label{Key: i18n.MemoRequestsStatusApproved}),
		row("CR3", "", Label{Key: i18n.MemoRequestsStatusRejected}), row("CR4", "CI9", Label{Key: i18n.MemoRequestsStatusPosted}), row("CR5", "", Label{Raw: "frozen"}),
		row("DR6", "DM1", Label{Key: i18n.MemoRequestsStatusCancelled})}
	rows[1].Returns = "RO1"
	rows[4].Kind = Label{Raw: "barter"}
	rows[5].Kind, rows[5].BillingDoc = Label{Key: i18n.MemoRequestsKindDM}, ""
	return MemoRequestsList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: MemoRequestsPath, Current: true}}, Companies: []Option{{Value: "c1", Text: "Acme"}},
		More: MemoRequestsPath + "?page=t2", Billing: "/sales/billing?status=posted", Rows: rows}
}

// memoRequestsPageOf is a request: an open one with its approval and rejection
// in error, or a posted one with its posting form in error and its links.
func memoRequestsPageOf(open bool) MemoRequestsPage {
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	cp := MemoRequestsPage{ID: "c1", Number: "CR1", Company: "2000 Acme GmbH", Customer: "BP7 Northwind", BillingDoc: "BD1", Order: "SO1", Date: day,
		Amount: eur("10.00"), Items: []MemoRequestsItem{{No: 1, BillingItem: 1, OrderItem: 1, Description: "Bracket", Billed: eur("25.03"), Amount: eur("10.00"),
			Account: "400000 Revenue"}}}
	if open {
		a := &MemoRequestsAction{Action: "/a", CSRF: "c", ETag: `"1"`, Key: "k", Text: "No", TextError: i18n.ActionReasonNeeded}
		cp.Status, cp.Reason, cp.Release, cp.Decline, cp.Done = Label{Key: i18n.MemoRequestsStatusOpen}, "Goodwill", a, a, i18n.MemoRequestsDoneCreated
		return cp
	}
	posted := day
	cp.Status, cp.Returns, cp.Posting, cp.Memo, cp.EntryNumber = Label{Key: i18n.MemoRequestsStatusPosted}, "RO1", &posted, "CI9", "1800000001"
	cp.Items[0].Key, cp.Items[0].Quantity, cp.Items[0].Unit, cp.Items[0].TaxCode, cp.Items[0].Jurisdiction = "BRACKET-M8", "1", "KG", "S5", "DU"
	cp.Links = MemoRequestsLinks{BillingDoc: "/b", Order: "/o", Returns: "/r", Customer: "/c", Memo: "/m", Entry: "/e", Audit: "/a", Refund: MemoRequestRefundFor("c1", "6000001")}
	cp.Post = &MemoRequestsAction{Action: "/p", CSRF: "c", ETag: `"3"`, Key: "k", Date: "soon", DateError: i18n.ActionDateInvalid}
	return cp
}

// debitRequestPage is a cancelled debit memo request without a billing
// document (V302, V303): its item names no billed item and no billed amount.
func debitRequestPage() MemoRequestsPage {
	return MemoRequestsPage{ID: "d1", Number: "DR6", Company: "2000 Acme GmbH", Customer: "BP7 Northwind", Date: day, Debit: true,
		Amount: Money{Amount: "40.00", Currency: "EUR"}, Status: Label{Key: i18n.MemoRequestsStatusCancelled}, Reason: "Late fee",
		Items: []MemoRequestsItem{{No: 1, Description: "Late fee", Amount: Money{Amount: "40.00", Currency: "EUR"}, Account: "480000 Other income"}}}
}

// memoRequestsFormOf is the form by amount with a value in error and a
// refusal, or by a returns order.
func memoRequestsFormOf(byAmount bool) MemoRequestsForm {
	f := MemoRequestsForm{BillingID: "b1", CSRF: "c", Key: "k", Billing: &ReturnsBillingView{Number: "BD1", Path: "/b", Customer: "BP7 Northwind"}}
	if !byAmount {
		f.ReturnsID, f.ReturnsNumber, f.ReturnsPath = "r1", "RO1", "/r"
		return f
	}
	r := refusal()
	f.Reason, f.ReasonError, f.LinesError, f.Refusal = "Goodwill", i18n.BillingReasonTooLong, i18n.ReturnsLinesNone, &r
	f.Lines = []ReturnsFormLine{{No: 1, Key: "BRACKET-M8", Description: "Bracket", Unit: "EUR", Amount: "25.03", Credited: "5.00", CreditedCurrency: "USD", Quantity: "x",
		Error: i18n.ReturnsQuantityInvalid}}
	return f
}

// TestMemoRequestDebit: a debit memo request is named as one on its page
// and in the list, and a cancelled request says so in words.
func TestMemoRequestDebit(t *testing.T) {
	page := markupOf(t, locale(t), CreditRequest(signedIn(), debitRequestPage()))
	for _, want := range []string{"Debit memo request", "Cancelled", "its posted memo was reversed"} {
		if !strings.Contains(page, want) {
			t.Errorf("the debit memo request's page lacks %q", want)
		}
	}
	if strings.Contains(page, "Credit memo request</h1>") {
		t.Error("the debit memo request's page is titled a credit memo request")
	}
	list := markupOf(t, locale(t), Credits(signedIn(), memoRequestsList()))
	for _, want := range []string{"Debit memo", "Credit memo", "barter"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks the kind %q", want)
		}
	}
}

// TestMemoRequestWords: an approved debit memo request posts a debit memo
// and says so, a posted one names its debit memo, and a credit without a
// billing document takes its tax from its items' codes (V302, V303).
func TestMemoRequestWords(t *testing.T) {
	approved := debitRequestPage()
	approved.Status = Label{Key: i18n.MemoRequestsStatusApproved}
	approved.Post = &MemoRequestsAction{Action: "/p", CSRF: "c", ETag: `"2"`, Key: "k"}
	got := markupOf(t, locale(t), CreditRequest(signedIn(), approved))
	for _, want := range []string{"Post the debit memo", "posts the customer debit memo", "posting it enters the customer debit memo"} {
		if !strings.Contains(got, want) {
			t.Errorf("an approved debit memo request: lacks %q", want)
		}
	}
	posted := debitRequestPage()
	posted.Status, posted.Memo = Label{Key: i18n.MemoRequestsStatusPosted}, "DM1"
	got = markupOf(t, locale(t), CreditRequest(signedIn(), posted))
	for _, want := range []string{"Posted as the debit memo below", "Debit memo"} {
		if !strings.Contains(got, want) {
			t.Errorf("a posted debit memo request: lacks %q", want)
		}
	}
	if strings.Contains(got, "credit memo") {
		t.Error("a posted debit memo request: names a credit memo")
	}
	own := debitRequestPage()
	own.Debit, own.Status, own.Post = false, Label{Key: i18n.MemoRequestsStatusApproved}, approved.Post
	got = markupOf(t, locale(t), CreditRequest(signedIn(), own))
	if !strings.Contains(got, "at each item&#39;s tax code") || strings.Contains(got, "billing document&#39;s codes") {
		t.Error("a credit without a billing document: its posting hint does not take the tax from the items' codes")
	}
}

// TestMemoRequestLineCredited: a line of the request's form names what
// was credited already with that amount's own currency.
func TestMemoRequestLineCredited(t *testing.T) {
	got := markupOf(t, locale(t), NewMemoRequests(signedIn(), memoRequestsFormOf(true)))
	if !strings.Contains(got, "credited: 5.00 USD") {
		t.Errorf("the line: got no %q in %s", "credited: 5.00 USD", got)
	}
}

// TestReturnsPaths: the addresses carry what they name.
func TestReturnsPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"new returns":         {NewReturnsFor("b 1"), NewReturnsPath + "?billing=b+1"},
		"a receipt":           {ReturnsReceiptPath("r1", "c1"), ReturnsPath + "/r1/receipts/c1/reverse"},
		"returns of a doc":    {ReturnsFor(url.Values{ReturnsBilling: {"b1"}}), ReturnsPath + "?billing=b1"},
		"new credit":          {NewMemoRequestsFor("b1", ""), NewMemoRequestsPath + "?billing=b1"},
		"new credit, returns": {NewMemoRequestsFor("b1", "r1"), NewMemoRequestsPath + "?billing=b1&returns=r1"},
		"credits":             {MemoRequestsFor(url.Values{}), MemoRequestsPath},
		"sales data":          {CustomerSalesDataPath("p1", ""), CustomersPath + "/p1/sales-data"},
		"sales data, company": {CustomerSalesDataPath("p1", "c1"), CustomersPath + "/p1/sales-data?legal_entity_id=c1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestReturnsReceiveSelects: a receipt's line offers the locations and
// the deliveries as lists with the one sent chosen.
func TestReturnsReceiveSelects(t *testing.T) {
	html := markup(t, returnsDocument(returnsPageOf(true)))
	for _, want := range []string{`<option selected value="l1"`, `<option selected value="d1"`, `value="S1"`, `value="SX"`} {
		if !strings.Contains(html, want) {
			t.Errorf("got no %q in the receipt's form", want)
		}
	}
}
