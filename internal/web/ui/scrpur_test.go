package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// scrpurComponents are the screens lane scrpur added, with the variants
// their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func scrpurComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for name, cp := range scrpurContracts() {
		out["Contract "+name] = Contract(signedIn(), cp)
	}
	edit := contractFormOf(true)
	edit.Edit = &ContractDraft{Action: ContractEditPath("c1"), Back: ContractPath("c1"), Number: "5100000002", ETag: `"3"`,
		Kind: Label{Key: i18n.ContractKindContract}, Company: "Acme GmbH", Supplier: "BP1 Acme Supplies", Currency: "EUR"}
	out["NewContract edit"] = NewContract(signedIn(), edit)
	out["NewContract edit barred"] = NewContract(signedIn(), ContractForm{Barred: true, Edit: &ContractDraft{Back: ContractPath("c1")}})
	awarded := rfqPage(false)
	awarded.Status, awarded.Publish, awarded.Cancel = Label{Key: i18n.RfqStatusAwarded}, nil, nil
	awarded.Withdraw = &RfqAction{Action: RfqActionPath("1", RfqWithdraw), CSRF: "c", ETag: `"3"`, Key: "k", ReasonError: i18n.RfqReasonNeeded}
	awarded.Withdrawn = []RfqWithdrawn{{Supplier: "BP1 Tyrell", To: Label{Key: i18n.RfqAwardToContract}, Document: "5100000009",
		AwardReason: "Cheapest", Reason: "Cannot deliver after all", At: day}, {Supplier: "BP2 Cabot", To: Label{Raw: "lease"}, Reason: "Entered twice", At: day}}
	out["Rfq award to withdraw"] = Rfq(signedIn(), awarded)
	po := POPage{Header: POHeader{Number: "4500000001", Status: Label{Key: i18n.POStatusReleased}, Currency: "EUR"}, Items: []POItem{
		{No: 1, Per: 1, Description: "Paper", Quantity: "10", Unit: "EA", Set: &POItemAction{Action: PurchaseOrderItemDeliveryPath("1", 1), CSRF: "c", ETag: `"3"`, Key: "k", Complete: true}},
		{No: 2, Per: 1, Description: "Toner", Quantity: "5", Unit: "KG", Completed: true},
		{No: 3, Per: 1, Description: "Ink", Quantity: "5", Unit: "KG", Completed: true, ByHand: true,
			Set: &POItemAction{Action: PurchaseOrderItemDeliveryPath("1", 3), CSRF: "c", ETag: `"3"`, Key: "k"}},
		{No: 4, Per: 1, Description: "Pens", Quantity: "5", Unit: "EA"}}}
	po.Links.Clearings = PurchaseOrderClearingsPath("1")
	out["PurchaseOrder item indicators"] = PODocument(signedIn(), po)
	r := refusal()
	cp := POClearingsPage{Order: PurchaseOrderPath("1"), Number: "4500000001", Status: Label{Key: i18n.POStatusClosed}, More: "/next", Done: i18n.POClearingDone,
		Form: &POClearingForm{Action: PurchaseOrderClearingsPath("1"), CSRF: "c", Key: "k", Reason: "Short", Date: "soon", Items: "x",
			ReasonError: i18n.RfqReasonNeeded, DateError: i18n.POClearingItemsInvalid, ItemsError: i18n.POClearingItemsInvalid},
		Rows: []POClearingRow{
			{Created: day, Posting: day, Status: Label{Key: i18n.POClearingPending}, Reason: "Delivered short", Total: Money{Amount: "-58.00", Currency: "EUR"},
				Approval: "/approvals/9", Items: []POClearingItem{{No: 1, Quantity: "-4", Unit: "EA", Amount: Money{Amount: "-48.00", Currency: "EUR"}, Account: "590000 Price differences"}}},
			{Created: day, Posting: day, Status: Label{Key: i18n.POClearingPosted}, Entry: "5000000007", Comment: "Agreed"},
			{Created: day, Posting: day, Status: Label{Key: i18n.POClearingRejected}}, {Created: day, Posting: day, Status: Label{Key: i18n.POClearingCancelled}}}}
	out["POClearings"] = POClearings(signedIn(), cp)
	cp.Rows, cp.Form, cp.Done, cp.Refusal, cp.More = nil, nil, "", &r, ""
	out["POClearings none refused"] = POClearings(signedIn(), cp)
	cp.Unread, cp.Refusal = &r, nil
	out["POClearings unread"] = POClearings(signedIn(), cp)
	for name, c := range catalogComponents() {
		out[name] = c
	}
	for name, c := range stockOrderComponents() {
		out[name] = c
	}
	for name, c := range expOwnComponents() {
		out[name] = c
	}
	issueRefused := refusal()
	ip := POIssuePage{Order: "/purchasing/orders/7", Number: "4500000001", Plant: "P300 Boston", Status: Label{Key: i18n.POStatusReleased}, Intercompany: true,
		Lines: []POIssueLine{{No: 1, Description: "Paper", Quantity: "10", Unit: "EA", Location: "S9", Batch: "B-7", Serials: []Picked{{Value: "S1"}},
			LocationError: i18n.MovementLocationUnknown}},
		Form: &POIssueForm{Action: PurchaseOrderIssuePath("7"), CSRF: "c", ETag: `"3"`, Key: "k", Locations: listedOf(LookupStorageLocation, ds.Entry{Code: "S300", Name: "Main"}), Batches: listedOf(LookupBatch),
			Serials: SerialPicks{List: listedOf(LookupSerialNumber)}}, Refusal: &issueRefused}
	out["POIssue form"] = POIssue(signedIn(), ip)
	ip.Form, ip.Refusal, ip.Done, ip.Document, ip.DocumentPath, ip.Date = nil, nil, true, "4900000009", "/stock-movements/1", &day
	out["POIssue posted"] = POIssue(signedIn(), ip)
	out["POIssue none"] = POIssue(signedIn(), POIssuePage{Order: "/purchasing/orders/7", Number: "4500000001"})
	return out
}

