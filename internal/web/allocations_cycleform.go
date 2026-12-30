package web

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new allocation cycle (createAllocationCycle; ADR-0064 §5,
// As built T60j, T60k, T60s). The company is chosen first, so that the cost
// centers, accounts and key figures the form suggests and a fixed amount's
// currency are its own. The person picks the sender, each receiver and the
// assessment account from the company's pick lists (ADR-0087: searched as
// the person types, found again through the lookup, pickedCodes), and the
// basis accounts too, a line an account (ui.OpAddBasis asks for another
// line); a person who may not read a list types its codes as before. The workspace turns each into its
// id before the write (entry_lookup.go's books and finders). Which share a receiver takes (a percentage, an
// amount, none) follows the basis, and the API says which is missing or
// not taken there, beside the line. The cycle's first segment alone is
// built here; a cycle of several segments or senders is the API's (T60t)
// and shown on its page. A person who may not create cycles is told so
// with 403 and nothing is read (GET and POST alike).

// allocCode is a cycle's or a key figure's code as the API takes one.
var allocCode = regexp.MustCompile(`^[0-9A-Z_-]{1,12}$`)

// allocPercentage is a receiver's percentage as the API takes one.
var allocPercentage = regexp.MustCompile(`^(100(\.0{1,2})?|[0-9]{1,2}(\.[0-9]{1,2})?)$`)

// allocMaxName is the longest name the API takes.
const allocMaxName = 100

// allocCycleHeader are the header's fields the form reads; allocCycleLine
// each line's.
var (
	allocCycleHeader = []string{ui.FieldAllocCode, ui.FieldAllocName, ui.FieldAllocKind, ui.FieldAllocBasis, ui.FieldAllocAccount,
		ui.FieldAllocKeyFigure, ui.FieldAllocSender}
	allocCycleLine = []string{ui.FieldAllocReceiver, ui.FieldAllocPercentage, ui.FieldAllocAmount}
)

// allocCycleFields are the API's names of the header's fields, by the
// form's; allocReceiverFields a receiver's.
var (
	allocCycleFields = map[string]string{"code": ui.FieldAllocCode, "name": ui.FieldAllocName, "kind": ui.FieldAllocKind,
		"share_basis": ui.FieldAllocBasis, "assessment_account_id": ui.FieldAllocAccount, "statistical_key_figure_id": ui.FieldAllocKeyFigure,
		"basis_account_ids": ui.FieldAllocBasisAccounts, "sender_cost_center_id": ui.FieldAllocSender}
	allocReceiverFields = map[string]string{"cost_center_id": ui.FieldAllocReceiver, "percentage": ui.FieldAllocPercentage,
		"amount": ui.FieldAllocAmount}
)

// allocCycleTyped is what the person typed in the form: the company, the
// form's key, what its button asks, the header's fields, the basis
// accounts, a field an account, and the lines, and what is wrong with them.
type allocCycleTyped struct {
	company, key, op string
	v                map[string]string
	errs             map[string]ui.FormSaid
	basis            []ui.Picked
	lines            []allocLine
	linesErr         i18n.Key
}

// fail records what is wrong with a header's field.
func (t *allocCycleTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: k}
}

// wrong reports whether anything typed is wrong.
func (t *allocCycleTyped) wrong() bool {
	return len(t.errs) > 0 || t.linesErr != "" || allocLinesWrong(t.lines) ||
		slices.ContainsFunc(t.basis, func(b ui.Picked) bool { return b.Error != "" })
}

// allocCycleBook is what the form of a company reads: the company, its cost
// centers, its accounts and its key figures.
type allocCycleBook struct {
	company   gen.LegalEntity
	centers   book
	findCtr   finder
	chart     chart
	keyFigure []ui.Option
}

// allocCycleMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not create cycles, the
// page that says so with 403 and no form.
func (s *Server) allocCycleMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permAllocWrite) {
		s.render(w, r, http.StatusForbidden, ui.AllocCycleFormPage(s.page(i18n.AllocCycleNew, ui.AllocationCyclesPath, p, m),
			ui.AllocCycleForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// allocCycleNew is the form, of the company the address names, else of the
// only one, else the choice of one.
func (s *Server) allocCycleNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.allocCycleMay(w, r, p)
	if !ok {
		return
	}
	t := allocCycleTyped{company: r.URL.Query().Get(ui.FieldCompany), key: uuid.NewString(), v: map[string]string{}}
	t.lines = allocPad(nil, blankAllocLines)
	s.showAllocCycleForm(w, r, p, m, http.StatusOK, t, nil, nil)
}

// allocCycleBookOf reads the company's lists, when the company is one of
// the person's; nil otherwise.
func (s *Server) allocCycleBookOf(ctx context.Context, m me, entities map[uuid.UUID]gen.LegalEntity, company string) *allocCycleBook {
	id, err := uuid.Parse(company)
	e, ok := entities[id]
	if err != nil || !ok {
		return nil
	}
	b := &allocCycleBook{company: e}
	b.centers, b.findCtr = s.allocCenters(ctx, m, id)
	b.chart = s.chartOf(ctx, m, id)
	if page, ok := listed[*gen.StatisticalKeyFigurePage](ctx, s, m, permAllocKeyRead, "listStatisticalKeyFigures", func() (any, error) {
		return s.API.ListStatisticalKeyFigures(ctx, gen.ListStatisticalKeyFiguresParams{LegalEntityID: gen.NewOptUUID(id),
			PageSize: gen.NewOptInt32(maxCenters), OrderBy: gen.NewOptString("code")})
	}); ok {
		for _, k := range page.Items {
			b.keyFigure = append(b.keyFigure, ui.Option{Value: k.ID.String(), Text: codeName(k.Code, k.Name)})
		}
	}
	return b
}

// showAllocCycleForm renders the form with status: the choice of a company
// while none of the person's is chosen (the only one chosen for them), else
// the form of the company with what was typed, its suggestions (the lists
// read with the send's, b, or now) and the API's refusal.
func (s *Server) showAllocCycleForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t allocCycleTyped, b *allocCycleBook,
	refused *ui.Refusal) {
	f := ui.AllocCycleForm{CSRF: p.CSRF, Key: t.key, Values: t.v, Errors: t.errs, Basis: t.basis, Lines: allocFormLines(t.lines), LinesError: t.linesErr,
		Refusal: refused}
	if b == nil {
		entities := s.entities(r.Context(), m)
		options := companyOptions(companyNames(entities), t.company)
		b = s.allocCycleBookOf(r.Context(), m, entities, datedCompany(t.company, options))
		f.Companies, f.NoCompany = options, len(options) == 0
	}
	if b != nil {
		f.Company, f.CompanyName, f.Currency = b.company.ID.String(), b.company.Name, b.company.LocalCurrency
		f.Centers, f.Accounts, f.KeyFigures = allocCodeOptions(b.centers), b.chart.options(), b.keyFigure
		f.Picks = s.allocPicks(m, b.company.ID)
	}
	s.render(w, r, status, ui.AllocCycleFormPage(s.page(i18n.AllocCycleNew, ui.AllocationCyclesPath, p, m), f))
}

// readAllocCycleTyped reads the posted form, sent under key.
func readAllocCycleTyped(r *http.Request, key string) allocCycleTyped {
	f := r.PostForm
	t := allocCycleTyped{company: f.Get(ui.FieldCompany), key: key, op: f.Get(ui.FieldOp), v: map[string]string{}}
	for _, name := range allocCycleHeader {
		t.v[name] = strings.TrimSpace(f.Get(name))
	}
	for _, name := range []string{ui.FieldAllocCode, ui.FieldAllocSender, ui.FieldAllocAccount} {
		t.v[name] = strings.ToUpper(t.v[name])
	}
	for _, account := range f[ui.FieldAllocBasisAccounts] {
		if account = strings.TrimSpace(account); account != "" {
			t.basis = append(t.basis, ui.Picked{Value: account})
		}
	}
	t.lines = readAllocLines(f, allocCycleLine)
	for i := range t.lines {
		t.lines[i].v[ui.FieldAllocReceiver] = strings.ToUpper(t.lines[i].v[ui.FieldAllocReceiver])
	}
	return t
}

// check checks the shapes of what was typed before anything is looked up
// or sent: the code, name and kind, the sender, and each receiver's code,
// percentage (above 0 and at most 100, two decimals) and amount (a decimal
// above zero), read in the person's locale. Whether a share is needed or
// taken with the basis is the API's to say.
func (t *allocCycleTyped) check(loc i18n.Locale) {
	switch code := t.v[ui.FieldAllocCode]; {
	case code == "":
		t.fail(ui.FieldAllocCode, i18n.AllocCodeNeeded)
	case !allocCode.MatchString(code):
		t.fail(ui.FieldAllocCode, i18n.AllocCodeInvalid)
	}
	switch name := t.v[ui.FieldAllocName]; {
	case name == "":
		t.fail(ui.FieldAllocName, i18n.AllocNameNeeded)
	case utf8.RuneCountInString(name) > allocMaxName:
		t.fail(ui.FieldAllocName, i18n.AllocNameTooLong)
	}
	if _, ok := allocKinds[t.v[ui.FieldAllocKind]]; !ok {
		t.fail(ui.FieldAllocKind, i18n.AllocKindNeeded)
	}
	if t.v[ui.FieldAllocSender] == "" {
		t.fail(ui.FieldAllocSender, i18n.AllocSenderNeeded)
	}
	t.lines = allocFilled(t.lines)
	for i := range t.lines {
		allocCheckReceiver(&t.lines[i], loc)
	}
	if len(t.lines) == 0 {
		t.linesErr = i18n.AllocReceiversNeeded
	}
}

// allocCheckReceiver checks a receiver's line.
func allocCheckReceiver(l *allocLine, loc i18n.Locale) {
	if l.v[ui.FieldAllocReceiver] == "" {
		l.fail(ui.FieldAllocReceiver, i18n.AllocReceiverNeeded)
	}
	if pct := l.v[ui.FieldAllocPercentage]; pct != "" {
		v, ok := loc.Amount(pct)
		if !ok || !allocPercentage.MatchString(v) || strings.Trim(v, "0.") == "" {
			l.fail(ui.FieldAllocPercentage, i18n.AllocPercentageInvalid)
		}
	}
	if amount := l.v[ui.FieldAllocAmount]; amount != "" {
		v, ok := loc.Amount(amount)
		if !ok || strings.HasPrefix(v, "-") || strings.Trim(v, "0.") == "" {
			l.fail(ui.FieldAllocAmount, i18n.AllocAmountInvalid)
		}
	}
}

// allocCycleCreate creates the cycle (createAllocationCycle), or, when a
// line was asked for, renders the form again with it. Created, the cycle's
// page says so; refused, the form says why beside each field and line the
// API names and keeps what was typed.
func (s *Server) allocCycleCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewAllocationCyclePath, i18n.AllocBackCycles)
	if !ok {
		return
	}
	m, ok := s.allocCycleMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readAllocCycleTyped(r, key)
	b := s.allocCycleBookOf(ctx, m, s.entities(ctx, m), t.company)
	switch {
	case b == nil:
		s.showAllocCycleForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil, nil)
		return
	case t.op == ui.OpAdd:
		t.lines = allocAddLine(t.lines)
		s.showAllocCycleForm(w, r, p, m, http.StatusOK, t, b, nil)
		return
	case t.op == ui.OpAddBasis: // the form again, which ends with an empty line for the next account
		s.showAllocCycleForm(w, r, p, m, http.StatusOK, t, b, nil)
		return
	}
	body := s.allocCycleBody(ctx, m, &t, b)
	if t.wrong() {
		t.lines = allocPad(t.lines, 1)
		s.showAllocCycleForm(w, r, p, m, http.StatusUnprocessableEntity, t, b, nil)
		return
	}
	res, err := s.API.CreateAllocationCycle(ctx, body, gen.CreateAllocationCycleParams{IdempotencyKey: key})
	if got, ok := res.(*gen.AllocationCycleHeaders); ok {
		http.Redirect(w, r, ui.AllocationCyclePath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createAllocationCycle", res, err); show {
		t.errs = allocFieldErrors(prob, allocCycleFields, t.errs)
		allocLineErrors(t.lines, ui.FormSaid{Key: i18n.AllocProblems[prob.Code], Code: prob.Code}, allocFieldNames(prob), "receivers",
			allocReceiverFields)
		t.key = uuid.NewString()
		s.showAllocCycleForm(w, r, p, m, int(prob.Status), t, b, explainIn(i18n.AllocProblems, i18n.AllocCycleRefused, prob, m))
	}
}

