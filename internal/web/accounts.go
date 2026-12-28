package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Finance master data: the accounts with their balances, the exchange rates and the companies (batch 117, lane masterdata; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the accounts' handlers; the
// exchange rates are in accounts_rates.go, the companies in
// accounts_companies.go. routes.go and operations.go already call both
// and need no further change. Accounts and companies are read only: they
// change through the configuration. Every figure is the API's.

// The permissions the lane's screens hide by, each its operation's
// x-permission.
const (
	permReadRates     = "ledger.rate.read"
	permMaintainRates = "ledger.rate.maintain"
)

// A list page of the lane shows masterPageSize rows.
const masterPageSize = 50

// masterdataRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) masterdataRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.AccountsPath, s.signedIn(s.accountList))
	route("GET "+ui.AccountsPath+"/{id}", s.signedIn(s.accountPage))
	route("GET "+ui.ExchangeRatesPath, s.signedIn(s.rateList))
	route("GET "+ui.RateNewPath, s.signedIn(s.rateNew))
	route("POST "+ui.RateNewPath, s.signedIn(s.csrf(s.rateCreate)))
	route("GET "+ui.CompaniesPath, s.signedIn(s.companyList))
	route("GET "+ui.CompaniesPath+"/{id}", s.signedIn(s.companyPage))
}

// masterdataScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. An account's
// page makes six reads: who the person is, the account, the companies,
// the ledgers, the company's day (when the address names no year) and
// the balances.
var masterdataScreens = map[string][]Operation{
	"GET /accounts": {opMe, opCompanies, opAccounts},
	"GET /accounts/{id}": {opMe, {ID: "getAccount", HiddenBy: permReadAccounts}, opCompanies, opLedgers, opToday,
		{ID: "listBalances", HiddenBy: permReadEntries}, opPickLists},
	"GET /exchange-rates":      {opMe, opPickList, {ID: "listExchangeRates", HiddenBy: permReadRates}, opNames},
	"GET /exchange-rates/new":  {opMe, opPickList},
	"POST /exchange-rates/new": {{ID: "createExchangeRate", HiddenBy: permMaintainRates}, opMe, opPickList},
	"GET /companies":           {opMe, opCompanies},
	"GET /companies/{id}":      {opMe, {ID: "getLegalEntity", HiddenBy: permReadCompanies}, opToday, opLedgers},
}

// The values of the lane's open enumerations the catalog names: the
// lifecycle statuses and rate types the filters offer (ui.Lifecycle,
// ui.RateTypes), an account's types and the subledgers it reconciles.
var (
	lifecycleStatuses = enumKeys(ui.Lifecycle)
	exchangeRateTypes = enumKeys(ui.RateTypes)
	accountTypes      = map[string]i18n.Key{"asset": i18n.MasterTypeAsset, "liability": i18n.MasterTypeLiability, "equity": i18n.MasterTypeEquity,
		"revenue": i18n.MasterTypeRevenue, "expense": i18n.MasterTypeExpense}
	accountKinds = map[string]i18n.Key{"none": i18n.MasterKindNone, "supplier": i18n.MasterKindSupplier, "customer": i18n.MasterKindCustomer,
		"asset": i18n.MasterKindAsset}
)

// enumKeys are an enumeration's names by value, for labelOf.
func enumKeys(values []ui.EnumValue) map[string]i18n.Key {
	out := make(map[string]i18n.Key, len(values))
	for _, v := range values {
		out[v.Value] = v.Label
	}
	return out
}

// accountPath is an account's page.
func accountPath(id uuid.UUID) string { return ui.AccountsPath + "/" + id.String() }

// accountList is the chart of accounts: a page of accounts by number, of
// the company, number and status the query names.
func (s *Server) accountList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AccountList{Filters: ui.AccountFilters{Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany)),
		Number: strings.TrimSpace(q.Get(ui.FieldNumber)), Status: q.Get(ui.FieldStatus)}}
	status := http.StatusOK
	if params, valid := accountParams(q, l.Filters); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListAccounts(r.Context(), params)
		page, isPage := res.(*gen.AccountPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listAccounts", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MasterProblems, i18n.MasterAccountsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = accountRows(page.Items)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.AccountsFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.Accounts(s.page(i18n.MasterAccountsTitle, ui.AccountsPath, p, m), l))
}

// accountParams are the API's filters the query asks for, and whether its
// company is an id and its number one an account can have.
func accountParams(q url.Values, f ui.AccountFilters) (gen.ListAccountsParams, bool) {
	params := gen.ListAccountsParams{PageSize: gen.NewOptInt32(masterPageSize), OrderBy: gen.NewOptString("number")}
	valid := len(f.Number) <= 10
	if v := q.Get(ui.FieldCompany); v != "" {
		id, err := uuid.Parse(v)
		valid = valid && err == nil
		params.LegalEntityID = gen.NewOptUUID(id)
	}
	if f.Number != "" {
		params.Number = gen.NewOptString(f.Number)
	}
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid
}

// accountRows are a page of accounts.
func accountRows(items []gen.Account) []ui.AccountRow {
	out := make([]ui.AccountRow, 0, len(items))
	for _, a := range items {
		out = append(out, ui.AccountRow{Path: accountPath(a.ID), Number: a.Number, Name: a.Name, Type: labelOf(accountTypes, a.AccountType),
			Kind: labelOf(accountKinds, a.ReconciliationKind), Status: labelOf(lifecycleStatuses, a.Status), BalanceSheet: a.IsBalanceSheet})
	}
	return out
}