// expOwnComponents are the employee's own expense pages in each state.
func expOwnComponents() map[string]templ.Component {
	r := refusal()
	l := ExpenseList{New: NewMyExpensePath, Rows: []ExpenseRow{{Number: "ER100001", Company: "2000 Acme", Description: "Trip", Date: day,
		Status: Label{Key: i18n.ExpStatusSubmitted, Raw: "submitted"}}}}
	out := map[string]templ.Component{"MyExpenses": MyExpenses(signedIn(), l, i18n.ExpOwnDone),
		"MyExpenses refused":  MyExpenses(signedIn(), ExpenseList{Refusal: &r}, ""),
		"Expenses employees":  Expenses(signedIn(), ExpenseList{New: NewExpensePath, Employees: ExpEmployeesPath}),
		"Expenses employees2": Expenses(signedIn(), ExpenseList{Employees: ExpEmployeesPath})}
	f := ExpenseForm{Own: true, CSRF: "c", Key: "k", Companies: []Option{{Value: "1", Text: "2000 Acme"}}, Values: map[string]string{FieldExpText: "Trip"},
		Centers: Lookup{Kind: LookupCostCenter, Listed: true, Unread: true}, Currency: Lookup{Kind: LookupCurrency, Listed: true, Entries: []ds.Entry{{Code: "EUR"}}},
		Errors: map[string]FormSaid{FieldCompany: {Key: i18n.ScrCompanyNeeded}}, Lines: []ExpenseLine{{No: 1}}, CanAdd: true, Refusal: &r}
	out["MyExpense form"] = NewExpense(signedIn(), f)
	out["MyExpense barred"] = NewExpense(signedIn(), ExpenseForm{Own: true, Barred: true})
	el := ExpEmployeeList{New: NewExpEmployeePath, More: "/next", Done: i18n.ExpEmployeeDoneNamed, Acted: &r, Rows: []ExpEmployeeRow{
		{Company: "2000 Acme", Person: "Ada", Employee: PartyName{Number: "BP1", Name: "Ada Lovelace"}, Status: Label{Key: i18n.ExpEmployeeActive}, Since: day,
			Remove: &ExpEmployeeAction{ID: "7", Action: "/expense-employees/7/remove", CSRF: "c", ETag: `"2"`, Key: "k"}},
		{Company: "2000 Acme", Person: "Ben", Inactive: true, Status: Label{Key: i18n.ExpEmployeeRemoved}, Since: day, Removed: &day, RemovedBy: "Cy"}}}
	out["ExpEmployees"] = ExpEmployees(signedIn(), el)
	out["ExpEmployees refused"] = ExpEmployees(signedIn(), ExpEmployeeList{Refusal: &r})
	ef := ExpEmployeeForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "1", Text: "2000 Acme"}}, People: []Option{{Value: "p1", Text: "Ada"}},
		Employees: []Option{{Value: "BP1", Text: "BP1 Ada Lovelace"}}, Values: map[string]string{FieldExpPerson: "p1", FieldExpEmployee: "BPX"},
		Errors: map[string]FormSaid{FieldExpEmployee: {Key: i18n.ExpEmployeeNeeded}}, Refusal: &r}
	out["ExpEmployee form"] = NewExpEmployee(signedIn(), ef)
	ef.Errors = nil
	out["ExpEmployee form clean"] = NewExpEmployee(signedIn(), ef)
	// The employee searched in the company's pick list (ADR-0087), and typed
	// with the hint by a person who may not read it.
	ef.Employee = listedOf(LookupEmployee)
	out["ExpEmployee form picked"] = NewExpEmployee(signedIn(), ef)
	ef.Employee = unreadOf(LookupEmployee)
	out["ExpEmployee form unread"] = NewExpEmployee(signedIn(), ef)
	out["ExpEmployee barred"] = NewExpEmployee(signedIn(), ExpEmployeeForm{Barred: true})
	return out
}