// allocFieldNames are the fields a refusal names.
func allocFieldNames(prob gen.Problem) []string {
	out := make([]string, 0, len(prob.Errors))
	for _, fe := range prob.Errors {
		out = append(out, fe.Field)
	}
	return out
}

// allocCycleBody checks what was typed, looks its codes up and answers the
// cycle as the API takes it; t says what is wrong.
func (s *Server) allocCycleBody(ctx context.Context, m me, t *allocCycleTyped, b *allocCycleBook) *gen.AllocationCycleCreate {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t.check(loc)
	if t.wrong() {
		return nil
	}
	body := &gen.AllocationCycleCreate{LegalEntityID: b.company.ID, Code: t.v[ui.FieldAllocCode], Name: t.v[ui.FieldAllocName],
		Kind: t.v[ui.FieldAllocKind]}
	if basis := t.v[ui.FieldAllocBasis]; basis != "" {
		body.ShareBasis = gen.NewOptString(basis)
	}
	if k := t.v[ui.FieldAllocKeyFigure]; k != "" {
		id, err := uuid.Parse(k)
		if err != nil {
			t.fail(ui.FieldAllocKeyFigure, i18n.AllocKeyFigureUnknown)
		}
		body.StatisticalKeyFigureID = gen.NewOptUUID(id)
	}
	allocCycleCenters(t, b, body, loc)
	s.allocCycleAccounts(ctx, m, t, b, body)
	return body
}

