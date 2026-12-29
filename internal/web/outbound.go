package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Outbound deliveries: the list, a delivery with its picking, goods issue
// (whole or partial), reversal, short close, cancellation, trade compliance
// release and proof of delivery, and the form that delivers a sales order from
// stock (batch 120, lane outbound; ADR-0052 §2, ADR-0083, ADR-0085). This file
// is the lane's: its routes, its inventory and the list. routes.go and
// operations.go already call both and need no further change. A delivery's
// page is in outbound_document.go, its actions in outbound_actions.go, the
// partial goods issue's form in outbound_partial.go and the form that
// delivers an order in outbound_form.go. Every rule is the API's: what is
// open of an order, what is in stock, what a goods issue costs; the
// workspace compares and adds no quantities or amounts.

// The permissions the outbound screens hide by besides operations.go's
// permReadShipping and permWriteShipping, each the x-permission of the
// operations it stands for: posting a goods issue (whole or partial), its
// reversal, a short closure and a cancellation; and releasing a trade
// compliance block, a trade compliance officer's alone.
const (
	permPostOutbound    = "shipping.goods_issue.post"
	permReleaseOutbound = "shipping.trade_compliance.release"
)

// outboundRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) outboundRoutes(route func(string, http.HandlerFunc)) {
	one := ui.OutboundDeliveriesPath + "/{id}"
	for verb := range outboundOps {
		route("POST "+one+"/"+verb, s.signedIn(s.csrf(s.outboundAct(verb))))
	}
	route("GET "+ui.OutboundDeliveriesPath, s.signedIn(s.outboundDeliveries))
	route("GET "+one, s.signedIn(s.outboundDelivery))
	route("GET "+one+"/"+ui.OutboundPartial, s.signedIn(s.outboundPartial))
	route("POST "+one+"/"+ui.OutboundPartial, s.signedIn(s.csrf(s.postOutboundPartial)))
	route("GET "+ui.NewOutboundDeliveryPath, s.signedIn(s.newOutboundDelivery))
	route("POST "+ui.NewOutboundDeliveryPath, s.signedIn(s.csrf(s.createOutboundDelivery)))
}

// The outbound screens' reads: a delivery, the stock at its storage
// location (beside its items, and the form's), a sales order typed by its
// number (the list's filter, the form's) and the org units a form ships
// from.
var (
	opOutbound       = Operation{ID: "getOutboundDelivery", HiddenBy: permReadShipping}
	opOutboundStock  = Operation{ID: "listStock", HiddenBy: permReadStock}
	opOutboundOrders = Operation{ID: "listSalesOrders", Lookup: true}
	opOutboundDoc    = []Operation{opMe, opOutbound, opOutboundStock, opPickList}
	opOutboundPart   = []Operation{opMe, opOutbound}
	opOutboundForm   = []Operation{opMe, opSalesOrder, {ID: "listOrgUnits", Lookup: true}, opOutboundStock, opOutboundOrders}
)

// outboundOps are the operations of a delivery's actions, by verb; all
// are people's alone.
var outboundOps = map[string]Operation{
	ui.OutboundPick:           {ID: "pickOutboundDelivery", HiddenBy: permWriteShipping, HumanOnly: true},
	ui.OutboundIssue:          {ID: "postOutboundDeliveryGoodsIssue", HiddenBy: permPostOutbound, HumanOnly: true},
	ui.OutboundReverse:        {ID: "reverseOutboundDeliveryGoodsIssue", HiddenBy: permPostOutbound, HumanOnly: true},
	ui.OutboundReversePartial: {ID: "reverseOutboundDeliveryPartialGoodsIssue", HiddenBy: permPostOutbound, HumanOnly: true},
	ui.OutboundCloseShort:     {ID: "closeOutboundDeliveryShort", HiddenBy: permPostOutbound, HumanOnly: true},
	ui.OutboundCancel:         {ID: "cancelOutboundDelivery", HiddenBy: permPostOutbound, HumanOnly: true},
	ui.OutboundRelease:        {ID: "releaseOutboundDeliveryTradeComplianceBlock", HiddenBy: permReleaseOutbound, HumanOnly: true},
	ui.OutboundProof:          {ID: "confirmOutboundDeliveryProofOfDelivery", HiddenBy: permWriteShipping, HumanOnly: true},
}

// opOutboundPartialPost is the partial goods issue's write.
var opOutboundPartialPost = Operation{ID: "postOutboundDeliveryPartialGoodsIssue", HiddenBy: permPostOutbound, HumanOnly: true}

// outboundScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var outboundScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /outbound-deliveries":               {opMe, opCompanies, {ID: "listOutboundDeliveries", HiddenBy: permReadShipping}, opOutboundOrders},
		"GET /outbound-deliveries/new":           opOutboundForm,
		"POST /outbound-deliveries/new":          append([]Operation{{ID: "createOutboundDelivery", HiddenBy: permWriteShipping, HumanOnly: true}}, opOutboundForm...),
		"GET /outbound-deliveries/{id}":          opOutboundDoc,
		"GET /outbound-deliveries/{id}/partial":  opOutboundPart,
		"POST /outbound-deliveries/{id}/partial": append([]Operation{opOutboundPartialPost}, opOutboundPart...),
	}
	for verb, op := range outboundOps {
		screens["POST /outbound-deliveries/{id}/"+verb] = append([]Operation{op}, opOutboundDoc...)
	}
	return screens
}()