// stockOrderComponents are the stock transport orders' screens in each
// state.
func stockOrderComponents() map[string]templ.Component {
	r := refusal()
	l := StockOrderList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: StockOrdersPath, Current: true}}, New: NewStockOrderPath, More: "/next",
		Companies: []Option{{Value: "1", Text: "2000 Acme GmbH"}},
		Rows: []StockOrderRow{{Path: StockOrderPath("7"), Number: "ST100001", Company: "2000", From: "P100 Hamburg", To: "P200 Berlin", Date: day, Items: 2,
			Status: Label{Key: i18n.StockOrderStatusOpen}}, {Path: StockOrderPath("8"), Number: "ST100002", Status: Label{Key: i18n.StockOrderStatusInTransit}, Date: day},
			{Path: StockOrderPath("9"), Number: "ST100003", Status: Label{Key: i18n.StockOrderStatusReceived}, Date: day},
			{Path: StockOrderPath("10"), Number: "ST100004", Status: Label{Raw: "held"}, Date: day}}}
	out := map[string]templ.Component{"StockOrders": StockOrders(signedIn(), l)}
	out["StockOrders refused"] = StockOrders(signedIn(), StockOrderList{Refusal: &r})
	action := func(verb string) StockOrderAction {
		return StockOrderAction{Verb: verb, Action: StockOrderPath("7") + "/" + verb, CSRF: "c", ETag: `"3"`, Key: "k-" + verb}
	}
	op := StockOrderPage{Number: "ST100001", Company: "2000", From: "P100 Hamburg", To: "P200 Berlin", Status: Label{Key: i18n.StockOrderStatusOpen}, Date: day,
		Items: []StockOrderItem{{No: 1, Material: "MA1", Description: "Bracket", From: "P100S Main", To: "P200S Other", Quantity: "2", Unit: "BOX", Base: "20",
			BaseUnit: "EA", InTransit: "0", InTransitUnit: "EA", Typed: StockOrderBatch{Batch: "B-7", Serials: []Picked{{Value: "S1"}, {Value: "S2"}}}}},
		Actions: []StockOrderAction{action(StockOrderIssue), action(StockOrderCancel)}, Batches: listedOf(LookupBatch),
		Serials: SerialPicks{List: listedOf(LookupSerialNumber), Company: "c1", More: true}, Done: i18n.StockOrderDoneCreated, Refusal: &r}
	out["StockOrder open"] = StockOrder(signedIn(), op)
	op.Actions, op.Issue, op.IssuePath, op.IssueDate, op.Done, op.Refusal = []StockOrderAction{action(StockOrderReceipt)}, "4900000001", "/stock-movements/1", &day, "", nil
	op.Receipt, op.ReceiptDate = "5000000001", &day
	out["StockOrder in transit"] = StockOrder(signedIn(), op)
	f := StockOrderForm{From: "P100", To: "P9", ToError: i18n.MovementPlantUnknown, Picks: stockOrderPicksOf(), CSRF: "c", Key: "k", Refusal: &r,
		Lines: []StockOrderLine{{No: 1, Values: map[string]string{FieldStockMaterial: "MA1", FieldStockQuantity: "x"},
			Errors: map[string]i18n.Key{FieldStockQuantity: i18n.EntryQuantityInvalid}}, {No: 2}}}
	out["NewStockOrder"] = NewStockOrder(signedIn(), f)
	f.LinesError = i18n.MovementLinesNeeded
	out["NewStockOrder no lines"] = NewStockOrder(signedIn(), f)
	out["NewStockOrder barred"] = NewStockOrder(signedIn(), StockOrderForm{Barred: true})
	return out
}

