package web

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The write-down runs (V373): their list with the form that computes one
// for a company and a key date (createNetRealizableValueRun, which posts
// nothing), and a run's page with its lines and, while it is computed,
// its posting at its ETag (postNetRealizableValueRun), which reverses the
// company's run in force in the same transaction.

// The run statuses the catalog names, the notices of what was just done,
// and the lines' tabs (every line first).
var (
	writeDownStatuses = map[string]i18n.Key{"computed": i18n.WriteDownStatusComputed, "posted": i18n.WriteDownStatusPosted,
		"reversed": i18n.WriteDownStatusReversed}
	writeDownDone = map[string]i18n.Key{"computed": i18n.WriteDownDoneComputed, "posted": i18n.WriteDownDonePosted}
	writeDownTabs = []struct {
		value string
		label i18n.Key
	}{{"", i18n.WriteDownTabAll}, {"true", i18n.WriteDownTabDown}, {"false", i18n.WriteDownTabNot}}
)

// computeTyped is what the person sent in the computation's form, and
// what is wrong with it.
type computeTyped struct {
	company, keyDate, key  string
	companyErr, keyDateErr i18n.Key
}

// writeDowns is the runs' list as the address filters it.
func (s *Server) writeDowns(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showWriteDowns(w, r, p, m, http.StatusOK, computeTyped{}, nil)
}

// showWriteDowns renders the list with status, the computation's form
// holding what was sent (for a person who may compute, where the
// companies could be listed) and the API's refusal of it.
func (s *Server) showWriteDowns(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t computeTyped, refused *ui.Refusal) {
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.WriteDownList{KeyDate: strings.TrimSpace(q.Get(ui.FieldKeyDate)), Companies: companyOptions(companies, q.Get(ui.FieldCompany)),
		ComputeRefusal: refused}
	if m.may(permValuationWrite) && companies != nil {
		l.Compute = &ui.WriteDownCompute{CSRF: p.CSRF, Key: keptOrNew(t.key), KeyDate: t.keyDate, Companies: companyOptions(companies, t.company),
			CompanyError: t.companyErr, KeyDateError: t.keyDateErr}
	}
	params := gen.ListNetRealizableValueRunsParams{PageSize: gen.NewOptInt32(writeDownPageSize), PageToken: optText(q.Get(ui.FieldPage))}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	params.KeyDate, l.KeyDateError = dateParam(l.KeyDate)
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.KeyDateError != "":
		status = http.StatusBadRequest
	default:
		res, err := s.API.ListNetRealizableValueRuns(ctx, params)
		if page, ok := res.(*gen.NetRealizableValueRunPage); ok {
			l.Rows, l.More = writeDownRows(page.Items), nextList(ui.WriteDownsFor, q, page.NextPageToken)
			break
		}
		prob, show := s.refusal(w, r, p, "listNetRealizableValueRuns", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ValuationProblems, i18n.WriteDownRefused, prob, m), max(status, int(prob.Status))
	}
	s.render(w, r, status, ui.WriteDowns(s.page(i18n.WriteDownTitle, ui.WriteDownsPath, p, m), l))
}

// writeDownRows are a page of runs as the list shows them.
func writeDownRows(items []gen.NetRealizableValueRun) []ui.WriteDownRow {
	out := make([]ui.WriteDownRow, 0, len(items))
	for _, run := range items {
		out = append(out, ui.WriteDownRow{Path: ui.WriteDownPath(run.ID.String()), Company: run.CompanyCode, KeyDate: run.KeyDate,
			Status: labelOf(writeDownStatuses, run.Status), Carrying: moneyOf(run.CarryingValue), WriteDown: moneyOf(run.WriteDown), Lines: run.LineCount,
			WrittenDown: run.WrittenDown, CreatedAt: run.CreatedAt})
	}
	return out
}

// runCompute is how a list computes a run for a company and a key date:
// the way back, the words of what is not typed, the operation and its
// call (the created run's page, "" when it was not created), the codes
// the list explains, its refusal's title, and the code of a key date the
// API refuses with the words said beside it.
type runCompute struct {
	back                    string
	backText, companyNeeded i18n.Key
	keyDateNeeded           i18n.Key
	op                      string
	create                  func(ctx context.Context, company uuid.UUID, day time.Time, key string) (string, any, error)
	show                    func(http.ResponseWriter, *http.Request, *person, me, int, computeTyped, *ui.Refusal)
	problems                map[string]i18n.Key
	refused                 i18n.Key
	keyDateCode             string
	keyDateRefused          i18n.Key
}

