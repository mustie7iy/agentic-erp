package web

import (
	"cmp"
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A control's form: a new control (createControl), its code, objective,
// process, owner, frequency, nature and framework references, created
// active; and an existing control's (updateControl, a merge patch at the
// control's ETag of the fields that differ from it as read, the
// references replaced as a whole, none clearing them). The shapes are the
// contract's, checked before the API is called so what was typed stays on
// the page; the API decides the rest (a code taken, an owner who is not an
// active person, a change that changes nothing) and its refusal is said
// in its words. Each form keeps its idempotency key until the API
// answers, and takes a new one after its refusal (keptOrNew). A person
// who may not write the library is told so with 403, nothing read.

// grcControlCodeForm is a control's code as the contract has it.
var grcControlCodeForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

// The contract's limits on a control's framework references: how many,
// and how long each.
const (
	grcControlMaxRefs = 50
	grcControlMaxRef  = 200
)

// grcControlMaxPeople is how many people a control's form offers: one
// page, the API's largest.
const grcControlMaxPeople = 500

// grcControlTexts are a control's fields an edit sends, with the API's
// name of each; grcControlNewFields a new control's, its code first.
var (
	grcControlTexts = []supplierField{
		{name: ui.FieldGrcControlObjective, api: "objective", required: true, max: 1000},
		{name: ui.FieldGrcControlProcess, api: "process", required: true, max: 100},
		{name: ui.FieldGrcControlOwner, api: "owner_id", required: true, max: 36, shape: uuidText},
		{name: ui.FieldGrcControlFrequency, api: "frequency", required: true, max: 20},
		{name: ui.FieldGrcControlNature, api: "nature", required: true, max: 20},
		{name: ui.FieldGrcControlRefs, api: "framework_references", max: grcControlMaxRefs * (grcControlMaxRef + 2)},
	}
	grcControlNewFields = append([]supplierField{{name: ui.FieldGrcControlCode, api: "code", required: true, max: 40, shape: grcControlCodeForm}},
		grcControlTexts...)
)

// grcControlRefs are the references typed, one a line, empty lines left
// out.
func grcControlRefs(v string) []string {
	out := []string{}
	for line := range strings.Lines(v) {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// grcControlChecked is the draft of a control's form checked: its
// fields' shapes, and its references, at most the contract's count each
// of its length.
func grcControlChecked(d supplierDraft) supplierDraft {
	d.check()
	refs := grcControlRefs(d.values[ui.FieldGrcControlRefs])
	long := slices.ContainsFunc(refs, func(r string) bool { return utf8.RuneCountInString(r) > grcControlMaxRef })
	if len(refs) > grcControlMaxRefs || long {
		d.errs[ui.FieldGrcControlRefs] = i18n.GrcControlRefsInvalid
	}
	return d
}

// grcControlRefused marks the fields the API's refusal names, a
// reference by its place in the list at the references' field.
func grcControlRefused(d *supplierDraft, prob gen.Problem) {
	d.refused(prob)
	for _, fe := range prob.Errors {
		if strings.HasPrefix(fe.Field, "framework_references") {
			d.errs[ui.FieldGrcControlRefs] = i18n.SupplierFieldRefused
		}
	}
}

// grcControlNew is a new control's form, the person as its owner.
func (s *Server) grcControlNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.grcControlMayWrite(w, r, p, false)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldGrcControlOwner: m.ID.String()}}
	s.showGrcControlForm(w, r, p, m, http.StatusOK, ui.GrcControlForm{Key: uuid.NewString()}, d, ui.Option{})
}

// grcControlMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person without the permission,
// the form's page barred draws, saying so with 403, nothing else read.
func (s *Server) grcControlMay(w http.ResponseWriter, r *http.Request, p *person, permission string, barred func(ui.Shell) templ.Component) (me,
	bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permission) {
		s.render(w, r, http.StatusForbidden, barred(s.page(i18n.GrcControlBarredTitle, ui.GrcControlsPath, p, m)))
		return m, false
	}
	return m, ok
}