// accountPage is one account: what it is, its settings per company and,
// for a person who may read entries and companies, its period totals.
func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetAccount(ctx, gen.GetAccountParams{ID: id})
	got, ok := res.(*gen.AccountHeaders)
	if !ok {
		s.masterRefused(w, r, p, m, "getAccount", res, err, i18n.MasterAccountTitle, i18n.MasterAccountRefused, ui.AccountsPath, i18n.MasterNavAccounts)
		return
	}
	a := got.Response
	companies := s.companies(ctx, m)
	ap := ui.AccountPage{Number: a.Number, Name: a.Name, Type: labelOf(accountTypes, a.AccountType), Kind: labelOf(accountKinds, a.ReconciliationKind),
		Status: labelOf(lifecycleStatuses, a.Status), BalanceSheet: a.IsBalanceSheet, UpdatedAt: a.UpdatedAt, Settings: accountSettings(a.CompanySettings, companies)}
	status := http.StatusOK
	if mayLedgerReports(m) { // the period totals are chosen by company, as the trial balance is
		if ap.Balances, status, ok = s.accountBalances(w, r, p, m, a.ID, balanceCompanies(a.CompanySettings, companies)); !ok {
			return
		}
	}
	s.render(w, r, status, ui.Account(s.page(i18n.MasterAccountTitle, ui.AccountsPath, p, m), ap))
}

// accountSettings are the account's settings in each company, the
// company by name, by its id where the person may not read companies.
func accountSettings(settings []gen.CompanyAccountSettings, companies map[uuid.UUID]string) []ui.AccountSetting {
	out := make([]ui.AccountSetting, 0, len(settings))
	for _, st := range settings {
		name, named := companies[st.LegalEntityID]
		if !named {
			name = st.LegalEntityID.String()
		}
		out = append(out, ui.AccountSetting{Company: name, PostingBlocked: st.IsPostingBlocked, OpenItems: st.IsOpenItemManaged, Keys: st.DeterminationKeys})
	}
	return out
}

// balanceCompanies are the companies an account's balances are offered
// for: those it has settings in, as the API returns them, since an
// account posts only in the companies of its chart; every company the
// person sees when it names none of them.
func balanceCompanies(settings []gen.CompanyAccountSettings, companies map[uuid.UUID]string) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, st := range settings {
		if name, ok := companies[st.LegalEntityID]; ok {
			out[st.LegalEntityID] = name
		}
	}
	if len(out) == 0 {
		return companies
	}
	return out
}

// accountBalances are the account's period totals (listBalances by
// account) in the company, ledger, year and period the query names: the
// first of its companies (balanceCompanies), the leading ledger and the year of the company's day
// until then, as the trial balance chooses them. ok is false when the
// page is already answered (the API is unavailable, or signs the person
// in again).
func (s *Server) accountBalances(w http.ResponseWriter, r *http.Request, p *person, m me, account uuid.UUID,
	companies map[uuid.UUID]string) (*ui.AccountBalances, int, bool) {
	ctx, q := r.Context(), r.URL.Query()
	b := &ui.AccountBalances{Filters: ui.LedgerFilters{Action: accountPath(account), Companies: companyOptions(companies, q.Get(ui.FieldCompany)),
		Ledgers: ledgerOptions(s.ledgers(ctx, m), q.Get(ui.FieldLedger))}}
	lq, valid := parseLedgerQuery(q, recentCompany(r), &b.Filters, s.yearOfCompany(ctx, m))
	s.ledgerPicks(ctx, m, q.Get(ui.FieldCompany), &b.Filters)
	switch {
	case !valid:
		b.Invalid = true
		return b, http.StatusBadRequest, true
	case b.Filters.YearError != "" || b.Filters.PeriodError != "":
		return b, http.StatusUnprocessableEntity, true
	}
	params := balanceParams(lq, reportPageSize, q.Get("page"))
	params.AccountID, params.OrderBy = gen.NewOptUUID(account), gen.NewOptString("fiscal_period")
	res, err := s.API.ListBalances(ctx, params)
	page, isPage := res.(*gen.BalancePage)
	if !isPage {
		prob, show := s.refusal(w, r, p, "listBalances", res, err)
		if !show {
			return nil, 0, false
		}
		b.Refusal = explainIn(i18n.MasterProblems, i18n.MasterBalancesRefused, prob, m)
		return b, int(prob.Status), true
	}
	b.Rows = accountBalanceRows(page.Items, lq, account)
	if next := page.NextPageToken.Or(""); next != "" {
		b.More = accountPath(account) + "?" + with(q, "page", next).Encode()
	}
	return b, http.StatusOK, true
}

// accountBalanceRows are a page of the account's totals, each linked to
// the account's entries of the row's period (the reports' page).
func accountBalanceRows(items []gen.Balance, lq ledgerQuery, account uuid.UUID) []ui.AccountBalanceRow {
	out := make([]ui.AccountBalanceRow, 0, len(items))
	for _, b := range items {
		q := lq.values()
		q.Set(ui.FieldAccount, account.String())
		q.Set(ui.FieldPeriod, strconv.Itoa(int(b.FiscalPeriod)))
		out = append(out, ui.AccountBalanceRow{Entries: ui.ReportFor(ui.AccountEntriesPath, q), Year: b.FiscalYear, Period: b.FiscalPeriod, Currency: b.Currency,
			Debit: moneyOf(b.Debit), Credit: moneyOf(b.Credit), DebitLC: moneyOf(b.DebitLc), CreditLC: moneyOf(b.CreditLc)})
	}
	return out
}

// masterRefused answers a document's first read that the API refused:
// not found, or the refusal on a page of its own under the list at back.
func (s *Server) masterRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, title, heading i18n.Key,
	back string, backText i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, back, p, m), heading, back, backText,
			*explainIn(i18n.MasterProblems, heading, prob, m)))
	}
}
