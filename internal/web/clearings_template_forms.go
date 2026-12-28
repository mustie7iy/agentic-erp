package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An entry template saved from the new entry's form and changed on its
// page (ADR-0056; createEntryTemplate, updateEntryTemplate; lane
// scrclose, PO 2026-12-22). The new entry's form saves its header and
// lines, checked as parking checks them, under the name typed; the
// entry's dates are not the template's. A template's page changes its
// name, reference, header text and schedule as a JSON merge patch of
// what differs from the template read (an emptied reference, header text
// or schedule is cleared); its lines are not changed there: a template of
// other lines is saved from the entry form. Only the template's owner,
// or anyone while no person owns it, changes it, as retiring it.

// maxTemplateName is the most characters a template's name holds.
const maxTemplateName = 100

// saveAsTemplate saves the new entry's form as a template
// (createEntryTemplate): saved, the person goes to the template's page;
// what is wrong, or the API's refusal, the form says, keeping what was
// typed.
func (s *Server) saveAsTemplate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewEntryPath, i18n.ParkedBack)
	if !ok {
		return
	}
	t, _ := readEntryForm(r)
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t.templateName = strings.TrimSpace(t.templateName)
	if e := templateNameError(t.templateName); e != "" {
		t.fail(ui.FieldTemplateName, e)
	}
	ctx := r.Context()
	company, ch, known := s.companyOf(ctx, m, &t)
	sent, valid := s.check(ctx, m, &t, company, ch, known && !t.switched())
	if !valid {
		t.pad()
		s.showNewEntry(w, r, p, m, http.StatusUnprocessableEntity, t, fillNone, &ch)
		return
	}
	entry := createOf(company, t, sent)
	res, err := s.API.CreateEntryTemplate(ctx, &gen.EntryTemplateCreate{LegalEntityID: company, LedgerID: entry.LedgerID, LedgerGroup: entry.LedgerGroup,
		Name: t.templateName, DocumentType: entry.DocumentType, Currency: entry.Currency, Reference: entry.Reference, HeaderText: entry.HeaderText,
		Lines: entry.Lines}, gen.CreateEntryTemplateParams{IdempotencyKey: key})
	if et, saved := res.(*gen.EntryTemplateHeaders); saved {
		http.Redirect(w, r, templatePath(et.Response.ID)+"?done=saved", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createEntryTemplate", res, err); show {
		t.refusal = explainIn(clearingProblems, i18n.EntryTemplateRefused, prob, m)
		markRefused(prob, t.lines)
		if prob.Code == "ledger.template_name_taken" {
			t.fail(ui.FieldTemplateName, i18n.EntryTemplateNameTaken)
		}
		s.showNewEntry(w, r, p, m, int(prob.Status), t, fillNone, &ch)
	}
}

// templateNameError is what is wrong with a template's name.
func templateNameError(name string) i18n.Key {
	if name == "" {
		return i18n.EntryTemplateNameNeeded
	}
	return textError(name, maxTemplateName)
}

// templateChange is what the person typed in a template's change, and
// what is wrong with it by field name.
type templateChange struct {
	name, reference, header             string
	frequency, day, starts, ends, count string
	errs                                map[string]i18n.Key
}

// changeOfTemplate is the change form as the template is.
func changeOfTemplate(et gen.EntryTemplate) templateChange {
	c := templateChange{name: et.Name, reference: et.Reference.Or(""), header: et.HeaderText.Or("")}
	if sc, ok := et.Schedule.Get(); ok {
		c.frequency, c.day, c.starts = sc.Frequency, strconv.Itoa(int(sc.DayOfMonth)), sc.StartsOn.Format(time.DateOnly)
		if d, ok := sc.EndsOn.Get(); ok {
			c.ends = d.Format(time.DateOnly)
		}
		if n, ok := sc.Occurrences.Get(); ok {
			c.count = strconv.Itoa(int(n))
		}
	}
	return c
}

// templateChangeOf is the template's change holding what was typed, or the
// template as it is.
func templateChangeOf(et gen.EntryTemplate, id uuid.UUID, p *person, tag string, typed *templateChange) *ui.TemplateChangeForm {
	c := changeOfTemplate(et)
	if typed != nil {
		c = *typed
	}
	f := &ui.TemplateChangeForm{Action: templatePath(id) + "/" + ui.TemplateChange, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Name: c.name,
		Reference: c.reference, Header: c.header, Frequency: c.frequency, Day: c.day, Starts: c.starts, Ends: c.ends, Count: c.count, Errors: c.errs}
	return f
}

// fail records what is wrong with a field of the change.
func (c *templateChange) fail(field string, k i18n.Key) {
	if c.errs == nil {
		c.errs = map[string]i18n.Key{}
	}
	c.errs[field] = k
}

