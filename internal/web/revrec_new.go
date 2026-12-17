package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A confirmed sales order's revenue contract (ADR-0068 §3-§4, T81a). The
// API creates it by itself shortly after the order is confirmed, and
// refuses a second (409 revenue.contract_exists): the sales order's link
// therefore leads to the order's contract when it has one, and offers to
// create it only when it has none yet (an order confirmed before
// contracts came by themselves, or whose event is still unread). The
// contract is created a draft; nothing is posted.

// revRecNewBarred answers a person who may not create contracts with no
// form, and says so; it reports whether it did. Nothing but the person is
// read.
func (s *Server) revRecNewBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permWriteRevenue) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.RevRecNewPage(s.page(i18n.RevRecNewTitle, ui.RevenueContractsPath, p, m), ui.RevRecNewForm{Barred: true}))
	return true
}

// revRecNew leads to the order's revenue contract, or, when it has none
// yet, offers to create it; an address that names no order says how to
// get here.
func (s *Server) revRecNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	switch {
	case !ok:
	case !m.may(permWriteRevenue):
		s.revRecNewRead(w, r, p, m)
	default:
		s.showRevRecNew(w, r, p, m, r.URL.Query().Get(ui.RevRecOrder), http.StatusOK, ui.RevRecNewForm{})
	}
}

// revRecNewRead leads a person who may read contracts but not create
// them to the order's contract, which the API created by itself; with
// none yet the page says it is still to come, which is a state of the
// order and no refusal (the crawl's findings, 2026-12-17: the sales
// order's link led such a person to a 403). For a person who may not
// read contracts, or when the lookup is refused, the page says they may
// not create it.
func (s *Server) revRecNewRead(w http.ResponseWriter, r *http.Request, p *person, m me) {
	if id, err := uuid.Parse(r.URL.Query().Get(ui.RevRecOrder)); err == nil && m.may(permRevRecRead) {
		contract, refused, ok := s.revRecOfOrder(w, r, p, m, id, &ui.RevRecNewForm{})
		switch {
		case !ok:
			return
		case contract != uuid.Nil:
			http.Redirect(w, r, ui.RevenueContractPath(contract.String()), http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
			return
		case refused == 0:
			s.render(w, r, http.StatusOK, ui.RevRecNewPage(s.page(i18n.RevRecNewTitle, ui.RevenueContractsPath, p, m),
				ui.RevRecNewForm{Pending: true, OrderPath: salesOrderPath(id)}))
			return
		}
	}
	s.revRecNewBarred(w, r, p, m)
}

// showRevRecNew renders the order's page with status, or leads to the
// order's contract (303) when it has one: the order, when the person may
// read orders, and the form under its key ("" a fresh one).
func (s *Server) showRevRecNew(w http.ResponseWriter, r *http.Request, p *person, m me, order string, status int, f ui.RevRecNewForm) {
	shell := s.page(i18n.RevRecNewTitle, ui.RevenueContractsPath, p, m)
	id, err := uuid.Parse(order)
	if err != nil {
		s.render(w, r, http.StatusBadRequest, ui.RevRecNewPage(shell, ui.RevRecNewForm{Missing: true}))
		return
	}
	contract, refused, ok := s.revRecOfOrder(w, r, p, m, id, &f)
	switch {
	case !ok:
		return
	case contract != uuid.Nil:
		http.Redirect(w, r, ui.RevenueContractPath(contract.String()), http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	case refused != 0 && status == http.StatusOK:
		status = refused
	}
	f.Order, f.OrderPath, f.CSRF, f.Key = id.String(), salesOrderPath(id), p.CSRF, keptOrNew(f.Key)
	if m.may(permReadSalesOrders) {
		res, err := s.API.GetSalesOrder(r.Context(), gen.GetSalesOrderParams{ID: id})
		got, isOrder := res.(*gen.GetSalesOrderOKHeaders)
		if !isOrder {
			prob, show := s.refusal(w, r, p, "getSalesOrder", res, err)
			if !show {
				return
			}
			f.OrderRefusal = explainIn(i18n.RevRecProblems, i18n.RevRecOrderRefused, prob, m)
		} else {
			o := got.Response
			net := moneyOf(o.NetAmount)
			f.Number, f.Customer, f.Status, f.Net = o.DocumentNumber, ui.PartyName{Number: o.CustomerNumber, Name: o.CustomerName},
				labelOf(salesOrderStatuses, o.Status), &net
		}
	}
	s.render(w, r, status, ui.RevRecNewPage(shell, f))
}

// revRecOfOrder is the id of the order's contract, uuid.Nil when it has none;
// the status of the API's refusal of the lookup, said on f, or 0. ok is
// false when the answer was written instead.
func (s *Server) revRecOfOrder(w http.ResponseWriter, r *http.Request, p *person, m me, order uuid.UUID, f *ui.RevRecNewForm) (uuid.UUID, int, bool) {
	res, err := s.API.ListRevenueContracts(r.Context(), gen.ListRevenueContractsParams{SalesOrderID: gen.NewOptUUID(order)})
	page, ok := res.(*gen.RevenueContractPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listRevenueContracts", res, err)
		if !show {
			return uuid.Nil, 0, false
		}
		if f.Refusal == nil {
			f.Refusal = explainIn(i18n.RevRecProblems, i18n.RevRecListRefused, prob, m)
		}
		return uuid.Nil, int(prob.Status), true
	}
	if len(page.Items) == 0 {
		return uuid.Nil, 0, true
	}
	return page.Items[0].ID, 0, true
}

// revRecCreate creates the order's contract (createRevenueContract):
// created, or sent again under the same key, the person goes to the
// contract; refused because the order has one meanwhile, to that one;
// refused otherwise, the page says why with a fresh key.
func (s *Server) revRecCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.RevenueContractsPath, i18n.RevRecNav)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.revRecNewBarred(w, r, p, m) {
		return
	}
	order := r.PostForm.Get(ui.RevRecOrder)
	id, err := uuid.Parse(order)
	if err != nil {
		s.render(w, r, http.StatusBadRequest, ui.RevRecNewPage(s.page(i18n.RevRecNewTitle, ui.RevenueContractsPath, p, m), ui.RevRecNewForm{Missing: true}))
		return
	}
	res, err := s.API.CreateRevenueContract(r.Context(), &gen.RevenueContractCreate{SalesOrderID: id}, gen.CreateRevenueContractParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RevenueContractHeaders); ok {
		http.Redirect(w, r, ui.RevenueContractPath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "createRevenueContract", res, err)
	if !show {
		return
	}
	if prob.Code == "revenue.contract_exists" {
		var f ui.RevRecNewForm
		if contract, _, ok := s.revRecOfOrder(w, r, p, m, id, &f); !ok || contract != uuid.Nil {
			if ok {
				http.Redirect(w, r, ui.RevenueContractPath(contract.String())+"?done=exists", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
			}
			return
		}
	}
	s.showRevRecNew(w, r, p, m, order, int(prob.Status), ui.RevRecNewForm{Refusal: explainIn(i18n.RevRecProblems, i18n.RevRecNewRefused, prob, m)})
}
