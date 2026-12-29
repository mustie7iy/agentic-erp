package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that posts a key figure's values for a period
// (createStatisticalKeyFigurePosting; ADR-0064 As built T60j, SAP KB31N):
// each line a cost center, picked from the company's (ADR-0087; typed by
// its code by a person who may not read the list), and its value in the key
// figure's unit, which adds to what was posted before (a negative value
// corrects an earlier one). A posting is never changed, so the form sends
// an idempotency key it carries: a resubmitted form replays the first
// answer. Posted, the key figure's page shows the period's values; refused,
// the form says why beside each line the API names, with a fresh key. A
// person who may not post values is told so with 403 and nothing is read.

// allocPostLine are each line's fields; allocPostFields the API's names of
// a line's fields and allocPostHeader of the period's.
var (
	allocPostLine   = []string{ui.FieldAllocCenter, ui.FieldAllocValue}
	allocPostFields = map[string]string{"cost_center_id": ui.FieldAllocCenter, "value": ui.FieldAllocValue}
	allocPostHeader = map[string]string{"fiscal_year": ui.FieldYear, "fiscal_period": ui.FieldPeriod}
)

// allocPostTyped is what the person typed: the form's key, what its button
// asks, the period, the lines and what is wrong with them.
type allocPostTyped struct {
	key, op  string
	v        map[string]string
	errs     map[string]ui.FormSaid
	lines    []allocLine
	linesErr i18n.Key
}

// allocPostMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not post values, the
// page that says so with 403 and no form.
func (s *Server) allocPostMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permAllocKeyWrite) {
		s.render(w, r, http.StatusForbidden, ui.AllocPostFormPage(s.page(i18n.AllocPostTitle, ui.KeyFiguresPath, p, m), ui.AllocPostForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// allocPostNew is the form, the year the company's today.
func (s *Server) allocPostNew(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.allocPostMay(w, r, p)
	if !ok {
		return
	}
	k, ok := s.readAllocKey(w, r, p, m, id)
	if !ok {
		return
	}
	t := allocPostTyped{key: uuid.NewString(), v: map[string]string{ui.FieldYear: s.year(r.Context(), m, k.LegalEntityID.String())},
		lines: allocPad(nil, blankAllocLines)}
	centers, _ := s.allocCenters(r.Context(), m, k.LegalEntityID)
	s.showAllocPost(w, r, p, m, http.StatusOK, k, t, centers, nil)
}

// showAllocPost renders the form with status: the key figure's, holding
// what was typed, the cost centers it suggests and the API's refusal.
func (s *Server) showAllocPost(w http.ResponseWriter, r *http.Request, p *person, m me, status int, k gen.StatisticalKeyFigure, t allocPostTyped,
	centers book, refused *ui.Refusal) {
	f := ui.AllocPostForm{Action: ui.KeyFigurePostPath(k.ID.String()), CSRF: p.CSRF, Key: t.key, KeyFigure: k.Code, KeyPath: ui.KeyFigurePath(k.ID.String()),
		Name: k.Name, Unit: k.Unit, Values: t.v, Errors: t.errs, Lines: allocFormLines(t.lines), LinesError: t.linesErr,
		Centers: allocCodeOptions(centers), Picks: s.allocPicks(m, k.LegalEntityID),
		Period: s.periodPicks(r.Context(), m, k.LegalEntityID.String(), "", nil), Refusal: refused}
	s.render(w, r, status, ui.AllocPostFormPage(s.page(i18n.AllocPostTitle, ui.KeyFiguresPath, p, m), f))
}

// allocPostSend posts the values, or, when a line was asked for, renders
// the form again with it.
func (s *Server) allocPostSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, ui.KeyFigurePostPath(id.String()), i18n.AllocBackKeys)
	if !ok {
		return
	}
	m, ok := s.allocPostMay(w, r, p)
	if !ok {
		return
	}
	k, ok := s.readAllocKey(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	t := allocPostTyped{key: key, op: r.PostForm.Get(ui.FieldOp), v: map[string]string{}, lines: readAllocLines(r.PostForm, allocPostLine)}
	for _, name := range []string{ui.FieldYear, ui.FieldPeriod} {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	centers, find := s.allocCenters(ctx, m, k.LegalEntityID)
	if t.op == ui.OpAdd {
		t.lines = allocAddLine(t.lines)
		s.showAllocPost(w, r, p, m, http.StatusOK, k, t, centers, nil)
		return
	}
	body := allocPostBody(ctx, &t, centers, find)
	if len(t.errs) > 0 || t.linesErr != "" || allocLinesWrong(t.lines) {
		t.lines = allocPad(t.lines, 1)
		s.showAllocPost(w, r, p, m, http.StatusUnprocessableEntity, k, t, centers, nil)
		return
	}
	res, err := s.API.CreateStatisticalKeyFigurePosting(ctx, body, gen.CreateStatisticalKeyFigurePostingParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.StatisticalKeyFigurePostingHeaders); ok {
		http.Redirect(w, r, allocKeyQuery(id.String(), body.FiscalYear, body.FiscalPeriod, "posted"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createStatisticalKeyFigurePosting", res, err); show {
		t.errs = allocFieldErrors(prob, allocPostHeader, t.errs)
		allocLineErrors(t.lines, ui.FormSaid{Key: i18n.AllocProblems[prob.Code], Code: prob.Code}, allocFieldNames(prob), "lines", allocPostFields)
		t.key = uuid.NewString()
		s.showAllocPost(w, r, p, m, int(prob.Status), k, t, centers, explainIn(i18n.AllocProblems, i18n.AllocPostRefused, prob, m))
	}
}

// allocPostBody checks the period and the lines (a cost center and a value
// not zero, read in the person's locale, each), looks the cost centers up
// and answers the posting as the API takes it; t says what is wrong.
func allocPostBody(ctx context.Context, t *allocPostTyped, centers book, find finder) *gen.StatisticalKeyFigurePostingCreate {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	period := allocPeriodOf(t.v[ui.FieldYear], t.v[ui.FieldPeriod])
	if errs := allocPeriodErrors(period); len(errs) > 0 {
		t.errs = errs
	}
	t.lines = allocFilled(t.lines)
	if len(t.lines) == 0 {
		t.linesErr = i18n.AllocValuesNeeded
	}
	body := &gen.StatisticalKeyFigurePostingCreate{FiscalYear: period.year, FiscalPeriod: period.period}
	codes := make([]string, 0, len(t.lines))
	for i := range t.lines {
		l := &t.lines[i]
		l.v[ui.FieldAllocCenter] = strings.ToUpper(l.v[ui.FieldAllocCenter])
		codes = append(codes, l.v[ui.FieldAllocCenter])
		if l.v[ui.FieldAllocCenter] == "" {
			l.fail(ui.FieldAllocCenter, i18n.AllocCenterNeeded)
		}
		v, ok := loc.Quantity(l.v[ui.FieldAllocValue])
		if !ok || strings.Trim(strings.TrimPrefix(v, "-"), "0.") == "" {
			l.fail(ui.FieldAllocValue, i18n.AllocValueInvalid)
		}
		body.Lines = append(body.Lines, gen.StatisticalKeyFigurePostingCreateLinesItem{Value: v})
	}
	if allocLinesWrong(t.lines) {
		return body
	}
	lk := lookups{left: maxCodeLookups}
	got := lk.lookUp(codes, centers, i18n.AllocCenterUnknown, find)
	for i := range t.lines {
		f := got[t.lines[i].v[ui.FieldAllocCenter]]
		if f.err != "" {
			t.lines[i].fail(ui.FieldAllocCenter, f.err)
		}
		body.Lines[i].CostCenterID = f.id
	}
	return body
}
