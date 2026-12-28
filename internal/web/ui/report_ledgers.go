package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ledgerFilters are a ledger report's choice of company, ledger, the
// ledger compared with, year (one of the company's fiscal years) and
// period (one of the year's, every period its empty choice); a choice
// that could not be listed is not offered.
func ledgerFilters(f LedgerFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: f.Action}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("report-company", FieldCompany, i18n.FilterCompany, f.Companies, ""))
	}
	if f.Ledgers != nil {
		bar.Fields = append(bar.Fields, reportSelect("report-ledger", FieldLedger, i18n.PeriodLedger, f.Ledgers, ""))
	}
	if f.Compare != nil {
		bar.Fields = append(bar.Fields, reportSelect("report-compare", FieldCompare, i18n.ReconCompareLedger, f.Compare, f.CompareError))
	}
	year := reportField("report-year", FieldYear, i18n.PeriodYear, i18n.PeriodYearHint, f.Year, f.YearError)
	period := reportField("report-period", FieldPeriod, i18n.ReportPeriod, i18n.ReportPeriodHint, f.Period, f.PeriodError)
	year.Attrs, period.Attrs = templ.Attributes{"inputmode": "numeric"}, templ.Attributes{"inputmode": "numeric"}
	bar.Fields = append(bar.Fields, filtered(year, f.Years.Choose(f.Year, false, "#report-company")),
		filtered(period, f.Periods.Filter(f.Period, i18n.InvoicesStatusAll)))
	return bar
}

// TrialBalance is a company's trial balance in a ledger and fiscal year
// (ADR-0052 §2, T73j): its totals per account, period and transaction
// currency, each account linked to its entries of the period (T73j2).
func TrialBalance(s Shell, tp TrialBalancePage) templ.Component {
	return Screen(s, trialBalancePage(tp))
}

// trialBalancePage fills the list.
func trialBalancePage(tp TrialBalancePage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.TrialBalanceTitle, i18n.TrialBalanceLead), Filters: ledgerFilters(tp.Filters)}
	switch {
	case tp.Invalid:
		p.Notice = reportInvalid()
	case tp.Refusal != nil:
		p.Notice = RefusalMessage(*tp.Refusal)
	default:
		p.Table = balancesTable(tp)
		if len(tp.Rows) > 0 {
			p.Toolbar = reportDownload(tp.CSV)
		}
	}
	return p
}

// balancesTable is a page of the trial balance's totals: an account's of
// a period in a currency, the account linked to its entries of the period
// (the row's period and currency are the link's context, WCAG 2.4.4).
func balancesTable(tp TrialBalancePage) ds.Table {
	t := reportTable(i18n.TrialBalanceTitle, i18n.TrialBalanceEmpty, tp.More,
		reportCol(i18n.BalanceAccount), reportCol(i18n.BalancePeriod), reportCol(i18n.BalanceCurrency),
		reportNum(i18n.BalanceDebit), reportNum(i18n.BalanceCredit), reportNum(i18n.BalanceDebitLC), reportNum(i18n.BalanceCreditLC))
	for _, r := range tp.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Entries, Cells: []templ.Component{
			ds.Code(r.Account), number(int64(r.Period)), ds.Code(r.Currency),
			money(r.Debit), money(r.Credit), money(r.DebitLC), money(r.CreditLC),
		}})
	}
	return t
}

// AccountEntries is a trial balance account's entries in a period
// (ADR-0052 §2, T73j2): the lines on the account, each linked to its
// entry.
func AccountEntries(s Shell, ap AccountEntriesPage) templ.Component {
	return Screen(s, accountEntriesPage(ap))
}

