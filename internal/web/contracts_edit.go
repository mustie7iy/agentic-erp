package web

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A draft contract's change (updateContract; lane scrpur): the new
// contract's form again, holding the draft's validity, target value and
// items, linked from the draft's page for a person who may manage
// contracts. Its kind, company, supplier and currency are not the
// change's and are shown as they are. The items are sent as a whole, as
// the API replaces them: an item whose material key the draft already
// has keeps its number and its material. Sent at the draft's version as
// If-Match with the form's own idempotency key; done, the contract's
// page says so; refused, the form says why and keeps what was typed. A
// contract that is no draft any more is shown on its own page.

// contractEditRoutes routes the change's form and its send.
func (s *Server) contractEditRoutes(route func(string, http.HandlerFunc)) {
	edit := ui.ContractsPath + "/{id}/" + ui.ContractEdit
	route("GET "+edit, s.signedIn(s.contractEdit))
	route("POST "+edit, s.signedIn(s.csrf(s.contractChange)))
}

// opContractEdit are the form's reads: the draft, its company's name and
// accounts and its supplier's name, and the pick lists of its items.
var opContractEdit = []Operation{opMe, {ID: "getContract", HiddenBy: permReadContracts}, opCompanies, opSupplier, opAccounts, opPickList}

// contractEditScreens are the operations each route calls.
var contractEditScreens = map[string][]Operation{
	"GET /purchasing/contracts/{id}/edit": opContractEdit,
	"POST /purchasing/contracts/{id}/edit": append(append([]Operation{{ID: "updateContract", HiddenBy: permManageContracts}}, opContractEdit...),
		Operation{ID: "listAccounts", Lookup: true}),
}

// contractEdit is the change's form, holding the draft as it is.
func (s *Server) contractEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showContractEdit(w, r, p, m, id, http.StatusOK, nil, "", nil)
}

// draftTyped is the draft as its change's form first holds it: its
// validity, its target as a person types an amount, and its items with
// their accounts by number, as the chart's page or, for a person who
// reads it, the accounts' pick list holds them (number; an account
// neither holds is left for the person to pick).
func draftTyped(c gen.Contract, number func(uuid.UUID) string, loc i18n.Locale) contractTyped {
	t := contractTyped{values: map[string]string{ui.FieldValidFrom: c.ValidFrom.Format(time.DateOnly), ui.FieldValidTo: c.ValidTo.Format(time.DateOnly),
		ui.FieldTargetValue: loc.AmountInput(c.TargetValue.Amount)}}
	for _, it := range c.Items {
		t.items = append(t.items, contractItem{values: map[string]string{ui.FieldItemKey: it.MaterialKey, ui.FieldItemDescription: it.Description,
			ui.FieldItemPrice: loc.AmountInput(it.UnitPrice.Amount), ui.FieldItemPer: strconv.FormatInt(int64(it.PriceUnit.Or(1)), 10),
			ui.FieldItemUnit: it.UomCode, ui.FieldItemAccount: number(it.AccountID)}})
	}
	return t
}

