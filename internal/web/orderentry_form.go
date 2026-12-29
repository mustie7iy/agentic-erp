package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The order form's pages (batch 119): a new order's (createSalesOrder)
// and an order's change (changeSalesOrder at the ETag the form was opened
// with: what the person changed and nothing else), each with a fresh
// idempotency key. A person who may not write orders gets neither form,
// on GET or POST, and nothing more is read for them. Saved, the person
// goes to the order, or, asked to see its prices, to its change's form,
// whose prices and net values are the API's.

// orderEntrySources are the words for where an item's price came from.
var orderEntrySources = map[string]i18n.Key{"manual": i18n.OrderEntrySourceManual, "price_list": i18n.OrderEntrySourceList}

// orderEntryMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not write orders, the
// page that says so with 403 and no form.
func (s *Server) orderEntryMay(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permWriteSalesOrders) {
		title := i18n.OrderEntryNew
		if edit {
			title = i18n.OrderEntryEdit
		}
		s.render(w, r, http.StatusForbidden, ui.OrderEntryPage(s.page(title, ui.SalesOrdersPath, p, m), ui.OrderEntryForm{Barred: true, Edit: edit}))
		return m, false
	}
	return m, ok
}

// orderEntryNew is the form of a new order, of the company the address
// names (else the default, defaultCompany), with empty lines.
func (s *Server) orderEntryNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.orderEntryMay(w, r, p, false)
	if !ok {
		return
	}
	t := orderEntryTyped{v: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}}
	t.pad(orderEntryBlankLines)
	s.showOrderEntry(w, r, p, m, http.StatusOK, t, nil)
}

// showOrderEntry renders the new order's form with status, its currency
// filled in for its company; with htmx, after its company was chosen, the
// form alone.
func (s *Server) showOrderEntry(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t orderEntryTyped, ch *chart) {
	ctx := r.Context()
	entities := s.entities(ctx, m)
	options := orderEntryCompanies(entities, t.v[ui.FieldCompany])
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), options)
	company, _ := uuid.Parse(t.v[ui.FieldCompany]) // uuid.Nil when none: its chart is then empty
	t.filledFor = orderEntryFill(t.v, t.filledFor, entities)
	if ch == nil {
		read := s.chartOf(ctx, m, company)
		ch = &read
	}
	f := t.view(ui.NewSalesOrderPath, p, *ch, s.orderEntryPicks(ctx, m, company, false))
	f.Companies, f.Back, f.Local = options, ui.SalesOrdersPath, entities[company].LocalCurrency
	if _, known := entities[company]; known {
		f.Suggest = ui.OrderEntrySuggestionsFor(company.String())
	}
	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" && t.op == ui.OpCompany {
		s.render(w, r, status, ui.OrderEntryView(f))
		return
	}
	s.render(w, r, status, ui.OrderEntryPage(s.page(i18n.OrderEntryNew, ui.SalesOrdersPath, p, m), f))
}

// orderEntryPicks are the order form's pick lists in the company
// (uuid.Nil: none, whose lists are empty): the customers, the materials
// and the accounts searched as the person types; the payment terms, the
// delivery blocks, the units and the company's tax codes of sales read
// for the form; and, for a new order (edit false), which alone names
// them, the currencies and the company's plants.
func (s *Server) orderEntryPicks(ctx context.Context, m me, company uuid.UUID, edit bool) ui.OrderEntryPicks {
	p := ui.OrderEntryPicks{Customers: s.lookupOf(m, ui.LookupCustomer), Materials: s.lookupOf(m, ui.LookupMaterial), Keys: s.lookupOf(m, ui.LookupItemKey),
		Accounts: s.lookupOf(m, ui.LookupAccount), Currencies: s.lookupOf(m, ui.LookupCurrency), Plants: s.lookupOf(m, ui.LookupPlant),
		Terms: s.lookupList(ctx, m, ui.LookupPaymentTerm, uuid.Nil), Blocks: s.lookupList(ctx, m, ui.LookupDeliveryBlock, uuid.Nil),
		Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil), TaxCodes: s.lookupList(ctx, m, ui.LookupOutputTaxCode, company)}
	if !edit {
		p.Currencies, p.Plants = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), s.lookupList(ctx, m, ui.LookupPlant, company)
	}
	return p
}

// orderEntryCompanies are a form's companies to choose from, by name; nil
// when they could not be read.
func orderEntryCompanies(entities map[uuid.UUID]gen.LegalEntity, chosen string) []ui.Option {
	var names map[uuid.UUID]string
	if entities != nil {
		names = make(map[uuid.UUID]string, len(entities))
	}
	for id, e := range entities {
		names[id] = e.Name
	}
	return companyOptions(names, chosen)
}

