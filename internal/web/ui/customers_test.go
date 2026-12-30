package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// customerComponents are the lane customers's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func customerComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Customers":              Customers(signedIn(), supplierList(true)),
		"customers refused":      partnersPage(SupplierList{Refusal: &r}, customerTexts),
		"CustomerDocument":       CustomerDocument(signedIn(), customerPage(true)),
		"customer plain":         customerDocument(customerPage(false)),
		"customer refused":       customerDocument(CustomerPage{CreditShown: true, SalesShown: true, ExposureError: &r, LimitsError: &r, SalesError: &r}),
		"NewCustomer":            NewCustomer(signedIn(), CustomerForm{SupplierForm: supplierFormView(true)}),
		"new customer barred":    newCustomerPage(CustomerForm{Barred: true}),
		"new customer plain":     newCustomerPage(CustomerForm{SupplierForm: supplierFormView(false)}),
		"CustomerLimitDocument":  CustomerLimitDocument(signedIn(), limitPage(true)),
		"limit plain":            customerLimitPage(limitPage(false)),
		"limit barred":           customerLimitPage(CustomerLimitPage{Barred: true}),
		"limit choose":           customerLimitPage(CustomerLimitPage{Customer: "/customers/1", Choose: []Option{{Value: "c1", Text: "Acme"}}}),
		"limit changes refused":  customerLimitPage(CustomerLimitPage{Customer: "/customers/1", Limit: &CustomerLimit{Limit: Money{"1.00", "EUR"}}, ChangesError: &r}),
		"limit form first, done": customerLimitPage(CustomerLimitPage{Customer: "/customers/1", Done: i18n.CustomerLimitRequested, Form: limitFormView(false)}),
		"limit form sent back":   limitForm(*limitFormView(true)),
	}
}

// customerPage is a customer: with everything, or plain.
func customerPage(full bool) CustomerPage {
	cp := CustomerPage{Partner: supplierPage(false)}
	if !full {
		return cp
	}
	cp.Partner = supplierPage(true)
	cp.Done, cp.CreditShown, cp.SalesShown = i18n.CustomerDoneCreated, true, true
	cp.Orders, cp.Invoices, cp.Statement, cp.NewLimit = "/sales-orders?customer_id=1", "/customer-invoices?customer_id=1", "/receivables/statement?customer=1",
		"/customers/1/credit-limit"
	cp.Companies = []CustomerCompany{{Company: "Acme GmbH", Named: true, Account: "120000", Term: "NT30", Current: true, Limit: "/customers/1/credit-limit?x"},
		{Company: "01929a1e-4c2b-7a10-9b3e-1f2a3b4c5d41", PostingBlocked: true, Exposure: "/customers/1?legal_entity_id=2"}}
	limit, available := Money{"5000.00", "EUR"}, Money{"-50.00", "EUR"}
	cp.Exposure = &CustomerExposure{Company: "2000 Acme GmbH", Day: day, OpenItems: Money{"4000.00", "EUR"}, OpenOrders: Money{"1050.00", "EUR"},
		Exposure: Money{"5050.00", "EUR"}, Items: 2, Orders: 1, Limit: &limit, Available: &available, Within: true}
	cp.Limits = []CustomerLimit{{Company: "2000 Acme GmbH", Limit: limit, From: &day, To: &day, Review: &day, Status: Label{Key: i18n.CustomerLimitActive},
		Pending: true, Path: "/customers/1/credit-limit?x"}, {Company: "1000 Acme", Limit: limit, Status: Label{Key: i18n.CustomerLimitPending}},
		{Company: "3000 Acme", Limit: limit, Status: Label{Raw: "frozen"}}}
	cp.LimitsMore, cp.SalesMore = "/customers/1?limits_page=l", "/customers/1?sales_page=s"
	cp.Sales = []CustomerSales{{Company: "2000 Acme GmbH", PriceGroup: "RETAIL", PriceGroupName: "Retail", Change: "/s"}, {Company: "1000 Acme"}}
	cp.NewSales = "/n"
	return cp
}

