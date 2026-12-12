package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that delivers a sales order from stock (createOutboundDelivery,
// ADR-0083 §3, S2a; SAP VL01N): the order's page links to it by the
// order's id, and opened without one it asks for the number of a
// confirmed order. It ships from a storage location of one of the order's
// company's plants (the order's own plant, where it names one), chosen in
// one field as "plant / location"; listOrgUnits has no parent filter, so
// the company's units are read once and the locations put under their
// plants here. The order's items of a material are listed with what is
// ordered, delivered and held by other deliveries and, once a location is
// chosen (or there is only one), the unrestricted stock there: a hint for
// the clerk, which the API does not hold the delivery to. A quantity typed
// delivers that much of an item; none typed delivers what is open of every
// item kept in stock at the location. The API decides what is open,
// stocked and deliverable, and the form says why it refuses.

// outboundSent is what the form's address or the form sent: the order,
// the location chosen ("plant/location", the option's value), the lines,
// and what is wrong with them; stock asks for the stock at the location
// without sending anything.
type outboundSent struct {
	order, location string
	locationErr     i18n.Key
	lines           *outboundLines
}

// newOutboundDelivery is the form for the order its address names, or
// the field that asks for one by its number.
func (s *Server) newOutboundDelivery(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := outboundSent{order: q.Get(ui.OutboundOrder), location: q.Get(ui.FieldOutboundLocation), lines: newOutboundLines()}
	number := strings.TrimSpace(q.Get(ui.FieldOutboundOrderNumber))
	if t.order == "" && number != "" && m.may(permWriteShipping) {
		if id, ok := s.outboundConfirmedOrder(r.Context(), m, number); ok {
			http.Redirect(w, r, ui.NewOutboundDeliveryFor(id.String()), http.StatusSeeOther)
			return
		}
		s.render(w, r, http.StatusOK, ui.NewOutboundDelivery(s.page(i18n.OutboundNewTitle, ui.OutboundDeliveriesPath, p, m),
			ui.OutboundForm{NoOrder: true, OrderNumber: number, OrderError: i18n.OutboundOrderNotFound}))
		return
	}
	s.showOutboundForm(w, r, p, m, http.StatusOK, t, nil)
}

// outboundConfirmedOrder is the id of the confirmed sales order of the
// number (listSalesOrders); ok is false when there is none the person may
// see, or it could not be read (logged).
func (s *Server) outboundConfirmedOrder(ctx context.Context, m me, number string) (uuid.UUID, bool) {
	page, ok := listed[*gen.SalesOrderPage](ctx, s, m, permReadSalesOrders, "listSalesOrders", func() (any, error) {
		return s.API.ListSalesOrders(ctx, gen.ListSalesOrdersParams{DocumentNumber: gen.NewOptString(number), Status: gen.NewOptString("confirmed"),
			PageSize: gen.NewOptInt32(1)})
	})
	if !ok || len(page.Items) == 0 {
		return uuid.Nil, false
	}
	return page.Items[0].ID, true
}

// showOutboundForm renders the form with status: the order, the locations
// it may ship from, a fresh idempotency key, what was sent and the API's
// refusal of it. A person who may not create deliveries gets no form and
// nothing read; one who may not read orders is told the form needs it.
func (s *Server) showOutboundForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t outboundSent, refused *ui.Refusal) {
	page := s.page(i18n.OutboundNewTitle, ui.OutboundDeliveriesPath, p, m)
	if !m.may(permWriteShipping) {
		s.render(w, r, http.StatusForbidden, ui.NewOutboundDelivery(page, ui.OutboundForm{Barred: true}))
		return
	}
	f := ui.OutboundForm{OrderID: t.order, CSRF: p.CSRF, Key: uuid.NewString(), Location: t.location, LocationError: t.locationErr,
		LinesError: t.lines.linesErr, Refusal: refused}
	id, err := uuid.Parse(t.order)
	switch {
	case t.order == "":
		f.NoOrder = true
	case err != nil:
		f.Invalid, status = true, max(status, http.StatusBadRequest)
	case m.may(permReadSalesOrders):
		read, ok := s.outboundFormOrder(w, r, p, m, id, t, &f)
		if !ok {
			return
		}
		status = max(status, read)
	}
	s.render(w, r, status, ui.NewOutboundDelivery(page, f))
}

