package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A purchase order's changes: the list, a change with its approval, its form, its submission and cancellation (batch 118, lane orderchanges; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.
//
// A change holds the order's values as they are to read, and its totals
// before and after (PurchaseOrderChange): the API gives no value before.
// So a change's page shows what the change holds beside the order as
// getPurchaseOrder reads it now, compares nothing and computes nothing.

// permCreateOrdersChange is the permission every write of a change
// needs (the x-permission of create-, update-, submit- and
// cancelPurchaseOrderChange). The lanes orders, orderform and
// requisitions declare the same permission under their own names;
// integration makes them one.
const permCreateOrdersChange = "procurement.order.create"

// orderChangePageSize is how many changes the list shows at a time.
const orderChangePageSize = 25

// The change statuses the catalog names, and the notice of what was just
// done.
var (
	orderChangeStatuses = map[string]i18n.Key{"draft": i18n.POChangeStatusDraft, "pending_approval": i18n.POChangeStatusPending,
		"applied": i18n.POChangeStatusApplied, "rejected": i18n.POChangeStatusRejected, "cancelled": i18n.POChangeStatusCancelled}
	orderChangeDone = map[string]i18n.Key{"created": i18n.POChangeDoneCreated, "saved": i18n.POChangeDoneSaved, "submitted": i18n.POChangeDoneSubmitted,
		"cancelled": i18n.POChangeDoneCancelled}
)

// orderChangeRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) orderChangeRoutes(route func(string, http.HandlerFunc)) {
	changes := ui.PurchaseOrdersPath + "/{id}/" + ui.PurchaseOrderChanges
	form, change := ui.PurchaseOrdersPath+"/{id}/"+ui.PurchaseOrderNewChange, changes+"/{change}"
	route("GET "+changes, s.signedIn(s.orderChanges))
	route("GET "+form, s.signedIn(s.newOrderChange))
	route("POST "+form, s.signedIn(s.csrf(s.createOrderChange)))
	route("GET "+change, s.signedIn(s.orderChange))
	route("GET "+change+"/"+ui.POChangeEditSegment, s.signedIn(s.editOrderChange))
	route("POST "+change+"/"+ui.POChangeEditSegment, s.signedIn(s.csrf(s.saveOrderChange)))
	route("POST "+change+"/"+ui.POChangeSubmitSegment, s.signedIn(s.csrf(s.decideOrderChange(ui.POChangeSubmitSegment))))
	route("POST "+change+"/"+ui.POChangeCancelSegment, s.signedIn(s.csrf(s.decideOrderChange(ui.POChangeCancelSegment))))
}

// orderChangeScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A form's send
// looks an added item's account and cost center up by their codes
// (entry_lookup.go).
var orderChangeScreens = func() map[string][]Operation {
	order := Operation{ID: "getPurchaseOrder", HiddenBy: permReadOrders}
	change := Operation{ID: "getPurchaseOrderChange", HiddenBy: permReadOrders}
	write := func(id string) Operation { return Operation{ID: id, HiddenBy: permCreateOrdersChange} }
	lookups := []Operation{{ID: "listAccounts", Lookup: true}, {ID: "listCostCenters", Lookup: true}}
	page := []Operation{opMe, change, order, opNames, opAccounts}
	changes, one := "/purchasing/orders/{id}/changes", "/purchasing/orders/{id}/changes/{change}"
	return map[string][]Operation{
		"GET " + changes:           {opMe, order, {ID: "listPurchaseOrderChanges", HiddenBy: permReadOrders}, opNames},
		"GET " + changes + "/new":  {opMe, order},
		"POST " + changes + "/new": append([]Operation{write("createPurchaseOrderChange"), opMe, order}, lookups...),
		"GET " + one:               page,
		"GET " + one + "/edit":     {opMe, change, order},
		"POST " + one + "/edit":    append([]Operation{write("updatePurchaseOrderChange"), opMe, change, order}, lookups...),
		"POST " + one + "/submit":  append([]Operation{write("submitPurchaseOrderChange")}, page...),
		"POST " + one + "/cancel":  append([]Operation{write("cancelPurchaseOrderChange")}, page...),
	}
}()

// orderChangeIDs are the order's and the change's ids of a change's
// address; ok is false, the answer written, when either is none.
func (s *Server) orderChangeIDs(w http.ResponseWriter, r *http.Request) (order, change uuid.UUID, ok bool) {
	order, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		change, err = uuid.Parse(r.PathValue("change"))
	}
	if err != nil {
		s.notFound(w, r)
		return order, change, false
	}
	return order, change, true
}

// orderChangeRefused answers a page's read that the API refused: not
// found, or the refusal on a page of its own with the way back.
func (s *Server) orderChangeRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, heading i18n.Key,
	back string, backText i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	refused := explainIn(i18n.POChangeProblems, heading, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(heading, ui.PurchaseOrdersPath, p, m), heading, back, backText, *refused))
}