// limitPage is a credit limit's page: with a limit, its waiting change
// and its changes, or a first limit with its exposure and its form.
func limitPage(full bool) CustomerLimitPage {
	exposure := customerPage(true).Exposure
	lp := CustomerLimitPage{Customer: "/customers/1", Number: "C0001", Name: "Northwind", Company: "2000 Acme GmbH", Exposure: exposure,
		Form: limitFormView(false)}
	if !full {
		exposure.Limit = nil
		return lp
	}
	before := Money{"4000.00", "EUR"}
	lp.Limit, lp.Waiting, lp.WaitingRequest, lp.Form = &customerPage(true).Limits[0], true, "/approvals/9", nil
	lp.Done, lp.Refusal, lp.ChangesMore = i18n.CustomerLimitChanged, new(refusal()), "/customers/1/credit-limit?changes_page=c"
	lp.Changes = []CustomerLimitChange{{Kind: Label{Key: i18n.CustomerLimitKindChange}, Status: Label{Key: i18n.SupplierChangePending},
		Limit: Money{"6000.00", "EUR"}, Before: &before, From: &day, By: Name{Text: "Avery"}, Created: day, Request: "/approvals/9"},
		{Kind: Label{Key: i18n.CustomerLimitKindCreate}, Status: Label{Key: i18n.SupplierChangeAppliedStatus}, Limit: before, Created: day, Decided: &day}}
	return lp
}

// limitFormView is the limit's form: a first one, or a change sent back
// with what is wrong.
func limitFormView(update bool) *CustomerLimitForm {
	f := &CustomerLimitForm{Action: "/customers/1/credit-limit", CSRF: "c", Key: "k", Company: "c1", Currency: "EUR"}
	if update {
		f.Update, f.ETag = true, `"3"`
		f.Values = map[string]string{FieldLimitAmount: "-1", FieldLimitTo: "x"}
		f.Errors = map[string]i18n.Key{FieldLimitAmount: i18n.SearchAmountInvalid, FieldLimitTo: i18n.FilterDateInvalid}
	}
	return f
}

// TestCustomerForms: the lane's forms are real forms posting the CSRF
// token first and their own idempotency key, the limit's version as
// If-Match and its company besides, each with one submit button; a
// form sent back says what is wrong on each field and links to it.
func TestCustomerForms(t *testing.T) {
	create := "csrf_token idempotency_key"
	for _, sec := range customerSections {
		for _, in := range sec.fields {
			create += " " + in.name
		}
	}
	create += strings.Repeat(" tax_country tax_scheme tax_value", len(taxNumbersView().shown())) + " " + FieldSupplierConfirm
	const limit = "csrf_token if_match idempotency_key legal_entity_id limit_amount valid_from valid_to next_review_on"
	for name, tc := range map[string]struct {
		form           templ.Component
		action, fields string
	}{
		"create": {newPartnerForm(supplierFormView(true), customerFormOf), NewCustomerPath, create},
		"limit":  {limitForm(*limitFormView(true)), "/customers/1/credit-limit", limit},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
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
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			if got, _ := attr(find(form, "button"), "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
		})
	}
	text := textOf(t, limitForm(*limitFormView(true)))
	for _, want := range []string{"Change the limit", "Check these fields", "Enter an amount with at most the currency's decimals", "Enter a date"} {
		if !strings.Contains(text, want) {
			t.Errorf("the limit's form sent back: got %q, want %q in it", text, want)
		}
	}
}

// TestCustomerPages: a customer's page shows the ways to its documents,
// its exposure as the API gave it with the check's word, and its limits
// with a change waiting; the limit's page links the waiting change's
// approval request and offers no form while it waits.
func TestCustomerPages(t *testing.T) {
	text := textOf(t, customerDocument(customerPage(true)))
	for _, want := range []string{"Its sales orders", "Its invoices", "Its account statement", "Open items (2)", "4,000.00", "Exposure", "5,050.00",
		"Credit check Within the limit", "A change waits for approval", "RETAIL Retail", "120000 NT30"} {
		if !strings.Contains(text, want) {
			t.Errorf("the customer's page: got %q, want %q in it", text, want)
		}
	}
	over := customerPage(true)
	over.Exposure.Within = false
	if text := textOf(t, customerDocument(over)); !strings.Contains(text, "Over the limit") {
		t.Errorf("an exposure over its limit: got %q", text)
	}
	lp := limitPage(true)
	if find(parse(t, locale(t), customerLimitPage(lp)), "form") != nil {
		t.Error("a limit whose change waits: a form is offered")
	}
	if text := textOf(t, customerLimitPage(lp)); !strings.Contains(text, "A change waits for approval") || !strings.Contains(text, "Open the approval request") {
		t.Errorf("the limit's page: got %q, want the change waiting and its request", text)
	}
}
