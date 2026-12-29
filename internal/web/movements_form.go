package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that posts a goods movement without a purchase order
// (createMaterialDocument, batch 120): one movement type, chosen first,
// and its lines. A person types each line's material by its number and
// its plant and storage location by their codes, and the header's cost
// center and where a transfer is received likewise; the workspace turns
// each into its id before the write (movements_lookup.go). The units go
// to the API as typed, a line without one in its material's base unit,
// and the API refuses one it cannot convert exactly. The reason, where
// typed, is every item's. The form adds nothing up: what a movement is
// worth is the API's, shown on the document it posts. A refusal keeps
// what was typed.

// blankMovementLines is how many empty lines a new movement starts with.
const blankMovementLines = 3

// movementHeaderFields are the header's fields the form reads.
var movementHeaderFields = []string{ui.FieldCompany, ui.FieldMovementCenter, ui.FieldMovementToPlant, ui.FieldMovementToLocation,
	ui.FieldMovementReason, ui.FieldMovementText}

// movementLineFields are each line's fields, in the form's order.
var movementLineFields = []string{ui.FieldMovementMaterial, ui.FieldMovementPlant, ui.FieldMovementLocation, ui.FieldMovementQuantity,
	ui.FieldMovementUnit}

// movementLine is one line as typed: its number in the form, its fields
// by name, what is wrong with each, and, checked and looked up, the item
// that is sent.
type movementLine struct {
	no    int
	v     map[string]string
	errs  map[string]i18n.Key
	focus bool
	item  gen.MaterialDocumentItemInput
}

