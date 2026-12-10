package web

import (
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A run's own page reads the run and, by the tab, a page of its
// translated balances or of its elimination entries: with
// getCurrentPrincipal three calls (ADR-0052 §10: six). The companies, the
// accounts, the trading partners and who finalized the run are named by
// the API on the run and its rows.

// groupAccountNumber is a group account's number as
// listConsolidationBalances takes it.
var groupAccountNumber = regexp.MustCompile(`^[0-9A-Z]{1,10}$`)

// consolidationRun is a run's own page.
func (s *Server) consolidationRun(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showConsolidationRun(w, r, p, m, id, http.StatusOK, nil)
}

// readConsolidationRun reads the run (getConsolidationRun) and its ETag.
// ok is false when the answer is already written (noConsolidationRun).
func (s *Server) readConsolidationRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.ConsolidationRun, string, bool) {
	res, err := s.API.GetConsolidationRun(r.Context(), gen.GetConsolidationRunParams{ID: id})
	got, ok := res.(*gen.ConsolidationRunHeaders)
	if !ok {
		s.noConsolidationRun(w, r, p, m, res, err)
		return gen.ConsolidationRun{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// noConsolidationRun answers for a run the API did not give: not found,
// or its refusal on a page of its own.
func (s *Server) noConsolidationRun(w http.ResponseWriter, r *http.Request, p *person, m me, res any, err error) {
	prob, show := s.refusal(w, r, p, "getConsolidationRun", res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), i18n.ConsolRefusedTitle,
		ui.ConsolidationPath, i18n.ConsolBack, *explainIn(i18n.ConsolProblems, i18n.ConsolRefusedTitle, prob, m)))
}

// optionalTime is an optional time, nil for none.
func optionalTime(t gen.OptDateTime) *time.Time {
	if v, ok := t.Get(); ok {
		return &v
	}
	return nil
}

// consolHeader is the run as the top of its pages shows it, on the tab.
func consolHeader(run gen.ConsolidationRun, tab string) ui.ConsolRunHeader {
	h := ui.ConsolRunHeader{ID: run.ID.String(), Group: run.GroupCode, GroupName: run.GroupName, Year: run.FiscalYear, Period: run.Period,
		Start: run.PeriodStart, End: run.PeriodEnd, Status: labelOf(consolStatuses, run.Status), Stale: run.Stale.Or(false), Currency: run.GroupCurrency,
		RateType: run.RateType, ConfigVersion: run.ConfigVersion, ComputedAt: optionalTime(run.ComputedAt), FinalizedBy: run.FinalizedByName.Or(""),
		FinalizedAt: optionalTime(run.FinalizedAt), Tab: tab}
	if by, ok := run.SupersededBy.Get(); ok {
		h.SupersededBy = consolRunPath(by)
	}
	if of, ok := run.Supersedes.Get(); ok {
		h.Supersedes = consolRunPath(of)
	}
	return h
}

// showConsolidationRun reads the run and renders its page with status:
// the decisions' forms fresh (the run's current ETag, new idempotency
// keys) and the API's refusal of what the person asked.
func (s *Server) showConsolidationRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	run, tag, ok := s.readConsolidationRun(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	tab := q.Get(ui.TabParam)
	if tab != ui.ConsolBalances && tab != ui.ConsolEntries {
		tab = ui.ConsolCompanies
	}
	rp := ui.ConsolRunPage{Header: consolHeader(run, tab), Done: consolDone[q.Get("done")], Refusal: refused,
		Waiting: run.Status == "queued" || run.Status == "running"}
	if prob, ok := run.Problem.Get(); ok {
		rp.Problem = &ui.ConsolRunProblem{Code: prob.Code, Detail: prob.Detail}
	}
	rp.Actions, rp.Why = consolActions(run, m, p, tag)
	switch tab {
	case ui.ConsolBalances:
		rp.Balances, ok = s.consolBalances(w, r, p, m, run, q)
	case ui.ConsolEntries:
		rp.Entries, ok = s.consolEntryList(w, r, p, m, run, q)
	default:
		rp.Members, rp.Counts = consolMembers(run.Members), consolCounts(run.DifferenceCounts)
	}
	if !ok {
		return
	}
	s.render(w, r, status, ui.ConsolidationRun(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), rp))
}

