package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// masterdataComponents are the lane masterdata's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func masterdataComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Accounts":           Accounts(signedIn(), accountList(true)),
		"accounts plain":     accountsPage(accountList(false)),
		"accounts invalid":   accountsPage(AccountList{Invalid: true}),
		"accounts refused":   accountsPage(AccountList{Refusal: &r}),
		"Account":            Account(signedIn(), accountPageOf(true)),
		"account plain":      accountDocument(accountPageOf(false)),
		"balances invalid":   balancesCard(AccountBalances{Invalid: true}),
		"balances refused":   balancesCard(AccountBalances{Refusal: &r}),
		"Rates":              Rates(signedIn(), rateList(true)),
		"rates plain":        ratesPage(rateList(false)),
		"rates refused":      ratesPage(RateList{Refusal: &r}),
		"RateNew":            RateNew(signedIn(), rateFormOf(true)),
		"rate form plain":    rateFormPage(rateFormOf(false)),
		"rate form barred":   rateFormPage(RateForm{Barred: true}),
		"Companies":          Companies(signedIn(), companyList()),
		"companies refused":  companiesPage(CompanyList{Refusal: &r}),
		"Company":            Company(signedIn(), companyPageOf(true)),
		"company plain":      companyDocument(companyPageOf(false)),
		"company no ledgers": companyDocument(CompanyPage{Ledgers: []CompanyLedger{}}),
	}
}

// accountList is the accounts' list: everything, or a page of one account
// whose companies could not be listed.
func accountList(full bool) AccountList {
	rows := []AccountRow{{Path: "/accounts/1", Number: "113100", Name: "Bank", Type: Label{Key: i18n.MasterTypeAsset}, Kind: Label{Key: i18n.MasterKindNone},
		Status: Label{Key: i18n.MasterStatusActive}, BalanceSheet: true}}
	if !full {
		return AccountList{Rows: rows}
	}
	rows = append(rows, AccountRow{Path: "/accounts/2", Number: "400000", Name: "Sales", Type: Label{Raw: "memo"}, Kind: Label{Raw: "bank"},
		Status: Label{Key: i18n.MasterStatusBlocked}}, AccountRow{Path: "/accounts/3", Number: "9", Status: Label{Raw: "draft"}})
	return AccountList{Filters: AccountFilters{Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Number: "113100", Status: "blocked"},
		Rows: rows, More: "/accounts?page=t"}
}

// accountPageOf is an account: with settings and balances, or without
// either.
func accountPageOf(full bool) AccountPage {
	ap := AccountPage{Number: "113100", Name: "Bank", Type: Label{Key: i18n.MasterTypeAsset}, Kind: Label{Key: i18n.MasterKindNone},
		Status: Label{Key: i18n.MasterStatusInactive}, UpdatedAt: day}
	if !full {
		return ap
	}
	ap.BalanceSheet = true
	ap.Settings = []AccountSetting{{Company: "Acme GmbH", PostingBlocked: true, OpenItems: true, Keys: []string{"BSX", "WRX"}}, {Company: "Acme Inc"}}
	m := Money{Amount: "1284330.00", Currency: "EUR"}
	ap.Balances = &AccountBalances{Filters: LedgerFilters{Action: "/accounts/1", Companies: []Option{{Value: "c1", Text: "Acme"}}, Year: "2026"},
		Rows: []AccountBalanceRow{{Entries: "/reports/trial-balance/entries?x=1", Year: 2026, Period: 3, Currency: "EUR", Debit: m, Credit: m, DebitLC: m, CreditLC: m}},
		More: "/accounts/1?page=t"}
	return ap
}

// rateList is the rates' list: everything, or a page of one rate for a
// person who may not record rates.
func rateList(full bool) RateList {
	rows := []RateRow{{Type: Label{Key: i18n.MasterRateAverage}, From: "EUR", To: "USD", ValidFrom: day, Rate: "1.083400000000", Source: "ECB", RecordedAt: day,
		RecordedBy: Name{Text: "Avery"}}}
	if !full {
		return RateList{Rows: rows}
	}
	rows = append(rows, RateRow{Type: Label{Raw: "spot"}, From: "USD", To: "AED", Rate: "3.6725", RecordedBy: Name{Text: "Rates", Agent: true}})
	return RateList{Filters: RateFilters{Type: "average", From: "EU", To: "USD", ValidOn: "x", FromError: i18n.MasterCurrencyInvalid,
		ValidError: i18n.FilterDateInvalid}, Rows: rows, More: "/exchange-rates?page=t", New: RateNewPath, Done: true}
}

