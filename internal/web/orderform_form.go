package web

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The order form's pages (batch 118): a new order's (createPurchaseOrder,
// from a requisition when the address names one) and a draft's change
// (updatePurchaseOrder at the ETag the form was opened with, its items
// replaced as a whole), each with a fresh idempotency key. A person who
// may not create orders gets neither form, on GET or POST, and nothing
// more is read for them. Saved, the person goes to the order, or, asked
// to keep editing, to the draft's form, whose total is the API's.

// orderFormMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not create orders, the
// page that says so with 403 and no form.
func (s *Server) orderFormMay(w http.ResponseWriter, r *http.Request, p *person, title i18n.Key) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCreateOrders) {
		s.render(w, r, http.StatusForbidden, ui.POFormPage(s.page(title, ui.PurchaseOrdersPath, p, m), ui.POForm{Barred: true, Edit: title == i18n.POFormEdit}))
		return m, false
	}
	return m, ok
}

// orderFormNew is the form of a new order, of the company the address
// names (else the default, defaultCompany), prefilled from the requisition it names.
func (s *Server) orderFormNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.orderFormMay(w, r, p, i18n.POFormNew)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := orderTyped{v: map[string]string{ui.FieldCompany: q.Get(ui.FieldCompany)}, requisition: q.Get(ui.FieldPORequisition)}
	if t.requisition != "" && !s.fromRequisition(w, r, p, m, &t) {
		return
	}
	t.pad(blankOrderLines)
	s.showOrderForm(w, r, p, m, http.StatusOK, t)
}

// fromRequisition fills the new order's form from the requisition its
// address names (getRequisition): its company, currency and supplier, and
// a line for each of its items, the accounts and cost centers by their
// codes. A requisition the person may not read, or that is none, is said
// above the form, which then orders none. ok is false when the answer is
// written.
func (s *Server) fromRequisition(w http.ResponseWriter, r *http.Request, p *person, m me, t *orderTyped) bool {
	ctx := r.Context()
	id, _ := uuid.Parse(t.requisition) // an id that is none is uuid.Nil, which the API answers with its 404
	res, err := s.API.GetRequisition(ctx, gen.GetRequisitionParams{ID: id, Expand: []string{"supplier"}})
	got, ok := res.(*gen.GetRequisitionOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getRequisition", res, err)
		if show {
			t.requisition, t.refusal = "", explainIn(i18n.POFormProblems, i18n.POFormRequisitionRefused, prob, m)
		}
		return show
	}
	req := got.Response
	t.v[ui.FieldCompany], t.v[ui.FieldCurrency] = req.LegalEntityID.String(), req.Currency
	if supplier, ok := req.SupplierID.Get(); ok {
		t.v[ui.FieldSupplier] = partnerNumber(supplier, req.Expanded)
	}
	names := orderNames{account: s.accountNumbers(ctx, m, req.LegalEntityID, s.chartOf(ctx, m, req.LegalEntityID)),
		centers: s.centerCodes(ctx, m, req.LegalEntityID)}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	for i, it := range req.Items {
		t.lines = append(t.lines, names.line(loc, i+1, gen.PurchaseOrderItem{MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity,
			UnitPrice: it.UnitPrice, PriceUnit: it.PriceUnit, AccountID: it.AccountID, CostCenterID: it.CostCenterID}))
	}
	return true
}

// partnerNumber is a supplier as the form names it: by its number, from
// the API's expansion, else by its id, which is sent as it is.
func partnerNumber(id uuid.UUID, expanded gen.OptExpanded) string {
	if sup, ok := expanded.Value.Supplier.Get(); ok {
		return strings.TrimSpace(sup.Number)
	}
	return id.String()
}

// orderNames name what an item holds by id as the form types it: an
// account by its number (accountNumbers), a cost center by its code, a
// material by its number; one neither a page of its list nor its pick
// list holds is named by its id, which is sent as it is. located is the
// person who picks a storage location from the company's list, whose
// entries name a location with its plant (ui.LocationCode).
type orderNames struct {
	account            func(uuid.UUID) string
	centers, materials map[uuid.UUID]string
	located            bool
}

