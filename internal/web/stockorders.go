package web

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Stock transport orders between plants of one company (lane scrpur;
// ADR-0082 As built S2h, ADR-0052 §2, ADR-0085): the list
// (listStockTransportOrders), an order with its items and the material
// documents of its goods issue and receipt (getStockTransportOrder), its
// cancellation (cancelStockTransportOrder), its goods issue
// (postStockTransportGoodsIssue) and its goods receipt
// (postStockTransportGoodsReceipt), each at the order's version; the
// form of a new order is in stockorders_form.go. Every write is
// human-only (x-agent: false). Every quantity shown is the API's.

// stockOrderRoutes routes the lane's pages; scrpur.go lists it.
func (s *Server) stockOrderRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.StockOrdersPath, s.signedIn(s.stockOrderList))
	route("GET "+ui.NewStockOrderPath, s.signedIn(s.newStockOrder))
	route("POST "+ui.NewStockOrderPath, s.signedIn(s.csrf(s.createStockOrder)))
	route("GET "+ui.StockOrdersPath+"/{id}", s.signedIn(s.stockOrder))
	for verb := range stockOrderVerbs {
		route("POST "+ui.StockOrdersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.stockOrderDecide(verb))))
	}
}

// The lane's permissions, each an operation's x-permission.
const (
	permReadStockOrders  = "procurement.stock_transport.read"
	permWriteStockOrders = "procurement.stock_transport.write"
	permPostStockOrders  = "procurement.stock_transport.post"
)

// stockOrderVerb is a decision on an order's page: the operation it
// calls, its permission, the status the order must be in, what the page
// says once done and the title of its refusal.
type stockOrderVerb struct {
	operation, permission, status string
	done, refused                 i18n.Key
}

// stockOrderVerbs are the decisions by their route's last segment.
var stockOrderVerbs = map[string]stockOrderVerb{
	ui.StockOrderCancel:  {"cancelStockTransportOrder", permWriteStockOrders, "open", i18n.StockOrderDoneCancelled, i18n.StockOrderCancelRefusedTitle},
	ui.StockOrderIssue:   {"postStockTransportGoodsIssue", permPostStockOrders, "open", i18n.StockOrderDoneIssued, i18n.StockOrderIssueRefusedTitle},
	ui.StockOrderReceipt: {"postStockTransportGoodsReceipt", permPostStockOrders, "in_transit", i18n.StockOrderDoneReceived, i18n.StockOrderReceiptRefusedTitle},
}

// The lane's reads, a page's at most six (ADR-0052 §10).
var (
	opStockOrderList = []Operation{opMe, opCompanies, {ID: "listStockTransportOrders", HiddenBy: permReadStockOrders}}
	opStockOrder     = []Operation{opMe, {ID: "getStockTransportOrder", HiddenBy: permReadStockOrders}}
	opStockOrderForm = []Operation{opMe, opMovementOrgs, opPickList}
)

// stockOrderScreens are the operations each of the lane's routes calls.
var stockOrderScreens = func() map[string][]Operation {
	out := map[string][]Operation{
		"GET /purchasing/stock-transport-orders":      opStockOrderList,
		"GET /purchasing/stock-transport-orders/new":  opStockOrderForm,
		"GET /purchasing/stock-transport-orders/{id}": opStockOrder,
		"POST /purchasing/stock-transport-orders/new": append([]Operation{{ID: "createStockTransportOrder", HiddenBy: permWriteStockOrders, HumanOnly: true},
			{ID: "listMaterials", Lookup: true}}, opStockOrderForm...),
	}
	for verb, v := range stockOrderVerbs {
		out["POST /purchasing/stock-transport-orders/{id}/"+verb] = append([]Operation{{ID: v.operation, HiddenBy: v.permission, HumanOnly: true}}, opStockOrder...)
		if verb != ui.StockOrderCancel { // a posting's batch is held to its pick list
			out["POST /purchasing/stock-transport-orders/{id}/"+verb] = append(out["POST /purchasing/stock-transport-orders/{id}/"+verb], opPickList)
		}
	}
	return out
}()

// The orders' statuses the contract names, the list's tabs (every status
// first) and a page's size.
var (
	stockOrderStatuses = map[string]i18n.Key{"open": i18n.StockOrderStatusOpen, "in_transit": i18n.StockOrderStatusInTransit,
		"received": i18n.StockOrderStatusReceived, "cancelled": i18n.StockOrderStatusCancelled}
	stockOrderTabs = []string{"", "open", "in_transit", "received", "cancelled"}
)

const stockOrderPageSize = 25