// orderEntryFill fills in a form's currency for its company (one the
// person may see): its local currency, in place of an empty one or one
// still holding what was filled in for another company (filledFor);
// what the person typed is kept. It answers the company the currency is
// now filled in for, "" for a company the person may not see, whose
// currency the API then refuses.
func orderEntryFill(v map[string]string, filledFor string, entities map[uuid.UUID]gen.LegalEntity) string {
	company := v[ui.FieldCompany]
	id, err := uuid.Parse(company)
	if err != nil || filledFor == company {
		return filledFor
	}
	e, known := entities[id]
	if !known {
		return ""
	}
	before := ""
	if old, err := uuid.Parse(filledFor); err == nil {
		before = entities[old].LocalCurrency
	}
	if cur := v[ui.FieldCurrency]; cur == "" || cur == before {
		v[ui.FieldCurrency] = e.LocalCurrency
	}
	return company
}

// orderEntryCreate creates the order (createSalesOrder), or, when a line
// was added or the company chosen instead, renders the form again. A form
// whose company was changed without the form being rendered for it is
// rendered for the company, its currency the company's, and sent only
// when sent again. Created, the person goes to the order; refused, the
// form says why and keeps what was typed.
func (s *Server) orderEntryCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSalesOrderPath, i18n.OrderEntryBack)
	if !ok {
		return
	}
	m, ok := s.orderEntryMay(w, r, p, false)
	if !ok {
		return
	}
	t := readOrderEntryForm(r)
	switch {
	case t.op == ui.OpAdd || t.op == ui.OpCompany:
		if t.op == ui.OpAdd {
			t.added()
		}
		t.pad(1)
		s.showOrderEntry(w, r, p, m, http.StatusOK, t, nil)
		return
	case t.switched():
		t.changed = true
		t.pad(1)
		s.showOrderEntry(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	ctx := r.Context()
	company, err := uuid.Parse(t.v[ui.FieldCompany])
	var ch chart
	if err != nil {
		t.fail(ui.FieldCompany, i18n.ProposeCompanyNeeded)
	} else {
		ch = s.chartOf(ctx, m, company)
	}
	if !s.checkOrderEntry(ctx, m, &t, company, ch, nil, err == nil) {
		t.pad(1)
		s.showOrderEntry(w, r, p, m, http.StatusUnprocessableEntity, t, &ch)
		return
	}
	res, err := s.API.CreateSalesOrder(ctx, t.create(company), gen.CreateSalesOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SalesOrderHeaders); ok {
		http.Redirect(w, r, t.after(got.Response.ID), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSalesOrder", res, err); show {
		t.refuse(prob, m, false)
		s.showOrderEntry(w, r, p, m, int(prob.Status), t, &ch)
	}
}

// checkOrderEntry checks the form before the API is called and looks its
// codes up in the company (lookup false: there is none to look them up
// in); a change's lines are checked against the order's items (items, by
// number; nil for a new order). ok is false when anything is wrong.
func (s *Server) checkOrderEntry(ctx context.Context, m me, t *orderEntryTyped, company uuid.UUID, ch chart, so *gen.SalesOrder, lookup bool) bool {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.checkHeader(so != nil)
	currency := t.v[ui.FieldCurrency]
	var items map[string]gen.SalesOrderItem
	if so != nil {
		currency, items = so.Currency, orderEntryItems(*so)
	}
	t.checkLines(loc, currency, items)
	// The codes are looked up once everything else is right: a send that
	// cannot go makes no call.
	if !lookup || !t.sound() {
		return false
	}
	s.resolveOrderEntry(ctx, m, company, ch, t, so)
	return t.sound()
}

// orderEntryItems are the order's items that stand (not removed), by
// number.
func orderEntryItems(so gen.SalesOrder) map[string]gen.SalesOrderItem {
	out := map[string]gen.SalesOrderItem{}
	for _, it := range so.Items {
		if !it.RemovedInChange.Set {
			out[strconv.Itoa(int(it.ItemNo))] = it
		}
	}
	return out
}

// orderEntryOrder reads the person and the order a change's address
// names (getSalesOrder) with its ETag. ok is false when the answer is
// written: no such order, the API's refusal, or, for a cancelled order,
// the way to its page, which says what it is.
func (s *Server) orderEntryOrder(w http.ResponseWriter, r *http.Request, p *person) (me, gen.SalesOrder, string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return me{}, gen.SalesOrder{}, "", false
	}
	m, ok := s.orderEntryMay(w, r, p, true)
	if !ok {
		return m, gen.SalesOrder{}, "", false
	}
	res, err := s.API.GetSalesOrder(r.Context(), gen.GetSalesOrderParams{ID: id})
	got, ok := res.(*gen.GetSalesOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getSalesOrder", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalPage(s.page(i18n.OrderEntryEdit, ui.SalesOrdersPath, p, m), i18n.OrderEntryOpenRefused,
				ui.SalesOrdersPath, i18n.OrderEntryBack, *explainIn(i18n.OrderEntryProblems, i18n.OrderEntryOpenRefused, prob, m)))
		}
		return m, gen.SalesOrder{}, "", false
	}
	if got.Response.Status == "cancelled" {
		http.Redirect(w, r, ui.SalesOrderPath(id.String()), http.StatusSeeOther)
		return m, gen.SalesOrder{}, "", false
	}
	return m, got.Response, got.ETag.Or(""), true
}