// codeOf is the code of what the id names, the id itself for one the
// codes do not hold, "" for none.
func codeOf(id gen.OptUUID, codes map[uuid.UUID]string) string {
	v, ok := id.Get()
	switch {
	case !ok:
		return ""
	case codes[v] != "":
		return codes[v]
	}
	return v.String()
}

// line is an item as the form shows it to be changed: its codes named,
// its quantity and price in the person's locale, a price unit above one,
// and its tolerances kept.
func (n orderNames) line(loc i18n.Locale, no int, it gen.PurchaseOrderItem) orderLine {
	account, location := cmp.Or(n.account(it.AccountID), it.AccountID.String()), it.StorageLocationCode.Or(idText(it.StorageLocationID))
	if n.located && it.PlantCode.Set && it.StorageLocationCode.Set {
		location = ui.LocationCode(it.PlantCode.Value, it.StorageLocationCode.Value)
	}
	v := map[string]string{ui.FieldPOMaterial: codeOf(it.MaterialID, n.materials), ui.FieldPODescription: it.Description,
		ui.FieldPOQuantity: loc.AmountInput(it.Quantity.Value), ui.FieldPOUnit: it.Quantity.Unit, ui.FieldPOPrice: loc.AmountInput(it.UnitPrice.Amount),
		ui.FieldPOAccount: account, ui.FieldPOCostCenter: codeOf(it.CostCenterID, n.centers), ui.FieldPOTaxCode: it.TaxCode.Or(""),
		ui.FieldPOPlant: it.PlantCode.Or(idText(it.PlantID)), ui.FieldPOLocation: location}
	if per, ok := it.PriceUnit.Get(); ok && per > 1 {
		v[ui.FieldPOPriceUnit] = strconv.Itoa(int(per))
	}
	if item, ok := it.ContractItemNo.Get(); ok {
		v[ui.FieldPOContractItem] = strconv.Itoa(int(item))
	}
	if day, ok := it.DeliveryDate.Get(); ok {
		v[ui.FieldPODelivery] = day.Format(time.DateOnly)
	}
	return orderLine{no: no, v: v, kept: string(it.OverDeliveryPct.Or("")) + "|" + string(it.UnderDeliveryPct.Or(""))}
}

// showOrderForm renders the new order's form with status, its currency
// and date filled in for its company and its pick lists the company's
// (orderPicks); with htmx, after its company was chosen, the form alone.
func (s *Server) showOrderForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t orderTyped) {
	ctx := r.Context()
	entities := s.entities(ctx, m)
	var names map[uuid.UUID]string
	if entities != nil {
		names = map[uuid.UUID]string{}
	}
	for id, e := range entities {
		names[id] = e.Name
	}
	options := companyOptions(names, t.v[ui.FieldCompany])
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), options)
	s.fillOrder(ctx, m, &t, entities)
	company, _ := uuid.Parse(t.v[ui.FieldCompany]) // uuid.Nil when none: its lists are then empty
	f := t.view(ui.NewPurchaseOrderPath, p)
	f.Companies, f.Back, f.Local = options, ui.PurchaseOrdersPath, entities[company].LocalCurrency
	f.Picks = s.orderPicks(ctx, m, company, false)
	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" && t.op == ui.OpCompany {
		s.render(w, r, status, ui.POFormView(f))
		return
	}
	s.render(w, r, status, ui.POFormPage(s.page(i18n.POFormNew, ui.PurchaseOrdersPath, p, m), f))
}

// fillOrder fills in a new order's currency and date for its company (one
// the person may see): its local currency and its day today
// (getLegalEntityToday). A field still holding what was filled in for
// another company is replaced, and so is an empty one; what the person
// typed is kept. For a company the person may not see nothing is filled
// in: sent, the API refuses the company.
func (s *Server) fillOrder(ctx context.Context, m me, t *orderTyped, entities map[uuid.UUID]gen.LegalEntity) {
	company := t.v[ui.FieldCompany]
	id, err := uuid.Parse(company)
	if err != nil || t.filledFor == company {
		return
	}
	e, known := entities[id]
	if !known {
		t.filledFor = ""
		return
	}
	before := ""
	if old, err := uuid.Parse(t.filledFor); err == nil {
		before = entities[old].LocalCurrency
	}
	today := s.today(ctx, m, company)
	if cur := t.v[ui.FieldCurrency]; cur == "" || cur == before {
		t.v[ui.FieldCurrency] = e.LocalCurrency
	}
	if day := t.v[ui.FieldPOOrderDate]; day == "" || day == t.filledOn {
		t.v[ui.FieldPOOrderDate] = today
	}
	t.filledFor, t.filledOn = company, today
}

