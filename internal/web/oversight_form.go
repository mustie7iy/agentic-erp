package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The lane's two forms. An audit evidence export's request
// (createAuditEvidenceExport): the companies and the period; requested,
// the person goes to the export's page, which shows it queued until the
// exporter has written it. A check of the audit chain (verifyAuditChain):
// the range of sequence numbers, both ends optional (the API checks from
// the last anchor to the head then); started, the person goes to the job
// that checks it, whose page shows the verdict. What is wrong is said at
// its field before the API is asked and the form keeps its key; the API's
// refusal is said beside the fields it names, with a fresh key.

// oversightAPIFields are the API's names of an export's fields with the
// form's field each is typed in.
var oversightAPIFields = map[string]string{"legal_entity_ids": ui.FieldOversightCompanies, "from": ui.FieldFrom, "to": ui.FieldTo,
	"from_seq": ui.FieldOversightFromSeq, "to_seq": ui.FieldOversightToSeq}

// oversightRefusedFields are the API's refusal said beside the fields it
// names.
func oversightRefusedFields(prob gen.Problem) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	why := ui.FormSaid{Key: i18n.OversightProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		name, _, _ := strings.Cut(fe.Field, "[")
		if field, ok := oversightAPIFields[name]; ok {
			errs[field] = why
		}
	}
	return errs
}

// oversightMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person without permission, the form's
// page that says so with 403 and no form.
func (s *Server) oversightMay(w http.ResponseWriter, r *http.Request, p *person, permission string) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if !ok || m.may(permission) {
		return m, ok
	}
	if permission == permOversightVerify {
		s.render(w, r, http.StatusForbidden, ui.OversightVerifyFormPage(s.page(i18n.OversightVerifyTitle, ui.OversightExportsPath, p, m),
			ui.OversightVerifyForm{Barred: true}))
		return m, false
	}
	s.render(w, r, http.StatusForbidden, ui.OversightExportFormPage(s.page(i18n.OversightExportNewTitle, ui.OversightExportsPath, p, m),
		ui.OversightExportForm{Barred: true}))
	return m, false
}

// oversightExportNew is the form of a new export: of the company the
// address names, else the one the page before named, else the first (by
// name), over the company's previous month.
func (s *Server) oversightExportNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.oversightMay(w, r, p, permOversightExport)
	if !ok {
		return
	}
	options := companyOptions(s.companies(r.Context(), m), "")
	company := defaultCompany(r.URL.Query().Get(ui.FieldCompany), recentCompany(r), options)
	values := map[string]string{}
	if day, err := time.Parse(time.DateOnly, s.today(r.Context(), m, company)); err == nil && company != "" {
		first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
		values[ui.FieldFrom], values[ui.FieldTo] = first.AddDate(0, -1, 0).Format(time.DateOnly), first.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	f := ui.OversightExportForm{Companies: oversightChoices(options, []string{company}), Values: values, CSRF: p.CSRF, Key: uuid.NewString()}
	s.render(w, r, http.StatusOK, ui.OversightExportFormPage(s.page(i18n.OversightExportNewTitle, ui.OversightExportsPath, p, m), f))
}

// oversightChoices are the companies the form offers, those chosen
// ticked.
func oversightChoices(options []ui.Option, chosen []string) []ui.OversightChoice {
	out := make([]ui.OversightChoice, 0, len(options))
	for _, o := range options {
		out = append(out, ui.OversightChoice{Value: o.Value, Text: o.Text, Chosen: slices.Contains(chosen, o.Value)})
	}
	return out
}

// oversightExportTyped is what the export's form sent.
type oversightExportTyped struct {
	companies []string
	values    map[string]string
}

// body is the request the form makes, and what is wrong with what was
// typed, by field.
func (t oversightExportTyped) body() (gen.AuditEvidenceExportCreate, map[string]ui.FormSaid) {
	errs := map[string]ui.FormSaid{}
	var body gen.AuditEvidenceExportCreate
	for _, c := range t.companies {
		id, err := uuid.Parse(c)
		if err != nil {
			errs[ui.FieldOversightCompanies] = ui.FormSaid{Key: i18n.OversightCompaniesNeeded}
			break
		}
		body.LegalEntityIds = append(body.LegalEntityIds, id)
	}
	if len(t.companies) == 0 {
		errs[ui.FieldOversightCompanies] = ui.FormSaid{Key: i18n.OversightCompaniesNeeded}
	}
	for field, into := range map[string]*time.Time{ui.FieldFrom: &body.From, ui.FieldTo: &body.To} {
		day, err := time.Parse(time.DateOnly, t.values[field])
		if err != nil {
			errs[field] = ui.FormSaid{Key: i18n.OversightDateNeeded}
		}
		*into = day
	}
	return body, errs
}