// outboundFormOrder reads the order (getSalesOrder) into the form with
// the locations it may ship from and the stock at the one chosen; a
// refusal is shown in the order's place, its status returned. ok is false
// when the answer is already written: the order is not found, or the API
// cannot answer.
func (s *Server) outboundFormOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, t outboundSent, f *ui.OutboundForm) (int, bool) {
	ctx := r.Context()
	res, err := s.API.GetSalesOrder(ctx, gen.GetSalesOrderParams{ID: id})
	got, ok := res.(*gen.GetSalesOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getSalesOrder", res, err)
		switch {
		case !show:
			return 0, false
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
			return 0, false
		}
		f.OrderRefusal = explainIn(i18n.OutboundProblems, i18n.OutboundOrderRefusedTitle, prob, m)
		return int(prob.Status), true
	}
	o := got.Response
	f.Order = &ui.OutboundOrderView{Number: o.DocumentNumber, Path: ui.SalesOrderPath(o.ID.String()), Customer: codeName(o.CustomerNumber, o.CustomerName),
		Company: codeName(o.CompanyCode, o.CompanyName), Plant: codeName(o.PlantCode.Or(""), o.PlantName.Or(""))}
	s.outboundLocations(ctx, m, o, f)
	stock := s.outboundFormStock(ctx, m, f)
	for _, it := range o.Items {
		material, ok := it.MaterialID.Get()
		if !ok || it.RemovedInChange.Set {
			continue // only an item of a material is delivered from stock
		}
		l := ui.OutboundLine{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Value: t.lines.quantities[it.ItemNo],
			Error: t.lines.errs[it.ItemNo], Shown: []ui.OutboundQty{outboundQty(it.Quantity), outboundQty(it.DeliveredQuantity), outboundQty(it.InDeliveryQuantity)}}
		if f.Stock {
			l.Shown = append(l.Shown, stock[material])
		}
		f.Lines = append(f.Lines, l)
	}
	return 0, true
}

// outboundLocations are the storage locations the order may ship from,
// each under its plant: the order's company's (listOrgUnits), under the
// order's plant where it names one. The one chosen is kept; with only
// one, it is chosen.
func (s *Server) outboundLocations(ctx context.Context, m me, o gen.SalesOrder, f *ui.OutboundForm) {
	book := s.orgUnits(ctx, m, o.LegalEntityID)
	f.LocationsUnread = book.err
	plants := map[uuid.UUID]string{}
	for _, u := range book.units {
		if u.Kind == "plant" && u.Status == "active" {
			plants[u.ID] = u.Code
		}
	}
	fixed, onePlant := o.PlantID.Get()
	for _, u := range book.units {
		parent, ok := u.ParentID.Get()
		code, isPlant := plants[parent]
		if u.Kind != "storage_location" || u.Status != "active" || !ok || !isPlant || (onePlant && parent != fixed) {
			continue
		}
		value := parent.String() + "/" + u.ID.String()
		f.Locations = append(f.Locations, ui.Option{Value: value, Text: code + " / " + u.Code + " " + u.Name, Selected: value == f.Location})
	}
	if len(f.Locations) == 1 && f.Location == "" {
		f.Location, f.Locations[0].Selected = f.Locations[0].Value, true
	}
}

// outboundLocationOf is the plant and storage location of a location's
// option's value; ok is false when it is not one.
func outboundLocationOf(v string) (plant, location uuid.UUID, ok bool) {
	ps, ls, found := strings.Cut(v, "/")
	plant, err1 := uuid.Parse(ps)
	location, err2 := uuid.Parse(ls)
	return plant, location, found && err1 == nil && err2 == nil
}