// consolActions are the person's decisions on the run in its status
// (advisory, ADR-0052 §7: the API decides each call): a computed run is
// finalized or discarded, a failed one discarded; without any the person
// may take, why.
func consolActions(run gen.ConsolidationRun, m me, p *person, tag string) ([]ui.ConsolAction, i18n.Key) {
	var verbs []string
	switch run.Status {
	case "computed":
		verbs = []string{ui.ConsolFinalize, ui.ConsolDiscard}
	case "failed":
		verbs = []string{ui.ConsolDiscard}
	default:
		return nil, ""
	}
	var out []ui.ConsolAction
	for _, verb := range verbs {
		if m.may(consolRunOps[verb].HiddenBy) {
			out = append(out, ui.ConsolAction{Verb: verb, Action: consolRunPath(run.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()})
		}
	}
	if len(out) == 0 {
		return nil, i18n.ConsolNotYours
	}
	return out, ""
}

// consolMembers are the run's companies as the API orders them: the
// parent first.
func consolMembers(members []gen.ConsolidationRunMember) []ui.ConsolMember {
	out := make([]ui.ConsolMember, 0, len(members))
	for _, mb := range members {
		v := ui.ConsolMember{Code: mb.CompanyCode, Name: mb.CompanyName, Role: labelOf(consolRoles, mb.Role), Currency: mb.LocalCurrency,
			Ownership: mb.OwnershipPercent.Or(""), FirstYear: mb.FirstFiscalYear.Or(0), FirstPeriod: mb.FirstFiscalPeriod.Or(0), Rate: mb.ClosingRate,
			Period: labelOf(periodStatuses, mb.PeriodStatus.Or(""))}
		if from, ok := mb.RateValidFrom.Get(); ok {
			v.RateFrom = &from
		}
		out = append(out, v)
	}
	return out
}

// consolCounts are the run's differences per status, as the API counts
// them.
func consolCounts(counts []gen.ConsolidationDifferenceCount) []ui.ConsolCount {
	out := make([]ui.ConsolCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, ui.ConsolCount{Status: labelOf(consolDiffs, c.Status), Count: c.Count})
	}
	return out
}

// tradingPartner is a trading partner by code and name, by its id when the
// API names neither, "" for none.
func tradingPartner(tp gen.OptTradingPartner) string {
	v, ok := tp.Get()
	if !ok {
		return ""
	}
	if text := spaced(v.Code.Or(""), v.Name.Or("")); text != "" {
		return text
	}
	return v.ID.String()
}

// spaced joins a code and a name that are given.
func spaced(code, name string) string {
	if code == "" || name == "" {
		return code + name
	}
	return code + " " + name
}

// optionalAccount is a company account by number and name, nil for none.
func optionalAccount(a gen.OptAssetAccountRef) *ui.ConsolAccount {
	if v, ok := a.Get(); ok {
		return &ui.ConsolAccount{Number: v.Number, Name: v.Name}
	}
	return nil
}

// optionalAmount is an optional amount, nil for none.
func optionalAmount(m gen.OptMoney) *ui.Money {
	if v, ok := m.Get(); ok {
		out := moneyOf(v)
		return &out
	}
	return nil
}

// consolBalances reads a page of the run's translated balances as the
// filters ask (listConsolidationBalances), with the API's totals over
// the filter. ok is false when the answer is already written; a refusal
// is shown in the balances' place.
func (s *Server) consolBalances(w http.ResponseWriter, r *http.Request, p *person, m me, run gen.ConsolidationRun, q url.Values) (*ui.ConsolBalanceList, bool) {
	b := &ui.ConsolBalanceList{Kind: q.Get(ui.FieldBalanceKind), GroupAccount: q.Get(ui.FieldGroupAccount), Companies: []ui.Option{}}
	for _, mb := range run.Members {
		b.Companies = append(b.Companies, ui.Option{Value: mb.LegalEntityID.String(), Text: mb.CompanyCode + " " + mb.CompanyName,
			Selected: mb.LegalEntityID.String() == q.Get(ui.FieldCompany)})
	}
	params := gen.ListConsolidationBalancesParams{ID: run.ID, PageSize: gen.NewOptInt32(consolidationPageSize)}
	if v := q.Get(ui.FieldCompany); v != "" {
		id, err := uuid.Parse(v)
		b.Invalid = err != nil
		params.LegalEntityID = gen.NewOptUUID(id)
	}
	if b.GroupAccount != "" && !groupAccountNumber.MatchString(b.GroupAccount) {
		b.Invalid = true
	}
	if b.Invalid {
		return b, true
	}
	setString(&params.Kind, b.Kind)
	setString(&params.GroupAccount, b.GroupAccount)
	setString(&params.PageToken, q.Get("page"))
	res, err := s.API.ListConsolidationBalances(r.Context(), params)
	page, ok := res.(*gen.ConsolidationBalancePage)
	if !ok {
		b.Error, ok = s.inPlace(w, r, p, m, i18n.ConsolProblems, "listConsolidationBalances", res, err, i18n.ConsolRefusedTitle, "balances-refusal")
		return b, ok
	}
	for _, row := range page.Items {
		b.Rows = append(b.Rows, ui.ConsolBalance{Company: row.CompanyCode, CompanyName: row.CompanyName, Kind: labelOf(consolKinds, row.Kind),
			GroupAccount: ui.ConsolAccount{Number: row.GroupAccount.Number, Name: row.GroupAccount.Name}, Account: optionalAccount(row.Account),
			Partner: tradingPartner(row.TradingPartner), Local: optionalAmount(row.AmountLc), Booked: optionalAmount(row.AmountGcBooked),
			Group: moneyOf(row.AmountGc), Rate: row.ClosingRate.Or("")})
	}
	for _, l := range page.Totals.Local {
		b.Locals = append(b.Locals, moneyOf(l))
	}
	b.Booked, b.Group = moneyOf(page.Totals.GroupBooked), moneyOf(page.Totals.Group)
	if next := page.NextPageToken.Or(""); next != "" {
		b.More = consolRunPath(run.ID) + "?" + with(without(q, "done"), "page", next).Encode()
	}
	return b, true
}

