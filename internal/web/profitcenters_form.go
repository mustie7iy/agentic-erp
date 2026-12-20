package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The request of a new profit center (createProfitCenter, SAP KE51;
// ADR-0050 §11): the API creates it pending with its center change, and
// a controller's approval makes it active with its first period and its
// companies. The form takes its code, texts and person responsible, its
// segment (optional), its validity, its companies and the reason the
// approver reads; its node in the standard hierarchy is left to the
// hierarchies' pages (the API puts it under the standard hierarchy's
// unassigned leaf). Its shapes are the contract's, checked before the API
// is called so a typed value stays on the page; everything else is the
// API's to refuse. A person who may not request profit centers is told
// so with 403 and nothing is read (GET and POST alike).

// The lengths the API takes a profit center's and a segment's texts in
// (ProfitCenterCreate, CenterTextsUpdate, SegmentCreate).
const (
	profitCtrMaxName        = 100
	profitCtrMaxDescription = 500
)

// profitCtrDraft is what the person sent in one of the lane's forms: its
// fields by name, trimmed (a code in capitals), the companies chosen,
// what is wrong with each field, the API's refusal, and the key the form
// was sent with when the screen's own checks refused it (nothing was sent
// under it, so the form keeps it; "" otherwise: the API keeps a refusal
// under its key, so what is sent again is another request).
type profitCtrDraft struct {
	values    map[string]string
	companies []string
	errs      map[string]ui.FormSaid
	refusal   *ui.Refusal
	key       string
}

// readProfitCtrDraft reads a posted form.
func readProfitCtrDraft(f url.Values) profitCtrDraft {
	d := profitCtrDraft{values: map[string]string{}, companies: f[ui.FieldProfitCtrCompanies]}
	for _, name := range []string{ui.FieldProfitCtrCode, ui.FieldProfitCtrName, ui.FieldProfitCtrDescription, ui.FieldProfitCtrResponsible,
		ui.FieldProfitCtrSegment, ui.FieldProfitCtrFrom, ui.FieldProfitCtrTo, ui.FieldProfitCtrLocked, ui.FieldProfitCtrReason} {
		d.values[name] = strings.TrimSpace(f.Get(name))
	}
	d.values[ui.FieldProfitCtrCode] = strings.ToUpper(d.values[ui.FieldProfitCtrCode])
	return d
}

// fail records what is wrong with a field.
func (d *profitCtrDraft) fail(field string, k i18n.Key) {
	if d.errs == nil {
		d.errs = map[string]ui.FormSaid{}
	}
	d.errs[field] = ui.FormSaid{Key: k}
}

// valid reports whether nothing is wrong with the draft.
func (d profitCtrDraft) valid() bool { return len(d.errs) == 0 }

// text checks a text field: required, and at most max characters.
func (d *profitCtrDraft) text(field string, max int, required bool) {
	switch v := d.values[field]; {
	case v == "" && required:
		d.fail(field, i18n.ProfitCtrFieldNeeded)
	case utf8.RuneCountInString(v) > max:
		d.fail(field, i18n.ProfitCtrTooLong)
	}
}

// code checks the code: required and of the API's shape.
func (d *profitCtrDraft) code() {
	switch v := d.values[ui.FieldProfitCtrCode]; {
	case v == "":
		d.fail(ui.FieldProfitCtrCode, i18n.ProfitCtrFieldNeeded)
	case !centerCode.MatchString(v):
		d.fail(ui.FieldProfitCtrCode, i18n.ProfitCtrCodeInvalid)
	}
}

// day is a date field's day, unset when empty; a date that is none, or
// one a field needs that is empty, is said on it.
func (d *profitCtrDraft) day(field string, required bool) gen.OptDate {
	v := d.values[field]
	if v == "" {
		if required {
			d.fail(field, i18n.ProfitCtrFieldNeeded)
		}
		return gen.OptDate{}
	}
	day, wrong := requiredDate(v)
	if wrong != "" {
		d.fail(field, wrong)
		return gen.OptDate{}
	}
	return gen.NewOptDate(day)
}

// reason checks the request's reason, which the approver reads.
func (d *profitCtrDraft) reason() string {
	v := d.values[ui.FieldProfitCtrReason]
	if wrong := reasonError(v, true); wrong != "" {
		d.fail(ui.FieldProfitCtrReason, wrong)
	}
	return v
}

// segment is the segment chosen, unset for none; one that is no id is
// said on its field.
func (d *profitCtrDraft) segment() gen.OptUUID {
	id, ok := idParam(d.values[ui.FieldProfitCtrSegment])
	if !ok {
		d.fail(ui.FieldProfitCtrSegment, i18n.ProfitCtrSegmentInvalid)
	}
	return id
}

// chosen are the companies chosen, at least one; one that is no id is
// said on the choice.
func (d *profitCtrDraft) chosen() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(d.companies))
	for _, v := range d.companies {
		id, err := uuid.Parse(v)
		if err != nil {
			d.fail(ui.FieldProfitCtrCompanies, i18n.ProfitCtrCompaniesNeeded)
			return nil
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		d.fail(ui.FieldProfitCtrCompanies, i18n.ProfitCtrCompaniesNeeded)
	}
	return out
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name (legal_entity_ids[0] is the
// companies' choice), in the code's words where the lane has them.
func (d *profitCtrDraft) refuse(prob gen.Problem, m me, title i18n.Key) {
	d.refusal = explainIn(i18n.ProfitCtrProblems, title, prob, m)
	why := ui.FormSaid{Key: i18n.ProfitCtrProblems[prob.Code], Code: prob.Code}
	if profitCtrCodeTaken[prob.Code] {
		// The API names no field of a code another holds (409, only a new
		// profit center's or segment's form sends a code): it is the
		// code's.
		if d.errs == nil {
			d.errs = map[string]ui.FormSaid{}
		}
		d.errs[ui.FieldProfitCtrCode] = why
	}
	for _, fe := range prob.Errors {
		field, _, _ := strings.Cut(fe.Field, "[")
		if _, ours := d.values[field]; ours || field == ui.FieldProfitCtrCompanies {
			if d.errs == nil {
				d.errs = map[string]ui.FormSaid{}
			}
			d.errs[field] = why
		}
	}
}

// profitCtrCodeTaken are the refusals of a code another profit center or
// segment holds.
var profitCtrCodeTaken = map[string]bool{"ledger.profit_center_exists": true, "ledger.segment_exists": true}

// profitCtrChoices are the companies to choose from by name, those in
// chosen ticked, leaving out those in skip; sorted by name.
func profitCtrChoices(companies map[uuid.UUID]string, chosen []string, skip []uuid.UUID) []ui.ProfitCtrChoice {
	options := companyOptions(companies, "")
	out := make([]ui.ProfitCtrChoice, 0, len(options))
	for _, o := range options {
		if !slices.Contains(skip, uuid.MustParse(o.Value)) {
			out = append(out, ui.ProfitCtrChoice{Value: o.Value, Text: o.Text, Chosen: slices.Contains(chosen, o.Value)})
		}
	}
	return out
}

// profitCtrMayChange reads the signed-in person; ok is false when the
// answer is written: the API's own, or, for a person who may not change
// profit centers, the page that says so with 403 and no form (barred).
func (s *Server) profitCtrMayChange(w http.ResponseWriter, r *http.Request, p *person, title i18n.Key, barred func(ui.Shell) templ.Component) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permChangeCenters) {
		s.render(w, r, http.StatusForbidden, barred(s.page(title, ui.ProfitCentersPath, p, m)))
		return m, false
	}
	return m, ok
}

