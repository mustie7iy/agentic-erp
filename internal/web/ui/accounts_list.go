package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Accounts is the chart of accounts (batch 117, ADR-0085) on the list
// template: the accounts by number, filtered by company, number and
// status in a plain GET form, each linked to its page. Accounts are read
// only here: they change through the configuration.
func Accounts(s Shell, l AccountList) templ.Component {
	return Screen(s, accountsPage(l))
}

// accountsPage fills the list.
func accountsPage(l AccountList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.MasterAccountsTitle), Sub: ds.M(i18n.MasterAccountsLead)}, Filters: accountFilters(l.Filters)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MasterAccountsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = accountsTable(l)
	}
	return p
}

// accountFilters are the list's filters; the companies are not offered
// when they could not be listed.
func accountFilters(f AccountFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: AccountsPath, Clear: AccountsPath}
	if f.Companies != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "accounts-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append(all, options(f.Companies)...)})
	}
	bar.Fields = append(bar.Fields,
		ds.Field{ID: "accounts-number", Name: FieldNumber, Label: ds.M(i18n.MasterAccountNumber), Help: ds.M(i18n.MasterAccountNumberHint), Value: f.Number,
			Code: true, Attrs: templ.Attributes{"translate": "no", "maxlength": "10"}},
		statusField("accounts-status", f.Status))
	return bar
}

// statusField is a list's choice of lifecycle status: every status, then
// those the catalog names.
func statusField(id, chosen string) ds.Field {
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldStatus, Label: ds.M(i18n.MasterStatus), Options: choices(i18n.MasterStatusAll, Lifecycle, chosen)}
}

// choices are an enumeration's values to choose from after the choice of
// none (every status, every rate type; "": no such choice).
func choices(none i18n.Key, of []EnumValue, chosen string) []ds.Option {
	var out []ds.Option
	if none != "" {
		out = append(out, ds.Option{Value: "", Label: ds.M(none)})
	}
	for _, c := range of {
		out = append(out, ds.Option{Value: c.Value, Label: ds.M(c.Label), Selected: c.Value == chosen})
	}
	return out
}

// accountsTable is a page of accounts.
func accountsTable(l AccountList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MasterAccountsCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.MasterAccountNumber)}, {Label: ds.M(i18n.MasterName)}, {Label: ds.M(i18n.MasterAccountType)},
			{Label: ds.M(i18n.MasterAccountStatement)}, {Label: ds.M(i18n.MasterAccountKind)}, {Label: ds.M(i18n.MasterStatus)}},
		Empty:      ds.Empty{Icon: "notebook", Title: ds.M(i18n.MasterAccountsEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), ds.Data(r.Name), labelMsg(r.Type), statement(r.BalanceSheet), labelMsg(r.Kind), masterStatus(r.Status),
		}})
	}
	return t
}

// statement is the statement an account belongs to, as the API derives it.
func statement(balanceSheet bool) ds.Msg {
	if balanceSheet {
		return ds.M(i18n.MasterBalanceSheet)
	}
	return ds.M(i18n.MasterProfitLoss)
}

// masterStatus is an account's or a company's lifecycle status as a tag:
// its word, and a tone beside it.
func masterStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.MasterStatusActive:
		return labelTag(l, ds.Success)
	case i18n.MasterStatusBlocked:
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// Account is one account on the document template: what it is in the
// header, its settings in each company the person sees, and its period
// totals in a company, ledger and fiscal year, each linked to the
// account's entries of the period. The figures are the API's.
func Account(s Shell, ap AccountPage) templ.Component {
	return Screen(s, accountDocument(ap))
}

// accountDocument fills the document.
func accountDocument(ap AccountPage) ds.DocumentPage {
	body := []templ.Component{ds.Card{Title: ds.M(i18n.MasterSettingsTitle), Body: settingsTable(ap.Settings)}}
	if ap.Balances != nil {
		body = append(body, balancesCard(*ap.Balances))
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MasterNavAccounts), Href: AccountsPath}, {Label: ds.M(i18n.MasterAccountTitle)}},
			Title:      ds.M(i18n.MasterAccountTitle), Code: ap.Number, Status: masterStatus(ap.Status),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.MasterName), Value: ds.Data(ap.Name)},
				{Label: ds.M(i18n.MasterAccountType), Value: labelMsg(ap.Type)},
				{Label: ds.M(i18n.MasterAccountStatement), Value: statement(ap.BalanceSheet)},
				{Label: ds.M(i18n.MasterAccountKind), Value: labelMsg(ap.Kind)},
				{Label: ds.M(i18n.MasterUpdated), Value: ds.Date(ap.UpdatedAt.UTC())},
			}},
		},
		Body: ds.Group(body...),
	}
}

// settingsTable are the account's settings, a company a row.
func settingsTable(settings []AccountSetting) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MasterSettingsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.FilterCompany)}, {Label: ds.M(i18n.MasterSettingPosting)}, {Label: ds.M(i18n.MasterSettingOpenItems)},
			{Label: ds.M(i18n.MasterSettingKeys)}},
		Empty: ds.Empty{Icon: "building", Title: ds.M(i18n.MasterSettingsEmpty)},
	}
	for _, st := range settings {
		posting := ds.Tag{Label: ds.M(i18n.MasterPostingAllowed), Tone: ds.Success}
		if st.PostingBlocked {
			posting = ds.Tag{Label: ds.M(i18n.MasterPostingBlocked), Tone: ds.Danger}
		}
		open := ds.M(i18n.MasterOpenItemsNo)
		if st.OpenItems {
			open = ds.M(i18n.MasterOpenItemsYes)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(st.Company), posting, open, keyCodes(st.Keys)}})
	}
	return t
}

// keyCodes are the keys that name the account (codes), or the word for
// none.
func keyCodes(list []string) templ.Component {
	if len(list) == 0 {
		return ds.M(i18n.LineNone)
	}
	return codes(list)
}

// balancesCard is the account's balances: the choice of company, ledger,
// year and period as a plain GET form on the account's own address, then
// the totals.
func balancesCard(b AccountBalances) ds.Card {
	body := []templ.Component{ds.Note{Body: ds.M(i18n.MasterBalancesLead), Muted: true}, ledgerFilters(b.Filters)}
	switch {
	case b.Invalid:
		body = append(body, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MasterBalancesRefused), Body: ds.M(i18n.FilterInvalid)})
	case b.Refusal != nil:
		body = append(body, RefusalMessage(*b.Refusal))
	default:
		body = append(body, accountBalances(b))
	}
	return ds.Card{Title: ds.M(i18n.MasterBalancesTitle), Body: ds.Group(body...)}
}

// accountBalances are the account's totals per period and transaction
// currency, the period linked to the entries behind it.
func accountBalances(b AccountBalances) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MasterBalancesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.BalancePeriod)}, {Label: ds.M(i18n.BalanceCurrency)}, {Label: ds.M(i18n.BalanceDebit), Numeric: true},
			{Label: ds.M(i18n.BalanceCredit), Numeric: true}, {Label: ds.M(i18n.BalanceDebitLC), Numeric: true}, {Label: ds.M(i18n.BalanceCreditLC), Numeric: true}},
		Empty:      ds.Empty{Title: ds.M(i18n.MasterBalancesEmpty)},
		Pagination: ds.Pagination{Next: b.More},
	}
	for _, r := range b.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Entries, Cells: []templ.Component{
			ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)), ds.Code(r.Currency),
			money(r.Debit), money(r.Credit), money(r.DebitLC), money(r.CreditLC),
		}})
	}
	return t
}
