package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A contract's further decisions (lane scrpur; ADR-0052 §2, ADR-0070):
// a draft's cancellation (cancelContract), the renewal of an active or
// expired contract nothing renews yet (renewContract: the day it ends
// and its target value, in the contract's currency), and a new line of
// an active scheduling agreement's schedule (createScheduleLine: one of
// its items, the day and the quantity in that item's unit). Each is a
// form of the contract's page for a person who may manage contracts,
// sent with its own idempotency key, the first two at the contract's
// version as If-Match. Done, the page says so (a renewal's own page);
// refused, the contract's page is read again and says why, with what was
// typed kept.

// contractMoreRoutes routes the three decisions.
func (s *Server) contractMoreRoutes(route func(string, http.HandlerFunc)) {
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractCancel, s.signedIn(s.csrf(s.contractCancel)))
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractRenew, s.signedIn(s.csrf(s.contractRenew)))
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractNewLine, s.signedIn(s.csrf(s.contractNewLine)))
}

// contractMoreScreens are the operations each route calls.
var contractMoreScreens = map[string][]Operation{
	"POST /purchasing/contracts/{id}/cancel":   append([]Operation{{ID: "cancelContract", HiddenBy: permManageContracts}}, opContract...),
	"POST /purchasing/contracts/{id}/renew":    append([]Operation{{ID: "renewContract", HiddenBy: permManageContracts}}, opContract...),
	"POST /purchasing/contracts/{id}/new-line": append([]Operation{{ID: "createScheduleLine", HiddenBy: permManageContracts}}, opContract...),
}

// renewTyped is a renewal as typed, with what is wrong with it and the
// key it was sent with while nothing went to the API under it.
type renewTyped struct {
	to, target, key  string
	toErr, targetErr i18n.Key
}

// newLineTyped is a schedule line as typed, likewise.
type newLineTyped struct {
	item, date, quantity, key     string
	itemErr, dateErr, quantityErr i18n.Key
}