// profitCtrNew is the form, empty: its validity from the company's today
// and that company chosen when the person sees one company alone.
func (s *Server) profitCtrNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.profitCtrMayChange(w, r, p, i18n.ProfitCtrNewTitle, profitCtrBarred)
	if !ok {
		return
	}
	ctx := r.Context()
	companies := s.companies(ctx, m)
	d := profitCtrDraft{values: map[string]string{}}
	if len(companies) == 1 {
		for id := range companies {
			d.companies = []string{id.String()}
			d.values[ui.FieldProfitCtrFrom] = s.today(ctx, m, id.String())
		}
	}
	s.showProfitCtrForm(w, r, p, m, http.StatusOK, d, companies)
}

// profitCtrBarred is the new profit center's page for a person who may
// not request one.
func profitCtrBarred(sh ui.Shell) templ.Component {
	return ui.ProfitCtrFormPage(sh, ui.ProfitCtrForm{Barred: true})
}

// showProfitCtrForm renders the form with status, holding what was typed
// and its key (keptOrNew).
func (s *Server) showProfitCtrForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, d profitCtrDraft, companies map[uuid.UUID]string) {
	f := ui.ProfitCtrForm{CSRF: p.CSRF, Key: keptOrNew(d.key), Values: d.values, Errors: d.errs, Refusal: d.refusal,
		Segments:  profitCtrSegmentOptions(s.profitCtrSegmentsOf(r.Context(), m), d.values[ui.FieldProfitCtrSegment]),
		Companies: profitCtrChoices(companies, d.companies, nil)}
	s.render(w, r, status, ui.ProfitCtrFormPage(s.page(i18n.ProfitCtrNewTitle, ui.ProfitCentersPath, p, m), f))
}