// A page of the deliveries' list shows outboundPageSize rows.
const outboundPageSize = 25

// The statuses and picking statuses the catalog names, the list's tabs
// (every status first) and where a delivery in each status stands.
var (
	outboundStatuses = map[string]i18n.Key{"created": i18n.OutboundStatusCreated, "goods_issued": i18n.OutboundStatusIssued,
		"goods_issue_reversed": i18n.OutboundStatusReversed, "closed_short": i18n.OutboundStatusClosedShort, "cancelled": i18n.OutboundStatusCancelled}
	outboundPicking = map[string]i18n.Key{"not_picked": i18n.OutboundPickingNone, "partly_picked": i18n.OutboundPickingPartly,
		"picked": i18n.OutboundPickingDone}
	outboundTabs = []string{"", "created", "goods_issued", "goods_issue_reversed", "closed_short", "cancelled"}
	outboundNext = map[string]i18n.Key{"created": i18n.OutboundNextCreated, "goods_issued": i18n.OutboundNextIssued,
		"goods_issue_reversed": i18n.OutboundNextReversed, "closed_short": i18n.OutboundNextClosedShort, "cancelled": i18n.OutboundNextCancelled}
)

// outboundPath is a delivery's page.
func outboundPath(id uuid.UUID) string { return ui.OutboundDeliveryPath(id.String()) }

// outboundDeliveries is the deliveries' list (listOutboundDeliveries), the
// latest first: a company's or every company's the person may see, of one
// status, one delivery number or one sales order, by its id (an address
// may name it) or by its number typed.
func (s *Server) outboundDeliveries(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.OutboundList{Tabs: outboundStatusTabs(q), Filters: ui.OutboundFilters{Status: q.Get(ui.FieldStatus), Order: q.Get(ui.OutboundOrder),
		Number: strings.TrimSpace(q.Get(ui.FieldNumber)), OrderNumber: strings.TrimSpace(q.Get(ui.FieldOutboundOrderNumber)),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}}
	if m.may(permWriteShipping) {
		l.New = ui.NewOutboundDeliveryPath
	}
	status := http.StatusOK
	params, valid := outboundParams(q, l.Filters)
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.Filters.OrderNumber != "" && !s.outboundOrderFilter(ctx, m, l.Filters.OrderNumber, &params):
		l.OrderUnknown = true
	default:
		if order, ok := params.SalesOrderID.Get(); ok && m.may(permReadSalesOrders) {
			l.Order = ui.SalesOrderPath(order.String())
		}
		res, err := s.API.ListOutboundDeliveries(ctx, params)
		page, ok := res.(*gen.OutboundDeliveryPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listOutboundDeliveries", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.OutboundProblems, i18n.OutboundRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = outboundRows(page.Items), nextList(ui.OutboundFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.OutboundDeliveries(s.page(i18n.OutboundTitle, ui.OutboundDeliveriesPath, p, m), l))
}

// outboundStatusTabs are the delivery statuses, each keeping the other
// filters.
func outboundStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(outboundTabs))
	for _, st := range outboundTabs {
		k := outboundStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.OutboundFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// outboundParams are the API's filters the query asks for, and whether
// its company and order are ids.
func outboundParams(q url.Values, f ui.OutboundFilters) (gen.ListOutboundDeliveriesParams, bool) {
	params := gen.ListOutboundDeliveriesParams{PageSize: gen.NewOptInt32(outboundPageSize)}
	var companyOK, orderOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.SalesOrderID, orderOK = idParam(f.Order)
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if f.Number != "" {
		params.Number = gen.NewOptString(f.Number)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, companyOK && orderOK
}

// outboundOrderFilter filters the list by the sales order of the number
// typed; false when there is none to filter by.
func (s *Server) outboundOrderFilter(ctx context.Context, m me, number string, params *gen.ListOutboundDeliveriesParams) bool {
	id, ok := s.outboundOrderByNumber(ctx, m, number)
	if ok {
		params.SalesOrderID = gen.NewOptUUID(id)
	}
	return ok
}

// outboundOrderByNumber is the id of the sales order of the number, of
// any company the person may see (listSalesOrders); ok is false when
// there is none, the person may not read orders or they could not be
// read (logged).
func (s *Server) outboundOrderByNumber(ctx context.Context, m me, number string) (uuid.UUID, bool) {
	page, ok := listed[*gen.SalesOrderPage](ctx, s, m, permReadSalesOrders, "listSalesOrders", func() (any, error) {
		return s.API.ListSalesOrders(ctx, gen.ListSalesOrdersParams{DocumentNumber: gen.NewOptString(number), PageSize: gen.NewOptInt32(1)})
	})
	if !ok || len(page.Items) == 0 {
		return uuid.Nil, false
	}
	return page.Items[0].ID, true
}

// outboundRows are a page of deliveries as the list shows them.
func outboundRows(items []gen.OutboundDelivery) []ui.OutboundRow {
	out := make([]ui.OutboundRow, 0, len(items))
	for _, d := range items {
		out = append(out, ui.OutboundRow{Path: outboundPath(d.ID), Number: d.Number, Customer: ui.PartyName{Number: d.CustomerNumber, Name: d.CustomerName},
			Order: d.SalesOrderNumber, Plant: d.PlantCode, Location: d.StorageLocationCode, Status: labelOf(outboundStatuses, d.Status),
			Picking: labelOf(outboundPicking, d.PickingStatus), Issued: optionalDay(d.GoodsIssueDate)})
	}
	return out
}
