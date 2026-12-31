package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// supplierComponents are the lane suppliers's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func supplierComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Suppliers":                Suppliers(signedIn(), supplierList(true)),
		"suppliers plain":          suppliersPage(supplierList(false)),
		"suppliers refused":        suppliersPage(SupplierList{Refusal: &r}),
		"suppliers filter invalid": suppliersPage(SupplierList{Filters: SupplierFilters{Name: "x", NameError: i18n.SupplierFilterNameInvalid}}),
		"suppliers number invalid": suppliersPage(SupplierList{Filters: SupplierFilters{NumberError: i18n.SupplierFilterNumberInvalid}}),
		"SupplierDocument":         SupplierDocument(signedIn(), supplierPage(true)),
		"supplier plain":           supplierDocument(supplierPage(false)),
		"supplier lists refused":   supplierDocument(SupplierPage{AccountsError: &r, ChangesError: &r, DataBlocked: &day}),
		"supplier unblock":         supplierActionForm(SupplierAction{Verb: SupplierUnblock, Action: "/x", Text: "t", TextError: i18n.ActionReasonNeeded}),
		"NewSupplier":              NewSupplier(signedIn(), supplierFormView(true)),
		"new supplier plain":       newSupplierPage(supplierFormView(false)),
		"new supplier barred":      newSupplierPage(SupplierForm{Barred: true}),
	}
}

// supplierList is the list: everything, or a page of one supplier.
func supplierList(full bool) SupplierList {
	row := SupplierRow{Path: "/suppliers/1", Number: "S0001", Name: "Tyrell", Country: "AE", Kind: Label{Key: i18n.SupplierKindOrganization},
		Status: Label{Key: i18n.SupplierStatusActive}}
	if !full {
		return SupplierList{Rows: []SupplierRow{row}}
	}
	pending, blocked, other := row, row, row
	pending.Status, blocked.Status, other.Status = Label{Key: i18n.SupplierStatusPending}, Label{Key: i18n.SupplierStatusBlocked}, Label{Raw: "archived"}
	return SupplierList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: SuppliersPath, Current: true}}, New: NewSupplierPath,
		Filters: SupplierFilters{Status: "active", Name: "Ty", Number: "S0001"}, Rows: []SupplierRow{row, pending, blocked, other}, More: "/suppliers?page=t"}
}

// supplierPage is a supplier: with everything, or plain.
func supplierPage(full bool) SupplierPage {
	sp := SupplierPage{Number: "S0001", Name: "Tyrell", Country: "AE", Kind: Label{Key: i18n.SupplierKindOrganization},
		Status: Label{Key: i18n.SupplierStatusActive}}
	if !full {
		return sp
	}
	sp.LegalName, sp.Language, sp.Group, sp.Roles = "Tyrell Corp. FZE", "en", "2000 Acme", []Label{{Key: i18n.SupplierRoleSupplier}, {Raw: "carrier"}}
	sp.Done, sp.Refusal, sp.DataBlocked, sp.DataDeleted = i18n.SupplierDoneBlocked, new(refusal()), &day, &day
	sp.Registration = &SupplierRegistration{Type: Label{Key: i18n.SupplierRegistrationPAS}, Last4: "7890", Authority: "DED", PassportCountry: "AE"}
	sp.Companies = []SupplierCompany{{Company: "Acme FZE", Named: true, Term: "NT30", PlanningGroup: "DOMESTIC", PostingBlocked: true, Methods: []string{"T"},
		Withholding: []string{"W1"}}, {Company: "01929a1e-4c2b-7a10-9b3e-1f2a3b4c5d41"}}
	sp.Addresses = []SupplierAddress{{Purpose: Label{Key: i18n.SupplierAddressLegal}, Line1: "1 Main St", Line2: "Floor 2", City: "Dubai", Country: "AE", From: day,
		To: &day}, {Purpose: Label{Raw: "billing"}, Line1: "2 Side St", City: "Dubai", Country: "AE", From: day}}
	sp.TaxIDs = []SupplierTaxID{{Scheme: "AE_VAT_TRN", Last4: "6789"}, {Scheme: "CA_QST", Last4: "5678", NonResident: true}}
	sp.Accounts = []SupplierAccount{{Purpose: Label{Key: i18n.SupplierAccountPayments}, Scheme: Label{Key: i18n.SupplierSchemeIBAN}, Last4: "4321",
		BIC: "COBADEFFXXX", Country: "DE", Holder: "Tyrell", From: day, To: &day}, {Scheme: Label{Key: i18n.SupplierSchemeCA}, Last4: "0001", Institution: "003",
		Transit: "12345", Country: "CA", Holder: "Tyrell", From: day}, {Last4: "9", From: day}}
	sp.AccountsMore, sp.ChangesMore = "/suppliers/1?accounts_page=a", "/suppliers/1?changes_page=c"
	sp.Changes = []SupplierChange{
		{Number: "PC-2", Reason: "Fraud alert", Kind: Label{Key: i18n.SupplierChangeUnblock}, Status: Label{Key: i18n.SupplierChangePending},
			RequestedBy: Name{Text: "Avery"}, Created: day, Request: "/approvals/9",
			Warnings:   []SupplierWarning{{Code: "partner.duplicate_bank_account", Message: "Used by S0002."}},
			Duplicates: []SupplierDuplicate{{Path: "/suppliers/2", Number: "S0002", Name: "Tyrel", Matched: []Label{{Key: i18n.SupplierMatchName}}}}},
		{Number: "PC-1", Reason: "New", Kind: Label{Key: i18n.SupplierChangeCreate}, Status: Label{Key: i18n.SupplierChangeAppliedStatus}, Fields: []string{"name"},
			RequestedBy: Name{Text: "Intake", Agent: true}, Created: day, Applied: &day},
		{Number: "PC-0", Kind: Label{Raw: "merge"}, Status: Label{Key: i18n.SupplierChangeRejected}, Created: day},
		{Number: "PC-00", Kind: Label{Raw: "merge"}, Status: Label{Raw: "expired"}, Created: day},
	}
	sp.Action = &SupplierAction{Verb: SupplierBlock, Action: "/suppliers/1/block", CSRF: "c", ETag: `"3"`, Key: "k"}
	return sp
}