// orderEntryEditForm is the form of an order's change, as the order is:
// each item that stands a line, whose quantity and price may change, and
// none new. An order with more items than the form takes gets no form:
// saved from one, the items it does not show could not be changed.
func (s *Server) orderEntryEditForm(w http.ResponseWriter, r *http.Request, p *person) {
	m, so, tag, ok := s.orderEntryOrder(w, r, p)
	if !ok {
		return
	}
	items := orderEntryItems(so)
	if len(items) > ui.MaxFormLines {
		s.render(w, r, http.StatusOK, ui.OrderEntryPage(s.page(i18n.OrderEntryEdit, ui.SalesOrdersPath, p, m),
			ui.OrderEntryForm{TooLong: true, Edit: true, Number: so.DocumentNumber, Back: ui.SalesOrderPath(so.ID.String())}))
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t := orderEntryTyped{ifMatch: tag, v: map[string]string{ui.FieldOrderEntryTerm: so.PaymentTermCode, ui.FieldOrderEntryBlock: so.DeliveryBlockCode.Or("")}}
	if d, ok := so.RequestedDeliveryDate.Get(); ok {
		t.v[ui.FieldOrderEntryRequested] = d.Format(time.DateOnly)
	}
	for _, it := range so.Items {
		if !it.RemovedInChange.Set {
			t.lines = append(t.lines, orderEntryLine{no: len(t.lines) + 1, itemNo: strconv.Itoa(int(it.ItemNo)), v: orderEntryShown(loc, it)})
		}
	}
	done := r.URL.Query().Get(ui.FieldOrderEntryDone) == ui.OrderEntrySaved
	s.showOrderEntryEdit(w, r, p, m, so, http.StatusOK, t, s.chartOf(ctx, m, so.LegalEntityID), done)
}

// showOrderEntryEdit renders an order's change with status: under its
// order's number, with its customer, its net value and each item's as
// the API computed them when it was last saved.
func (s *Server) showOrderEntryEdit(w http.ResponseWriter, r *http.Request, p *person, m me, so gen.SalesOrder, status int, t orderEntryTyped, ch chart,
	done bool) {
	id := so.ID.String()
	f := t.view(ui.SalesOrderEditPath(id), p, ch, s.orderEntryPicks(r.Context(), m, so.LegalEntityID, true))
	f.Company = so.LegalEntityID.String()
	net := moneyOf(so.NetAmount)
	f.Edit, f.Done, f.Number, f.Back, f.Net, f.Customer = true, done, so.DocumentNumber, ui.SalesOrderPath(id), &net,
		so.CustomerNumber+" "+so.CustomerName
	f.BillTo, f.Payer = orderParty(so.BillTo), orderParty(so.Payer)
	f.Suggest = ui.OrderEntrySuggestionsFor(so.LegalEntityID.String())
	items := orderEntryItems(so)
	for i, l := range f.Lines {
		if it, ok := items[l.ItemNo]; ok {
			itemNet := moneyOf(it.NetAmount)
			f.Lines[i].Net, f.Lines[i].Source = &itemNet, labelOf(orderEntrySources, it.PriceSource)
		}
	}
	s.render(w, r, status, ui.OrderEntryPage(s.page(i18n.OrderEntryEdit, ui.SalesOrdersPath, p, m), f))
}

// orderEntrySave sends an order's change (changeSalesOrder, at the ETag
// the form was opened with), or, when a line was added instead, renders
// the form again at that ETag. Saved, the person goes to the order;
// refused by the checks or by the API (a change meanwhile, an item
// delivered or billed), the form says why with what was typed and the
// ETag it was opened with, so sending it again never overwrites a change
// it did not show.
func (s *Server) orderEntrySave(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.SalesOrdersPath, i18n.OrderEntryBack)
	if !ok {
		return
	}
	m, so, _, ok := s.orderEntryOrder(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readOrderEntryForm(r)
	ch := s.chartOf(ctx, m, so.LegalEntityID)
	if t.op == ui.OpAdd {
		t.added()
		s.showOrderEntryEdit(w, r, p, m, so, http.StatusOK, t, ch, false)
		return
	}
	if !s.checkOrderEntry(ctx, m, &t, so.LegalEntityID, ch, &so, true) {
		s.showOrderEntryEdit(w, r, p, m, so, http.StatusUnprocessableEntity, t, ch, false)
		return
	}
	res, err := s.API.ChangeSalesOrder(ctx, t.changeOf(so), gen.ChangeSalesOrderParams{ID: so.ID, IfMatch: t.ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.CancelSalesOrderOKHeaders); ok {
		http.Redirect(w, r, t.after(so.ID), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "changeSalesOrder", res, err); show {
		t.refuse(prob, m, true)
		s.showOrderEntryEdit(w, r, p, m, so, int(prob.Status), t, ch, false)
	}
}
