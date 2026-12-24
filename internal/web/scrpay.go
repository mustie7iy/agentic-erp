package web

import (
	"maps"
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The screens of lane scrpay (PO 22 Dec 2026: every operation gets a
// screen): received e-invoices and an outgoing one's tax data, the
// transmission deadlines (einvoices*.go), the payables operations without
// a screen before (down payment requests, expense reports, an invoice
// entered without a document, a receiving company's invoice from an
// intercompany billing) and the payments ones (a bank file's download and
// the bank's status report on it, a statement's gap accepted). routes.go
// and operations.go call scrpayRoutes and take scrpayScreens in.

// scrpayRoutes routes the lane's screens.
func (s *Server) scrpayRoutes(route func(string, http.HandlerFunc)) {
	for _, routes := range []func(func(string, http.HandlerFunc)){
		s.bankFileRoutes, s.statementGapRoutes, s.dpRequestRoutes, s.expenseRoutes, s.invoiceNewRoutes, s.icBillingRoutes,
		s.einvoiceRoutes, s.outgoingRoutes,
	} {
		routes(route)
	}
}

// scrpayScreens are the operations each of the lane's routes calls.
var scrpayScreens = func() map[string][]Operation {
	out := map[string][]Operation{}
	for _, m := range []map[string][]Operation{
		bankFileScreens, statementGapScreens, dpRequestScreens, expenseScreens, invoiceNewScreens, icBillingScreens,
		einvoiceScreens, outgoingScreens,
	} {
		maps.Copy(out, m)
	}
	return out
}()

// payablesProblems are the payables screens' messages, the down payment
// requests' and expense reports' own first.
var payablesProblems = func() map[string]i18n.Key {
	out := maps.Clone(i18n.InvoiceProblems)
	maps.Copy(out, i18n.PayablesScrProblems)
	return out
}()

// invoiceWays are the payables pages the supplier invoices' queue links
// to, those the person may open: an invoice entered without a document
// and the intercompany billings to enter (each with the permission to
// capture invoices, the billings also with the sales billings' read), and
// the down payment requests (the invoices' read).
func invoiceWays(m me) []ui.Way {
	var out []ui.Way
	if m.may(permCaptureInvoices) {
		out = append(out, ui.Way{Path: ui.NewInvoicePath, Label: i18n.NewInvLink})
		if m.may(permReadBillings) {
			out = append(out, ui.Way{Path: ui.ICBillingsPath, Label: i18n.ICBillLink})
		}
	}
	if m.may(permReadInvoices) {
		out = append(out, ui.Way{Path: ui.DPRequestsPath, Label: i18n.DPReqLink})
	}
	return out
}