// contractMore puts the further decisions on the contract's page for a
// person who may manage contracts (advisory, ADR-0052 §7: the API
// decides each call): a draft's cancellation; the renewal of an active
// or expired contract that nothing renews; a new line of an active
// scheduling agreement's schedule, for one of its items.
func contractMore(cp *ui.ContractPage, c gen.Contract, m me, p *person, tag string, t contractSent) {
	if !m.may(permManageContracts) {
		return
	}
	base := contractPath(c.ID)
	if c.Status == "draft" {
		cp.Edit = ui.ContractEditPath(c.ID.String())
		cp.Cancel = &ui.ContractAction{Action: base + "/" + ui.ContractCancel, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if (c.Status == "active" || c.Status == "expired") && !c.RenewedByID.Set {
		cp.Renew = &ui.ContractRenewal{Action: base + "/" + ui.ContractRenew, CSRF: p.CSRF, ETag: tag, Key: keptOrNew(t.renew.key), Currency: c.Currency,
			To: t.renew.to, Target: t.renew.target, ToError: t.renew.toErr, TargetError: t.renew.targetErr}
	}
	if c.Status == "active" && c.Kind == kindScheduling {
		e := &ui.ScheduleEntry{Action: base + "/" + ui.ContractNewLine, CSRF: p.CSRF, Key: keptOrNew(t.line.key), Date: t.line.date,
			Quantity: t.line.quantity, ItemError: t.line.itemErr, DateError: t.line.dateErr, QuantityError: t.line.quantityErr}
		for i, it := range c.Items {
			no := strconv.FormatInt(int64(it.ItemNo.Or(int32(i+1))), 10)
			e.Items = append(e.Items, ui.Option{Value: no, Text: no + " " + it.MaterialKey + " (" + it.UomCode + ")", Selected: no == t.line.item})
		}
		cp.NewLine = e
	}
}

// contractCancel cancels a draft contract at the version the page was
// read at (cancelContract): done, its page says so; refused, it says why.
func (s *Server) contractCancel(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.CancelContract(r.Context(), gen.CancelContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateContractOKHeaders); ok {
		http.Redirect(w, r, contractPath(id)+"?done=cancelled", http.StatusSeeOther)
		return
	}
	s.contractRefused(w, r, p, m, id, "cancelContract", res, err, i18n.ContractCancelRefusedTitle)
}

// contractRenew creates the draft that renews the contract
// (renewContract) at the version the page was read at: valid to the day
// typed, for the target typed in the contract's currency, which the form
// carries and the API checks. Done, the person goes to the renewal's
// page, which says so; a day or a target that is none is said beside its
// field, sending nothing; refused, the page says why and keeps both.
func (s *Server) contractRenew(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	t := renewTyped{to: strings.TrimSpace(r.PostForm.Get(ui.FieldValidTo)), target: strings.TrimSpace(r.PostForm.Get(ui.FieldTargetValue)), key: key}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	body := gen.ContractRenew{TargetValue: gen.Money{Currency: r.PostForm.Get(ui.FieldCurrency)}}
	body.ValidTo, t.toErr = requiredDate(t.to)
	body.TargetValue.Amount, t.targetErr = amountTyped(loc, t.target)
	if t.toErr != "" || t.targetErr != "" {
		s.showContract(w, r, p, m, id, http.StatusUnprocessableEntity, contractSent{renew: t}, nil)
		return
	}
	res, err := s.API.RenewContract(r.Context(), &body, gen.RenewContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if made, ok := res.(*gen.ContractHeaders); ok {
		http.Redirect(w, r, contractPath(made.Response.ID)+"?done=renewed", http.StatusSeeOther)
		return
	}
	t.key = "" // sent: a resubmit after the refusal is a new request
	if prob, show := s.refusal(w, r, p, "renewContract", res, err); show {
		s.showContract(w, r, p, m, id, int(prob.Status), contractSent{renew: t}, explainIn(i18n.ContractProblems, i18n.ContractRenewRefusedTitle, prob, m))
	}
}

// contractNewLine enters a line of the agreement's schedule
// (createScheduleLine): the item chosen, the day and the quantity typed,
// in the unit of that item as the agreement read again holds it. Done,
// the agreement's page says so; an item, a day or a quantity that is
// none is said beside its field, sending nothing; refused, the page says
// why and keeps what was typed.
func (s *Server) contractNewLine(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, contractPath(id), i18n.ContractBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := newLineTyped{item: r.PostForm.Get(ui.FieldScheduleItem), date: strings.TrimSpace(r.PostForm.Get(ui.FieldScheduleDate)),
		quantity: strings.TrimSpace(r.PostForm.Get(ui.FieldScheduleQty)), key: key}
	body, ok := s.newLineBody(w, r, p, m, id, &t)
	if !ok {
		return
	}
	if body == nil {
		s.showContract(w, r, p, m, id, http.StatusUnprocessableEntity, contractSent{line: t}, nil)
		return
	}
	res, err := s.API.CreateScheduleLine(r.Context(), body, gen.CreateScheduleLineParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ScheduleLineHeaders); ok {
		http.Redirect(w, r, contractPath(id)+"?done=line_entered", http.StatusSeeOther)
		return
	}
	t.key = "" // sent: a resubmit after the refusal is a new request
	if prob, show := s.refusal(w, r, p, "createScheduleLine", res, err); show {
		s.showContract(w, r, p, m, id, int(prob.Status), contractSent{line: t}, explainIn(i18n.ContractProblems, i18n.ContractNewLineRefusedTitle, prob, m))
	}
}

// newLineBody checks the line's shapes and reads the agreement for the
// unit of the item chosen: the line as it is sent, nil with what is
// wrong in t when anything is. ok is false when the answer is already
// written (the agreement could not be read).
func (s *Server) newLineBody(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, t *newLineTyped) (*gen.ScheduleLineCreate, bool) {
	body := &gen.ScheduleLineCreate{}
	item, err := strconv.ParseInt(t.item, 10, 32)
	if err != nil || item < 1 {
		t.itemErr = i18n.ContractNewLineItemNeeded
	}
	body.ContractItemNo = int32(item) //nolint:gosec // G115: parsed with a bit size of 32
	if t.date == "" {
		t.dateErr = i18n.ScheduleLineDateNeeded
	} else if body.DeliveryDate, t.dateErr = requiredDate(t.date); t.dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	value, valid := loc.Quantity(t.quantity)
	if !valid {
		t.quantityErr = i18n.EntryQuantityInvalid
	}
	if t.itemErr != "" || t.dateErr != "" || t.quantityErr != "" {
		return nil, true
	}
	res, err := s.API.GetContract(r.Context(), gen.GetContractParams{ID: id})
	got, ok := res.(*gen.GetContractOKHeaders)
	if !ok {
		s.scheduleLineUnread(w, r, p, m, "getContract", res, err)
		return nil, false
	}
	for i, it := range got.Response.Items {
		if it.ItemNo.Or(int32(i+1)) == body.ContractItemNo {
			body.Quantity = gen.Quantity{Value: value, Unit: it.UomCode}
			return body, true
		}
	}
	t.itemErr = i18n.ContractNewLineItemNeeded
	return nil, true
}
