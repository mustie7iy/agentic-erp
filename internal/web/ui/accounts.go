package ui

// Finance master data: the accounts with their balances, the exchange rates and the companies (batch 117, lane masterdata; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Master.

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// AccountsPath is the accounts' list.
const AccountsPath = "/accounts"

// ExchangeRatesPath is the exchange rates' list.
const ExchangeRatesPath = "/exchange-rates"

// CompaniesPath is the companies' list.
const CompaniesPath = "/companies"

// CompanyPath is a company's page (Finance's; batch 123 scaffold: the
// org units' and the users' pages link to it, and the companies' writes
// are under it).
func CompanyPath(id string) string { return CompaniesPath + "/" + id }

// RateNewPath is the form that records an exchange rate, and where it is
// posted.
const RateNewPath = ExchangeRatesPath + "/new"

// AccountsFor, RatesFor and CompaniesFor are the lists with the query, ""
// values left out.
func AccountsFor(q url.Values) string  { return listPath(AccountsPath, q) }
func RatesFor(q url.Values) string     { return listPath(ExchangeRatesPath, q) }
func CompaniesFor(q url.Values) string { return listPath(CompaniesPath, q) }

// The lists' filters and the rate form's fields besides FieldCompany and
// FieldStatus: the API's own names.
const (
	FieldNumber       = "number"
	FieldRateType     = "rate_type"
	FieldFromCurrency = "from_currency"
	FieldToCurrency   = "to_currency"
	FieldValidOn      = "valid_on"
	FieldValidFrom    = "valid_from"
	FieldRate         = "rate"
	FieldSource       = "source"
)

// EnumValue is a value of an open enumeration the catalog names.
type EnumValue struct {
	Value string
	Label i18n.Key
}

// The enumerations the lane's filters and forms offer, in their order:
// an account's and a company's lifecycle statuses, and the rate types.
// The API's lists are open: a value not here is shown as it is.
var (
	Lifecycle = []EnumValue{{"active", i18n.MasterStatusActive}, {"blocked", i18n.MasterStatusBlocked}, {"inactive", i18n.MasterStatusInactive}}
	RateTypes = []EnumValue{{"average", i18n.MasterRateAverage}, {"bank_buying", i18n.MasterRateBankBuying},
		{"bank_selling", i18n.MasterRateBankSelling}, {"planning", i18n.MasterRatePlanning}}
)

// AccountFilters are the accounts' filters as chosen: the company whose
// accounts are listed (none: every chart's), a number and a status.
type AccountFilters struct {
	Companies []Option // nil: the companies could not be listed, so no choice is offered
	Number    string
	Status    string
}

// AccountRow is one account of the list.
type AccountRow struct {
	Path, Number, Name string
	Type, Kind, Status Label
	BalanceSheet       bool
}

// AccountList is a page of accounts by number, with the next page's path
// and the API's refusal.
type AccountList struct {
	Filters AccountFilters
	Rows    []AccountRow
	More    string
	Refusal *Refusal
	Invalid bool
}

// AccountSetting is an account's settings in one company.
type AccountSetting struct {
	Company                   string
	PostingBlocked, OpenItems bool
	Keys                      []string // the account determination keys that name it
}

// AccountBalanceRow is the account's totals of a period in a transaction
// currency, linked to its entries of the period.
type AccountBalanceRow struct {
	Entries                          string
	Year, Period                     int32
	Currency                         string
	Debit, Credit, DebitLC, CreditLC Money
}

// AccountBalances are the account's period totals in a company, ledger
// and fiscal year, as the API returns them: the workspace adds none.
type AccountBalances struct {
	Filters LedgerFilters
	Rows    []AccountBalanceRow
	More    string
	Refusal *Refusal
	Invalid bool
}

// AccountPage is one account: what it is, its settings per company and,
// for a person who may read entries, its balances.
type AccountPage struct {
	Number, Name       string
	Type, Kind, Status Label
	BalanceSheet       bool
	UpdatedAt          time.Time
	Settings           []AccountSetting
	Balances           *AccountBalances // nil: the person may not read entries
}

// RateFilters are the rates' filters as typed, and what is wrong with
// each.
type RateFilters struct {
	Type, From, To, ValidOn        string
	FromError, ToError, ValidError i18n.Key
	Currency                       Lookup // the currencies both filters list
}

// RateRow is one exchange rate: the rate is the API's decimal string.
type RateRow struct {
	Type       Label
	From, To   string
	ValidFrom  time.Time
	Rate       string
	Source     string
	RecordedAt time.Time
	RecordedBy Name
}

// RateList is a page of exchange rates, the newest first.
type RateList struct {
	Filters RateFilters
	Rows    []RateRow
	More    string
	New     string // the form's path; "" when the person may not record rates
	Done    bool   // a rate was just recorded
	Refusal *Refusal
}

// RateForm is the form that records a rate, holding what was sent and
// what is wrong with it by field.
type RateForm struct {
	CSRF, Key                               string
	Type, From, To, ValidFrom, Rate, Source string
	Errors                                  map[string]i18n.Key
	Refusal                                 *Refusal
	Barred                                  bool   // the person may not record rates: no form
	Currency                                Lookup // the currencies both of the pair's fields list
}

// CompanyRow is one company of the list.
type CompanyRow struct {
	Path, Code, Name, Country, Currency string
	Status                              Label
}

// CompanyList is a page of companies by code.
type CompanyList struct {
	Status  string
	Rows    []CompanyRow
	More    string
	Refusal *Refusal
}

// CompanyLedger is a ledger a company keeps.
type CompanyLedger struct {
	Code, Name, Principle string
	Leading               bool
}

// CompanyDay is the company's date today and the time zone it is in.
type CompanyDay struct {
	Date time.Time
	Zone string
}

// CompanyPage is one company, read only: what the API returns of it.
type CompanyPage struct {
	Code, Name, Country, Currency string
	Status                        Label
	UpdatedAt                     time.Time
	Today                         *CompanyDay     // nil: the API did not tell it
	Ledgers                       []CompanyLedger // nil: the person may not list ledgers, or they could not be read
	Accounts                      string          // the company's accounts; "" when the person may not read accounts
}
