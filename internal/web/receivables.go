package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Receivables: the aging of the customers' open items and a customer's account
// statement (batch 119, lane receivables; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and what both pages share;
// receivables_aging.go holds the aging and its download,
// receivables_statement.go the statement. Every figure is the API's,
// computed at the read (ADR-0063 §10, T75p): the workspace adds no amount up
// and never puts two currencies into one figure.

// permReadReceivableItems is the permission the aging and the statement are
// read with, the x-permission of both operations. Other Sales lanes read
// with it too, under their own names; integration makes them one.
const permReadReceivableItems = "receivables.invoice.read"

// receivablePageSize is how many rows a page of the aging or the statement
// shows (the Sales lanes' 25, within the page-weight budget).
const receivablePageSize = 25

// receivableRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) receivableRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ReceivablesAgingPath, s.signedIn(s.receivablesAging))
	route("GET "+ui.ReceivablesAgingPath+ui.CSVSuffix, s.signedIn(s.receivablesAgingCSV))
	route("GET "+ui.ReceivablesStatementPath, s.signedIn(s.customerStatement))
}

// opReceivablesAging is the aging's read; opCustomerByNumber looks the
// statement's customer up by the number typed.
var (
	opReceivablesAging = Operation{ID: "getReceivablesAging", HiddenBy: permReadReceivableItems}
	opCustomerByNumber = Operation{ID: "listBusinessPartners", HiddenBy: permReadSuppliers}
)

// receivableScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The aging makes
// four calls, its download the person and its pages, the statement five.
var receivableScreens = map[string][]Operation{
	"GET " + ui.ReceivablesAgingPath:                {opMe, opCompanies, opToday, opReceivablesAging},
	"GET " + ui.ReceivablesAgingPath + ui.CSVSuffix: {opMe, paged(opReceivablesAging)},
	"GET " + ui.ReceivablesStatementPath: {opMe, opCompanies, opToday, opCustomerByNumber,
		{ID: "getCustomerAccountStatement", HiddenBy: permReadReceivableItems}},
}

// receivableRefusal is the API's refusal of one of the lane's reads as the
// page says it, in the lane's words where it has its own, with its status;
// ok is false when the answer was written instead (refusal).
func (s *Server) receivableRefusal(w http.ResponseWriter, r *http.Request, p *person, m me, op string, title i18n.Key, res any,
	err error) (*ui.Refusal, int, bool) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return nil, 0, false
	}
	return explainIn(i18n.ReceivableProblems, title, prob, m), int(prob.Status), true
}