// catalogComponents are the purchasing catalog's screens in each state.
func catalogComponents() map[string]templ.Component {
	r := refusal()
	eur := func(amount string) Money { return Money{Amount: amount, Currency: "EUR"} }
	l := CatalogList{Tabs: []StatusTab{{Label: i18n.CatalogStatusActive, Path: CatalogPath, Current: true}, {Label: i18n.CatalogStatusRetired, Path: CatalogPath + "?status=retired"}},
		Text: "chair", Company: "1", Companies: []Option{{Value: "1", Text: "2000 Acme GmbH", Selected: true}}, More: "/next", New: NewCatalogItemPath,
		Map: &CatalogMapForm{Action: CatalogMapPath, CSRF: "c", Key: "k", Company: "1"}, MapRefusal: &r,
		Rows: []CatalogRow{{Path: CatalogItemPath("7"), Key: "CHAIR-01", Description: "Office chair", Supplier: "BP1 Tyrell", Unit: "EA", Price: eur("129.00"), Per: 1,
			Contract: "4600000001", Material: true, Status: Label{Key: i18n.CatalogStatusActive}},
			{Path: CatalogItemPath("8"), Key: "DESK-02", Description: "Desk", Supplier: "BP1 Tyrell", Unit: "EA", Price: eur("310.00"), Per: 100, Status: Label{Raw: "held"}}}}
	out := map[string]templ.Component{"Catalog": Catalog(signedIn(), l)}
	l.Rows, l.Map, l.New, l.MapRefusal, l.More, l.Companies = nil, nil, "", nil, "", nil
	out["Catalog empty"] = Catalog(signedIn(), l)
	l.Refusal = &r
	out["Catalog refused"] = Catalog(signedIn(), l)
	l.Refusal, l.Invalid = nil, true
	out["Catalog invalid"] = Catalog(signedIn(), l)
	l.Invalid, l.NoCompany = false, true
	out["Catalog no company"] = Catalog(signedIn(), l)
	ip := CatalogItemPage{Key: "CHAIR-01", Description: "Office chair", Company: "Acme GmbH", Supplier: "BP1 Tyrell", SupplierPath: "/suppliers/1", Unit: "EA",
		Contract: "4600000001", ContractPath: "/purchasing/contracts/1", ContractItem: 2, Per: 1, Back: CatalogPath, Status: Label{Key: i18n.CatalogStatusActive},
		Price: eur("129.00"), PriceDate: day, Material: true, Prices: []CatalogPriceRow{{To: &day, Price: eur("119.00")}, {From: &day, Price: eur("129.00")}},
		AddPrice: &CatalogPriceForm{Action: CatalogItemPath("7") + "/" + CatalogPrices, CSRF: "c", ETag: `"3"`, Key: "k", From: "soon", Amount: "x", Currency: "EUR",
			FromError: i18n.ActionDateInvalid, AmountError: i18n.EntryAmountInvalid},
		Retire: &CatalogAction{Action: CatalogItemPath("7") + "/" + CatalogRetire, CSRF: "c", ETag: `"3"`, Key: "k"}, Done: i18n.CatalogDonePriced, Refusal: &r}
	out["CatalogItem"] = CatalogItem(signedIn(), ip)
	ip.Contract, ip.Prices, ip.AddPrice, ip.Retire, ip.Material, ip.Status, ip.Done, ip.Refusal = "", nil, nil, nil, false, Label{Key: i18n.CatalogStatusRetired}, "", nil
	out["CatalogItem retired"] = CatalogItem(signedIn(), ip)
	f := CatalogForm{Companies: []Option{{Value: "1", Text: "2000 Acme GmbH"}}, Supplier: listedOf(LookupSupplier),
		Units: listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}), Currency: listedOf(LookupCurrency, ds.Entry{Code: "EUR", Name: "Euro"}),
		Values: map[string]string{FieldItemKey: "CHAIR-01", FieldItemPrice: "x"}, Errors: map[string]i18n.Key{FieldItemPrice: i18n.EntryAmountInvalid,
			FieldCompany: i18n.ContractCompanyNeeded}, CSRF: "c", Key: "k", Refusal: &r}
	out["NewCatalogItem"] = NewCatalogItem(signedIn(), f)
	out["NewCatalogItem barred"] = NewCatalogItem(signedIn(), CatalogForm{Barred: true})
	out["CatalogMapped"] = CatalogMapped(signedIn(), CatalogMapping{Company: "2000 Acme GmbH", Back: CatalogPath, Mapped: 2, NoMaterial: 1, NotMappable: 3,
		Keys: []CatalogKeyRow{{Key: "CHAIR-01", Material: "CHAIR-01 Chair", Outcome: Label{Key: i18n.CatalogMapMapped}, Items: 2},
			{Key: "DESK-02", Outcome: Label{Key: i18n.CatalogMapNoMaterial}, Items: 1},
			{Key: "LAMP-03", Material: "LAMP-03", Reason: "ordered in BOX", Outcome: Label{Key: i18n.CatalogMapNotMappable}, Items: 3}}})
	out["CatalogMapped none"] = CatalogMapped(signedIn(), CatalogMapping{Company: "2000 Acme GmbH", Back: CatalogPath})
	return out
}