// supplierFormView is the new supplier's form: sent back with everything
// wrong and the confirmation asked for, or empty for a person who may
// read no company.
func supplierFormView(full bool) SupplierForm {
	if !full {
		return SupplierForm{CSRF: "c", Key: "k"}
	}
	return SupplierForm{PartnerLists: partnerLists(), TaxNumbers: taxNumbersView(), CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}}, Confirm: true, Confirmed: true,
		Values:  map[string]string{FieldSupplierFullName: "Tyrell", FieldSupplierKind: "person", FieldSupplierTaxValue: "100234567890003", FieldSupplierBankNumber: "DE89370400440532013000"},
		Errors:  map[string]i18n.Key{FieldSupplierCountry: i18n.SupplierFieldNeeded, FieldSupplierBankNumber: i18n.SupplierFieldInvalid},
		Refusal: new(refusal())}
}

// TestSupplierForms: the lane's forms are real forms posting the CSRF
// token first and their own idempotency key, a decision the supplier's
// version as If-Match besides, each with one submit button.
func TestSupplierForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key comment"
	create := "csrf_token idempotency_key"
	for _, sec := range supplierSections {
		for _, in := range sec.fields {
			create += " " + in.name
		}
	}
	create += strings.Repeat(" tax_country tax_scheme tax_value", len(taxNumbersView().shown())) + " " + FieldSupplierConfirm
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		button string
	}{
		"block":   {supplierActionForm(*supplierPage(true).Action), "/suppliers/1/block", decide, "supplier-block-button"},
		"unblock": {supplierActionForm(SupplierAction{Verb: SupplierUnblock, Action: "/suppliers/1/unblock", CSRF: "c", ETag: `"3"`, Key: "k"}), "/suppliers/1/unblock", decide, "supplier-unblock-button"},
		"create":  {supplierForm(supplierFormView(true)), NewSupplierPath, create, ""},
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
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
		})
	}
}

// TestSupplierSecretsStayOut: the form sent back never holds a tax
// identifier's value or a bank account's number, whatever was sent, and
// asks the browser not to keep them; what else was sent is kept.
func TestSupplierSecretsStayOut(t *testing.T) {
	f := supplierFormView(true)
	var b strings.Builder
	if err := supplierForm(f).Render(locale(t), &b); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for name := range SupplierSecret {
		if v := f.Values[name]; v == "" || strings.Contains(page, v) {
			t.Errorf("%s: sent %q, and the form holds it: %v", name, v, strings.Contains(page, v))
		}
	}
	if !strings.Contains(page, `value="Tyrell"`) {
		t.Error("the name sent: not kept in the form")
	}
	_, values := formFields(find(parse(t, locale(t), supplierForm(f)), "form"))
	for name := range SupplierSecret {
		if values[name] != "" {
			t.Errorf("%s: the form's field holds %q, want it empty", name, values[name])
		}
	}
	// Besides the bank account's number and each line's tax number, the
	// reconciliation account's search and each line's scheme: their lists
	// are the lookup's, not the browser's memory of what was typed.
	if got, want := strings.Count(page, `autocomplete="off"`), 2+2*len(taxNumbersView().shown()); got != want {
		t.Errorf("fields the browser is asked not to keep: got %d, want %d", got, want)
	}
}

// TestSupplierMasked: a supplier's page shows of a bank account, a tax
// identifier and a legal registration the last characters the API
// answers, marked as masked.
func TestSupplierMasked(t *testing.T) {
	text := textOf(t, supplierDocument(supplierPage(true)))
	for _, want := range []string{"•••• 4321", "•••• 6789", "•••• 7890", "COBADEFFXXX", "003 12345"} {
		if !strings.Contains(text, want) {
			t.Errorf("the supplier's page: got %q, want %q in it", text, want)
		}
	}
}

// textOf is a component's text, its white space folded.
func textOf(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	walkAll(parse(t, locale(t), c), func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data + " ")
		}
	})
	return strings.Join(strings.Fields(b.String()), " ")
}
