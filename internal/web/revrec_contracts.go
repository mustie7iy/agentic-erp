package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The revenue contracts (ADR-0068 §3-§8, T81a-T81e): their list, by
// status, and a contract's page with its obligations, an active
// contract's recognition schedule, and the activation of a draft, which
// allocates its transaction price and fixes it; nothing of it posts.

// revRecList is the contracts' list: a company's or every one the person
// may read, of a status (the drafts unless another is asked for), by
// sales order number.
func (s *Server) revRecList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.RevRecContractList{Tabs: revRecStatusTabs(q), Status: q.Get(ui.FieldStatus), Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	status := http.StatusOK
	if params, valid := revRecListParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListRevenueContracts(ctx, params)
		page, isPage := res.(*gen.RevenueContractPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listRevenueContracts", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.RevRecProblems, i18n.RevRecListRefused, prob, m), int(prob.Status)
		} else {
			for _, c := range page.Items {
				l.Rows = append(l.Rows, ui.RevRecContractRow{Path: ui.RevenueContractPath(c.ID.String()), Order: c.SalesOrderNumber, Company: c.CompanyCode,
					Customer: ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, Status: labelOf(revRecStatuses, c.Status),
					Ended: c.EndedAt.Set, Price: moneyOf(c.TransactionPrice), Obligations: len(c.Obligations)})
			}
			l.More = nextList(ui.RevenueContractsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.RevRecContracts(s.page(i18n.RevRecNav, ui.RevenueContractsPath, p, m), l))
}

// revRecStatusTabs are the list's statuses, each keeping the company and
// starting at its first page.
func revRecStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(revRecTabs))
	for _, t := range revRecTabs {
		tabs = append(tabs, ui.StatusTab{Label: t.label, Path: ui.RevenueContractsFor(with(q, ui.FieldStatus, t.status)),
			Current: q.Get(ui.FieldStatus) == t.status})
	}
	return tabs
}

// revRecListParams are the API's filters the query asks for, by sales
// order number, and whether the company is an id: a status (none: the
// drafts; all: any).
func revRecListParams(q url.Values) (gen.ListRevenueContractsParams, bool) {
	params := gen.ListRevenueContractsParams{PageSize: gen.NewOptInt32(revRecPageSize), OrderBy: gen.NewOptString("sales_order_number")}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("draft")
	case revRecAll:
	default:
		params.Status = gen.NewOptString(st)
	}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, valid
}

// revRecRead reads a contract with its ETag; ok is false when the answer
// was written instead (not found, the API's refusal or failure).
func (s *Server) revRecRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.RevenueContract, string, bool) {
	res, err := s.API.GetRevenueContract(r.Context(), gen.GetRevenueContractParams{ID: id})
	if got, ok := res.(*gen.GetRevenueContractOKHeaders); ok {
		return got.Response, got.ETag.Or(""), true
	}
	s.revRecUnread(w, r, p, m, "getRevenueContract", res, err, i18n.RevRecContractTitle, i18n.RevRecContractRefused, ui.RevenueContractsPath,
		i18n.RevRecNav)
	return gen.RevenueContract{}, "", false
}

// revRecUnread answers a document's read that failed: not found, or the
// API's refusal on a page of its own with the way back to its list.
func (s *Server) revRecUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title, refused i18n.Key,
	list string, listText i18n.Key) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	why := explainIn(i18n.RevRecProblems, refused, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, list, p, m), refused, list, listText, *why))
}

// revRecDoc is a contract's page, with what was just done.
func (s *Server) revRecDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRevRec(w, r, p, m, id, http.StatusOK, ui.RevRecContractDoc{Done: revRecDone[r.URL.Query().Get("done")]})
}

