package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The round trips of lane scrpay's payables forms (PO 2026-12-22: a
// screen for every operation): a down payment request created and
// cancelled, and an invoice entered without its document.

// TestRoundTripsOfDownPaymentRequests: a request created for a supplier
// (refused first for an amount that is no number) and cancelled with its
// reason (refused without one); then an invoice entered by hand without
// an order (refused first without the supplier's invoice number).
func TestRoundTripsOfDownPaymentRequests(t *testing.T) {
	endToEnd(t)
	s := newDownPayments(t)
	s.f.Tenant.Grant(t, "partner.supplier.read", s.f.Approver) // the form looks the supplier up by its number
	v := visiting(t, s.stack)
	ours := func(t *testing.T) map[string]any {
		t.Helper()
		for _, r := range apiItems(t, s.stack, s.f.Tenant.Human, "/v1/down-payment-requests?page_size=100") {
			if r["reference"] == "ADV-E2E" {
				return r
			}
		}
		return nil
	}
	held := func(t *testing.T) string {
		t.Helper()
		r := ours(t)
		if r == nil {
			return "none"
		}
		return fmt.Sprintf("%v %v %v %v", r["amount"], r["tax_code"], r["status"], r["cancel_reason"])
	}
	roundTrip(t, v, trip{route: "POST /down-payment-requests/new", page: ui.NewDPRequestPath, form: "dprequest",
		wrong: map[string]string{ui.FieldCompany: s.f.DE.String(), ui.FieldDPSupplier: "BP90000001", ui.FieldDPAmount: "lots", ui.FieldDPCurrency: "EUR",
			ui.FieldDPTaxCode: "V1", ui.FieldDPDue: "2026-03-25", ui.FieldDPReference: "ADV-E2E"},
		field: ui.FieldDPAmount, right: map[string]string{ui.FieldDPAmount: "357.00"},
		read: held, want: "map[amount:357.00 currency:EUR] V1 open <nil>",
		done: "The down payment request is created", shown: []string{"ADV-E2E", "357.00", "2026-03-25"},
		list: ui.DPRequestsPath + "?status=open", listed: []string{"BP90000001", "357.00"}})
	page := ui.DPRequestPath(fmt.Sprint(ours(t)["id"]))
	roundTrip(t, v, trip{route: "POST /down-payment-requests/{id}/cancel", page: page, form: "dprequest-cancel",
		wrong: map[string]string{ui.FieldComment: ""}, field: ui.FieldComment, right: map[string]string{ui.FieldComment: "The order was changed"},
		read: held, want: "map[amount:357.00 currency:EUR] V1 cancelled The order was changed",
		done: "The down payment request is cancelled.", shown: []string{"The order was changed"},
		list: ui.DPRequestsPath + "?status=cancelled", listed: []string{"357.00"}})

	entered := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, inv := range apiItems(t, s.stack, s.f.Tenant.Human, "/v1/supplier-invoices?page_size=100") {
			if inv["supplier_reference"] == "HAND-7" {
				out = append(out, fmt.Sprintf("%v %v %v", inv["status"], inv["source"], inv["gross_amount"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /invoices/new", page: ui.NewInvoicePath, form: "newinvoice",
		wrong: map[string]string{ui.FieldCompany: s.f.DE.String(), ui.FieldNewInvSupplier: "BP90000002", ui.FieldNewInvReference: "",
			ui.FieldNewInvDate: "2026-03-12", ui.FieldNewInvCurrency: "EUR", ui.FieldNewInvGross: "59.50", ui.FieldNewInvTax: "9.50",
			ui.FieldNewInvText: "Courier, March", ui.FieldNewInvQuantity: "1", ui.FieldNewInvUnit: "EA", ui.FieldNewInvAmount: "50.00",
			ui.FieldNewInvTaxCode: "V1", ui.FieldNewInvAccount: "520000"},
		field: ui.FieldNewInvReference, right: map[string]string{ui.FieldNewInvReference: "HAND-7"},
		read: entered, want: "parked manual map[amount:59.50 currency:EUR]",
		done: "The invoice is entered and parked", shown: []string{"HAND-7", "Courier, March", "59.50"},
		list: "/invoices?status=parked", listed: []string{"HAND-7"}})
}

// TestPayablesEntriesInTheBrowser: the down payment requests' list, a
// request's page, its form and the form of an invoice entered by hand,
// in English and French at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func TestPayablesEntriesInTheBrowser(t *testing.T) {
	s := newDownPayments(t)
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	request := fmt.Sprint(apiItems(t, s.stack, s.f.Tenant.Human, "/v1/down-payment-requests?page_size=1")[0]["id"])
	paths := []string{ui.DPRequestsPath, ui.DPRequestPath(request), ui.NewDPRequestPath, ui.NewInvoicePath, ui.ICBillingsPath}
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}