// stockOrderPath is an order's page.
func stockOrderPath(id uuid.UUID) string { return ui.StockOrderPath(id.String()) }

// stockOrderList is the orders' list: a company's or every company's, in
// a status or in every one, the latest first.
func (s *Server) stockOrderList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.StockOrderList{Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	for _, st := range stockOrderTabs {
		k := stockOrderStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.StockOrdersFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	if m.may(permWriteStockOrders) {
		l.New = ui.NewStockOrderPath
	}
	params := gen.ListStockTransportOrdersParams{PageSize: gen.NewOptInt32(stockOrderPageSize), Status: optional(l.Status)}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListStockTransportOrders(ctx, params)
		page, ok := readList[gen.StockTransportOrderPage](s, w, r, p, m, "listStockTransportOrders", res, err, i18n.StockOrderRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, o := range page.Items {
				l.Rows = append(l.Rows, ui.StockOrderRow{Path: stockOrderPath(o.ID), Number: o.Number, Company: o.CompanyCode, Date: o.OrderDate,
					From: joined(o.SupplyingPlantCode, o.SupplyingPlantName), To: joined(o.ReceivingPlantCode, o.ReceivingPlantName), Items: len(o.Items),
					Status: labelOf(stockOrderStatuses, o.Status)})
			}
			l.More = nextList(ui.StockOrdersFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.StockOrders(s.page(i18n.StockOrderTitle, ui.StockOrdersPath, p, m), l))
}

// stockOrder is an order's page.
func (s *Server) stockOrder(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showStockOrder(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showStockOrder reads the order and renders its page with status: its
// items as the API holds them, the material documents of its goods issue
// and receipt, and the decisions its status and the person's permissions
// offer, each at the version read. typed is what a posting's form held,
// by item, with what is wrong with it, when it is shown again.
func (s *Server) showStockOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed map[int32]ui.StockOrderBatch,
	refused *ui.Refusal) {
	res, err := s.API.GetStockTransportOrder(r.Context(), gen.GetStockTransportOrderParams{ID: id})
	got, ok := res.(*gen.GetStockTransportOrderOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.StockOrderProblems, docRead{op: "getStockTransportOrder", list: ui.StockOrdersPath, title: i18n.StockOrderDocTitle,
			heading: i18n.StockOrderDocRefusedTitle, back: i18n.StockOrderBack}, res, err)
		return
	}
	o, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	op := ui.StockOrderPage{Number: o.Number, Status: labelOf(stockOrderStatuses, o.Status), Company: o.CompanyCode, Date: o.OrderDate,
		From: joined(o.SupplyingPlantCode, o.SupplyingPlantName), To: joined(o.ReceivingPlantCode, o.ReceivingPlantName),
		Issue: o.IssueDocumentNumber.Or(""), IssueDate: optionalDay(o.IssueDate), Receipt: o.ReceiptDocumentNumber.Or(""),
		ReceiptDate: optionalDay(o.ReceiptDate), Refusal: refused}
	if v, known := stockOrderVerbs[r.URL.Query().Get("done")]; known {
		op.Done = v.done
	} else if r.URL.Query().Get("done") == "created" {
		op.Done = i18n.StockOrderDoneCreated
	}
	if m.may(permReadStock) {
		op.IssuePath, op.ReceiptPath = optionalPath(o.IssueDocumentID), optionalPath(o.ReceiptDocumentID)
	}
	for _, it := range o.Items {
		row := ui.StockOrderItem{No: it.ItemNo, Material: it.MaterialNumber, Description: it.MaterialDescription, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit,
			Base: it.BaseQuantity.Value, BaseUnit: it.BaseQuantity.Unit, InTransit: it.InTransitQuantity.Value, InTransitUnit: it.InTransitQuantity.Unit,
			From: joined(it.SupplyingStorageLocationCode, it.SupplyingStorageLocationName),
			To:   joined(it.ReceivingStorageLocationCode, it.ReceivingStorageLocationName)}
		row.Typed = typed[it.ItemNo]
		op.Items = append(op.Items, row)
	}
	// A posting's batch and serial numbers, asked for as the person types
	// (ADR-0087): the serial numbers in the order's company.
	op.Batches, op.Serials = s.lookupOf(m, ui.LookupBatch), s.serialPicks(r, m, o.LegalEntityID)
	for _, verb := range []string{ui.StockOrderIssue, ui.StockOrderReceipt, ui.StockOrderCancel} {
		if v := stockOrderVerbs[verb]; o.Status == v.status && m.may(v.permission) {
			op.Actions = append(op.Actions, ui.StockOrderAction{Verb: verb, Action: stockOrderPath(id) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()})
		}
	}
	s.render(w, r, status, ui.StockOrder(s.page(i18n.StockOrderDocTitle, ui.StockOrdersPath, p, m), op))
}

// optionalPath is a material document's page, "" without one.
func optionalPath(id gen.OptUUID) string {
	if v, ok := id.Get(); ok {
		return ui.MovementPath(v.String())
	}
	return ""
}

// stockOrderBatches are the batch and serial numbers a posting's form
// names by item: the items that name either, as the API takes them, and
// what was sent by item for the form shown again. An item's serial
// numbers are its own fields', a field a number (serialsSent).
func stockOrderBatches(r *http.Request) ([]gen.StockTransportGoodsMovementItemsItem, map[int32]ui.StockOrderBatch) {
	var items []gen.StockTransportGoodsMovementItemsItem
	typed := map[int32]ui.StockOrderBatch{}
	batches := r.PostForm[ui.FieldStockOrderBatch]
	for i, raw := range r.PostForm[ui.FieldStockItemNo] {
		no, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || i >= len(batches) {
			continue
		}
		t := ui.StockOrderBatch{Batch: strings.TrimSpace(batches[i]), Serials: serialsSent(r.PostForm, int32(no))}
		typed[int32(no)] = t
		numbers := serialNumbers(t.Serials)
		if t.Batch == "" && len(numbers) == 0 {
			continue
		}
		items = append(items, gen.StockTransportGoodsMovementItemsItem{ItemNo: int32(no), BatchNumber: optional(t.Batch), SerialNumbers: numbers})
	}
	return items, typed
}

// stockOrderListed holds the batch and the serial numbers each item
// names, picked from the batch numbers' list and from the serial
// numbers' of the company the form was drawn for, to the picker's rule
// (pickedOnce), in the items' order: what is wrong is said on each, and
// it reports whether all are entries of their lists. Nothing is wrong
// for a person who may not read a list.
func (s *Server) stockOrderListed(ctx context.Context, m me, company uuid.UUID, typed map[int32]ui.StockOrderBatch) bool {
	left, all := maxCodeLookups, true
	batch := s.pickedOnce(ctx, m, ui.LookupBatch, uuid.Nil, &left)
	serial := s.pickedOnce(ctx, m, ui.LookupSerialNumber, company, &left)
	for _, no := range slices.Sorted(maps.Keys(typed)) {
		t := typed[no]
		t.BatchError = batch(t.Batch)
		all = serialsListed(t.Serials, serial) && t.BatchError == "" && all
		typed[no] = t
	}
	return all
}

// stockOrderDecide cancels the order or posts its goods issue or receipt
// at the version the page was read at: done, the order's page says so;
// refused, it says why and keeps the batch and serial numbers sent. Sent
// by the button for more serial numbers, the page is drawn again as
// sent and nothing is posted.
func (s *Server) stockOrderDecide(verb string) func(http.ResponseWriter, *http.Request, *person) {
	v := stockOrderVerbs[verb]
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, stockOrderPath(id), i18n.StockOrderBackOrder)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		items, typed := stockOrderBatches(r)
		if askedMore(r) {
			s.showStockOrder(w, r, p, m, id, http.StatusOK, typed, nil)
			return
		}
		if !s.stockOrderListed(r.Context(), m, uuidOr(r.PostForm.Get(ui.FieldCompany)), typed) {
			s.showStockOrder(w, r, p, m, id, http.StatusUnprocessableEntity, typed, nil)
			return
		}
		body := gen.OptStockTransportGoodsMovement{}
		if len(items) > 0 {
			body = gen.NewOptStockTransportGoodsMovement(gen.StockTransportGoodsMovement{Items: items})
		}
		var res any
		switch verb {
		case ui.StockOrderCancel:
			res, err = s.API.CancelStockTransportOrder(r.Context(), gen.CancelStockTransportOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		case ui.StockOrderIssue:
			res, err = s.API.PostStockTransportGoodsIssue(r.Context(), body, gen.PostStockTransportGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		default:
			res, err = s.API.PostStockTransportGoodsReceipt(r.Context(), body,
				gen.PostStockTransportGoodsReceiptParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.CancelStockTransportOrderOKHeaders); ok {
			http.Redirect(w, r, stockOrderPath(id)+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, v.operation, res, err); show {
			s.showStockOrder(w, r, p, m, id, int(prob.Status), typed, explainIn(i18n.StockOrderProblems, v.refused, prob, m))
		}
	}
}