// rateFormOf is the rate form: holding what was sent, wrong and refused,
// or empty.
func rateFormOf(full bool) RateForm {
	if !full {
		return RateForm{CSRF: "c", Key: "k"}
	}
	r := refusal()
	return RateForm{CSRF: "c", Key: "k", Type: "planning", From: "EUR", To: "EUR", ValidFrom: "2026-03-10", Rate: "1,08", Source: "ECB",
		Errors: map[string]i18n.Key{FieldRate: i18n.MasterRateInvalid}, Refusal: &r}
}

// companyList is the companies' list filtered by status.
func companyList() CompanyList {
	return CompanyList{Status: "active", More: "/companies?page=t", Rows: []CompanyRow{
		{Path: "/companies/1", Code: "2000", Name: "Acme GmbH", Country: "DE", Currency: "EUR", Status: Label{Key: i18n.MasterStatusActive}}}}
}

// companyPageOf is a company: with its day, ledgers and the way to its
// accounts, or what a person who reads companies alone sees.
func companyPageOf(full bool) CompanyPage {
	cp := CompanyPage{Code: "2000", Name: "Acme GmbH", Country: "DE", Currency: "EUR", Status: Label{Key: i18n.MasterStatusActive}, UpdatedAt: day}
	if !full {
		return cp
	}
	cp.Today, cp.Accounts = &CompanyDay{Date: day, Zone: "Europe/Berlin"}, "/accounts?legal_entity_id=1"
	cp.Ledgers = []CompanyLedger{{Code: "0L", Name: "Leading ledger", Principle: "IFRS", Leading: true}, {Code: "2L", Name: "Local", Principle: "HGB"}}
	return cp
}

// renderMaster is the component's markup in English.
func renderMaster(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(locale(t), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestMasterdataViews: what the lane's views hold to: a rate is written
// with every digit the API returned, grouped by no float; the rate form
// posts the CSRF token and its idempotency key and keeps what was sent;
// an account's balance rows link to its entries; a person who may not
// record rates is offered neither the button nor the form; a company
// page without a day or ledgers shows neither.
func TestMasterdataViews(t *testing.T) {
	for name, tc := range map[string]struct {
		view     templ.Component
		holds    []string
		holdsNot []string
	}{
		"rates": {ratesPage(rateList(true)), []string{"1.083400000000", "3.6725", "spot", `href="/exchange-rates/new"`, "The exchange rate is recorded.",
			"Enter the currency as three letters", `href="/exchange-rates?page=t"`}, nil},
		"rates for a reader": {ratesPage(rateList(false)), []string{"1.083400000000"}, []string{`href="/exchange-rates/new"`, "The exchange rate is recorded."}},
		"rate form": {rateFormPage(rateFormOf(true)), []string{`action="/exchange-rates/new"`, `name="csrf_token" type="hidden" value="c"`, `name="idempotency_key" type="hidden" value="k"`,
			`value="1,08"`, "Enter the rate as a number with a point", "identity.sod_conflict", `<option selected value="planning">`}, []string{"if_match"}},
		"rate form barred": {rateFormPage(RateForm{Barred: true}), []string{"You may read exchange rates but not record them."}, []string{"<form"}},
		"accounts": {accountsPage(accountList(true)), []string{`href="/accounts/1"`, "113100", "Balance sheet", "Profit and loss", "memo", "draft", "Blocked",
			`href="/accounts?page=t"`, `<option selected value="blocked">`}, nil},
		"account": {accountDocument(accountPageOf(true)), []string{"113100", "Acme GmbH", "BSX", "WRX", "Managed as open items", "Not managed",
			`href="/reports/trial-balance/entries?x=1"`, "Period 3 of 2026", "1,284,330.00", `action="/accounts/1"`}, nil},
		"account for a reader of accounts": {accountDocument(accountPageOf(false)), []string{"No company you can see has settings"}, []string{"Balances"}},
		"company": {companyDocument(companyPageOf(true)), []string{"2000", "Acme GmbH", "Europe/Berlin", "Leading ledger", "Parallel ledger", "HGB",
			`href="/accounts?legal_entity_id=1"`}, nil},
		"company plain":      {companyDocument(companyPageOf(false)), []string{"Acme GmbH"}, []string{"Time zone", "Ledgers the company keeps", "/accounts"}},
		"company no ledgers": {companyDocument(CompanyPage{Ledgers: []CompanyLedger{}}), []string{"The company keeps no ledger you can see."}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := renderMaster(t, tc.view)
			for _, want := range tc.holds {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q, want it in the page", want)
				}
			}
			for _, not := range tc.holdsNot {
				if strings.Contains(got, not) {
					t.Errorf("got %q in the page, want none", not)
				}
			}
		})
	}
}