// consolEntryList reads a page of the run's elimination entries of the
// kind asked for (listConsolidationEntries), with the API's totals by
// kind. ok is false when the answer is already written; a refusal is
// shown in the entries' place.
func (s *Server) consolEntryList(w http.ResponseWriter, r *http.Request, p *person, m me, run gen.ConsolidationRun, q url.Values) (*ui.ConsolEntryList, bool) {
	e := &ui.ConsolEntryList{Kind: q.Get(ui.FieldBalanceKind)}
	params := gen.ListConsolidationEntriesParams{ID: run.ID, PageSize: gen.NewOptInt32(consolidationPageSize)}
	setString(&params.Kind, e.Kind)
	setString(&params.PageToken, q.Get("page"))
	res, err := s.API.ListConsolidationEntries(r.Context(), params)
	page, ok := res.(*gen.ConsolidationEntryPage)
	if !ok {
		e.Error, ok = s.inPlace(w, r, p, m, i18n.ConsolProblems, "listConsolidationEntries", res, err, i18n.ConsolRefusedTitle, "entries-refusal")
		return e, ok
	}
	for _, en := range page.Items {
		v := ui.ConsolEntry{Number: en.EntryNo, Kind: labelOf(consolEntries, en.Kind), Company: spaced(en.CompanyCode, en.CompanyName),
			Partner: tradingPartner(en.Partner), Debits: moneyOf(en.Debits)}
		if el, ok := en.Elimination.Get(); ok {
			v.Elimination = spaced(el.Code, el.Name)
		}
		for _, l := range en.Lines {
			v.Lines = append(v.Lines, ui.ConsolEntryLine{Line: l.LineNo, GroupAccount: ui.ConsolAccount{Number: l.GroupAccount.Number, Name: l.GroupAccount.Name},
				Company: spaced(l.CompanyCode.Or(""), l.CompanyName.Or("")), Account: optionalAccount(l.Account), Partner: tradingPartner(l.TradingPartner),
				Component: l.Component.Or(""), Amount: moneyOf(l.Amount)})
		}
		e.Entries = append(e.Entries, v)
	}
	for _, t := range page.Totals {
		e.Totals = append(e.Totals, ui.ConsolEntryTotal{Kind: labelOf(consolEntries, t.Kind), Count: t.Count, Debits: moneyOf(t.Debits)})
	}
	if next := page.NextPageToken.Or(""); next != "" {
		e.More = consolRunPath(run.ID) + "?" + with(without(q, "done"), "page", next).Encode()
	}
	return e, true
}

// decideConsolidation takes the decision verb on the run: its
// finalization or its discarding, each with the run's ETag as If-Match
// and the form's idempotency key. Done, the run's page says so; refused,
// it is rendered again, fresh from the API, with the refusal.
func (s *Server) decideConsolidation(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, consolRunPath(id), i18n.ConsolBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var res any
		done := "finalized"
		if verb == ui.ConsolFinalize {
			res, err = s.API.FinalizeConsolidationRun(r.Context(), gen.FinalizeConsolidationRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else { // ui.ConsolDiscard: the routes are the verbs of consolRunOps
			done = "discarded"
			res, err = s.API.DiscardConsolidationRun(r.Context(), gen.DiscardConsolidationRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.DiscardConsolidationRunOKHeaders); ok {
			http.Redirect(w, r, consolRunPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, consolRunOps[verb].ID, res, err); show {
			s.showConsolidationRun(w, r, p, m, id, int(prob.Status), explainIn(i18n.ConsolProblems, i18n.ConsolRunRefusedTitle, prob, m))
		}
	}
}
