package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Recurring entries (ADR-0056, batch 117): the entry templates by status
// and a template's page with its schedule and lines, where a person parks
// an entry from it (parkFromEntryTemplate), which then is an ordinary
// parked entry on its own page, and its owner retires it
// (retireEntryTemplate). Each is a real form with the template's ETag as
// If-Match and the form's own idempotency key. Ownership is the API's:
// the page offers the retirement to the owner, and to every person while
// no person owns an agent's or a service's template (advisory, ADR-0052
// §7). A template is saved and changed through the API; the workspace
// has no form for it yet.

// The template statuses and schedule frequencies the catalog names, the
// list's tabs (every status first) and the notice of what was just done.
var (
	templateStatuses    = map[string]i18n.Key{"active": i18n.ClearingTemplateActive, "retired": i18n.ClearingTemplateRetired}
	templateTabs        = []string{"", "active", "retired"}
	templateFrequencies = map[string]i18n.Key{"monthly": i18n.ClearingFrequencyMonthly, "quarterly": i18n.ClearingFrequencyQuarterly,
		"yearly": i18n.ClearingFrequencyYearly}
	templateDone = map[string]i18n.Key{"retired": i18n.ClearingDoneRetired, "changed": i18n.TemplateDoneChanged, "saved": i18n.TemplateDoneSaved}
)

// templatePath is a template's page.
func templatePath(id uuid.UUID) string { return ui.TemplatesPath + "/" + id.String() }