// checkOrder checks the form before the API is called and looks its codes
// up in the company (lookup false: there is none to look them up in). ok
// is false when anything is wrong; the lines left are then those not
// empty.
func (s *Server) checkOrder(ctx context.Context, m me, t *orderTyped, company uuid.UUID, ch chart, lookup bool) bool {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.checkHeader()
	t.checkLines(loc)
	// The codes are looked up once everything else is right: a send that
	// cannot go makes no call.
	if !lookup || !t.sound() {
		return false
	}
	s.resolveOrder(ctx, m, company, ch, t)
	return t.sound()
}

// orderFormCreate creates the order (createPurchaseOrder), or, when a
// line was added or the company chosen instead, renders the form again.
// A form whose company was changed without the form being rendered for
// it is rendered for the company, its currency and date the company's,
// and sent only when sent again. Created, the person goes to the order;
// refused, the form says why and keeps what was typed.
func (s *Server) orderFormCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewPurchaseOrderPath, i18n.POFormBack)
	if !ok {
		return
	}
	m, ok := s.orderFormMay(w, r, p, i18n.POFormNew)
	if !ok {
		return
	}
	t := readOrderForm(r)
	switch {
	case t.op == ui.OpAdd || t.op == ui.OpCompany:
		if t.op == ui.OpAdd {
			t.added()
		}
		t.pad(1)
		s.showOrderForm(w, r, p, m, http.StatusOK, t)
		return
	case t.switched():
		t.changed = true
		t.pad(1)
		s.showOrderForm(w, r, p, m, http.StatusUnprocessableEntity, t)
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
	if !s.checkOrder(ctx, m, &t, company, ch, err == nil) {
		t.pad(1)
		s.showOrderForm(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CreatePurchaseOrder(ctx, t.create(company), gen.CreatePurchaseOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PurchaseOrderHeaders); ok {
		http.Redirect(w, r, t.after(got.Response.ID), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPurchaseOrder", res, err); show {
		t.refuse(prob, m)
		s.showOrderForm(w, r, p, m, int(prob.Status), t)
	}
}

// draftOrder reads the person and the draft a change's address names
// (getPurchaseOrder, its supplier expanded) with its ETag. ok is false
// when the answer is written: no such order, the API's refusal, or, for
// an order that is no draft any more, the way to its page, which says
// what it is now.
func (s *Server) draftOrder(w http.ResponseWriter, r *http.Request, p *person) (me, gen.PurchaseOrder, string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return me{}, gen.PurchaseOrder{}, "", false
	}
	m, ok := s.orderFormMay(w, r, p, i18n.POFormEdit)
	if !ok {
		return m, gen.PurchaseOrder{}, "", false
	}
	res, err := s.API.GetPurchaseOrder(r.Context(), gen.GetPurchaseOrderParams{ID: id, Expand: []string{"supplier"}})
	got, ok := res.(*gen.GetPurchaseOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getPurchaseOrder", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalPage(s.page(i18n.POFormEdit, ui.PurchaseOrdersPath, p, m), i18n.POFormOpenRefused,
				ui.PurchaseOrdersPath, i18n.POFormBack, *explainIn(i18n.POFormProblems, i18n.POFormOpenRefused, prob, m)))
		}
		return m, gen.PurchaseOrder{}, "", false
	}
	if got.Response.Status != "draft" {
		http.Redirect(w, r, ui.PurchaseOrderPath(id.String()), http.StatusSeeOther)
		return m, gen.PurchaseOrder{}, "", false
	}
	return m, got.Response, got.ETag.Or(""), true
}