// accountEntriesPage fills the list: the way back is the trial balance
// the account was opened from.
func accountEntriesPage(ap AccountEntriesPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.AccountEntriesTitle, i18n.AccountEntriesLead, ds.Crumb{Label: ds.M(i18n.TrialBalanceTitle), Href: ap.Back})}
	if ap.Invalid {
		p.Notice = reportInvalid()
		return p
	}
	p.Header.Facts = accountEntriesFacts(ap)
	if ap.Refusal != nil {
		p.Notice = RefusalMessage(*ap.Refusal)
		return p
	}
	p.Table = accountEntriesTable(ap)
	return p
}

// accountEntriesFacts say whose entries these are: the account, the
// ledger when the address names one, the year and the period when it is
// not the whole year.
func accountEntriesFacts(ap AccountEntriesPage) ds.Facts {
	facts := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.BalanceAccount), Value: ds.Code(ap.Account)}}}
	if ap.Ledger != "" {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.PeriodLedger), Value: ds.Code(ap.Ledger)})
	}
	facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.PeriodYear), Value: ds.Code(ap.Year)})
	if ap.Period != "" {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.BalancePeriod), Value: ds.Code(ap.Period)})
	}
	return facts
}

// accountEntriesTable is the lines on the account; their texts are data.
func accountEntriesTable(ap AccountEntriesPage) ds.Table {
	t := reportTable(i18n.AccountEntriesTitle, i18n.AccountEntriesEmpty, ap.More,
		reportCol(i18n.OpenItemDocument), reportCol(i18n.LineNo), reportCol(i18n.EntryPostingDate), reportCol(i18n.BalancePeriod),
		reportCol(i18n.AccountEntriesText), reportNum(i18n.EntryLineAmount), reportNum(i18n.EntryLineAmountLC))
	for _, r := range ap.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			reportEntry(r.Number, r.Entry), number(int64(r.Line)), ds.Date(r.Posting), number(int64(r.Period)), ds.Excerpt(r.Text),
			money(r.Amount), money(r.AmountLC),
		}})
	}
	return t
}

// LedgerRecon is the reconciliation of two ledgers of a company
// (ADR-0052 §2, ADR-0045, T73j): each ledger's trial balance check and
// the accounts that differ, each linked to the entries behind it.
func LedgerRecon(s Shell, lp LedgerReconPage) templ.Component {
	return Screen(s, ledgerReconPage(lp))
}

// ledgerReconPage fills the list: what cannot be reconciled is said in
// its place; a ledger compared with itself is said beside its field,
// and as a message where the ledgers could not be listed.
func ledgerReconPage(lp LedgerReconPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.LedgerReconTitle, i18n.LedgerReconLead), Filters: ledgerFilters(lp.Filters)}
	switch {
	case lp.Invalid:
		p.Notice = reportInvalid()
	case lp.Unknown:
		p.Notice = ds.Message{Tone: ds.Warning, Body: ds.M(i18n.CheckLedgerUnknown)}
	case lp.Single:
		p.Notice = ds.Message{Body: ds.M(i18n.CheckLedgerSingle)}
	case lp.Filters.CompareError != "":
		if lp.Filters.Compare == nil {
			p.Notice = ds.Message{Tone: ds.Danger, ID: "report-invalid", Title: ds.M(i18n.ReportRefusedTitle), Body: ds.M(lp.Filters.CompareError)}
		}
	case lp.Refusal != nil:
		p.Notice = RefusalMessage(*lp.Refusal)
	default:
		p.Notice, p.Table = ledgerTrials(lp), differencesReportTable(lp)
		if len(lp.Differences) > 0 {
			p.Toolbar = reportDownload(lp.CSV)
		}
	}
	return p
}

