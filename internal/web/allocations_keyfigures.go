package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Statistical key figures (ADR-0064 As built T60j; SAP KK01/KB31N): a
// quantity such as employees or floor space posted per cost center and
// period, which a cycle may take its receivers' shares from. The list, a
// key figure's page with its values in a period and their total as the
// API adds them up, and the form of a new one. A key figure is not changed
// in this version of the API.

// allocUnit is a unit of measure's code as the API takes one.
var allocUnit = regexp.MustCompile(`^[A-Z0-9]{1,6}$`)

// allocKeyDone are the notices of what was just done to a key figure.
var allocKeyDone = map[string]i18n.Key{"created": i18n.AllocKeyDoneCreated, "posted": i18n.AllocKeyDonePosted}

// allocKeyFields are the API's names of the form's fields.
var allocKeyFields = map[string]string{"legal_entity_id": ui.FieldCompany, "code": ui.FieldAllocCode, "name": ui.FieldAllocName,
	"unit": ui.FieldAllocUnit}

// allocKeyList is the key figures' list, by code: a company's or every one
// the person may read, or the one of a code.
func (s *Server) allocKeyList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AllocKeyList{Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldAllocCode)))}
	companies, options := s.allocCompanies(r, m, q.Get(ui.FieldCompany))
	l.Companies = options
	if m.may(permAllocKeyWrite) {
		l.New = ui.NewKeyFigurePath
	}
	params := gen.ListStatisticalKeyFiguresParams{PageSize: gen.NewOptInt32(allocPageSize), OrderBy: gen.NewOptString("code")}
	company, valid := idParam(q.Get(ui.FieldCompany))
	params.LegalEntityID = company
	if l.Code != "" {
		params.Code = gen.NewOptString(l.Code)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	if !valid || (l.Code != "" && !allocCode.MatchString(l.Code)) {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.AllocKeys(s.page(i18n.AllocKeysTitle, ui.KeyFiguresPath, p, m), l))
		return
	}
	status := http.StatusOK
	res, err := s.API.ListStatisticalKeyFigures(r.Context(), params)
	if page, ok := res.(*gen.StatisticalKeyFigurePage); ok {
		for _, k := range page.Items {
			l.Rows = append(l.Rows, ui.AllocKeyRow{Path: ui.KeyFigurePath(k.ID.String()), Code: k.Code, Name: k.Name, Unit: k.Unit,
				Company: allocNamed(companies, k.LegalEntityID.String())})
		}
		l.More = nextList(ui.KeyFiguresFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listStatisticalKeyFigures", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AllocProblems, i18n.AllocKeysRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AllocKeys(s.page(i18n.AllocKeysTitle, ui.KeyFiguresPath, p, m), l))
}

// readAllocKey reads the key figure and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own.
func (s *Server) readAllocKey(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.StatisticalKeyFigure, bool) {
	res, err := s.API.GetStatisticalKeyFigure(r.Context(), gen.GetStatisticalKeyFigureParams{ID: id})
	got, ok := res.(*gen.GetStatisticalKeyFigureOKHeaders)
	if !ok {
		s.allocUnread(w, r, p, m, "getStatisticalKeyFigure", res, err, i18n.AllocKeyOne, ui.KeyFiguresPath, i18n.AllocBackKeys)
		return gen.StatisticalKeyFigure{}, false
	}
	return got.Response, true
}

// allocKeyDocument is a key figure's page: its values in the period the
// address asks for, a page at a time, with the API's total.
func (s *Server) allocKeyDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	k, ok := s.readAllocKey(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies, _ := s.allocCompanies(r, m, "")
	kp := ui.AllocKeyPage{ID: id.String(), Code: k.Code, Name: k.Name, Unit: k.Unit, Company: allocNamed(companies, k.LegalEntityID.String()),
		Year: q.Get(ui.FieldYear), Period: q.Get(ui.FieldPeriod), Done: allocKeyDone[q.Get("done")], Audit: auditLink(m, id)}
	if m.may(permAllocKeyWrite) {
		kp.Post = ui.KeyFigurePostPath(id.String())
	}
	status := http.StatusOK
	if kp.Year == "" && kp.Period == "" {
		kp.Year = s.year(r.Context(), m, k.LegalEntityID.String())
	} else if !s.allocKeyValues(w, r, p, m, k, &kp, &status) {
		return
	}
	kp.Picks = s.periodPicks(r.Context(), m, k.LegalEntityID.String(), kp.Year, nil)
	s.render(w, r, status, ui.AllocKeyDocument(s.page(i18n.AllocKeyOne, ui.KeyFiguresPath, p, m), kp))
}

// allocKeyValues reads a page of the key figure's values in the period
// the page asks for. ok is false when the answer is already written; a
// period that is not valid is said on its field, and a refusal shown in
// the values' place.
func (s *Server) allocKeyValues(w http.ResponseWriter, r *http.Request, p *person, m me, k gen.StatisticalKeyFigure, kp *ui.AllocKeyPage,
	status *int) bool {
	period := allocPeriodOf(kp.Year, kp.Period)
	if period.yearErr != "" || period.periodErr != "" {
		kp.YearError, kp.PeriodError, *status = period.yearErr, period.periodErr, http.StatusBadRequest
		return true
	}
	kp.Asked = true
	q := r.URL.Query()
	params := gen.ListStatisticalKeyFigureValuesParams{ID: k.ID, FiscalYear: period.year, FiscalPeriod: period.period,
		PageSize: gen.NewOptInt32(allocPageSize)}
	if token := q.Get(ui.FieldPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListStatisticalKeyFigureValues(r.Context(), params)
	page, ok := res.(*gen.StatisticalKeyFigureValuePage)
	if !ok {
		kp.ValuesError, ok = s.inPlace(w, r, p, m, i18n.AllocProblems, "listStatisticalKeyFigureValues", res, err, i18n.AllocValuesRefused,
			"values-refusal")
		return ok
	}
	for _, v := range page.Items {
		kp.Values = append(kp.Values, ui.AllocKeyValue{Center: v.CostCenterCode, Value: v.Value})
	}
	kp.Total = page.Total
	kp.More = nextList(func(q url.Values) string { return ui.KeyFigureFor(k.ID.String(), q) }, without(q, "done"), page.NextPageToken)
	return true
}

// allocKeyMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not create key figures,
// the page that says so with 403 and no form.
func (s *Server) allocKeyMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permAllocKeyWrite) {
		s.render(w, r, http.StatusForbidden, ui.AllocKeyFormPage(s.page(i18n.AllocKeyNew, ui.KeyFiguresPath, p, m), ui.AllocKeyForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// allocKeyNew is the form of a new key figure, of the company the address
// names.
func (s *Server) allocKeyNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.allocKeyMay(w, r, p)
	if !ok {
		return
	}
	v := map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}
	s.showAllocKeyForm(w, r, p, m, http.StatusOK, ui.AllocKeyForm{Key: uuid.NewString(), Values: v})
}

// showAllocKeyForm renders the form with status, the companies to choose
// from.
func (s *Server) showAllocKeyForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.AllocKeyForm) {
	f.CSRF = p.CSRF
	_, f.Companies = s.allocCompanies(r, m, f.Values[ui.FieldCompany])
	f.Units = s.lookupList(r.Context(), m, ui.LookupUnit, uuid.Nil)
	s.render(w, r, status, ui.AllocKeyFormPage(s.page(i18n.AllocKeyNew, ui.KeyFiguresPath, p, m), f))
}

// allocKeyCreate creates the key figure (createStatisticalKeyFigure):
// created, its page says so; refused, the form says why with what was
// typed.
func (s *Server) allocKeyCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewKeyFigurePath, i18n.AllocBackKeys)
	if !ok {
		return
	}
	m, ok := s.allocKeyMay(w, r, p)
	if !ok {
		return
	}
	f := ui.AllocKeyForm{Key: key, Values: map[string]string{}}
	for _, name := range []string{ui.FieldCompany, ui.FieldAllocCode, ui.FieldAllocName, ui.FieldAllocUnit} {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	f.Values[ui.FieldAllocCode], f.Values[ui.FieldAllocUnit] = strings.ToUpper(f.Values[ui.FieldAllocCode]), strings.ToUpper(f.Values[ui.FieldAllocUnit])
	body, errs := allocKeyBody(f.Values)
	if _, bad := errs[ui.FieldAllocUnit]; !bad {
		// A unit chosen from the list is one of its entries (pickedCode).
		if why := s.pickedCode(r.Context(), m, ui.LookupUnit, uuid.Nil, f.Values[ui.FieldAllocUnit], false); why != "" {
			errs[ui.FieldAllocUnit] = ui.FormSaid{Key: why}
		}
	}
	if len(errs) > 0 {
		f.Errors = errs
		s.showAllocKeyForm(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateStatisticalKeyFigure(r.Context(), body, gen.CreateStatisticalKeyFigureParams{IdempotencyKey: key})
	if got, ok := res.(*gen.StatisticalKeyFigureHeaders); ok {
		http.Redirect(w, r, ui.KeyFigurePath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createStatisticalKeyFigure", res, err); show {
		f.Errors, f.Key = allocFieldErrors(prob, allocKeyFields, nil), uuid.NewString()
		f.Refusal = explainIn(i18n.AllocProblems, i18n.AllocKeyRefused, prob, m)
		s.showAllocKeyForm(w, r, p, m, int(prob.Status), f)
	}
}

// allocKeyBody checks what was typed and answers the key figure as the API
// takes it, or what is wrong by field.
func allocKeyBody(v map[string]string) (*gen.StatisticalKeyFigureCreate, map[string]ui.FormSaid) {
	errs := map[string]ui.FormSaid{}
	company, err := uuid.Parse(v[ui.FieldCompany])
	if err != nil {
		errs[ui.FieldCompany] = ui.FormSaid{Key: i18n.AllocCompanyNeeded}
	}
	switch code := v[ui.FieldAllocCode]; {
	case code == "":
		errs[ui.FieldAllocCode] = ui.FormSaid{Key: i18n.AllocCodeNeeded}
	case !allocCode.MatchString(code):
		errs[ui.FieldAllocCode] = ui.FormSaid{Key: i18n.AllocCodeInvalid}
	}
	switch name := v[ui.FieldAllocName]; {
	case name == "":
		errs[ui.FieldAllocName] = ui.FormSaid{Key: i18n.AllocNameNeeded}
	case utf8.RuneCountInString(name) > allocMaxName:
		errs[ui.FieldAllocName] = ui.FormSaid{Key: i18n.AllocNameTooLong}
	}
	if !allocUnit.MatchString(v[ui.FieldAllocUnit]) {
		errs[ui.FieldAllocUnit] = ui.FormSaid{Key: i18n.AllocUnitInvalid}
	}
	return &gen.StatisticalKeyFigureCreate{LegalEntityID: company, Code: v[ui.FieldAllocCode], Name: v[ui.FieldAllocName], Unit: v[ui.FieldAllocUnit]}, errs
}

// allocKeyQuery is the key figure's page of a period, with what was done.
func allocKeyQuery(id string, year, period int32, done string) string {
	return ui.KeyFigureFor(id, url.Values{ui.FieldYear: {strconv.Itoa(int(year))}, ui.FieldPeriod: {strconv.Itoa(int(period))},
		"done": {done}})
}