// showRevRec renders the contract's page with status: who created it, its
// obligations or, on its tab, an active contract's schedule, and for a
// draft that has not ended the ways to change it and to activate it, for
// a person who may, with a fresh key.
func (s *Server) showRevRec(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, d ui.RevRecContractDoc) {
	c, tag, ok := s.revRecRead(w, r, p, m, id)
	if !ok {
		return
	}
	revRecContractOf(&d, c, m)
	d.By = s.names(r.Context(), p, []uuid.UUID{c.CreatedBy})[c.CreatedBy]
	if c.Status == "draft" && !c.EndedAt.Set {
		if m.may(permWriteRevenue) {
			d.Edit = ui.RevenueContractEditPath(d.ID)
		}
		if m.may(permRevRecActivate) {
			d.Activate = &ui.RevRecAction{Action: ui.RevenueContractActivatePath(d.ID), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		}
	}
	d.ScheduleShown = d.Active && r.URL.Query().Get(ui.RevRecView) == ui.RevRecViewSchedule
	if d.ScheduleShown {
		refused, ok := s.revRecSchedule(w, r, p, m, id, &d)
		if !ok {
			return
		}
		if refused != 0 && status == http.StatusOK {
			status = refused
		}
	}
	s.render(w, r, status, ui.RevRecContract(s.page(i18n.RevRecContractTitle, ui.RevenueContractsPath, p, m), d))
}

// revRecContractOf fills the page's contract and its obligations.
func revRecContractOf(d *ui.RevRecContractDoc, c gen.RevenueContract, m me) {
	d.ID, d.Order, d.Company = c.ID.String(), c.SalesOrderNumber, c.CompanyCode+" "+c.CompanyName
	if m.may(permReadSalesOrders) {
		d.OrderPath = salesOrderPath(c.SalesOrderID)
	}
	d.Customer, d.Status, d.Price = ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, labelOf(revRecStatuses, c.Status), moneyOf(c.TransactionPrice)
	d.Changes, d.Ended, d.Created, d.Active = c.Changes, instantOf(c.EndedAt), c.CreatedAt, c.Status == "active"
	for _, o := range c.Obligations {
		ob := ui.RevRecObligation{No: o.ObligationNo, Item: o.OrderItemNo, Key: o.ItemKey.Or(""), Description: o.Description,
			Timing: labelOf(revRecTimings, o.Timing), From: optionalDay(o.ServiceFrom), To: optionalDay(o.ServiceTo), On: optionalDay(o.SatisfiedOn),
			Net: moneyOf(o.NetAmount), Price: moneyOf(o.StandaloneSellingPrice), Ended: instantOf(o.EndedAt)}
		if a, ok := o.AllocatedAmount.Get(); ok {
			ma := moneyOf(a)
			ob.Allocated = &ma
		}
		d.Obligations = append(d.Obligations, ob)
	}
}

// revRecSchedule reads an active contract's schedule into d; the status
// of the API's refusal, said in its place, or 0. ok is false when the
// answer was written instead.
func (s *Server) revRecSchedule(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, d *ui.RevRecContractDoc) (int, bool) {
	res, err := s.API.GetRevenueSchedule(r.Context(), gen.GetRevenueScheduleParams{ID: id})
	v, ok := res.(*gen.RevenueSchedule)
	if !ok {
		prob, show := s.refusal(w, r, p, "getRevenueSchedule", res, err)
		if !show {
			return 0, false
		}
		d.ScheduleRefusal = explainIn(i18n.RevRecProblems, i18n.RevRecScheduleRefused, prob, m)
		return int(prob.Status), true
	}
	sc := &ui.RevRecSchedule{AsOf: v.AsOf, Price: moneyOf(v.TransactionPrice), Recognized: moneyOf(v.RecognizedAmount), Planned: moneyOf(v.PlannedAmount),
		Unscheduled: moneyOf(v.UnscheduledAmount)}
	for _, o := range v.Obligations {
		sc.Obligations = append(sc.Obligations, ui.RevRecScheduleObligation{No: o.ObligationNo, Description: o.Description,
			Timing: labelOf(revRecTimings, o.Timing), Allocated: moneyOf(o.AllocatedAmount), Recognized: moneyOf(o.RecognizedAmount),
			Planned: moneyOf(o.PlannedAmount), Unscheduled: moneyOf(o.UnscheduledAmount)})
	}
	for _, pd := range v.Periods {
		sc.Periods = append(sc.Periods, ui.RevRecPeriod{Year: pd.FiscalYear, Period: pd.FiscalPeriod, Amount: moneyOf(pd.Amount),
			Recognized: moneyOf(pd.RecognizedAmount), Planned: moneyOf(pd.PlannedAmount)})
	}
	d.Schedule = sc
	return 0, true
}

// revRecActivate activates a draft contract (activateRevenueContract) at
// the ETag its page was read at: done, its page says so with the
// allocated amounts; refused, the page is read again and says why, the
// activation offered with a fresh key.
func (s *Server) revRecActivate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RevenueContractPath(id.String()), i18n.RevRecBackContract)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ActivateRevenueContract(r.Context(), gen.ActivateRevenueContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateRevenueContractOKHeaders); ok {
		http.Redirect(w, r, ui.RevenueContractPath(id.String())+"?done=activated", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "activateRevenueContract", res, err)
	if !show {
		return
	}
	s.showRevRec(w, r, p, m, id, int(prob.Status), ui.RevRecContractDoc{Refusal: explainIn(i18n.RevRecProblems, i18n.RevRecActivateRefused, prob, m)})
}
