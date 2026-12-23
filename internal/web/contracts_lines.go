package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A scheduling agreement's schedule line (ADR-0070 §6; lane scr141): its
// page, linked from the line's number in the agreement's schedule for a
// person who may manage contracts while the agreement is
// active and the line scheduled, changes its delivery date or quantity
// (updateScheduleLine) or deletes it (deleteScheduleLine), each at the
// line's version as If-Match with the form's own idempotency key. Done,
// the agreement's page says so; refused, the line's page says why, read
// again, with what was typed kept.

// scheduleLineRoutes routes the line's page, its change and its deletion.
func (s *Server) scheduleLineRoutes(route func(string, http.HandlerFunc)) {
	line := ui.ContractsPath + "/{id}/" + ui.ScheduleLineSegment + "/{line}"
	route("GET "+line, s.signedIn(s.scheduleLine))
	route("POST "+line, s.signedIn(s.csrf(s.scheduleLineChange)))
	route("POST "+line+"/"+ui.ScheduleLineDelete, s.signedIn(s.csrf(s.scheduleLineDelete)))
}

// opScheduleLine are the line page's reads: the agreement and its line.
var opScheduleLine = []Operation{opMe, {ID: "getContract", HiddenBy: permReadContracts}, {ID: "listScheduleLines", HiddenBy: permReadContracts}}

// scheduleLineScreens are the operations each route calls.
var scheduleLineScreens = map[string][]Operation{
	"GET /purchasing/contracts/{id}/lines/{line}": opScheduleLine,
	"POST /purchasing/contracts/{id}/lines/{line}": append([]Operation{{ID: "updateScheduleLine", HiddenBy: permManageContracts}},
		opScheduleLine...),
	"POST /purchasing/contracts/{id}/lines/{line}/delete": append([]Operation{{ID: "deleteScheduleLine", HiddenBy: permManageContracts}},
		opScheduleLine...),
}

// scheduleLineTyped is the change as typed and what is wrong with it.
type scheduleLineTyped struct {
	date, quantity, key  string
	dateErr, quantityErr i18n.Key
	typed                bool
}

// scheduleLineAt reads the address's agreement and line; ok is false
// when the answer is written (not found for an address that names none).
func (s *Server) scheduleLineAt(w http.ResponseWriter, r *http.Request) (uuid.UUID, int32, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	line, lineErr := strconv.ParseInt(r.PathValue("line"), 10, 32)
	if err != nil || lineErr != nil || line < 1 {
		s.notFound(w, r)
		return id, 0, false
	}
	return id, int32(line), true
}

// scheduleLine is the line's page.
func (s *Server) scheduleLine(w http.ResponseWriter, r *http.Request, p *person) {
	id, line, ok := s.scheduleLineAt(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showScheduleLine(w, r, p, m, id, line, http.StatusOK, scheduleLineTyped{}, nil)
}

// showScheduleLine reads the agreement and the line and renders the
// line's page with status, what was typed and the refusal. A person who
// may not manage contracts is told so (403); a line that cannot change
// any more (called off, deleted, the agreement no longer active) is
// shown on the agreement's page, where its status says why.
func (s *Server) showScheduleLine(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, line int32, status int, t scheduleLineTyped,
	refused *ui.Refusal) {
	shell := s.page(i18n.ContractDocTitle, ui.ContractsPath, p, m)
	f := ui.ScheduleLineForm{ContractPath: contractPath(id), Line: line, CSRF: p.CSRF}
	if !m.may(permManageContracts) {
		f.Barred = true
		s.render(w, r, http.StatusForbidden, ui.ScheduleLinePage(shell, f))
		return
	}
	ctx := r.Context()
	res, err := s.API.GetContract(ctx, gen.GetContractParams{ID: id})
	got, ok := res.(*gen.GetContractOKHeaders)
	if !ok {
		s.scheduleLineUnread(w, r, p, m, "getContract", res, err)
		return
	}
	if got.Response.Status != "active" {
		http.Redirect(w, r, contractPath(id), http.StatusSeeOther)
		return
	}
	lres, err := s.API.ListScheduleLines(ctx, gen.ListScheduleLinesParams{ID: id, LineNo: gen.NewOptInt32(line)})
	page, ok := lres.(*gen.ScheduleLinePage)
	if !ok {
		s.scheduleLineUnread(w, r, p, m, "listScheduleLines", lres, err)
		return
	}
	if len(page.Items) == 0 || page.Items[0].Status != lineScheduled {
		http.Redirect(w, r, contractPath(id), http.StatusSeeOther)
		return
	}
	l := page.Items[0]
	f.Contract, f.Item, f.Key, f.Description, f.Unit = got.Response.DocumentNumber, l.ContractItemNo, l.MaterialKey, l.Description, l.Quantity.Unit
	f.ETag, f.Date, f.Quantity, f.Refusal = etag.Format(l.Version), l.DeliveryDate.Format(time.DateOnly), l.Quantity.Value, refused
	// A change the screen refused keeps its key: nothing was sent under it.
	f.ChangeKey, f.DeleteKey = keptOrNew(t.key), uuid.NewString()
	if t.typed {
		f.Date, f.Quantity, f.DateError, f.QuantityError = t.date, t.quantity, t.dateErr, t.quantityErr
	}
	s.render(w, r, status, ui.ScheduleLinePage(shell, f))
}

// scheduleLineUnread answers a read of the line's page the API refused:
// not found as such, else the refusal on a page of its own.
func (s *Server) scheduleLineUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error) {
	prob, show := s.refusal(w, r, p, op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.ContractDocTitle, ui.ContractsPath, p, m), i18n.ContractDocRefusedTitle,
			ui.ContractsPath, i18n.ContractBack, *explainIn(i18n.ContractProblems, i18n.ContractDocRefusedTitle, prob, m)))
	}
}