// orderFormEdit is the form of a draft's change, as the draft is. A draft
// with more lines than the form takes gets no form: saved from one, the
// lines it does not show would be dropped.
func (s *Server) orderFormEdit(w http.ResponseWriter, r *http.Request, p *person) {
	m, po, tag, ok := s.draftOrder(w, r, p)
	if !ok {
		return
	}
	if len(po.Items) > ui.MaxFormLines {
		s.render(w, r, http.StatusOK, ui.POFormPage(s.page(i18n.POFormEdit, ui.PurchaseOrdersPath, p, m),
			ui.POForm{TooLong: true, Edit: true, Number: po.DocumentNumber, Back: ui.PurchaseOrderPath(po.ID.String())}))
		return
	}
	ctx := r.Context()
	ch := s.chartOf(ctx, m, po.LegalEntityID)
	t := orderTyped{ifMatch: tag, v: map[string]string{ui.FieldSupplier: partnerNumber(po.SupplierID, po.Expanded),
		ui.FieldPOOrderDate: po.OrderDate.Format(time.DateOnly), ui.FieldCurrency: po.Currency, ui.FieldPOPaymentTerm: po.PaymentTermCode,
		ui.FieldPOContract: idText(po.ContractID)}}
	if org, ok := po.PurchasingOrgID.Get(); ok {
		t.v[ui.FieldPOPurchasingOrg] = s.purchasingOrgCode(ctx, m, po.LegalEntityID, org)
	}
	names := orderNames{account: s.accountNumbers(ctx, m, po.LegalEntityID, ch), centers: s.centerCodes(ctx, m, po.LegalEntityID),
		materials: s.materialNumbers(ctx, m), located: lookupSources[ui.LookupStorageLocation].readable(m)}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	for i, it := range po.Items {
		t.lines = append(t.lines, names.line(loc, i+1, it))
	}
	s.showOrderEdit(w, r, p, m, po, http.StatusOK, t, r.URL.Query().Get("done") == "saved")
}

// showOrderEdit renders a draft's change with status: under its order's
// number, with the order's total as the API computed it when it was last
// saved.
func (s *Server) showOrderEdit(w http.ResponseWriter, r *http.Request, p *person, m me, po gen.PurchaseOrder, status int, t orderTyped, done bool) {
	id := po.ID.String()
	f := t.view(ui.PurchaseOrderEditPath(id), p)
	total := moneyOf(po.TotalAmount)
	f.Edit, f.Done, f.Number, f.Back, f.Total = true, done, po.DocumentNumber, ui.PurchaseOrderPath(id), &total
	f.Picks = s.orderPicks(r.Context(), m, po.LegalEntityID, true)
	s.render(w, r, status, ui.POFormPage(s.page(i18n.POFormEdit, ui.PurchaseOrdersPath, p, m), f))
}

// orderFormSave sends a draft's change (updatePurchaseOrder, at the ETag
// the form was opened with), or, when a line was added instead, renders
// the form again at that ETag. Saved, the person goes to the order;
// refused by the checks or by the API (a change meanwhile, an order no
// longer a draft), the form says why with what was typed and the ETag it
// was opened with, so sending it again never overwrites a change it did
// not show.
func (s *Server) orderFormSave(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.PurchaseOrdersPath, i18n.POFormBack)
	if !ok {
		return
	}
	m, po, _, ok := s.draftOrder(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readOrderForm(r)
	if t.op == ui.OpAdd {
		t.added()
		s.showOrderEdit(w, r, p, m, po, http.StatusOK, t, false)
		return
	}
	if !s.checkOrder(ctx, m, &t, po.LegalEntityID, s.chartOf(ctx, m, po.LegalEntityID), true) {
		t.pad(1)
		s.showOrderEdit(w, r, p, m, po, http.StatusUnprocessableEntity, t, false)
		return
	}
	res, err := s.API.UpdatePurchaseOrder(ctx, t.change(), gen.UpdatePurchaseOrderParams{ID: po.ID, IfMatch: t.ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePurchaseOrderOKHeaders); ok {
		http.Redirect(w, r, t.after(po.ID), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updatePurchaseOrder", res, err); show {
		t.refuse(prob, m)
		s.showOrderEdit(w, r, p, m, po, int(prob.Status), t, false)
	}
}
