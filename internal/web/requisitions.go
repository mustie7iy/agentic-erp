package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Requisitions: the list, a requisition with its approval, its form, its submission and cancellation, and the purchase order made from it (batch 118, lane requisitions; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, the requisitions' list and a
// requisition's page with its requester's decisions. The form of a new
// requisition and of a draft's change is in requisitions_form.go.
// routes.go and operations.go already call both and need no further
// change.
//
// An approved requisition is ordered on the new purchase order's form
// (the lane orderform's), which the page links to with the requisition in
// its address: createPurchaseOrder takes a supplier, an order date and
// items with their tax codes besides the requisition, none of which the
// requisition holds for certain, so no order is created from here.

// requisitionRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) requisitionRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.RequisitionsPath, s.signedIn(s.requisitionList))
	route("GET "+ui.NewRequisitionPath, s.signedIn(s.newRequisition))
	route("POST "+ui.NewRequisitionPath, s.signedIn(s.csrf(s.createRequisition)))
	route("GET "+ui.RequisitionsPath+"/{id}", s.signedIn(s.requisitionDoc))
	route("GET "+ui.RequisitionsPath+"/{id}/"+ui.RequisitionEdit, s.signedIn(s.editRequisition))
	route("POST "+ui.RequisitionsPath+"/{id}/"+ui.RequisitionEdit, s.signedIn(s.csrf(s.saveRequisition)))
	for verb := range requisitionOps {
		route("POST "+ui.RequisitionsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideRequisition(verb))))
	}
}

// The lane's permissions, each an operation's x-permission: the reads,
// the requester's writes (create, update, submit and cancel share one),
// and those the page offers the ways on by (advisory, ADR-0052 §7): the
// new purchase order's form and the RFQ's page. procurement.order.create
// is declared by other lanes of the batch under their own names too.
const (
	permReadRequisitions        = "procurement.requisition.read"
	permWriteRequisitions       = "procurement.requisition.create"
	permCreateOrdersRequisition = "procurement.order.create"
	permReadRfqsRequisition     = "procurement.rfq.read"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the list names
// its companies and requesters (its suppliers by the API's expansion); a
// requisition's page its company, its requester, and its items' accounts
// and cost centers; the forms suggest the company's accounts, a change's
// showing the draft's cost centers by their codes besides. Sending a form
// looks its codes up (entry_lookup.go): they are not a page's reads.
var (
	opGetRequisition     = Operation{ID: "getRequisition", HiddenBy: permReadRequisitions}
	opCenters            = Operation{ID: "listCostCenters", HiddenBy: permReadCenters}
	opRequisitionList    = []Operation{opMe, opCompanies, {ID: "listRequisitions", HiddenBy: permReadRequisitions}, opNames}
	opRequisitionDoc     = []Operation{opMe, opGetRequisition, opCompanies, opNames, opAccounts, opCenters}
	opRequisitionNew     = []Operation{opMe, opCompanies, opAccounts}
	opRequisitionEdit    = []Operation{opMe, opGetRequisition, opCompanies, opAccounts, opCenters}
	opRequisitionLookups = []Operation{{ID: "listAccounts", Lookup: true}, {ID: "listCostCenters", Lookup: true}, {ID: "listBusinessPartners", Lookup: true}}
	// requisitionOps are the requester's decisions on a requisition, by
	// the verb in their routes.
	requisitionOps = map[string]Operation{
		ui.RequisitionSubmit: {ID: "submitRequisition", HiddenBy: permWriteRequisitions},
		ui.RequisitionCancel: {ID: "cancelRequisition", HiddenBy: permWriteRequisitions},
	}
)

// requisitionScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var requisitionScreens = func() map[string][]Operation {
	out := map[string][]Operation{
		"GET /purchasing/requisitions":     opRequisitionList,
		"GET /purchasing/requisitions/new": opRequisitionNew,
		"POST /purchasing/requisitions/new": append(append([]Operation{{ID: "createRequisition", HiddenBy: permWriteRequisitions}}, opRequisitionNew...),
			opRequisitionLookups...),
		"GET /purchasing/requisitions/{id}":      opRequisitionDoc,
		"GET /purchasing/requisitions/{id}/edit": opRequisitionEdit,
		"POST /purchasing/requisitions/{id}/edit": append(append([]Operation{{ID: "updateRequisition", HiddenBy: permWriteRequisitions}}, opRequisitionEdit...),
			opRequisitionLookups...),
	}
	for verb, op := range requisitionOps {
		out["POST /purchasing/requisitions/{id}/"+verb] = append([]Operation{op}, opRequisitionDoc...)
	}
	return out
}()

// requisitionPageSize is how many requisitions a list page shows.
const requisitionPageSize = 25