// grcControlMayWrite is grcControlMay for a control's form, a new one's
// or (edit) an existing one's.
func (s *Server) grcControlMayWrite(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	return s.grcControlMay(w, r, p, permGrcControlWrite, func(sh ui.Shell) templ.Component {
		return ui.GrcControlFormPage(sh, ui.GrcControlForm{Barred: true, Edit: edit})
	})
}

// showGrcControlForm renders a control's form with status, holding what
// was typed and what is wrong with it, with the people it may be given
// to; owner is the control's owner as read, kept among them.
func (s *Server) showGrcControlForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.GrcControlForm, d supplierDraft,
	owner ui.Option) {
	f.CSRF, f.Values, f.Errors, f.Refusal = p.CSRF, d.values, d.errs, d.refusal
	f.Owners = s.activePeople(r.Context(), p, m, d.values[ui.FieldGrcControlOwner], owner)
	title := i18n.GrcControlNewTitle
	if f.Edit {
		title = i18n.GrcControlEditTitle
	}
	s.render(w, r, status, ui.GrcControlFormPage(s.page(title, ui.GrcControlsPath, p, m), f))
}

// activePeople are the people a control (or a close's task, which
// closing_assign.go assigns) may be given to: the
// tenant's active people by name (one page, the API's largest), the
// person themselves and the control's owner as read (owner, zero for a
// new control) always among them however many people the tenant has, the
// chosen one (by its id) selected; one without a name is offered by its
// id, as the person themselves is, never as an option with no label. When the people could not be read
// (logged; listPrincipals needs identity.access.read) they are the person
// and the owner alone, so the form can still be sent; the API checks
// whoever is chosen.
func (s *Server) activePeople(ctx context.Context, p *person, m me, chosen string, owner ui.Option) []ui.Option {
	res, err := s.API.ListPrincipals(ctx, gen.ListPrincipalsParams{Kind: gen.NewOptString("human"), Status: gen.NewOptString("active"),
		PageSize: gen.NewOptInt32(grcControlMaxPeople)})
	people := map[string]string{}
	if page, ok := res.(*gen.PrincipalPage); ok {
		for _, pr := range page.Items {
			people[pr.ID.String()] = pr.DisplayName
		}
	} else {
		s.Log.WarnContext(ctx, "web: the people could not be read", unanswered("listPrincipals", res, err)...)
	}
	if _, listed := people[m.ID.String()]; !listed {
		people[m.ID.String()] = cmp.Or(s.names(ctx, p, []uuid.UUID{m.ID})[m.ID].Text, m.ID.String())
	}
	if _, listed := people[owner.Value]; !listed && owner.Value != "" {
		people[owner.Value] = owner.Text
	}
	out := make([]ui.Option, 0, len(people))
	for id, name := range people {
		out = append(out, ui.Option{Value: id, Text: cmp.Or(name, id), Selected: id == chosen})
	}
	sortOptions(out)
	return out
}

// grcControlOwnerOf is the control's owner as read, by id and name.
func grcControlOwnerOf(c gen.Control) ui.Option {
	return ui.Option{Value: c.OwnerID.String(), Text: c.OwnerName}
}

// grcControlCreate records the control (createControl): done, the person
// goes to its page; not valid or refused, the form says why and keeps
// what was typed.
func (s *Server) grcControlCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewGrcControlPath, i18n.GrcControlBackList)
	if !ok {
		return
	}
	m, ok := s.grcControlMayWrite(w, r, p, false)
	if !ok {
		return
	}
	d := grcControlChecked(readPartnerDraft(r.PostForm, grcControlNewFields))
	if !d.valid() {
		s.showGrcControlForm(w, r, p, m, http.StatusUnprocessableEntity, ui.GrcControlForm{Key: key}, d, ui.Option{})
		return
	}
	v := d.values
	res, err := s.API.CreateControl(r.Context(), &gen.ControlCreate{Code: v[ui.FieldGrcControlCode], Objective: v[ui.FieldGrcControlObjective],
		Process: v[ui.FieldGrcControlProcess], OwnerID: uuid.MustParse(v[ui.FieldGrcControlOwner]), Frequency: v[ui.FieldGrcControlFrequency],
		Nature: v[ui.FieldGrcControlNature], FrameworkReferences: grcControlRefs(v[ui.FieldGrcControlRefs])},
		gen.CreateControlParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ControlHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(got.Response.ID.String())+"?"+ui.FieldGrcControlDone+"=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createControl", res, err); show {
		grcControlRefused(&d, prob)
		d.refusal = explainIn(i18n.GrcControlProblems, i18n.GrcControlNewRefused, prob, m)
		s.showGrcControlForm(w, r, p, m, int(prob.Status), ui.GrcControlForm{Key: keptOrNew("")}, d, ui.Option{})
	}
}