// outboundFormStock is the unrestricted stock at the location chosen, by
// material, in its base unit, for a person who may read the stock; the
// form says why it shows none where it could not be read.
func (s *Server) outboundFormStock(ctx context.Context, m me, f *ui.OutboundForm) map[uuid.UUID]ui.OutboundQty {
	plant, location, ok := outboundLocationOf(f.Location)
	if !ok || !m.may(permReadStock) {
		return nil
	}
	stock, ok := s.outboundStockAt(ctx, plant, location)
	if !ok {
		f.StockUnread = i18n.OutboundStockUnread
		return nil
	}
	out := make(map[uuid.UUID]ui.OutboundQty, len(stock))
	for material, q := range stock {
		out[material] = outboundQty(q)
	}
	f.Stock = true
	return out
}

// createOutboundDelivery creates the delivery typed (createOutboundDelivery):
// done, the person goes to its page, which says so; refused, the form
// says why with what was typed, the items the API names marked. Asked
// for the stock at the location, the form is drawn again with it and
// nothing is sent.
func (s *Server) createOutboundDelivery(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.OutboundDeliveriesPath, i18n.OutboundBack)
	if !ok {
		return
	}
	order, err := uuid.Parse(r.PostForm.Get(ui.OutboundOrder))
	if err != nil {
		// Not the page's form: it always sends its order.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.OutboundDeliveriesPath,
			i18n.OutboundBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, body, sent := outboundCreateOf(r, order)
	switch {
	case r.PostForm.Get(ui.FieldOp) == ui.OutboundOpStock:
		t.locationErr, t.lines = "", newOutboundLines().keep(t.lines)
		s.showOutboundForm(w, r, p, m, http.StatusOK, t, nil)
		return
	case !m.may(permWriteShipping) || t.locationErr != "" || t.lines.wrong():
		// Barred, the form answers 403 and calls nothing.
		s.showOutboundForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateOutboundDelivery(r.Context(), body, gen.CreateOutboundDeliveryParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OutboundDeliveryHeaders); ok {
		http.Redirect(w, r, outboundPath(got.Response.ID)+"?done=created", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	prob, show := s.refusal(w, r, p, "createOutboundDelivery", res, err)
	if !show {
		return
	}
	t.lines.mark(prob, sent)
	s.showOutboundForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.OutboundProblems, i18n.OutboundCreateRefused, prob, m))
}

// outboundCreateOf is the delivery the form sent: the order, the location
// chosen (required) and the items with a quantity typed, checked before
// the API is called; sent are the order items' numbers of the body's
// items, in its order. No item typed delivers all that is open.
func outboundCreateOf(r *http.Request, order uuid.UUID) (outboundSent, *gen.OutboundDeliveryCreate, []int32) {
	t := outboundSent{order: order.String(), location: r.PostForm.Get(ui.FieldOutboundLocation), lines: newOutboundLines()}
	body := &gen.OutboundDeliveryCreate{SalesOrderID: order}
	plant, location, ok := outboundLocationOf(t.location)
	if !ok {
		t.locationErr = i18n.OutboundLocationRequired
	}
	body.PlantID, body.StorageLocationID = plant, location
	var sent []int32
	outboundQuantities(r, t.lines, func(no int32, q gen.Quantity) {
		body.Items = append(body.Items, gen.OutboundDeliveryItemInput{OrderItemNo: no, Quantity: q})
		sent = append(sent, no)
	})
	return t, body, sent
}

// keep is a fresh record of a form's lines holding the quantities typed,
// without what was wrong with them: the form drawn again for the stock
// checks nothing.
func (l *outboundLines) keep(typed *outboundLines) *outboundLines {
	for no, q := range typed.quantities {
		l.quantities[no] = q
	}
	return l
}