// The requisitions' statuses the catalog names, the list's tabs (every
// status first), and the notices of what was just done to one.
var (
	requisitionStatuses = map[string]i18n.Key{"draft": i18n.RequisitionStatusDraft, "pending_approval": i18n.RequisitionStatusPending,
		"approved": i18n.RequisitionStatusApproved, "rejected": i18n.RequisitionStatusRejected, "cancelled": i18n.RequisitionStatusCancelled,
		"ordered": i18n.RequisitionStatusOrdered, "in_sourcing": i18n.RequisitionStatusInSourcing}
	requisitionTabs = []string{"", "draft", "pending_approval", "approved", "in_sourcing", "ordered", "rejected", "cancelled"}
	requisitionDone = map[string]i18n.Key{"created": i18n.RequisitionDoneCreated, "changed": i18n.RequisitionDoneChanged,
		"submitted": i18n.RequisitionDoneSubmitted, "approved": i18n.RequisitionDoneApproved, "cancelled": i18n.RequisitionDoneCancelled}
)

// requisitionPath is a requisition's page.
func requisitionPath(id uuid.UUID) string { return ui.RequisitionPath(id.String()) }

// suppliersExpanded is the expansion that names a requisition's supplier
// when the person may read business partners (advisory, ADR-0052 §7: the
// API leaves it out for anyone else), none otherwise.
func (m me) suppliersExpanded() []string {
	if m.may(permReadSuppliers) {
		return []string{"supplier"}
	}
	return nil
}

// supplierText is the supplier an expansion names, by number and name;
// by its id where the answer names it without one (a person who may not
// read suppliers is not told there is none); "" without a supplier.
func supplierText(exp gen.OptExpanded, id gen.OptUUID) string {
	if sup, ok := exp.Value.Supplier.Get(); ok && exp.Set {
		return sup.Number + " " + sup.Name
	}
	return idText(id)
}

// requisitionList is the requisitions' list: a company's, or every
// company's the person may see, the latest first, by status.
func (s *Server) requisitionList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.RequisitionList{Tabs: requisitionStatusTabs(q), Status: q.Get(ui.FieldStatus), Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	if m.may(permWriteRequisitions) {
		l.New = ui.NewRequisitionPath
	}
	params := gen.ListRequisitionsParams{PageSize: gen.NewOptInt32(requisitionPageSize), OrderBy: gen.NewOptString("created_at desc"),
		Expand: m.suppliersExpanded()}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListRequisitions(ctx, params)
		page, isPage := res.(*gen.RequisitionPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listRequisitions", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.RequisitionProblems, i18n.RequisitionRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = s.requisitionRows(r, p, page.Items, companies)
			l.More = nextList(ui.RequisitionsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Requisitions(s.page(i18n.RequisitionTitle, ui.RequisitionsPath, p, m), l))
}

// requisitionStatusTabs are the list's statuses, each keeping the
// company and starting at its first page.
func requisitionStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(requisitionTabs))
	for _, st := range requisitionTabs {
		k := requisitionStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.RequisitionsFor(with(with(q, ui.FieldStatus, st), ui.FieldPage, "")),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// requisitionRows are a page of requisitions, each with its company and
// its requester by name.
func (s *Server) requisitionRows(r *http.Request, p *person, items []gen.Requisition, companies map[uuid.UUID]string) []ui.RequisitionRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.RequesterID)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.RequisitionRow, 0, len(items))
	for _, it := range items {
		row := ui.RequisitionRow{Path: requisitionPath(it.ID), Number: it.DocumentNumber, Status: labelOf(requisitionStatuses, it.Status),
			Company: companies[it.LegalEntityID], Requester: names[it.RequesterID], Supplier: supplierText(it.Expanded, it.SupplierID), Date: it.RequisitionDate,
			Total: moneyOf(it.TotalAmount)}
		if d, ok := it.NeededBy.Get(); ok {
			row.NeededBy = &d
		}
		out = append(out, row)
	}
	return out
}

// readRequisition reads the requisition (getRequisition) and its ETag,
// its supplier named when the person may read suppliers. ok is false when
// the answer is already written: not found, or the refusal on a page of
// its own, under the list's row of the navigation, with the way back.
func (s *Server) readRequisition(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Requisition, string, bool) {
	res, err := s.API.GetRequisition(r.Context(), gen.GetRequisitionParams{ID: id, Expand: m.suppliersExpanded()})
	if got, ok := res.(*gen.GetRequisitionOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	prob, show := s.refusal(w, r, p, "getRequisition", res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.RequisitionDocTitle, ui.RequisitionsPath, p, m), i18n.RequisitionDocRefusedTitle,
			ui.RequisitionsPath, i18n.RequisitionBack, *explainIn(i18n.RequisitionProblems, i18n.RequisitionDocRefusedTitle, prob, m)))
	}
	return gen.Requisition{}, "", false
}

// requisitionDoc is a requisition's page.
func (s *Server) requisitionDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRequisition(w, r, p, m, id, http.StatusOK, nil)
}