// ledgerTrials is the reconciliation's summary: the ledgers compared,
// whether there is anything to look at, and each ledger's trial balance
// check in local currency.
func ledgerTrials(lp LedgerReconPage) ds.Card {
	card := ds.Card{Title: ds.M(i18n.LedgerReconCompared, lp.Ledger, lp.Compare), Aside: reportChecked(len(lp.Differences) == 0 && balanced(lp.Trials))}
	if len(lp.Trials) == 0 {
		return card
	}
	t := ds.Table{Caption: ds.M(i18n.CheckTrialResult), Columns: []ds.Column{reportCol(i18n.CheckTrialLedger), reportNum(i18n.CheckTrialDebits),
		reportNum(i18n.CheckTrialCredits), reportCol(i18n.CheckTrialResult)}}
	for _, tb := range lp.Trials {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(tb.Ledger), money(tb.Debit), money(tb.Credit), trialStatus(tb.Balanced)}})
	}
	card.Body = t
	return card
}

// trialStatus is a ledger's trial balance check in words.
func trialStatus(ok bool) ds.Status {
	if ok {
		return ds.Status{Label: ds.M(i18n.CheckTrialBalanced), Tone: ds.Success}
	}
	return ds.Status{Label: ds.M(i18n.CheckTrialUnbalanced), Tone: ds.Danger}
}

// differencesReportTable is a page of the accounts whose balances differ
// between the ledgers, each linked to the entries behind its difference
// where they can be named.
func differencesReportTable(lp LedgerReconPage) ds.Table {
	t := reportTable(i18n.CheckLedgerTitle, i18n.CheckLedgerNone, lp.More,
		reportCol(i18n.DifferenceAccount), reportCol(i18n.DifferenceCurrency), reportNum(i18n.DifferenceBalance),
		reportNum(i18n.DifferenceCompare), reportNum(i18n.DifferenceAmount))
	t.Empty = ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.CheckLedgerNone)}
	for _, d := range lp.Differences {
		t.Rows = append(t.Rows, ds.Row{Href: d.Entries, Cells: []templ.Component{
			ds.Code(d.Account), ds.Code(d.Currency), money(d.Balance), money(d.Compare), money(d.Difference),
		}})
	}
	return t
}

// ReconEntries is the entries behind one account's difference between two
// ledgers (ADR-0045, T73j): each ledger's lines whose entry has no copy in
// the other, each linked to its entry.
func ReconEntries(s Shell, ep ReconEntriesPage) templ.Component {
	return Screen(s, reconEntriesPage(ep))
}

// reconEntriesPage fills the list: the way back is the reconciliation
// the difference was opened from.
func reconEntriesPage(ep ReconEntriesPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.ReconEntriesTitle, i18n.ReconEntriesLead, ds.Crumb{Label: ds.M(i18n.LedgerReconTitle), Href: ep.Back})}
	if ep.Invalid {
		p.Notice = reportInvalid()
		return p
	}
	p.Header.Facts = ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.DifferenceAccount), Value: ds.Code(ep.Account)}, {Label: ds.M(i18n.DifferenceCurrency), Value: ds.Code(ep.Currency)},
		{Label: ds.M(i18n.PeriodLedger), Value: ds.Code(ep.Ledger)}, {Label: ds.M(i18n.ReconCompareLedger), Value: ds.Code(ep.Compare)},
	}}
	if ep.Refusal != nil {
		p.Notice = RefusalMessage(*ep.Refusal)
		return p
	}
	p.Table = reconEntriesTable(ep)
	return p
}

// reconEntriesTable is the lines behind a difference.
func reconEntriesTable(ep ReconEntriesPage) ds.Table {
	t := reportTable(i18n.ReconEntriesTitle, i18n.ReconEntriesEmpty, ep.More,
		reportCol(i18n.PeriodLedger), reportCol(i18n.OpenItemDocument), reportCol(i18n.LineNo), reportCol(i18n.EntryPostingDate),
		reportCol(i18n.BalancePeriod), reportNum(i18n.EntryLineAmount), reportNum(i18n.EntryLineAmountLC))
	for _, r := range ep.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			ds.Code(r.Ledger), reportEntry(r.Number, r.Entry), number(int64(r.Line)), ds.Date(r.Posting), number(int64(r.Period)),
			money(r.Amount), money(r.AmountLC),
		}})
	}
	return t
}