// allocCycleCenters looks the sender and the receivers up by code and
// gives the receivers their shares.
func allocCycleCenters(t *allocCycleTyped, b *allocCycleBook, body *gen.AllocationCycleCreate, loc i18n.Locale) {
	codes := []string{t.v[ui.FieldAllocSender]}
	for _, l := range t.lines {
		codes = append(codes, l.v[ui.FieldAllocReceiver])
	}
	lk := lookups{left: maxCodeLookups}
	got := lk.lookUp(codes, b.centers, i18n.AllocCenterUnknown, b.findCtr)
	if f := got[t.v[ui.FieldAllocSender]]; f.err != "" {
		t.fail(ui.FieldAllocSender, f.err)
	} else {
		body.SenderCostCenterID = f.id
	}
	for i := range t.lines {
		l := &t.lines[i]
		f := got[l.v[ui.FieldAllocReceiver]]
		if f.err != "" {
			l.fail(ui.FieldAllocReceiver, f.err)
		}
		rc := gen.AllocationReceiverCreate{CostCenterID: f.id}
		if pct := l.v[ui.FieldAllocPercentage]; pct != "" {
			v, _ := loc.Amount(pct) // checked above
			rc.Percentage = gen.NewOptString(v)
		}
		if amount := l.v[ui.FieldAllocAmount]; amount != "" {
			v, _ := loc.Amount(amount) // checked above
			rc.Amount = gen.NewOptMoney(gen.Money{Amount: v, Currency: b.company.LocalCurrency})
		}
		body.Receivers = append(body.Receivers, rc)
	}
}

// allocCycleAccounts looks the assessment account and the basis accounts
// up by number: in the accounts' pick list for a person who reads it
// (pickedOf), else in the chart as before.
func (s *Server) allocCycleAccounts(ctx context.Context, m me, t *allocCycleTyped, b *allocCycleBook, body *gen.AllocationCycleCreate) {
	account := t.v[ui.FieldAllocAccount]
	if account == "" && len(t.basis) == 0 {
		return
	}
	codes := []string{account}
	for _, b := range t.basis {
		codes = append(codes, b.Value)
	}
	lk := lookups{left: maxCodeLookups}
	known, find := s.pickedOf(ctx, m, ui.LookupAccount, b.company.ID, book{ids: b.chart.byNumber, more: b.chart.more}, s.accountFinder(ctx, b.company.ID))
	got := lk.lookUp(codes, known, i18n.AllocAccountUnknown, find)
	if account != "" {
		if f := got[account]; f.err != "" {
			t.fail(ui.FieldAllocAccount, f.err)
		} else {
			body.AssessmentAccountID = gen.NewOptUUID(f.id)
		}
	}
	for i, b := range t.basis {
		if f := got[b.Value]; f.err != "" {
			t.basis[i].Error = f.err
		} else {
			body.BasisAccountIds = append(body.BasisAccountIds, f.id)
		}
	}
}