// scrpurContracts are a draft with its change and cancellation, and an
// active scheduling agreement with its renewal and a new line, each
// fresh and with what was wrong with what was typed.
func scrpurContracts() map[string]ContractPage {
	draft := contractPageOf(false)
	draft.Edit = ContractEditPath("2")
	draft.Cancel = &ContractAction{Action: "/purchasing/contracts/2/cancel", CSRF: "c", ETag: `"3"`, Key: "k4"}
	active := contractPageOf(true)
	active.Renew = &ContractRenewal{Action: "/purchasing/contracts/2/renew", CSRF: "c", ETag: `"3"`, Key: "k5", Currency: "EUR"}
	active.NewLine = &ScheduleEntry{Action: "/purchasing/contracts/2/new-line", CSRF: "c", Key: "k6",
		Items: []Option{{Value: "1", Text: "1 CHAIR-01 (EA)", Selected: true}}}
	wrong := contractPageOf(true)
	wrong.Renew = &ContractRenewal{Action: "/purchasing/contracts/2/renew", CSRF: "c", ETag: `"3"`, Key: "k5", Currency: "EUR", To: "soon", Target: "much",
		ToError: i18n.ActionDateInvalid, TargetError: i18n.EntryAmountInvalid}
	wrong.NewLine = &ScheduleEntry{Action: "/purchasing/contracts/2/new-line", CSRF: "c", Key: "k6", Date: "x", Quantity: "y",
		ItemError: i18n.ContractNewLineItemNeeded, DateError: i18n.ActionDateInvalid, QuantityError: i18n.EntryQuantityInvalid}
	return map[string]ContractPage{"draft to change": draft, "to renew": active, "renewal wrong": wrong}
}