// oversightExportCreate requests the export: done, the person goes to its
// page; not valid or refused, the form says why and keeps what was typed.
func (s *Server) oversightExportCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewOversightExportPath, i18n.OversightBack)
	if !ok {
		return
	}
	m, ok := s.oversightMay(w, r, p, permOversightExport)
	if !ok {
		return
	}
	t := oversightExportTyped{companies: r.PostForm[ui.FieldOversightCompanies], values: map[string]string{
		ui.FieldFrom: strings.TrimSpace(r.PostForm.Get(ui.FieldFrom)), ui.FieldTo: strings.TrimSpace(r.PostForm.Get(ui.FieldTo))}}
	f := ui.OversightExportForm{Values: t.values, CSRF: p.CSRF, Key: key}
	body, errs := t.body()
	if len(errs) > 0 {
		f.Errors = errs
		s.showOversightExportForm(w, r, p, m, http.StatusUnprocessableEntity, f, t.companies)
		return
	}
	res, err := s.API.CreateAuditEvidenceExport(r.Context(), &body, gen.CreateAuditEvidenceExportParams{IdempotencyKey: key})
	if got, done := res.(*gen.AuditEvidenceExportHeaders); done {
		http.Redirect(w, r, ui.OversightExportPath(got.Response.ID.String())+"?done=requested", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createAuditEvidenceExport", res, err); show {
		f.Key, f.Errors = "", oversightRefusedFields(prob)
		f.Refusal = explainIn(i18n.OversightProblems, i18n.OversightExportRefusedTitle, prob, m)
		s.showOversightExportForm(w, r, p, m, int(prob.Status), f, t.companies)
	}
}

// showOversightExportForm draws the export's form again with what was
// chosen and typed, its key kept or new (keptOrNew).
func (s *Server) showOversightExportForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.OversightExportForm,
	chosen []string) {
	f.Key = keptOrNew(f.Key)
	f.Companies = oversightChoices(companyOptions(s.companies(r.Context(), m), ""), chosen)
	s.render(w, r, status, ui.OversightExportFormPage(s.page(i18n.OversightExportNewTitle, ui.OversightExportsPath, p, m), f))
}

// oversightVerifyNew is the form that checks the audit chain, both ends
// of its range left for the API's defaults.
func (s *Server) oversightVerifyNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.oversightMay(w, r, p, permOversightVerify)
	if !ok {
		return
	}
	f := ui.OversightVerifyForm{CSRF: p.CSRF, Key: uuid.NewString()}
	s.render(w, r, http.StatusOK, ui.OversightVerifyFormPage(s.page(i18n.OversightVerifyTitle, ui.OversightExportsPath, p, m), f))
}

// oversightSeq is a sequence number typed, nil when none is; ok is false
// when what was typed is not one (a whole number from 1).
func oversightSeq(typed string) (*int64, bool) {
	if typed == "" {
		return nil, true
	}
	n, err := strconv.ParseInt(typed, 10, 64)
	if err != nil || n < 1 {
		return nil, false
	}
	return &n, true
}

// oversightVerify starts the check of the audit chain: started, the
// person goes to the job's page; not valid or refused, the form says why
// and keeps what was typed.
func (s *Server) oversightVerify(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.OversightVerifyPath, i18n.OversightBack)
	if !ok {
		return
	}
	m, ok := s.oversightMay(w, r, p, permOversightVerify)
	if !ok {
		return
	}
	f := ui.OversightVerifyForm{CSRF: p.CSRF, Key: key, Errors: map[string]ui.FormSaid{}, Values: map[string]string{
		ui.FieldOversightFromSeq: strings.TrimSpace(r.PostForm.Get(ui.FieldOversightFromSeq)),
		ui.FieldOversightToSeq:   strings.TrimSpace(r.PostForm.Get(ui.FieldOversightToSeq))}}
	var body gen.AuditVerify
	for field, into := range map[string]*gen.OptInt64{ui.FieldOversightFromSeq: &body.FromSeq, ui.FieldOversightToSeq: &body.ToSeq} {
		seq, valid := oversightSeq(f.Values[field])
		switch {
		case !valid:
			f.Errors[field] = ui.FormSaid{Key: i18n.OversightSeqInvalid}
		case seq != nil:
			*into = gen.NewOptInt64(*seq)
		}
	}
	if len(f.Errors) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.OversightVerifyFormPage(s.page(i18n.OversightVerifyTitle, ui.OversightExportsPath, p, m), f))
		return
	}
	res, err := s.API.VerifyAuditChain(r.Context(), &body, gen.VerifyAuditChainParams{IdempotencyKey: key})
	if got, done := res.(*gen.OperationHeaders); done {
		http.Redirect(w, r, ui.OversightJobPath(got.Response.ID.String())+"?done=verified", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "verifyAuditChain", res, err); show {
		f.Key, f.Errors = uuid.NewString(), oversightRefusedFields(prob)
		f.Refusal = explainIn(i18n.OversightProblems, i18n.OversightVerifyRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.OversightVerifyFormPage(s.page(i18n.OversightVerifyTitle, ui.OversightExportsPath, p, m), f))
	}
}