// templateList is the entry templates' list: a company's or every
// company's, in a status or in every one, the newest first.
func (s *Server) templateList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.TemplateList{Status: q.Get(ui.FieldStatus), Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	for _, st := range templateTabs {
		k := templateStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.TemplatesFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	params := gen.ListEntryTemplatesParams{PageSize: gen.NewOptInt32(clearingPageSize), OrderBy: gen.NewOptString("created_at desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListEntryTemplates(ctx, params)
		page, ok := readList[gen.EntryTemplatePage](s, w, r, p, m, "listEntryTemplates", res, err, i18n.ClearingTemplatesRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			l.Rows = s.templateRows(r, p, page.Items, companies)
			l.More = nextList(ui.TemplatesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Templates(s.page(i18n.ClearingTemplatesTitle, ui.TemplatesPath, p, m), l))
}

// templateRows are a page of templates, each with its company, its
// schedule's frequency and next date and its owner by name.
func (s *Server) templateRows(r *http.Request, p *person, items []gen.EntryTemplate, companies map[uuid.UUID]string) []ui.TemplateRow {
	var ids []uuid.UUID
	for _, t := range items {
		if owner, ok := t.OwnerID.Get(); ok {
			ids = append(ids, owner)
		}
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.TemplateRow, 0, len(items))
	for _, t := range items {
		row := ui.TemplateRow{Path: templatePath(t.ID), Name: t.Name, Company: companies[t.LegalEntityID], DocType: t.DocumentType, Currency: t.Currency,
			Status: labelOf(templateStatuses, t.Status)}
		if sc, ok := t.Schedule.Get(); ok {
			frequency := labelOf(templateFrequencies, sc.Frequency)
			row.Frequency = &frequency
		}
		if due, ok := t.NextDueOn.Get(); ok {
			row.NextDue = &due
		}
		if owner, ok := t.OwnerID.Get(); ok {
			name := names[owner]
			row.Owner = &name
		}
		out = append(out, row)
	}
	return out
}

// templateDoc is a template's page.
func (s *Server) templateDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showTemplate(w, r, p, m, id, http.StatusOK, templateTyped{}, nil)
}

// templateTyped is what the person sent in the form that parks an entry
// and that the API refused or that was not valid.
type templateTyped struct {
	posting, docDate, reference    string
	postingErr, docDateErr, refErr i18n.Key
	change                         *templateChange // the template's change sent
}

// showTemplate reads the template and renders its page with status: the
// forms fresh (the template's current ETag, new idempotency keys) holding
// what the person typed, and the API's refusal of what they asked.
func (s *Server) showTemplate(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t templateTyped, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetEntryTemplate(ctx, gen.GetEntryTemplateParams{ID: id})
	got, ok := res.(*gen.GetEntryTemplateOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getEntryTemplate", res, err, ui.TemplatesPath, i18n.ClearingTemplateTitle, i18n.ClearingTemplateRefusedTitle,
			i18n.ClearingTemplateBack)
		return
	}
	et, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	ids := []uuid.UUID{et.CreatedBy}
	owner, owned := et.OwnerID.Get()
	if owned {
		ids = append(ids, owner)
	}
	names := s.names(ctx, p, ids)
	tp := ui.TemplatePage{Name: et.Name, Status: labelOf(templateStatuses, et.Status), Retired: et.Status == "retired",
		Company: s.companies(ctx, m)[et.LegalEntityID], DocType: et.DocumentType, Currency: et.Currency, Reference: et.Reference.Or(""),
		Header: et.HeaderText.Or(""), SavedBy: names[et.CreatedBy], SavedAt: et.CreatedAt, Schedule: scheduleOf(et),
		Lines: parkedLines(et.Lines, s.accounts(ctx, m, et.LegalEntityID), s.linePartners(ctx, m, et.Lines)),
		Done:  templateDone[r.URL.Query().Get("done")], Refusal: refused}
	if owned {
		name := names[owner]
		tp.Owner = &name
	}
	if u, ok := et.LastRefusal.Get(); ok {
		tp.Unparked = &ui.TemplateRefusal{Date: u.OccurrenceDate, Code: u.Code, Detail: u.Detail}
	}
	if et.Status == "active" && m.may(permParkEntries) {
		tp.Park = &ui.TemplateParkForm{Action: templatePath(id) + "/" + ui.TemplatePark, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Posting: t.posting, DocDate: t.docDate, Reference: t.reference, PostingError: t.postingErr, DocDateError: t.docDateErr, RefError: t.refErr}
		if owned && owner != m.ID {
			tp.Why = i18n.ClearingRetireOthers
		} else {
			tp.Retire = &ui.TemplateRetireForm{Action: templatePath(id) + "/" + ui.TemplateRetire, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
			tp.Change = templateChangeOf(et, id, p, tag, t.change)
		}
	}
	s.render(w, r, status, ui.Template(s.page(i18n.ClearingTemplateTitle, ui.TemplatesPath, p, m), tp))
}

// scheduleOf is a template's schedule as its page shows it, nil without
// one.
func scheduleOf(et gen.EntryTemplate) *ui.TemplateSchedule {
	sc, ok := et.Schedule.Get()
	if !ok {
		return nil
	}
	out := &ui.TemplateSchedule{Frequency: labelOf(templateFrequencies, sc.Frequency), Day: sc.DayOfMonth, Starts: sc.StartsOn, Occurrences: sc.Occurrences.Or(0)}
	if d, ok := sc.EndsOn.Get(); ok {
		out.Ends = &d
	}
	if d, ok := et.NextDueOn.Get(); ok {
		out.NextDue = &d
	}
	if d, ok := et.LastOccurrenceOn.Get(); ok {
		out.Last = &d
	}
	return out
}

// linePartners are the partners a template's lines name, by number and
// name, by id (partnersByID): a template's read expands nothing.
func (s *Server) linePartners(ctx context.Context, m me, lines []gen.ParkedJournalLine) map[uuid.UUID]string {
	ids := make([]gen.OptUUID, len(lines))
	for i, l := range lines {
		ids[i] = l.PartnerID
	}
	out := map[uuid.UUID]string{}
	for id, b := range s.partnersByID(ctx, m, "a template's partners", ids) {
		out[id] = b.Number + " " + b.Name
	}
	return out
}

// templatePark parks an entry from the template at the version the page
// was read at: done, the person goes to the parked entry's page, where it
// is posted, changed or cancelled as any parked entry; refused (a retired
// template, an account blocked since, a version passed), the template's
// page says why and keeps what was typed.
func (s *Server) templatePark(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, templatePath(id), i18n.ClearingTemplateBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := templateTyped{posting: strings.TrimSpace(f.Get(ui.FieldPostingDate)), docDate: strings.TrimSpace(f.Get(ui.FieldDocDate)),
		reference: strings.TrimSpace(f.Get(ui.FieldReference))}
	body := gen.EntryTemplateUse{}
	body.PostingDate, t.postingErr = requiredDate(t.posting)
	if body.DocumentDate, t.docDateErr = dateParam(t.docDate); t.docDateErr != "" {
		t.docDateErr = i18n.ActionDateInvalid
	}
	if t.refErr = textError(t.reference, maxReference); t.reference != "" {
		body.Reference = gen.NewOptString(t.reference)
	}
	if t.postingErr != "" || t.docDateErr != "" || t.refErr != "" {
		s.showTemplate(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.ParkFromEntryTemplate(r.Context(), &body, gen.ParkFromEntryTemplateParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.ParkedJournalEntryHeaders); ok {
		http.Redirect(w, r, parkedPath(got.Response.ID)+"?done=parked", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "parkFromEntryTemplate", res, err); show {
		s.showTemplate(w, r, p, m, id, int(prob.Status), t, explainIn(clearingProblems, i18n.ClearingParkRefusedTitle, prob, m))
	}
}

// templateRetire retires the template for good at the version the page
// was read at: done, its page says so; refused (not its owner, retired
// already, a version passed), the page says why.
func (s *Server) templateRetire(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, templatePath(id), i18n.ClearingTemplateBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RetireEntryTemplate(r.Context(), gen.RetireEntryTemplateParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateEntryTemplateOKHeaders); ok { // the operation answers the template, as a change does
		http.Redirect(w, r, templatePath(id)+"?done=retired", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "retireEntryTemplate", res, err); show {
		s.showTemplate(w, r, p, m, id, int(prob.Status), templateTyped{}, explainIn(clearingProblems, i18n.ClearingRetireRefusedTitle, prob, m))
	}
}