// TestScrpurViews: a draft links its change and posts its cancellation
// at its version; an active agreement posts its renewal at its version
// with the contract's currency and a new line with its key alone; what
// was typed wrong is kept and said; the change's form posts to the
// draft's own address at its version, without the fields a change
// leaves as they are.
func TestScrpurViews(t *testing.T) {
	ctx := locale(t)
	c := scrpurComponents()
	for name, tc := range map[string]struct {
		c            templ.Component
		want, wanted []string
	}{
		"draft": {c["Contract draft to change"], []string{`href="/purchasing/contracts/2/edit"`, "Change the draft", `action="/purchasing/contracts/2/cancel"`,
			"Cancel the draft", "This cannot be undone."}, []string{`action="/purchasing/contracts/2/renew"`}},
		"renew": {c["Contract to renew"], []string{`action="/purchasing/contracts/2/renew"`, `name="currency"`, `value="EUR"`, `name="if_match"`,
			`action="/purchasing/contracts/2/new-line"`, `name="contract_item_no"`, "1 CHAIR-01 (EA)", "Enter the line"},
			[]string{`action="/purchasing/contracts/2/cancel"`}},
		"wrong": {c["Contract renewal wrong"], []string{`value="soon"`, `value="much"`, "Enter a date as year-month-day", "Choose one of the agreement&#39;s items.",
			`value="x"`, `value="y"`}, nil},
		"edit": {c["NewContract edit"], []string{`action="/purchasing/contracts/c1/edit"`, `name="if_match"`, "Save the draft",
			"5100000002", "BP1 Acme Supplies", `name="valid_to"`, `name="item_key"`}, []string{`name="supplier"`, `name="kind"`, `name="legal_entity_id"`}},
		"edit barred": {c["NewContract edit barred"], []string{"Change the draft contract"}, []string{"<form"}},
		"indicators": {c["PurchaseOrder item indicators"], []string{`action="/purchasing/orders/1/items/1/delivery-completed"`, "Set completed", "Delivered completely",
			"Completed by hand", "Take off", `name="delivery_completed"`, `value="false"`, `href="/purchasing/orders/1/gr-ir-clearings"`}, nil},
		"clearings": {c["POClearings"], []string{`action="/purchasing/orders/1/gr-ir-clearings"`, "Pending approval", "(48.00)", "590000 Price differences",
			"5000000007", "Agreed", "Rejected", "Withdrawn", `href="/approvals/9"`, `href="/next"`, "Propose the clearing", "Give the reason."}, []string{`name="if_match"`}},
		"no clearings":     {c["POClearings none refused"], []string{"No clearing was proposed for this order."}, []string{"<form"}},
		"clearings unread": {c["POClearings unread"], []string{"GR/IR clearings"}, []string{"No clearing was proposed"}},
		"catalog": {c["Catalog"], []string{`action="/purchasing/catalog/map-materials"`, "CHAIR-01", "4600000001", "Named", "Free text", "held", `href="/next"`,
			`href="/purchasing/catalog/new"`, `name="text"`, `value="chair"`}, nil},
		"catalog empty":      {c["Catalog empty"], []string{"No catalog items"}, []string{"catalog-map"}},
		"catalog refused":    {c["Catalog refused"], []string{"Purchasing catalog"}, []string{"No catalog items"}},
		"catalog invalid":    {c["Catalog invalid"], []string{"The catalog could not be shown"}, []string{"No catalog items"}},
		"catalog no company": {c["Catalog no company"], []string{"No company to show"}, []string{"No catalog items"}},
		"catalog item": {c["CatalogItem"], []string{`action="/purchasing/catalog/7/prices"`, `action="/purchasing/catalog/7/retire"`, `name="if_match"`, `name="currency"`,
			"The new price is saved.", "119.00", `href="/purchasing/contracts/1"`, `href="/suppliers/1"`, "item 2", "Named"}, nil},
		"catalog item retired": {c["CatalogItem retired"], []string{"Retired", "its contract item prices it", "Free text"}, []string{"<form action=\"/purchasing/catalog"}},
		"catalog form":         {c["NewCatalogItem"], []string{`action="/purchasing/catalog/new"`, `hx-get="/lookups/supplier"`, "CHAIR-01", "EUR Euro"}, nil},
		"catalog form barred":  {c["NewCatalogItem barred"], []string{"You may not manage the catalog"}, []string{"catalog-form"}},
		"catalog mapped": {c["CatalogMapped"], []string{"Mapped", "No such material", "Not mappable", "ordered in BOX", "CHAIR-01 Chair",
			`href="/purchasing/catalog"`}, nil},
		"catalog mapped none": {c["CatalogMapped none"], []string{"Every active item of the company already names a material."}, nil},
		"intercompany issue form": {c["POIssue form"], []string{`action="/purchasing/orders/7/intercompany-goods-issue"`, `name="if_match"`, `name="issue_location"`,
			`value="S9"`, `value="B-7"`, "S300 Main", "Item 1 (Paper): storage location", "Not posted"}, nil},
		"intercompany issue posted":     {c["POIssue posted"], []string{"4900000009", `href="/stock-movements/1"`, "The goods issue is posted"}, []string{"po-issue-button"}},
		"intercompany issue none":       {c["POIssue none"], []string{"This order has no intercompany goods issue"}, []string{"po-issue-button", "Supplying plant"}},
		"my expenses":                   {c["MyExpenses"], []string{"My expense reports", "ER100001", "The expense report is submitted", `href="/my-expense-reports/new"`}, nil},
		"my expenses refused":           {c["MyExpenses refused"], []string{"My expense reports"}, []string{"The expense report is submitted"}},
		"expenses with employees":       {c["Expenses employees"], []string{`href="/expense-employees"`, `href="/expense-reports/new"`}, nil},
		"expenses with employees alone": {c["Expenses employees2"], []string{`href="/expense-employees"`}, []string{`href="/expense-reports/new"`}},
		"my expense form": {c["MyExpense form"], []string{`action="/my-expense-reports/new"`, "Submit the report", `href="/my-expense-reports"`, `value="Trip"`},
			[]string{`name="employee"`}},
		"my expense barred": {c["MyExpense barred"], []string{"You may not submit expense reports"}, []string{`action="/my-expense-reports/new"`}},
		"expense employees": {c["ExpEmployees"], []string{"Ada", "BP1", "May not submit", "Cy", `action="/expense-employees/7/remove"`, `name="if_match"`,
			`href="/next"`, `href="/expense-employees/new"`, "The person is named the employee"}, nil},
		"expense employees refused": {c["ExpEmployees refused"], []string{"Expense employees"}, []string{"The person is named the employee"}},
		"expense employee form": {c["ExpEmployee form"], []string{`action="/expense-employees/new"`, `name="person"`, "Ada", `value="BPX"`, "BP1 Ada Lovelace",
			"expense-employee-errors"}, nil},
		"expense employee form clean": {c["ExpEmployee form clean"], []string{`action="/expense-employees/new"`}, []string{"expense-employee-errors"}},
		"expense employee barred":     {c["ExpEmployee barred"], []string{"You may not name expense employees"}, []string{`action="/expense-employees/new"`}},
		"stock orders": {c["StockOrders"], []string{"ST100001", "P100 Hamburg", "In transit", "Received", "held", `href="/next"`,
			`href="/purchasing/stock-transport-orders/new"`}, nil},
		"stock orders refused": {c["StockOrders refused"], []string{"Stock transport orders"}, []string{"No stock transport orders"}},
		"stock order open": {c["StockOrder open"], []string{`action="/purchasing/stock-transport-orders/7/goods-issue"`,
			`action="/purchasing/stock-transport-orders/7/cancel"`, `name="if_match"`, `name="item_no"`, `value="B-7"`, `value="S1"`, `value="S2"`, "Item 1 (MA1): batch",
			"The order is created."}, []string{"goods-receipt"}},
		"stock order in transit": {c["StockOrder in transit"], []string{`action="/purchasing/stock-transport-orders/7/goods-receipt"`, `href="/stock-movements/1"`,
			"5000000001"}, []string{"stockorder-cancel"}},
		"stock order form": {c["NewStockOrder"], []string{`action="/purchasing/stock-transport-orders/new"`, `hx-get="/lookups/material"`, `list="stockorder-locations"`, "P100 Hamburg", "Item 2",
			`value="P9"`}, nil},
		"stock order form no lines": {c["NewStockOrder no lines"], []string{"stockorder-lines-error"}, nil},
		"stock order form barred":   {c["NewStockOrder barred"], []string{"You may not create stock transport orders"}, []string{"stockorder-form"}},
		"withdraw": {c["Rfq award to withdraw"], []string{`action="/purchasing/rfqs/1/withdraw-award"`, "Withdraw the award", "Give the reason.",
			"Awards withdrawn", "5100000009", "Cannot deliver after all", "lease"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			if err := tc.c.Render(ctx, &b); err != nil {
				t.Fatal(err)
			}
			_, main, found := strings.Cut(b.String(), "<main")
			if !found {
				t.Fatal("got no main landmark, want the screen in one")
			}
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Errorf("got no %q, want it", want)
				}
			}
			for _, not := range tc.wanted {
				if strings.Contains(main, not) {
					t.Errorf("got %q, want none", not)
				}
			}
		})
	}
}