// computeRun computes the run asked for: done, the person goes to its
// page; refused, the list says why above the form, what was sent kept.
func (s *Server) computeRun(w http.ResponseWriter, r *http.Request, p *person, c runCompute) {
	key, ok := s.formKey(w, r, c.back, c.backText)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := computeTyped{company: f.Get(ui.FieldCompany), keyDate: strings.TrimSpace(f.Get(ui.FieldKeyDate)), key: key}
	company, err := uuid.Parse(t.company)
	if err != nil {
		t.companyErr = c.companyNeeded
	}
	day, err := time.Parse(time.DateOnly, t.keyDate)
	if err != nil {
		t.keyDateErr = c.keyDateNeeded
	}
	if t.companyErr != "" || t.keyDateErr != "" {
		c.show(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	page, res, err := c.create(r.Context(), company, day, key)
	if page != "" {
		http.Redirect(w, r, page+"?done=computed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, c.op, res, err)
	if !show {
		return
	}
	t.key = "" // the API keeps its refusal under the key: a resend is another request
	if prob.Code == c.keyDateCode {
		t.keyDateErr = c.keyDateRefused
	}
	refused := explainIn(c.problems, c.refused, prob, m)
	refused.ID = "compute-refusal"
	c.show(w, r, p, m, int(prob.Status), t, refused)
}

// computeWriteDown computes the run asked for (computeRun).
func (s *Server) computeWriteDown(w http.ResponseWriter, r *http.Request, p *person) {
	s.computeRun(w, r, p, runCompute{back: ui.WriteDownsPath, backText: i18n.WriteDownBack, companyNeeded: i18n.WriteDownCompanyNeeded,
		keyDateNeeded: i18n.NRVKeyDateNeeded, op: "createNetRealizableValueRun", show: s.showWriteDowns, problems: i18n.ValuationProblems,
		refused: i18n.WriteDownComputeRefused, keyDateCode: "inventory.nrv_key_date_invalid", keyDateRefused: i18n.WriteDownProblemKeyDate,
		create: s.createWriteDown})
}

// createWriteDown asks the API for the run: its page once computed.
func (s *Server) createWriteDown(ctx context.Context, company uuid.UUID, day time.Time, key string) (string, any, error) {
	res, err := s.API.CreateNetRealizableValueRun(ctx, &gen.NetRealizableValueRunCreate{LegalEntityID: company, KeyDate: day},
		gen.CreateNetRealizableValueRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.NetRealizableValueRunHeaders); ok {
		return ui.WriteDownPath(got.Response.ID.String()), res, err
	}
	return "", res, err
}

// writeDown is a run's page.
func (s *Server) writeDown(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showWriteDown(w, r, p, m, id, http.StatusOK, nil)
}

// writeDownRead is how a run's page answers its read refused.
var writeDownRead = docRead{op: "getNetRealizableValueRun", list: ui.WriteDownsPath, title: i18n.WriteDownOne, heading: i18n.WriteDownDocRefused,
	back: i18n.WriteDownBack}

// readWriteDown reads the run and its ETag. ok is false when the answer
// is already written: not found, or the refusal on a page of its own.
func (s *Server) readWriteDown(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.NetRealizableValueRun, string, bool) {
	res, err := s.API.GetNetRealizableValueRun(r.Context(), gen.GetNetRealizableValueRunParams{ID: id})
	return readTagged(s, w, r, p, m, writeDownRead, res, err, func(got *gen.GetNetRealizableValueRunOKHeaders) (gen.NetRealizableValueRun, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// showWriteDown reads the run and a page of its lines and renders its
// page with status: its posting fresh (its current ETag, a new key)
// while it is computed, and the API's refusal of what was asked.
func (s *Server) showWriteDown(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	run, tag, ok := s.readWriteDown(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	wp := writeDownPage(run, m)
	wp.Done, wp.Refusal = writeDownDone[q.Get("done")], refused
	if run.Status == "computed" {
		if m.may(permValuationWrite) {
			wp.Post = &ui.RunDecision{Action: ui.WriteDownPath(id.String()) + "/" + ui.WriteDownPost, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		} else {
			wp.Why = i18n.WriteDownNotYours
		}
	}
	lines := maps.Clone(q) // the lines' tab and page, without the notice
	delete(lines, "done")
	if !s.writeDownLines(w, r, p, m, id, lines, &wp) {
		return
	}
	s.render(w, r, status, ui.WriteDownDocument(s.page(i18n.WriteDownOne, ui.WriteDownsPath, p, m), wp))
}

// writeDownPage is a run as its page shows it.
func writeDownPage(run gen.NetRealizableValueRun, m me) ui.WriteDownPage {
	wp := ui.WriteDownPage{Company: run.CompanyCode, KeyDate: run.KeyDate, Status: labelOf(writeDownStatuses, run.Status),
		Carrying: moneyOf(run.CarryingValue), WriteDown: moneyOf(run.WriteDown), Lines: run.LineCount, WithoutValue: run.WithoutValue,
		WrittenDown: run.WrittenDown, Negative: run.NegativeValue, CreatedBy: ui.Name{Text: run.CreatedByName}, CreatedAt: run.CreatedAt,
		Audit: auditLink(m, run.ID)}
	if at, ok := run.PostedAt.Get(); ok {
		wp.PostedAt, wp.PostedBy = &at, ui.Name{Text: run.PostedByName.Or("")}
	}
	wp.Entry = writeDownEntryOf(run.JournalEntryID, run.JournalEntryNumber, run.JournalEntryYear, m)
	wp.Reversal = writeDownEntryOf(run.ReversalEntryID, run.ReversalEntryNumber, run.ReversalEntryYear, m)
	if replaced, ok := run.ReplacedRunID.Get(); ok {
		wp.Replaced = ui.WriteDownPath(replaced.String())
	}
	if by, ok := run.ReversedByRunID.Get(); ok {
		wp.ReversedBy = ui.WriteDownPath(by.String())
	}
	return wp
}

// writeDownEntryOf is a run's journal entry by number and year, linked
// for a person who may open it; nil when there is none.
func writeDownEntryOf(id gen.OptUUID, number gen.OptString, year gen.OptInt32, m me) *ui.WriteDownEntry {
	n, ok := number.Get()
	if !ok {
		return nil
	}
	e := &ui.WriteDownEntry{Number: n, Year: year.Or(0)}
	if entry, ok := id.Get(); ok && m.may(permReadEntries) {
		e.Path = entryPath(entry)
	}
	return e
}

// writeDownFor is a run's page with the query, "" values left out.
func writeDownFor(id uuid.UUID, q url.Values) string { return ui.WriteDownFor(id.String(), q) }

// writeDownLines reads a page of the run's lines, all of them or those
// written down or not as the address's tab asks. ok is false when the
// answer is already written; a refusal is shown in their place.
func (s *Server) writeDownLines(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, wp *ui.WriteDownPage) bool {
	down := q.Get(ui.FieldWrittenDown)
	for _, tab := range writeDownTabs {
		wp.Tabs = append(wp.Tabs, ui.StatusTab{Label: tab.label, Path: writeDownFor(id, with(q, ui.FieldWrittenDown, tab.value)), Current: down == tab.value})
	}
	params := gen.ListNetRealizableValueRunLinesParams{ID: id, PageSize: gen.NewOptInt32(writeDownPageSize), PageToken: optText(q.Get(ui.FieldPage))}
	if down == "true" || down == "false" {
		params.WrittenDown = gen.NewOptBool(down == "true")
	}
	res, err := s.API.ListNetRealizableValueRunLines(r.Context(), params)
	page, ok := res.(*gen.NetRealizableValueRunLinePage)
	if !ok {
		wp.LinesError, ok = s.inPlace(w, r, p, m, i18n.ValuationProblems, "listNetRealizableValueRunLines", res, err, i18n.WriteDownLinesRefused,
			"lines-refusal")
		return ok
	}
	for _, l := range page.Items {
		wp.Rows = append(wp.Rows, writeDownLineOf(l))
	}
	if next := page.NextPageToken.Or(""); next != "" {
		wp.More = writeDownFor(id, with(q, ui.FieldPage, next))
	}
	return true
}

// writeDownLineOf is a line as the page shows it, its material linked to
// its valuation (the run's reader may read valuations).
func writeDownLineOf(l gen.NetRealizableValueRunLine) ui.WriteDownLine {
	line := ui.WriteDownLine{No: l.LineNo, Material: l.MaterialNumber, Description: l.MaterialDescription, Valuation: ui.ValuationPath(l.ValuationID.String()),
		Plant: l.PlantCode, Class: l.ValuationClass, Quantity: l.Quantity.Value, Unit: l.Quantity.Unit, Carrying: moneyOf(l.CarryingValue),
		PriceUnit: l.PriceUnit, WriteDown: moneyOf(l.WriteDown)}
	if price, ok := l.Price.Get(); ok {
		v := moneyOf(price)
		line.Price = &v
	}
	if value, ok := l.NetRealizableValue.Get(); ok {
		v := moneyOf(value)
		line.Value = &v
	}
	return line
}

// runAction is a run's posted decision: its id, the If-Match and key its
// form sent, and the person; ok is false when the answer is already
// written (not found, or a form that is not the page's, with the way
// back to page).
func (s *Server) runAction(w http.ResponseWriter, r *http.Request, p *person, page func(string) string, back i18n.Key) (id uuid.UUID,
	ifMatch, key string, m me, ok bool) {
	if id, ok = parsedID(r); !ok {
		s.notFound(w, r)
		return id, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, page(id.String()), back); !ok {
		return id, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// parsedID is the id in the route's path; ok is false when it is none.
func parsedID(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	return id, err == nil
}

// postWriteDown posts the run at the ETag the page was drawn with: done,
// its page says so; refused, it is drawn again with the refusal.
func (s *Server) postWriteDown(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.runAction(w, r, p, ui.WriteDownPath, i18n.WriteDownBack)
	if !ok {
		return
	}
	res, err := s.API.PostNetRealizableValueRun(r.Context(), gen.PostNetRealizableValueRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, posted := res.(*gen.PostNetRealizableValueRunOKHeaders); posted {
		http.Redirect(w, r, ui.WriteDownPath(id.String())+"?done=posted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "postNetRealizableValueRun", res, err); show {
		s.showWriteDown(w, r, p, m, id, int(prob.Status), explainIn(i18n.ValuationProblems, i18n.WriteDownPostRefused, prob, m))
	}
}