// readDraft reads the contract for its change: ok is false when the
// answer is already written (it could not be read, or it is no draft any
// more and its own page shows why).
func (s *Server) readDraft(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Contract, string, bool) {
	res, err := s.API.GetContract(r.Context(), gen.GetContractParams{ID: id})
	got, ok := res.(*gen.GetContractOKHeaders)
	if !ok {
		s.scheduleLineUnread(w, r, p, m, "getContract", res, err)
		return gen.Contract{}, "", false
	}
	if got.Response.Status != "draft" {
		http.Redirect(w, r, contractPath(id), http.StatusSeeOther)
		return gen.Contract{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// showContractEdit reads the draft and renders its change's form with
// status: the draft's own values, or what was typed (t) with what is
// wrong with it, at the version its form was read at (t.ifMatch; the
// draft's own for the form opened fresh), and the API's refusal. A person who may not manage contracts gets no
// form and nothing is read.
func (s *Server) showContractEdit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t *contractTyped, key string,
	refused *ui.Refusal) {
	shell := s.page(i18n.ContractEditTitle, ui.ContractsPath, p, m)
	edit := &ui.ContractDraft{Action: ui.ContractEditPath(id.String()), Back: contractPath(id)}
	if !m.may(permManageContracts) {
		s.render(w, r, http.StatusForbidden, ui.NewContract(shell, ui.ContractForm{Barred: true, Edit: edit}))
		return
	}
	c, tag, ok := s.readDraft(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	if t == nil {
		loc, _ := i18n.From(ctx) // every request has its locale (localized)
		fresh := draftTyped(c, s.accountNumbers(ctx, m, c.LegalEntityID, s.chartOf(ctx, m, c.LegalEntityID)), loc)
		t = &fresh
	}
	if t.ifMatch != "" {
		// What was typed is shown again at the version its form was read
		// at, never the draft's version now: a change made by another
		// person since is refused (412), not overwritten unseen.
		tag = t.ifMatch
	}
	edit.Number, edit.ETag, edit.Kind, edit.Currency = c.DocumentNumber, tag, labelOf(contractKinds, c.Kind), c.Currency
	edit.Company = s.companies(ctx, m)[c.LegalEntityID]
	edit.Supplier = supplierText(s.partnersByID(ctx, m, "a contract's supplier", []gen.OptUUID{gen.NewOptUUID(c.SupplierID)}), c.SupplierID)
	if e, listed := s.supplierListed(ctx, m, c.LegalEntityID, c.SupplierID); listed && edit.Supplier == "" {
		edit.Supplier = e.Code + " " + e.Name // for a person who reads the suppliers' pick list and not the suppliers
	}
	f := ui.ContractForm{Edit: edit, Values: t.values, Errors: t.errs, Picks: s.contractPicks(ctx, m, c.LegalEntityID), LinesError: t.itemsErr,
		CanAdd: len(t.items) < maxContractItems, CSRF: p.CSRF, Key: keptOrNew(key), Refusal: refused}
	if len(t.items) == 0 {
		t.items = make([]contractItem, 1)
	}
	for i, it := range t.items {
		f.Lines = append(f.Lines, ui.ContractLine{No: i + 1, Values: it.values, Errors: it.errs})
	}
	s.render(w, r, status, ui.NewContract(shell, f))
}

// contractChange changes the draft as the form describes
// (updateContract), or, asked for another item, renders the form again
// with one more: done, the contract's page says so; not valid or
// refused, the form says why and keeps what was typed.
func (s *Server) contractChange(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	if !m.may(permManageContracts) {
		s.showContractEdit(w, r, p, m, id, http.StatusForbidden, nil, "", nil)
		return
	}
	t := contractRead(r.PostForm)
	t.ifMatch = ifMatch
	if r.PostForm.Get(ui.FieldOp) == ui.OpAdd {
		if len(t.items) < maxContractItems {
			t.items = append(t.items, contractItem{})
		}
		s.showContractEdit(w, r, p, m, id, http.StatusOK, &t, key, nil)
		return
	}
	c, _, ok := s.readDraft(w, r, p, m, id)
	if !ok {
		return
	}
	body := s.draftChange(r, m, c, &t)
	if body == nil {
		s.showContractEdit(w, r, p, m, id, http.StatusUnprocessableEntity, &t, key, nil)
		return
	}
	res, err := s.API.UpdateContract(r.Context(), body, gen.UpdateContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateContractOKHeaders); ok {
		http.Redirect(w, r, contractPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateContract", res, err); show {
		s.showContractEdit(w, r, p, m, id, int(prob.Status), &t, "", explainIn(i18n.ContractProblems, i18n.ContractEditRefusedTitle, prob, m))
	}
}

// draftChange checks what was typed as a new contract's form is checked,
// with the draft's own company, supplier and currency, and turns it into
// the change: the validity, the target and the items as a whole, an item
// whose material key the draft has keeping its number and its material.
// It is nil, with what is wrong in t, when anything is.
func (s *Server) draftChange(r *http.Request, m me, c gen.Contract, t *contractTyped) *gen.ContractUpdate {
	t.values[ui.FieldCompany], t.values[ui.FieldSupplier], t.values[ui.FieldCurrency] = c.LegalEntityID.String(), c.SupplierID.String(), c.Currency
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	created := t.check(loc)
	if created == nil {
		return nil
	}
	for _, it := range c.Items {
		t.heldKeys = append(t.heldKeys, it.MaterialKey)
	}
	items, well := s.contractAccounts(withHeld(r.Context(), &c), m, t, c.LegalEntityID, maxCodeLookups) // an id the draft names is sent back as it is
	if !well {
		return nil
	}
	held := map[string]gen.ContractItem{}
	for _, it := range c.Items {
		held[it.MaterialKey] = it
	}
	for i := range items {
		if was, ok := held[items[i].MaterialKey]; ok {
			items[i].ItemNo, items[i].MaterialID = was.ItemNo, was.MaterialID
		}
	}
	return &gen.ContractUpdate{ValidFrom: gen.NewOptDate(created.ValidFrom), ValidTo: gen.NewOptDate(created.ValidTo),
		TargetValue: gen.NewOptMoney(created.TargetValue), Items: items}
}
