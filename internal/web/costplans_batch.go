package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that plans lines by batch (applyPlanBatch, ADR-0050 §8, SAP
// KP06): a version, a company's fiscal year, and lines, each of a cost
// center, a profit center or neither, an account, a period and an amount
// in the company's currency. The company is chosen first, so that the
// amounts are typed knowing its currency, which the form names and
// sends: the currency is never the form's. The batch replaces the
// version's plan of the year on every center it names. The centers'
// codes and the accounts' numbers become ids before the write (lookups),
// every other rule is the API's, said on the line it names.
//
// The batch's key is made once, when the form is first drawn, and kept
// while the form is drawn again (a line added, a refusal): the same key
// with the same lines changes nothing and answers the batch as applied,
// so a resubmit plans nothing twice; the key with other lines, sent from
// a page the browser kept, is refused (controlling.plan_batch_reused),
// said so, and the form takes a new key. A person who may not plan is
// told so with 403 and nothing is read (GET and POST alike).

// The form's limits: how many lines it starts with and how many it takes
// (a longer plan is a file's, costplans_upload.go), and the API's
// periods.
const (
	costPlanFreshLines = 5
	costPlanMaxLines   = 100
	costPlanMaxPeriod  = 16
)

// costPlanKeyShape is a batch key as the API takes one.
var costPlanKeyShape = regexp.MustCompile(`^\S(.{0,98}\S)?$`)

// costPlanNewKey is a new batch key: the form's, unique.
func costPlanNewKey() string { return "web-" + uuid.NewString() }

// costPlanLineOf is the line's field each of the API's names stands for (a
// FieldError names lines[N].field).
var costPlanLineOf = map[string]string{"cost_center_id": ui.FieldCostPlanLineCost, "profit_center_id": ui.FieldCostPlanLineProfit,
	"account_id": ui.FieldCostPlanLineAccount, "fiscal_period": ui.FieldCostPlanLinePeriod, "amount": ui.FieldCostPlanLineAmount}

// costPlanLine is a line as typed, by its fields' names, what is wrong
// with each, and the line as it is sent.
type costPlanLine struct {
	values map[string]string
	errs   map[string]ui.FormSaid
	sent   gen.PlanBatchLine
}

// fail records what is wrong with the line's field.
func (l *costPlanLine) fail(field string, said ui.FormSaid) {
	if l.errs == nil {
		l.errs = map[string]ui.FormSaid{}
	}
	l.errs[field] = said
}

// costPlanBatchTyped is the form as the person sent it: the company it
// was drawn for, the version, the year and the batch's key, its lines,
// what is wrong with them, the API's refusal, the company's chart once
// read for the lines' accounts, and the form's idempotency key while
// nothing was sent under it (keptOrNew; the batch's key is the once-only
// one the API replays by).
type costPlanBatchTyped struct {
	company, version, year, key string
	sentKey                     string
	errs                        map[string]ui.FormSaid
	lines                       []costPlanLine
	linesErr                    i18n.Key
	refusal                     *ui.Refusal
	chart                       *chart
}

// costPlanBatchMay reads the signed-in person; ok is false when the
// answer is written: the API's own, or, for a person who may not plan,
// the page that says so with 403 and no form.
func (s *Server) costPlanBatchMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCostPlanWrite) {
		s.render(w, r, http.StatusForbidden, ui.CostPlanBatchPage(s.page(i18n.CostPlanBatchTitle, ui.PlanLinesPath, p, m), ui.CostPlanBatchForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// costPlanBatchNew is the form, fresh: of the company and version the
// address names, in the company's year today, with empty lines.
func (s *Server) costPlanBatchNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.costPlanBatchMay(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := costPlanBatchTyped{company: q.Get(ui.FieldCompany), version: q.Get(ui.FieldPlanVersion), year: strings.TrimSpace(q.Get(ui.FieldYear)),
		key: costPlanNewKey(), lines: make([]costPlanLine, costPlanFreshLines)}
	s.showCostPlanBatch(w, r, p, m, http.StatusOK, t, s.entities(r.Context(), m))
}

// showCostPlanBatch renders the form with status: the choice of a company
// when none of the person's is chosen, else the form of the company in
// its currency, holding what was typed, with its idempotency key
// (keptOrNew) and the batch's key, the company's accounts and cost centers suggested, and
// the API's refusal.
func (s *Server) showCostPlanBatch(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t costPlanBatchTyped,
	entities map[uuid.UUID]gen.LegalEntity) {
	ctx := r.Context()
	f := ui.CostPlanBatchForm{CSRF: p.CSRF, Key: keptOrNew(t.sentKey), BatchKey: t.key, Versions: costPlanOptions(s.costPlanVersions(ctx, m), t.version, ""),
		Errors: t.errs, LinesError: t.linesErr, Refusal: t.refusal, CanAdd: len(t.lines) < costPlanMaxLines}
	id, err := uuid.Parse(t.company)
	e, known := entities[id]
	switch {
	case len(entities) == 0:
		f.NoCompany = true
	case err != nil || !known:
		f.Companies = costPlanCompanyOptions(entities)
	default:
		f.Company, f.CompanyName, f.Currency = id.String(), codeName(e.Code, e.Name), e.LocalCurrency
		if f.Year = t.year; f.Year == "" {
			f.Year = s.year(ctx, m, f.Company)
		}
		if t.chart == nil {
			ch := s.chartOf(ctx, m, id)
			t.chart = &ch
		}
		f.Accounts, f.Centers = t.chart.options(), s.costPlanCenters(ctx, m, id)
		f.Picks = s.costPlanPicks(ctx, m, f.Company, true)
		if len(t.lines) == 0 {
			t.lines = make([]costPlanLine, 1)
		}
		for i, l := range t.lines {
			f.Lines = append(f.Lines, ui.CostPlanBatchLine{No: i + 1, Values: l.values, Errors: l.errs})
		}
	}
	s.render(w, r, status, ui.CostPlanBatchPage(s.page(i18n.CostPlanBatchTitle, ui.PlanLinesPath, p, m), f))
}

// costPlanCompanyOptions are the companies to choose, by code and name.
func costPlanCompanyOptions(entities map[uuid.UUID]gen.LegalEntity) []ui.Option {
	out := make([]ui.Option, 0, len(entities))
	for id, e := range entities {
		out = append(out, ui.Option{Value: id.String(), Text: codeName(e.Code, e.Name)})
	}
	sortOptions(out)
	return out
}

// costPlanCenters are the company's first cost centers by code, which a
// line's cost center suggests; any other code may be typed. None without
// the permission to read them or when they could not be read (logged).
func (s *Server) costPlanCenters(ctx context.Context, m me, company uuid.UUID) []ui.Option {
	page, ok := listed[*gen.CostCenterPage](ctx, s, m, permReadCenters, "listCostCenters", func() (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxSuggestions),
			OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, option(c.Code, c.Name))
	}
	return out
}

// costPlanBatchRead reads the posted form: its lines by their place,
// those left empty or ticked to leave out left out; a batch key that is
// not one (a form that is not the page's) is made anew.
func costPlanBatchRead(f url.Values) costPlanBatchTyped {
	t := costPlanBatchTyped{company: f.Get(ui.FieldCompany), version: f.Get(ui.FieldPlanVersion), year: strings.TrimSpace(f.Get(ui.FieldYear)),
		key: f.Get(ui.FieldCostPlanBatchKey), errs: map[string]ui.FormSaid{}}
	if !costPlanKeyShape.MatchString(t.key) {
		t.key = costPlanNewKey()
	}
	removed := f[ui.FieldCostPlanLineRemove]
	for i := range f[ui.FieldCostPlanLineAccount] {
		l := costPlanLine{values: map[string]string{}}
		typed := ""
		for _, name := range ui.CostPlanLineFields {
			if vs := f[name]; i < len(vs) {
				l.values[name] = strings.TrimSpace(vs[i])
				typed += l.values[name]
			}
		}
		if typed != "" && !slices.Contains(removed, strconv.Itoa(i+1)) {
			t.lines = append(t.lines, l)
		}
	}
	return t
}

// check checks the form's shapes before the API is called, in the
// person's locale and the company's currency: a version, a year, and
// between one line and the form's limit, each as its own check says. The
// body is nil when anything is wrong; its lines' ids are looked up after
// (costPlanResolve).
func (t *costPlanBatchTyped) check(loc i18n.Locale, company uuid.UUID, currency string) *gen.PlanBatchCreate {
	body := &gen.PlanBatchCreate{LegalEntityID: company, BatchKey: t.key}
	var err error
	if body.PlanCategoryID, err = uuid.Parse(t.version); err != nil {
		t.errs[ui.FieldPlanVersion] = ui.FormSaid{Key: i18n.CostPlanVersionNeeded}
	}
	var why i18n.Key
	if body.FiscalYear, why = fiscalYear(t.year); why != "" || body.FiscalYear == 0 {
		t.errs[ui.FieldYear] = ui.FormSaid{Key: i18n.ConsolYearInvalid}
	}
	switch {
	case len(t.lines) == 0:
		t.linesErr = i18n.CostPlanLinesNeeded
	case len(t.lines) > costPlanMaxLines:
		t.linesErr = i18n.CostPlanLinesTooMany
	}
	well := t.linesErr == "" && len(t.errs) == 0
	for i := range t.lines {
		t.lines[i].check(loc, currency)
		well = well && len(t.lines[i].errs) == 0
	}
	if !well {
		return nil
	}
	return body
}

// check checks the line's shapes into the line as it is sent: its
// centers' codes (in capitals, as the API keeps them; at most one of the
// two), its account's number, its period a whole number of the year, and
// its amount a decimal in the person's locale, in the currency.
func (l *costPlanLine) check(loc i18n.Locale, currency string) {
	v := l.values
	fail := func(field string, k i18n.Key) { l.fail(field, ui.FormSaid{Key: k}) }
	for _, field := range []string{ui.FieldCostPlanLineCost, ui.FieldCostPlanLineProfit} {
		v[field] = strings.ToUpper(v[field])
		if v[field] != "" && !centerCode.MatchString(v[field]) {
			fail(field, i18n.EntryCodeInvalid)
		}
	}
	if v[ui.FieldCostPlanLineCost] != "" && v[ui.FieldCostPlanLineProfit] != "" {
		fail(ui.FieldCostPlanLineProfit, i18n.CostPlanBothCenters)
	}
	if v[ui.FieldCostPlanLineAccount] == "" {
		fail(ui.FieldCostPlanLineAccount, i18n.EntryAccountNeeded)
	}
	period, err := strconv.ParseInt(v[ui.FieldCostPlanLinePeriod], 10, 32)
	if err != nil || period < 1 || period > costPlanMaxPeriod {
		fail(ui.FieldCostPlanLinePeriod, i18n.CostPlanPeriodInvalid)
	}
	amount, wrong := amountTyped(loc, v[ui.FieldCostPlanLineAmount])
	if wrong != "" {
		fail(ui.FieldCostPlanLineAmount, wrong)
	}
	l.sent = gen.PlanBatchLine{FiscalPeriod: int32(period), Amount: gen.Money{Amount: amount, Currency: currency}} // #nosec G115 -- 1..16 when sent
}

// costPlanResolve turns the lines' account numbers and center codes into
// their ids in the body: found in the company's pick lists by a person
// who reads them (pickedCodes: what the form offered is found under the
// lookup's permissions); else the accounts from the company's chart, those
// its page does not hold looked up one by one, the centers from a page of
// the company's (at most maxCodeLookups codes a send by themselves). What
// cannot be told is its line's error; it reports whether all could.
func (s *Server) costPlanResolve(ctx context.Context, m me, company uuid.UUID, t *costPlanBatchTyped, body *gen.PlanBatchCreate) bool {
	ch := s.chartOf(ctx, m, company)
	t.chart = &ch
	codes := func(field string) []string {
		var out []string
		for _, l := range t.lines {
			if c := l.values[field]; c != "" {
				out = append(out, c)
			}
		}
		return out
	}
	lk := &lookups{left: maxCodeLookups}
	accounts, findAccount := s.pickedOf(ctx, m, ui.LookupAccount, company, book{ids: ch.byNumber, more: ch.more || !m.may(permReadAccounts)},
		s.accountFinder(ctx, company))
	found := map[string]map[string]found{ui.FieldCostPlanLineAccount: lk.lookUp(codes(ui.FieldCostPlanLineAccount), accounts, i18n.EntryAccountUnknown,
		findAccount)}
	if c := codes(ui.FieldCostPlanLineCost); len(c) > 0 {
		b, f := s.allocCenters(ctx, m, company)
		found[ui.FieldCostPlanLineCost] = lk.lookUp(c, b, i18n.EntryCostCenterUnknown, f)
	}
	if c := codes(ui.FieldCostPlanLineProfit); len(c) > 0 {
		b, f := s.pickedCodes(ctx, m, ui.LookupProfitCenter, company, func() (book, finder) { return s.profitCenters(ctx, company) })
		found[ui.FieldCostPlanLineProfit] = lk.lookUp(c, b, i18n.EntryProfitCenterUnknown, f)
	}
	well := true
	for i := range t.lines {
		l := &t.lines[i]
		for field, set := range map[string]func(uuid.UUID){
			ui.FieldCostPlanLineAccount: func(id uuid.UUID) { l.sent.AccountID = id },
			ui.FieldCostPlanLineCost:    func(id uuid.UUID) { l.sent.CostCenterID = gen.NewOptUUID(id) },
			ui.FieldCostPlanLineProfit:  func(id uuid.UUID) { l.sent.ProfitCenterID = gen.NewOptUUID(id) },
		} {
			if code := l.values[field]; code != "" {
				if f := found[field][code]; f.err != "" {
					l.fail(field, ui.FormSaid{Key: f.err})
				} else {
					set(f.id)
				}
			}
		}
		body.Lines = append(body.Lines, l.sent)
		well = well && len(l.errs) == 0
	}
	return well
}

// refuse records the API's refusal: said above the form by its code, and
// on each line the field its FieldErrors name with the API's reason; the
// version's or year's beside its field. A key the API took with other
// lines is made anew, so the form can be sent as a batch of its own.
func (t *costPlanBatchTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.CostPlanProblems, i18n.CostPlanBatchRefused, prob, m)
	if prob.Code == "controlling.plan_batch_reused" {
		t.key = costPlanNewKey()
	}
	for i, fields := range refusedFields(prob, "lines", len(t.lines)) {
		for _, rf := range fields {
			if name, ok := costPlanLineOf[rf.api]; ok {
				t.lines[i].fail(name, ui.FormSaid{Code: rf.reason})
			}
		}
	}
	for _, fe := range prob.Errors {
		switch fe.Field {
		case "plan_category_id":
			t.errs[ui.FieldPlanVersion] = ui.FormSaid{Code: fe.Code}
		case "fiscal_year":
			t.errs[ui.FieldYear] = ui.FormSaid{Code: fe.Code}
		}
	}
}

// costPlanBatchSend applies the batch the form describes, or, asked for
// another line, renders the form again with one more: done, the lines
// the batch wrote are listed and say so; not valid or refused, the form
// says why and keeps what was typed and its batch's key.
func (s *Server) costPlanBatchSend(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewPlanLinesPath, i18n.CostPlanBackLines)
	if !ok {
		return
	}
	m, ok := s.costPlanBatchMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := costPlanBatchRead(r.PostForm)
	t.sentKey = key
	entities := s.entities(ctx, m)
	company, err := uuid.Parse(t.company)
	e, known := entities[company]
	switch {
	case err != nil || !known:
		s.showCostPlanBatch(w, r, p, m, http.StatusUnprocessableEntity, t, entities)
		return
	case r.PostForm.Get(ui.FieldOp) == ui.OpAdd:
		if len(t.lines) < costPlanMaxLines {
			t.lines = append(t.lines, costPlanLine{})
		}
		s.showCostPlanBatch(w, r, p, m, http.StatusOK, t, entities)
		return
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	body := t.check(loc, company, e.LocalCurrency)
	if body == nil || !s.costPlanResolve(ctx, m, company, &t, body) {
		s.showCostPlanBatch(w, r, p, m, http.StatusUnprocessableEntity, t, entities)
		return
	}
	res, err := s.API.ApplyPlanBatch(ctx, body, gen.ApplyPlanBatchParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PlanBatchHeaders); ok {
		http.Redirect(w, r, costPlanBatchPath(got.Response, costPlanApplied(got.Response, "applied")), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "applyPlanBatch", res, err); show {
		t.refuse(prob, m)
		t.sentKey = ""
		s.showCostPlanBatch(w, r, p, m, int(prob.Status), t, entities)
	}
}

// costPlanApplied is the notice of a batch applied: done, or, its key
// already applied with the same lines, replayed with nothing changed.
func costPlanApplied(b gen.PlanBatch, done string) string {
	if b.Replayed {
		return "replayed"
	}
	return done
}