// patch is the merge patch of what the change sets differently from the
// template: its name, its reference and header text (emptied: null) and
// its schedule (none chosen: null), each checked first.
func (c *templateChange) patch(et gen.EntryTemplate) gen.EntryTemplateUpdate {
	var body gen.EntryTemplateUpdate
	was := changeOfTemplate(et)
	if e := templateNameError(c.name); e != "" {
		c.fail(ui.FieldTemplateName, e)
	} else if c.name != was.name {
		body.Name = gen.NewOptString(c.name)
	}
	for _, f := range []struct {
		field, now, was string
		most            int
		long            i18n.Key
		into            *gen.OptNilString
	}{{ui.FieldReference, c.reference, was.reference, maxReference, i18n.EntryReferenceTooLong, &body.Reference},
		{ui.FieldHeaderText, c.header, was.header, maxHeaderText, i18n.EntryTextTooLong, &body.HeaderText}} {
		switch e := textError(f.now, f.most); {
		case e != "":
			c.fail(f.field, f.long)
		case f.now == f.was:
		case f.now == "":
			f.into.SetToNull()
		default:
			*f.into = gen.NewOptNilString(f.now)
		}
	}
	if sc, changed := c.schedule(was); changed {
		body.Schedule = sc
	}
	return body
}

// schedule is the schedule the change sets, and whether it differs from
// the template's; what is wrong with its fields is recorded.
func (c *templateChange) schedule(was templateChange) (gen.OptNilNullableEntrySchedule, bool) {
	var out gen.OptNilNullableEntrySchedule
	same := c.frequency == was.frequency && c.day == was.day && c.starts == was.starts && c.ends == was.ends && c.count == was.count
	if c.frequency == "" {
		out.SetToNull()
		return out, was.frequency != ""
	}
	sc := gen.NullableEntrySchedule{Frequency: c.frequency}
	var key i18n.Key
	if sc.DayOfMonth, key = neededNumber(c.day, 1, 31, i18n.TemplateDayInvalid, i18n.TemplateDayInvalid); key != "" {
		c.fail(ui.FieldDayOfMonth, key)
	}
	if sc.StartsOn, key = requiredDate(c.starts); key != "" {
		c.fail(ui.FieldStartsOn, key)
	}
	ends, endsErr := dateParam(c.ends)
	switch {
	case endsErr != "":
		c.fail(ui.FieldEndsOn, i18n.ActionDateInvalid)
	case ends.Set && c.count != "":
		c.fail(ui.FieldOccurrences, i18n.TemplateEndsOrCount)
	case ends.Set:
		sc.EndsOn = gen.NewOptDate(ends.Value)
	}
	if count, key := numberIn(c.count, 1, 1200, i18n.TemplateOccurrencesInvalid); key != "" {
		c.fail(ui.FieldOccurrences, key)
	} else if count > 0 {
		sc.Occurrences = gen.NewOptInt32(count)
	}
	out.SetTo(sc)
	return out, !same
}

// changeTemplate changes the template at the version the page was read
// at (updateEntryTemplate): done, its page says so; what is wrong, or the
// API's refusal, its page says, keeping what was typed.
func (s *Server) changeTemplate(w http.ResponseWriter, r *http.Request, p *person) {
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
	c := templateChange{name: strings.TrimSpace(f.Get(ui.FieldTemplateName)), reference: strings.TrimSpace(f.Get(ui.FieldReference)),
		header: strings.TrimSpace(f.Get(ui.FieldHeaderText)), frequency: f.Get(ui.FieldFrequency), day: strings.TrimSpace(f.Get(ui.FieldDayOfMonth)),
		starts: strings.TrimSpace(f.Get(ui.FieldStartsOn)), ends: strings.TrimSpace(f.Get(ui.FieldEndsOn)), count: strings.TrimSpace(f.Get(ui.FieldOccurrences))}
	res, err := s.API.GetEntryTemplate(r.Context(), gen.GetEntryTemplateParams{ID: id})
	got, read := res.(*gen.GetEntryTemplateOKHeaders)
	if !read {
		s.docRefused(w, r, p, m, "getEntryTemplate", res, err, ui.TemplatesPath, i18n.ClearingTemplateTitle, i18n.ClearingTemplateRefusedTitle,
			i18n.ClearingTemplateBack)
		return
	}
	body := c.patch(got.Response)
	if len(c.errs) > 0 {
		s.showTemplate(w, r, p, m, id, http.StatusUnprocessableEntity, templateTyped{change: &c}, nil)
		return
	}
	sent, err := s.API.UpdateEntryTemplate(r.Context(), &body, gen.UpdateEntryTemplateParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := sent.(*gen.UpdateEntryTemplateOKHeaders); done {
		http.Redirect(w, r, templatePath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateEntryTemplate", sent, err); show {
		if prob.Code == "ledger.template_name_taken" {
			c.fail(ui.FieldTemplateName, i18n.EntryTemplateNameTaken)
		}
		s.showTemplate(w, r, p, m, id, int(prob.Status), templateTyped{change: &c},
			explainIn(clearingProblems, i18n.TemplateChangeRefused, prob, m))
	}
}