// changedOrder reads the order a page of its changes is under; ok is
// false when the answer is already written.
func (s *Server) changedOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, heading i18n.Key) (gen.PurchaseOrder, bool) {
	res, err := s.API.GetPurchaseOrder(r.Context(), gen.GetPurchaseOrderParams{ID: id})
	got, ok := res.(*gen.GetPurchaseOrderOKHeaders)
	if !ok {
		s.orderChangeRefused(w, r, p, m, "getPurchaseOrder", res, err, heading, ui.PurchaseOrdersPath, i18n.POChangeOrdersBack)
		return gen.PurchaseOrder{}, false
	}
	return got.Response, true
}

// readOrderChange reads a change of the order with its ETag; ok is false
// when the answer is already written.
func (s *Server) readOrderChange(w http.ResponseWriter, r *http.Request, p *person, m me, order, id uuid.UUID) (gen.PurchaseOrderChange, string, bool) {
	res, err := s.API.GetPurchaseOrderChange(r.Context(), gen.GetPurchaseOrderChangeParams{ID: order, ChangeID: id})
	got, ok := res.(*gen.GetPurchaseOrderChangeOKHeaders)
	if !ok {
		s.orderChangeRefused(w, r, p, m, "getPurchaseOrderChange", res, err, i18n.POChangeRefusedTitle, ui.PurchaseOrderChangesPath(order.String()),
			i18n.POChangeBack)
		return gen.PurchaseOrderChange{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// orderOf is an order as its changes' pages name it.
func orderOf(po gen.PurchaseOrder) ui.POChangeOrder {
	return ui.POChangeOrder{ID: po.ID.String(), Number: po.DocumentNumber}
}

// orderChanges is the list of an order's changes, the newest first, with
// the form's link for a person who may propose one while the order is
// released.
func (s *Server) orderChanges(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	po, ok := s.changedOrder(w, r, p, m, id, i18n.POChangeListRefusedTitle)
	if !ok {
		return
	}
	l := ui.POChangeList{Order: orderOf(po), Unreleased: po.Status != "released"}
	if !l.Unreleased && m.may(permCreateOrdersChange) {
		l.New = ui.NewPurchaseOrderChangePath(l.Order.ID)
	}
	params := gen.ListPurchaseOrderChangesParams{ID: id, PageSize: gen.NewOptInt32(orderChangePageSize), OrderBy: gen.NewOptString("created_at desc")}
	if token := r.URL.Query().Get(ui.FieldPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	status := http.StatusOK
	res, err := s.API.ListPurchaseOrderChanges(r.Context(), params)
	if page, isPage := res.(*gen.PurchaseOrderChangePage); isPage {
		l.Rows = s.orderChangeRows(r, p, page.Items)
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.ListPath(ui.PurchaseOrderChangesPath(l.Order.ID), map[string][]string{ui.FieldPage: {next}})
		}
	} else {
		prob, show := s.refusal(w, r, p, "listPurchaseOrderChanges", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.POChangeProblems, i18n.POChangeListRefusedTitle, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.POChanges(s.page(i18n.POChangeListTitle, ui.PurchaseOrdersPath, p, m), l))
}

// orderChangeRows are a page of changes, each with who proposed it by
// name.
func (s *Server) orderChangeRows(r *http.Request, p *person, items []gen.PurchaseOrderChange) []ui.POChangeRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, ch := range items {
		ids = append(ids, ch.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.POChangeRow, 0, len(items))
	for _, ch := range items {
		out = append(out, ui.POChangeRow{Path: ui.PurchaseOrderChangePath(ch.PurchaseOrderID.String(), ch.ID.String()), Reason: ch.Reason,
			Status: labelOf(orderChangeStatuses, ch.Status), Base: ch.BaseRevision, Revision: revisionOf(ch.Revision), Before: moneyOf(ch.TotalBefore),
			After: moneyOf(ch.TotalAfter), By: names[ch.CreatedBy], At: ch.CreatedAt})
	}
	return out
}

// revisionOf is the revision a change made, nil while it made none.
func revisionOf(v gen.OptInt32) *int32 {
	if n, ok := v.Get(); ok {
		return &n
	}
	return nil
}

// orderChange is a change's page.
func (s *Server) orderChange(w http.ResponseWriter, r *http.Request, p *person) {
	order, id, ok := s.orderChangeIDs(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showOrderChange(w, r, p, m, order, id, http.StatusOK, nil)
}

// showOrderChange reads the change and its order and renders the
// change's page with status: what the change holds beside the order as
// it reads now, the link to its approval request for a person who may
// read requests, and, for a draft and a person who may write changes, its
// form's link and its decisions, fresh (the change's current ETag, new
// idempotency keys), with the API's refusal of what they asked.
func (s *Server) showOrderChange(w http.ResponseWriter, r *http.Request, p *person, m me, order, id uuid.UUID, status int, refused *ui.Refusal) {
	ch, tag, ok := s.readOrderChange(w, r, p, m, order, id)
	if !ok {
		return
	}
	po, ok := s.changedOrder(w, r, p, m, order, i18n.POChangeRefusedTitle)
	if !ok {
		return
	}
	ctx := r.Context()
	c := ui.POChangePage{Order: orderOf(po), Reason: ch.Reason, Status: labelOf(orderChangeStatuses, ch.Status), Base: ch.BaseRevision,
		Revision: revisionOf(ch.Revision), OrderRevision: po.Revision.Or(1), Before: moneyOf(ch.TotalBefore), After: moneyOf(ch.TotalAfter),
		By: s.names(ctx, p, []uuid.UUID{ch.CreatedBy})[ch.CreatedBy], At: ch.CreatedAt, OrderDate: ch.OrderDate, OrderDateN: po.OrderDate,
		Term: ch.PaymentTermCode, TermN: po.PaymentTermCode, Items: changeItems(po.Items, ch.Items, s.accounts(ctx, m, po.LegalEntityID)),
		Done: orderChangeDone[r.URL.Query().Get("done")], Refusal: refused}
	if request, asked := ch.ApprovalRequestID.Get(); asked && m.may(permReadApprovals) {
		c.Approval = ui.ApprovalsPath + "/" + request.String()
	}
	if ch.Status == "draft" && m.may(permCreateOrdersChange) {
		path := ui.PurchaseOrderChangePath(c.Order.ID, id.String())
		c.Edit = ui.POChangeEditPath(c.Order.ID, id.String())
		c.Submit = &ui.POChangeAction{Action: path + "/" + ui.POChangeSubmitSegment, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		c.Cancel = &ui.POChangeAction{Action: path + "/" + ui.POChangeCancelSegment, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.POChange(s.page(i18n.POChangeTitle, ui.PurchaseOrdersPath, p, m), c))
}

// changeItems are the items by their numbers, which are their places in
// the order and in the change alike (the API numbers both 1 to n): each
// as the order reads now and as the change reads, nil on the side that
// has fewer.
func changeItems(now, changed []gen.PurchaseOrderItem, accounts map[uuid.UUID]string) []ui.POChangeItem {
	out := make([]ui.POChangeItem, max(len(now), len(changed)))
	for i := range out {
		out[i].No = i + 1
		if i < len(now) {
			out[i].Now = itemValues(now[i], accounts)
		}
		if i < len(changed) {
			out[i].Change = itemValues(changed[i], accounts)
		}
	}
	return out
}

// itemValues are an item's values as the API gives them, its account
// named where the chart could be read.
func itemValues(it gen.PurchaseOrderItem, accounts map[uuid.UUID]string) *ui.POChangeValues {
	v := &ui.POChangeValues{Description: it.Description, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Price: moneyOf(it.UnitPrice),
		Per: it.PriceUnit.Or(1), TaxCode: it.TaxCode.Or(""), Account: accounts[it.AccountID]}
	if d, ok := it.DeliveryDate.Get(); ok {
		v.Delivery = &d
	}
	return v
}

// decideOrderChange submits or cancels a drafted change at the version
// its page was read at: done, the change's page says so, and shows it
// applied, waiting for approval or cancelled as the API answered;
// refused (no longer a draft, a version passed, no approval tiers), the
// page says why.
func (s *Server) decideOrderChange(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		order, id, ok := s.orderChangeIDs(w, r)
		if !ok {
			return
		}
		path := ui.PurchaseOrderChangePath(order.String(), id.String())
		ifMatch, key, ok := s.formFields(w, r, path, i18n.POChangeBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var res any
		var err error
		operation, title, done := "submitPurchaseOrderChange", i18n.POChangeSubmitRefused, "submitted"
		if verb == ui.POChangeCancelSegment {
			operation, title, done = "cancelPurchaseOrderChange", i18n.POChangeCancelRefused, "cancelled"
			res, err = s.API.CancelPurchaseOrderChange(r.Context(), gen.CancelPurchaseOrderChangeParams{ID: order, ChangeID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else {
			res, err = s.API.SubmitPurchaseOrderChange(r.Context(), gen.SubmitPurchaseOrderChangeParams{ID: order, ChangeID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.UpdatePurchaseOrderChangeOKHeaders); ok { // both answer the change, as its update does
			http.Redirect(w, r, path+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, operation, res, err); show {
			s.showOrderChange(w, r, p, m, order, id, int(prob.Status), explainIn(i18n.POChangeProblems, title, prob, m))
		}
	}
}