// linePost is what the line's forms post: the line, its version as
// If-Match, the form's idempotency key and who asks.
type linePost struct {
	id           uuid.UUID
	line         int32
	ifMatch, key string
	m            me
}

// scheduleLinePost reads what the line's forms post; ok is false when the
// answer is written.
func (s *Server) scheduleLinePost(w http.ResponseWriter, r *http.Request, p *person) (linePost, bool) {
	var lp linePost
	var ok bool
	if lp.id, lp.line, ok = s.scheduleLineAt(w, r); !ok {
		return lp, false
	}
	if lp.ifMatch, lp.key, ok = s.formFields(w, r, ui.ScheduleLinePath(lp.id.String(), lp.line), i18n.ContractBack); !ok {
		return lp, false
	}
	lp.m, ok = s.whoami(w, r, p)
	return lp, ok
}

// scheduleLineChange changes the line's date and quantity as typed
// (updateScheduleLine): done, the agreement's page says so; a date or a
// quantity that is none is said beside its field, sending nothing;
// refused, the line's page says why.
func (s *Server) scheduleLineChange(w http.ResponseWriter, r *http.Request, p *person) {
	lp, ok := s.scheduleLinePost(w, r, p)
	if !ok {
		return
	}
	t := scheduleLineTyped{date: strings.TrimSpace(r.PostForm.Get(ui.FieldScheduleDate)), quantity: strings.TrimSpace(r.PostForm.Get(ui.FieldScheduleQty)),
		key: lp.key, typed: true}
	body := gen.ScheduleLineUpdate{}
	day, wrong := dateParam(t.date)
	switch {
	case t.date == "":
		t.dateErr = i18n.ScheduleLineDateNeeded
	case wrong != "":
		t.dateErr = i18n.ActionDateInvalid
	default:
		body.DeliveryDate = day
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	value, valid := loc.Quantity(t.quantity)
	if !valid {
		t.quantityErr = i18n.EntryQuantityInvalid
	}
	if t.dateErr != "" || t.quantityErr != "" {
		s.showScheduleLine(w, r, p, lp.m, lp.id, lp.line, http.StatusUnprocessableEntity, t, nil)
		return
	}
	body.Quantity = gen.NewOptQuantity(gen.Quantity{Value: value, Unit: strings.TrimSpace(r.PostForm.Get(ui.FieldScheduleUnit))})
	res, err := s.API.UpdateScheduleLine(r.Context(), &body, gen.UpdateScheduleLineParams{ID: lp.id, LineNo: lp.line, IfMatch: lp.ifMatch,
		IdempotencyKey: lp.key})
	t.key = "" // sent: a resubmit after the refusal is a new request
	s.scheduleLineDone(w, r, p, lp, t, "updateScheduleLine", "line_changed", res, err)
}

// scheduleLineDelete deletes the line (deleteScheduleLine): done, the
// agreement's page says so; refused, the line's page says why.
func (s *Server) scheduleLineDelete(w http.ResponseWriter, r *http.Request, p *person) {
	lp, ok := s.scheduleLinePost(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.DeleteScheduleLine(r.Context(), gen.DeleteScheduleLineParams{ID: lp.id, LineNo: lp.line, IfMatch: lp.ifMatch, IdempotencyKey: lp.key})
	s.scheduleLineDone(w, r, p, lp, scheduleLineTyped{}, "deleteScheduleLine", "line_deleted", res, err)
}

// scheduleLineDone answers a change or a deletion: done, the agreement's
// page with the notice; refused, the line's page again with why.
func (s *Server) scheduleLineDone(w http.ResponseWriter, r *http.Request, p *person, lp linePost, t scheduleLineTyped, op, done string,
	res any, err error) {
	if _, ok := res.(*gen.UpdateScheduleLineOKHeaders); ok {
		http.Redirect(w, r, contractPath(lp.id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showScheduleLine(w, r, p, lp.m, lp.id, lp.line, int(prob.Status), t, explainIn(i18n.ContractProblems, i18n.ScheduleLineRefused, prob, lp.m))
	}
}