// create checks the new profit center's form and answers it as the API
// takes it.
func (d *profitCtrDraft) create() gen.ProfitCenterCreate {
	d.code()
	d.text(ui.FieldProfitCtrName, profitCtrMaxName, true)
	d.text(ui.FieldProfitCtrDescription, profitCtrMaxDescription, false)
	d.text(ui.FieldProfitCtrResponsible, profitCtrMaxName, true)
	v := d.values
	body := gen.ProfitCenterCreate{Code: v[ui.FieldProfitCtrCode], Name: v[ui.FieldProfitCtrName], Description: optText(v[ui.FieldProfitCtrDescription]),
		Responsible: v[ui.FieldProfitCtrResponsible], SegmentID: d.segment(), ValidFrom: d.day(ui.FieldProfitCtrFrom, true).Value,
		ValidTo: d.day(ui.FieldProfitCtrTo, false), LegalEntityIds: d.chosen()}
	body.Reason = d.reason()
	return body
}

// profitCtrCreate requests the new profit center (createProfitCenter):
// done, the person goes to its page, which shows it pending and its
// change waiting for approval; not valid or refused, the form says why
// and keeps what was typed.
func (s *Server) profitCtrCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewProfitCenterPath, i18n.ProfitCtrBack)
	if !ok {
		return
	}
	m, ok := s.profitCtrMayChange(w, r, p, i18n.ProfitCtrNewTitle, profitCtrBarred)
	if !ok {
		return
	}
	ctx := r.Context()
	d := readProfitCtrDraft(r.PostForm)
	body := d.create()
	if !d.valid() {
		d.key = key
		s.showProfitCtrForm(w, r, p, m, http.StatusUnprocessableEntity, d, s.companies(ctx, m))
		return
	}
	res, err := s.API.CreateProfitCenter(ctx, &body, gen.CreateProfitCenterParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ProfitCenterHeaders); ok {
		http.Redirect(w, r, profitCtrDonePath(got.Response.ID, "created"), http.StatusSeeOther) // #nosec G710 -- a fixed path, a UUID and a fixed word
		return
	}
	if prob, show := s.refusal(w, r, p, "createProfitCenter", res, err); show {
		d.refuse(prob, m, i18n.ProfitCtrCreateRefused)
		s.showProfitCtrForm(w, r, p, m, int(prob.Status), d, s.companies(ctx, m))
	}
}

// profitCtrDonePath is a profit center's page with the notice of what was
// just done.
func profitCtrDonePath(id uuid.UUID, done string) string {
	return ui.ProfitCenterPath(id.String()) + "?" + url.Values{"done": {done}}.Encode()
}