// grcControlValues are the control's fields as its form shows them.
func grcControlValues(c gen.Control) map[string]string {
	return map[string]string{ui.FieldGrcControlObjective: c.Objective, ui.FieldGrcControlProcess: c.Process,
		ui.FieldGrcControlOwner: c.OwnerID.String(), ui.FieldGrcControlFrequency: c.Frequency, ui.FieldGrcControlNature: c.Nature,
		ui.FieldGrcControlRefs: strings.Join(c.FrameworkReferences, "\n")}
}

// grcControlEdit is the form of an active control, filled with its
// fields as the control has them.
func (s *Server) grcControlEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	m, ok := s.grcControlMayWrite(w, r, p, true)
	if !ok {
		return
	}
	c, tag, ok := s.readGrcControl(w, r, p, m, id)
	if !ok {
		return
	}
	f := ui.GrcControlForm{Edit: true, ID: id.String(), Code: c.Code, ETag: tag, Key: uuid.NewString()}
	s.showGrcControlForm(w, r, p, m, http.StatusOK, f, supplierDraft{values: grcControlValues(c)}, grcControlOwnerOf(c))
}

// grcControlPatch is the merge patch of the fields typed that differ
// from the control as read.
func grcControlPatch(c gen.Control, v map[string]string) gen.ControlUpdate {
	var body gen.ControlUpdate
	if v[ui.FieldGrcControlObjective] != c.Objective {
		body.Objective = gen.NewOptString(v[ui.FieldGrcControlObjective])
	}
	if v[ui.FieldGrcControlProcess] != c.Process {
		body.Process = gen.NewOptString(v[ui.FieldGrcControlProcess])
	}
	if owner := uuid.MustParse(v[ui.FieldGrcControlOwner]); owner != c.OwnerID {
		body.OwnerID = gen.NewOptUUID(owner)
	}
	if v[ui.FieldGrcControlFrequency] != c.Frequency {
		body.Frequency = gen.NewOptString(v[ui.FieldGrcControlFrequency])
	}
	if v[ui.FieldGrcControlNature] != c.Nature {
		body.Nature = gen.NewOptString(v[ui.FieldGrcControlNature])
	}
	if refs := grcControlRefs(v[ui.FieldGrcControlRefs]); !slices.Equal(refs, c.FrameworkReferences) {
		body.FrameworkReferences = refs
	}
	return body
}

// grcControlUpdate changes the control at the ETag the form was drawn
// with, sending what differs from it: done, the person goes to its page;
// not valid or refused, the form says why, drawn again at the control's
// ETag as read now.
func (s *Server) grcControlUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.GrcControlEditPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, ok := s.grcControlMayWrite(w, r, p, true)
	if !ok {
		return
	}
	c, tag, ok := s.readGrcControl(w, r, p, m, id)
	if !ok {
		return
	}
	f, owner := ui.GrcControlForm{Edit: true, ID: id.String(), Code: c.Code, ETag: tag, Key: key}, grcControlOwnerOf(c)
	d := grcControlChecked(readPartnerDraft(r.PostForm, grcControlTexts))
	if !d.valid() {
		s.showGrcControlForm(w, r, p, m, http.StatusUnprocessableEntity, f, d, owner)
		return
	}
	body := grcControlPatch(c, d.values)
	res, err := s.API.UpdateControl(r.Context(), &body, gen.UpdateControlParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateControlOKHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(id.String())+"?"+ui.FieldGrcControlDone+"=edited", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateControl", res, err); show {
		grcControlRefused(&d, prob)
		d.refusal = explainIn(i18n.GrcControlProblems, i18n.GrcControlEditRefused, prob, m)
		f.Key = keptOrNew("")
		s.showGrcControlForm(w, r, p, m, int(prob.Status), f, d, owner)
	}
}
