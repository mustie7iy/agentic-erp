package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// contractComponents are the lane contracts's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func contractComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Contracts":                 Contracts(signedIn(), contractList()),
		"contracts plain":           contractsPage(ContractList{}),
		"contracts invalid":         contractsPage(ContractList{Invalid: true}),
		"contracts refused":         contractsPage(ContractList{Refusal: &r}),
		"Contract":                  Contract(signedIn(), contractPageOf(true)),
		"contract plain":            contractDocument(contractPageOf(false)),
		"contract schedule refused": contractDocument(ContractPage{Scheduling: true, ScheduleRefusal: &Refusal{ID: "contract-schedule-refusal", Title: i18n.ContractScheduleRefusedTitle, Code: "x.y"}}),
		"NewContract":               NewContract(signedIn(), contractFormOf(true)),
		"new contract plain":        contractFormPage(contractFormOf(false)),
		"new contract barred":       contractFormPage(ContractForm{Barred: true}),
	}
}

// contractList is the list: a contract in each tone of status and one in
// a status and of a kind the workspace does not know, a next page, and
// the way to a new contract.
func contractList() ContractList {
	eur := func(amount string) Money { return Money{Amount: amount, Currency: "EUR"} }
	row := func(number string, kind, status Label) ContractRow {
		return ContractRow{Path: "/purchasing/contracts/" + number, Number: number, Kind: kind, Supplier: "BP1 Acme Supplies", Company: "Acme GmbH", From: day, To: day,
			Target: eur("50000.00"), Consumed: eur("1200.00"), Status: status}
	}
	contract, agreement := Label{Key: i18n.ContractKindContract}, Label{Key: i18n.ContractKindScheduling}
	return ContractList{
		Tabs:   []StatusTab{{Label: i18n.InvoicesStatusAll, Path: ContractsPath, Current: true}, {Label: i18n.ContractStatusActive, Path: ContractsPath + "?status=active"}},
		Kinds:  []LabelOption{{Value: "contract", Label: contract, Selected: true}, {Value: "scheduling_agreement", Label: agreement}},
		Status: "active", Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: ContractsPath + "?page=t2", New: NewContractPath,
		Rows: []ContractRow{row("5100000001", contract, Label{Key: i18n.ContractStatusActive}), row("5100000002", agreement, Label{Key: i18n.ContractStatusDraft}),
			row("5100000003", contract, Label{Key: i18n.ContractStatusExpired}), row("5100000004", contract, Label{Key: i18n.ContractStatusTerminated}),
			{Path: "/purchasing/contracts/5", Number: "5100000005", Kind: Label{Raw: "framework"}, From: day, To: day, Target: eur("1.00"), Consumed: eur("0.00"),
				Status: Label{Raw: "frozen"}}},
	}
}

// contractPageOf is a contract: an active scheduling agreement with
// everything (its links, a schedule of a line called off with its order
// linked, one whose order is not linked, one to call off and one not
// offered, its termination with a reason to correct, a notice and a
// refusal), or a draft contract with its release alone.
func contractPageOf(full bool) ContractPage {
	eur := func(amount string) Money { return Money{Amount: amount, Currency: "EUR"} }
	cp := ContractPage{Number: "5100000002", Kind: Label{Key: i18n.ContractKindContract}, Status: Label{Key: i18n.ContractStatusDraft}, Supplier: "BP1 Acme Supplies",
		From: day, To: day, Target: eur("50000.00"), Consumed: eur("0.00"), RfqNumber: "6000000001",
		Items:   []ContractItemRow{{No: 1, Key: "CHAIR-01", Description: "Office chairs", Price: eur("412.50"), Per: 1, Unit: "EA"}},
		Release: &ContractAction{Action: "/purchasing/contracts/2/release", CSRF: "c", ETag: `"3"`, Key: "k1"}}
	if !full {
		return cp
	}
	r := refusal()
	cp.Kind, cp.Scheduling, cp.Status, cp.Release = Label{Key: i18n.ContractKindScheduling}, true, Label{Key: i18n.ContractStatusActive}, nil
	cp.SupplierPath, cp.Company, cp.RenewalOf, cp.RenewedBy, cp.Rfq = "/suppliers/1", "Acme GmbH", "/purchasing/contracts/1", "/purchasing/contracts/3", "/purchasing/rfqs/1"
	cp.ExpiryAlerted, cp.Done, cp.Refusal, cp.ScheduleMore = &day, i18n.ContractDoneCalledOff, &r, "/purchasing/contracts/2?lines=t2"
	cp.Items[0].Account = "520000 Office supplies"
	line := func(no int32, status i18n.Key) ScheduleRow {
		return ScheduleRow{No: no, Item: 1, Key: "CHAIR-01", Description: "Office chairs", Date: day, Quantity: "40", Unit: "EA", Amount: eur("16500.00"),
			Status: Label{Key: status}}
	}
	linked, unlinked, open, closed := line(1, i18n.ContractLineCalledOff), line(2, i18n.ContractLineCalledOff), line(3, i18n.ContractLineScheduled), line(4, i18n.ContractLineScheduled)
	linked.Order, linked.OrderNumber, unlinked.OrderNumber = "/purchasing/orders/1", "4500000001", "4500000002"
	open.CallOff = &ContractAction{Action: "/purchasing/contracts/2/call-off?lines=t1", CSRF: "c", ETag: `"1"`, Key: "k3", Line: 3}
	cp.Schedule = []ScheduleRow{linked, unlinked, open, closed}
	cp.Terminate = &ContractAction{Action: "/purchasing/contracts/2/terminate", CSRF: "c", ETag: `"3"`, Key: "k2", Text: " ", TextError: i18n.ActionReasonNeeded}
	return cp
}