// showRequisition reads the requisition and renders its page with
// status: its summary, its items with their accounts and cost centers
// named, the ways on from it and its requester's decisions, fresh, and
// the API's refusal of what the person asked.
func (s *Server) showRequisition(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	req, tag, ok := s.readRequisition(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	d := ui.RequisitionDoc{Number: req.DocumentNumber, Status: labelOf(requisitionStatuses, req.Status), Company: s.companies(ctx, m)[req.LegalEntityID],
		Requester: s.names(ctx, p, []uuid.UUID{req.RequesterID})[req.RequesterID], Supplier: supplierText(req.Expanded, req.SupplierID), Currency: req.Currency,
		Date: req.RequisitionDate, Total: moneyOf(req.TotalAmount), Created: req.CreatedAt, RfqNumber: req.RfqDocumentNumber.Or(""),
		Done: requisitionDone[r.URL.Query().Get("done")], Refusal: refused}
	if day, ok := req.NeededBy.Get(); ok {
		d.NeededBy = &day
	}
	accounts := s.chartOf(ctx, m, req.LegalEntityID).names()
	var centers book
	if m.may(permReadCenters) {
		centers, _ = s.costCenters(ctx, req.LegalEntityID)
	}
	for _, it := range req.Items {
		d.Items = append(d.Items, ui.RequisitionItem{No: it.ItemNo.Or(0), Key: it.ItemKey.Or(""), Text: it.Description,
			Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Price: moneyOf(it.UnitPrice), PriceUnit: it.PriceUnit.Or(1),
			Account: accountText(accounts, it.AccountID), CostCenter: codeIn(centers, it.CostCenterID)})
	}
	requisitionWays(&d, req, m)
	requisitionForms(&d, req, m, p, tag)
	s.render(w, r, status, ui.Requisition(s.page(i18n.RequisitionDocTitle, ui.RequisitionsPath, p, m), d))
}

// requisitionWays are the ways on from a requisition, each offered by the
// permission its page's first read needs (advisory, ADR-0052 §7): its
// supplier's page (named only for a person who may read suppliers), its
// approval request, the RFQ sourcing it, and, once it is approved, the
// new purchase order's form for it.
func requisitionWays(d *ui.RequisitionDoc, req gen.Requisition, m me) {
	if sup, ok := req.SupplierID.Get(); ok && m.may(permReadSuppliers) {
		d.SupplierPath = ui.SuppliersPath + "/" + sup.String()
	}
	if request, ok := req.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		d.Approval = ui.ApprovalsPath + "/" + request.String()
	}
	if rfq, ok := req.RfqID.Get(); ok && m.may(permReadRfqsRequisition) {
		d.Rfq = ui.RfqPath(rfq.String())
	}
	if req.Status == "approved" && m.may(permCreateOrdersRequisition) {
		d.Order = ui.OrderRequisitionPath(req.ID.String())
	}
}

// requisitionForms are the requester's decisions on the requisition
// (advisory, ADR-0052 §7: the API decides each call): a draft is changed,
// submitted or cancelled, one waiting for approval or approved cancelled;
// for another person who may request, why there are none.
func requisitionForms(d *ui.RequisitionDoc, req gen.Requisition, m me, p *person, tag string) {
	var verbs []string
	switch req.Status {
	case "draft":
		verbs = []string{ui.RequisitionSubmit, ui.RequisitionCancel}
	case "pending_approval", "approved":
		verbs = []string{ui.RequisitionCancel}
	}
	switch {
	case len(verbs) == 0 || !m.may(permWriteRequisitions):
		return
	case req.RequesterID != m.ID:
		d.Why = i18n.RequisitionWhyOthers
		return
	}
	if req.Status == "draft" {
		d.Edit = ui.RequisitionEditPath(req.ID.String())
	}
	for _, verb := range verbs {
		d.Actions = append(d.Actions, ui.RequisitionAction{Verb: verb, Action: requisitionPath(req.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag,
			Key: uuid.NewString()})
	}
}

// decideRequisition takes the decision verb on the requisition: done, the
// person goes to its page, which says so; refused (another person's, a
// status that no longer allows it, no approval policy), the page is read
// again and says why.
func (s *Server) decideRequisition(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, requisitionPath(id), i18n.RequisitionBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var res any
		done := "cancelled"
		if verb == ui.RequisitionSubmit {
			res, err = s.API.SubmitRequisition(r.Context(), gen.SubmitRequisitionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
			done = "submitted"
		} else {
			res, err = s.API.CancelRequisition(r.Context(), gen.CancelRequisitionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if got, ok := res.(*gen.UpdateRequisitionOKHeaders); ok {
			if verb == ui.RequisitionSubmit && got.Response.Status == "approved" {
				done = "approved" // no approval was required
			}
			http.Redirect(w, r, requisitionPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, requisitionOps[verb].ID, res, err); show {
			s.showRequisition(w, r, p, m, id, int(prob.Status), explainIn(i18n.RequisitionProblems, i18n.RequisitionDecisionRefusedTitle, prob, m))
		}
	}
}