// fail records what is wrong with the line's field.
func (l *movementLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// blank reports whether the line holds nothing: it is left out.
func (l movementLine) blank() bool {
	for _, v := range l.v {
		if v != "" {
			return false
		}
	}
	return true
}

// movementTyped is what the person typed in the form: its movement type,
// its header's fields by name, what its button asks, its lines, and what
// is wrong with them.
type movementTyped struct {
	kind     string
	op       string
	v        map[string]string
	errs     map[string]i18n.Key
	lines    []movementLine
	linesErr i18n.Key
}

// fail records what is wrong with a header's field.
func (t *movementTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// wrong reports whether anything typed is wrong.
func (t movementTyped) wrong() bool {
	if len(t.errs) > 0 || t.linesErr != "" {
		return true
	}
	return slices.ContainsFunc(t.lines, func(l movementLine) bool { return len(l.errs) > 0 })
}

// pad gives the form at least n lines.
func (t *movementTyped) pad(n int) {
	for len(t.lines) < n {
		t.lines = append(t.lines, movementLine{no: len(t.lines) + 1, v: map[string]string{}})
	}
}

// readMovementForm reads the posted form: its type, its header, what it
// asks, and its lines in their order, those ticked to be left out
// dropped and the rest numbered again, at most ui.MaxFormLines.
func readMovementForm(r *http.Request) movementTyped {
	f := r.PostForm
	t := movementTyped{kind: f.Get(ui.MovementType), op: f.Get(ui.FieldOp), v: map[string]string{}}
	for _, name := range movementHeaderFields {
		t.v[name] = strings.TrimSpace(f.Get(name))
	}
	left := map[string]bool{}
	for _, v := range f[ui.FieldLineRemove] {
		left[v] = true
	}
	for i := range min(len(f[ui.FieldMovementMaterial]), ui.MaxFormLines) {
		if left[strconv.Itoa(i+1)] {
			continue
		}
		l := movementLine{no: len(t.lines) + 1, v: map[string]string{}}
		for _, name := range movementLineFields {
			l.v[name] = strings.TrimSpace(nth(f[name], i))
		}
		t.lines = append(t.lines, l)
	}
	return t
}

// check checks the shapes of what was typed before anything is looked
// up or sent: what the type asks of the header, a reason's code and the
// text's length; each line's material, plant, storage location and
// quantity, the quantity a decimal in the person's locale and the unit a
// unit's code. Codes are taken in capitals, as the API keeps them. A
// form without a line says so.
func (t *movementTyped) check(loc i18n.Locale) {
	for _, name := range []string{ui.FieldMovementCenter, ui.FieldMovementReason} {
		t.v[name] = strings.ToUpper(t.v[name])
	}
	asks := ui.MovementAsks(t.kind)
	for _, need := range []struct {
		asked bool
		field string
		why   i18n.Key
	}{{asks.Center, ui.FieldMovementCenter, i18n.MovementCenterNeeded}, {asks.ToPlant, ui.FieldMovementToPlant, i18n.MovementToPlantNeeded},
		{asks.ToLocation, ui.FieldMovementToLocation, i18n.MovementToLocationNeeded}} {
		if need.asked && t.v[need.field] == "" {
			t.fail(need.field, need.why)
		}
	}
	if reason := t.v[ui.FieldMovementReason]; reason != "" && !movementReason.MatchString(reason) {
		t.fail(ui.FieldMovementReason, i18n.MovementReasonInvalid)
	}
	if why := textError(t.v[ui.FieldMovementText], maxHeaderText); why != "" {
		t.fail(ui.FieldMovementText, why)
	}
	t.lines = slices.DeleteFunc(t.lines, movementLine.blank)
	for i := range t.lines {
		t.lines[i].no = i + 1
		t.lines[i].check(loc)
	}
	if len(t.lines) == 0 {
		t.linesErr = i18n.MovementLinesNeeded
	}
}

// check checks the line's shapes and begins the item that is sent.
func (l *movementLine) check(loc i18n.Locale) {
	l.v[ui.FieldMovementUnit] = strings.ToUpper(l.v[ui.FieldMovementUnit])
	for _, need := range []struct {
		field string
		why   i18n.Key
	}{{ui.FieldMovementMaterial, i18n.MovementMaterialNeeded}, {ui.FieldMovementPlant, i18n.MovementPlantNeeded},
		{ui.FieldMovementLocation, i18n.MovementLocationNeeded}, {ui.FieldMovementQuantity, i18n.MovementQuantityNeeded}} {
		if l.v[need.field] == "" {
			l.fail(need.field, need.why)
		}
	}
	value, ok := loc.Quantity(l.v[ui.FieldMovementQuantity])
	if !ok && l.v[ui.FieldMovementQuantity] != "" {
		l.fail(ui.FieldMovementQuantity, i18n.EntryQuantityInvalid)
	}
	if unit := l.v[ui.FieldMovementUnit]; unit != "" && !unitCode.MatchString(unit) {
		l.fail(ui.FieldMovementUnit, i18n.EntryUnitInvalid)
	}
	l.item.Quantity = gen.Quantity{Value: value, Unit: l.v[ui.FieldMovementUnit]}
}

// movementFormNew is the form: the movement types to choose from while
// the address names none the form posts, else the form of the type with
// its empty lines. A person who may not post movements is told so, and
// nothing more is read.
func (s *Server) movementFormNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := movementTyped{kind: r.URL.Query().Get(ui.MovementType), v: map[string]string{}}
	t.pad(blankMovementLines)
	s.movementFormPage(w, r, p, m, http.StatusOK, t, movementRead{}, nil)
}

// movementFormPost sends the movement (createMaterialDocument), or, when
// a line was asked for, renders the form again with it. What is wrong
// with what was typed is said on its field before anything is sent;
// posted, the person goes to the document; refused, the form says why
// with what was typed.
func (s *Server) movementFormPost(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewMovementPath, i18n.MovementNav)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := readMovementForm(r)
	if t.op == ui.OpAdd && len(t.lines) < ui.MaxFormLines {
		t.lines = append(t.lines, movementLine{no: len(t.lines) + 1, v: map[string]string{}, focus: true})
	}
	if t.op == ui.OpAdd || !m.may(permMovementPost) || !slices.Contains(ui.MovementPostable, t.kind) {
		s.movementFormPage(w, r, p, m, http.StatusOK, t, movementRead{}, nil)
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.check(loc)
	read := s.movementResolve(ctx, m, &t)
	if t.wrong() {
		t.pad(1)
		s.movementFormPage(w, r, p, m, http.StatusUnprocessableEntity, t, read, nil)
		return
	}
	body := &gen.MaterialDocumentCreate{MovementType: t.kind}
	if text := t.v[ui.FieldMovementText]; text != "" {
		body.HeaderText = gen.NewOptString(text)
	}
	for _, l := range t.lines {
		body.Items = append(body.Items, l.item)
	}
	res, err := s.API.CreateMaterialDocument(ctx, body, gen.CreateMaterialDocumentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MaterialDocumentHeaders); ok {
		http.Redirect(w, r, movementPath(got.Response.ID)+"?done=posted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMaterialDocument", res, err); show {
		s.movementFormPage(w, r, p, m, int(prob.Status), t, read, explainIn(i18n.MovementProblems, i18n.MovementPostRefusedTitle, prob, m))
	}
}

// movementRead is what a send read that its page shows again: whether
// the form picks, with its companies, or the org units of a form that
// is typed. Nothing of it is read twice for one answer.
type movementRead struct {
	picking *movementPicking
	orgs    *movementOrgs
}

// movementResolve looks up what the form names, once its shapes are
// right: in its pick lists for a form that picks (movements_picked.go),
// else among the org units, the materials and the cost centers the
// person may read (movements_lookup.go).
func (s *Server) movementResolve(ctx context.Context, m me, t *movementTyped) movementRead {
	pk := s.movementPicking(ctx, m)
	if pk.on {
		if !t.wrong() {
			s.resolveMovementPicked(ctx, m, t)
		}
		return movementRead{picking: &pk}
	}
	orgs := s.movementOrgUnits(ctx, m)
	if !t.wrong() {
		s.resolveMovement(ctx, t, orgs)
	}
	return movementRead{picking: &pk, orgs: &orgs}
}

// movementFormLists fills the form's lists: for a form that picks, its
// companies and the pick lists of the company it shows; else the
// suggestions (the org units read once with the send's, or now). What
// the send read is not read again.
func (s *Server) movementFormLists(r *http.Request, m me, t *movementTyped, read movementRead, f *ui.MovementForm) {
	ctx := r.Context()
	if read.picking == nil {
		pk := s.movementPicking(ctx, m)
		read.picking = &pk
	}
	if read.picking.on {
		f.Companies = companyOptions(read.picking.companies, t.v[ui.FieldCompany])
		movementCompany(r, t, f.Companies)
		f.Picks = s.movementPicks(ctx, m, *read.picking, uuidOr(t.v[ui.FieldCompany]))
		return
	}
	if read.orgs == nil {
		orgs := s.movementOrgUnits(ctx, m)
		read.orgs = &orgs
	}
	f.Picks = s.movementPicks(ctx, m, *read.picking, uuid.Nil)
	f.Lists = s.movementLists(ctx, m, t.kind, *read.orgs)
}

// movementFormPage renders the form with status: for a person who may
// not post movements, the page saying so (403, nothing read); for a type
// the form does not post, the types to choose from (400 when the address
// named one); else the form with what was typed, the suggestions (the
// org units read once with the send's, orgs, or now) and the API's
// refusal.
func (s *Server) movementFormPage(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t movementTyped, read movementRead,
	refused *ui.Refusal) {
	f := ui.MovementForm{Type: t.kind, CSRF: p.CSRF, Key: uuid.NewString(), Values: t.v, Errors: t.errs, LinesError: t.linesErr, Refusal: refused}
	switch {
	case !m.may(permMovementPost):
		f.Barred, status = true, http.StatusForbidden
	case !slices.Contains(ui.MovementPostable, t.kind):
		f.Unknown, f.Type = t.kind != "", ""
		if f.Unknown {
			status = http.StatusBadRequest
		}
		for _, kind := range ui.MovementPostable {
			f.Choices = append(f.Choices, ui.MovementChoice{Type: kind, Label: movementLabel(kind, ""), Path: ui.NewMovementFor(kind)})
		}
	default:
		f.Kind = movementLabel(t.kind, "")
		for _, l := range t.lines {
			f.Lines = append(f.Lines, ui.MovementFormLine{No: l.no, Values: l.v, Errors: l.errs, Focus: l.focus})
		}
		s.movementFormLists(r, m, &t, read, &f)
	}
	s.render(w, r, status, ui.MovementFormPage(s.page(i18n.MovementNew, ui.MovementsPath, p, m), f))
}