// contractFormOf is the form: fresh with one empty item, or sent with
// what is wrong with its header, its items as a whole and an item, the
// API's refusal, and no room for another item.
func contractFormOf(full bool) ContractForm {
	f := ContractForm{Kinds: []LabelOption{{Value: "contract", Label: Label{Key: i18n.ContractKindContract}}}, CanAdd: true, CSRF: "c", Key: "k",
		Lines: []ContractLine{{No: 1}}}
	if full {
		r := refusal()
		f.Companies, f.Suppliers, f.Accounts = []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, []Option{{Value: "BP1", Text: "BP1 Acme Supplies"}},
			[]Option{{Value: "520000", Text: "520000 Office supplies"}}
		f.Values = map[string]string{FieldSupplier: "BP9", FieldCurrency: "EUR", FieldValidFrom: "2026-01-01", FieldValidTo: "2026-13-01", FieldTargetValue: "50000.00"}
		f.Errors = map[string]i18n.Key{FieldCompany: i18n.ContractCompanyNeeded, FieldSupplier: i18n.POFormSupplierUnknown, FieldValidTo: i18n.ActionDateInvalid}
		f.Lines = []ContractLine{{No: 1, Values: map[string]string{FieldItemKey: "CHAIR-01", FieldItemDescription: "Office chairs", FieldItemPrice: "412,50",
			FieldItemPer: "1", FieldItemUnit: "EA", FieldItemAccount: "520000"}, Errors: map[string]i18n.Key{FieldItemPrice: i18n.EntryAmountInvalid}}, {No: 2}}
		f.LinesError, f.CanAdd, f.Refusal = i18n.ContractItemsTooMany, false, &r
	}
	return f
}

// TestContractForms: the lane's four writes are real forms that post the
// CSRF token and an idempotency key; a decision on a contract posts its
// version as If-Match, a call-off the line's with the line's number, to
// the page of the schedule it is on; the form of a new contract posts
// its header and each item's fields.
func TestContractForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	full, draft := contractPageOf(true), contractPageOf(false)
	item := " item_key item_description item_price item_price_unit item_unit item_account item_remove"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		etag   string
	}{
		"create": {contractForm(contractFormOf(true)), NewContractPath,
			"csrf_token idempotency_key kind legal_entity_id supplier currency valid_from valid_to target_value" + item + item, ""},
		"release":   {contractActions(draft)[0], "/purchasing/contracts/2/release", decide, `"3"`},
		"terminate": {contractActions(full)[0], "/purchasing/contracts/2/terminate", decide + " comment", `"3"`},
		"call off":  {callOffForm(*full.Schedule[2].CallOff), "/purchasing/contracts/2/call-off?lines=t1", decide + " line_no", `"1"`},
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
			if got := values[FieldIfMatch]; got != tc.etag {
				t.Errorf("If-Match: got %q, want %q, the version read", got, tc.etag)
			}
		})
	}
}

// TestContractDocument: a scheduling agreement's page shows the API's two
// figures and no third, its schedule with the order a line was called
// off as, and offers the termination but no release; a draft contract's
// offers its release and no schedule.
func TestContractDocument(t *testing.T) {
	full := plain(t, contractDocument(contractPageOf(true)))
	for _, want := range []string{"Scheduling agreement", "5100000002", "Active", "BP1 Acme Supplies", "Target value", "50,000.00 EUR", "Released to orders", "0.00 EUR",
		"Delivery schedule", "16,500.00 EUR", "Called off", "4500000001", "4500000002", "Scheduled", "Call off", "Terminate the contract", "Enter the reason.",
		"Renews", "Renewed by", "6000000001", "Expiry announced on", "520000 Office supplies"} {
		if !strings.Contains(full, want) {
			t.Errorf("an active scheduling agreement: got %q, want it to hold %q", full, want)
		}
	}
	draft := plain(t, contractDocument(contractPageOf(false)))
	for _, want := range []string{"Contract", "Draft", "Release the contract", "6000000001"} {
		if !strings.Contains(draft, want) {
			t.Errorf("a draft contract: got %q, want it to hold %q", draft, want)
		}
	}
	for _, not := range []string{"Delivery schedule", "Terminate the contract", "Renews", "Expiry announced on"} {
		if strings.Contains(draft, not) {
			t.Errorf("a draft contract: got %q, want it without %q", draft, not)
		}
	}
	if strings.Contains(full, "Release the contract") {
		t.Errorf("an active agreement: got %q, want no release offered", full)
	}
}

// TestContractFormStates: a person who may not manage contracts gets the
// notice and no form; a form that takes no further item offers no add;
// what is wrong is said beside its field.
func TestContractFormStates(t *testing.T) {
	barred := parse(t, locale(t), contractFormPage(ContractForm{Barred: true}))
	if find(barred, "form") != nil {
		t.Error("a person who may not manage contracts: got a form, want none")
	}
	sent := plain(t, contractFormPage(contractFormOf(true)))
	for _, want := range []string{"No supplier has this number or a name that begins so.", "Choose the company.", "This form takes at most 50 items.", "Enter the amount as digits", "Item 2"} {
		if !strings.Contains(sent, want) {
			t.Errorf("a form sent: got %q, want it to hold %q", sent, want)
		}
	}
	if strings.Contains(sent, "Add a line") {
		t.Errorf("a full form: got %q, want no further item offered", sent)
	}
	if fresh := plain(t, contractFormPage(contractFormOf(false))); !strings.Contains(fresh, "Add a line") {
		t.Errorf("a fresh form: got %q, want another item offered", fresh)
	}
}
