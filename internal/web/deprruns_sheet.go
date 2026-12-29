package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The asset history sheet (ADR-0057 §9, T57i; IAS 16.73(d), (e)) of a
// company, ledger and fiscal year, by class or by asset, its CSV
// download, and the report of what invoices expensed on asset purchase
// order items (ADR-0057 §6). Every amount is the API's, in the company's
// currency, and every total the API's: the page sums nothing.

// deprRunSheetQuery is a sheet's or a report's company and year from the
// address, with the sheet's ledger, rows and class; the company's year
// today until one is typed, and the default company (defaultCompany)
// until one is chosen.
type deprRunSheetQuery struct {
	company      uuid.UUID
	ledger       gen.OptUUID
	year         int32
	group, class string
	values       url.Values
}

// deprRunSheetFilters reads a report's filters from the address into f,
// with the fiscal years its year is chosen from (the company's, or
// those of the companies offered): what is wrong with them is said on
// f; ok is false then, or when no company is chosen yet (nothing is
// read).
func (s *Server) deprRunSheetFilters(ctx context.Context, m me, q url.Values, recent string, f *ui.DeprRunSheetFilters) (deprRunSheetQuery, bool) {
	companies := s.companies(ctx, m)
	f.Companies = companyOptions(companies, q.Get(ui.FieldCompany))
	f.Company = defaultCompanyIn(q, recent, f.Companies)
	f.Ledger, f.Class = q.Get(ui.FieldLedger), strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldDeprRunClass)))
	f.GroupBy, f.Year = q.Get(ui.FieldDeprRunGroup), strings.TrimSpace(q.Get(ui.FieldYear))
	if f.GroupBy != "asset" {
		f.GroupBy = "class"
	}
	f.Years = s.fiscalYears(ctx, m, f.Company, f.Companies)
	if f.Company == "" {
		return deprRunSheetQuery{}, false
	}
	return s.deprRunSheetQueryOf(ctx, m, f)
}

// deprRunSheetQueryOf is the query the filters name, with what is wrong
// with its company, ledger or year said on f.
func (s *Server) deprRunSheetQueryOf(ctx context.Context, m me, f *ui.DeprRunSheetFilters) (deprRunSheetQuery, bool) {
	company, ok := deprRunCompany(f.Company)
	if !ok {
		f.CompanyError = i18n.DeprRunCompanyNeeded
	}
	ledger, ok := idParam(f.Ledger)
	if !ok {
		f.CompanyError = i18n.FilterInvalid
	}
	if f.Year == "" && f.CompanyError == "" {
		f.Year = s.year(ctx, m, f.Company)
	}
	year, yearErr := neededNumber(f.Year, 1900, 2999, i18n.DeprRunYearNeeded, i18n.DeprRunYearInvalid)
	f.YearError = yearErr
	sq := deprRunSheetQuery{company: company, ledger: ledger, year: year, group: f.GroupBy, class: f.Class,
		values: url.Values{ui.FieldCompany: {f.Company}, ui.FieldLedger: {f.Ledger}, ui.FieldYear: {f.Year}, ui.FieldDeprRunGroup: {f.GroupBy},
			ui.FieldDeprRunClass: {f.Class}}}
	return sq, f.CompanyError == "" && f.YearError == ""
}

// params are the sheet's query to the API: a page of pageSize rows from
// the token.
func (sq deprRunSheetQuery) params(pageSize int32, token string) gen.GetAssetHistorySheetParams {
	p := gen.GetAssetHistorySheetParams{LegalEntityID: sq.company, LedgerID: sq.ledger, FiscalYear: sq.year, GroupBy: gen.NewOptString(sq.group),
		PageSize: gen.NewOptInt32(pageSize)}
	setString(&p.Class, sq.class)
	setString(&p.PageToken, token)
	return p
}

// deprRunSheet is the asset history sheet: its filters and, for a
// company and year, the sheet's rows (a page of them by asset) and the
// API's totals.
func (s *Server) deprRunSheet(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	var v ui.DeprRunSheet
	v.Filters.Ledgers = ledgerOptions(s.ledgers(ctx, m), q.Get(ui.FieldLedger))
	sq, asked := s.deprRunSheetFilters(ctx, m, q, recentCompany(r), &v.Filters)
	v.Filters.Classes = listedOrTyped(s.lookupList(ctx, m, ui.LookupAssetClass, uuid.Nil))
	v.Expenses = ui.AssetOrderExpensesPath
	status := http.StatusOK
	if v.Filters.CompanyError != "" || v.Filters.YearError != "" {
		status = http.StatusBadRequest
	}
	if asked {
		res, err := s.API.GetAssetHistorySheet(ctx, sq.params(deprRunPageSize, q.Get(ui.FieldPage)))
		sheet, isSheet := res.(*gen.AssetHistorySheet)
		if !isSheet {
			prob, show := s.refusal(w, r, p, "getAssetHistorySheet", res, err)
			if !show {
				return
			}
			v.Refusal, status = explainIn(i18n.DeprRunProblems, i18n.DeprRunSheetRefused, prob, m), int(prob.Status)
		} else {
			deprRunSheetOf(&v, sheet, q, sq)
		}
	}
	s.render(w, r, status, ui.DeprRunSheetPage(s.page(i18n.DeprRunNavSheet, ui.AssetHistorySheetPath, p, m), v))
}

// deprRunSheetOf fills v with the sheet the API answered: what it is of,
// its rows, totals, next page, download and the way to the order
// expenses of the company and year (without a sheet, to the expenses'
// own filters).
func deprRunSheetOf(v *ui.DeprRunSheet, sheet *gen.AssetHistorySheet, q url.Values, sq deprRunSheetQuery) {
	v.Head = &ui.DeprRunSheetHead{Company: sheet.CompanyCode + " " + sheet.CompanyName, Ledger: deprRunLedgerText(sheet.LedgerCode, sheet.LedgerName),
		Currency: sheet.Currency, From: sheet.StartDate, To: sheet.EndDate}
	v.ByAsset = sheet.GroupBy == "asset"
	v.Totals = deprRunValuesOf(sheet.Totals)
	for _, row := range sheet.Items {
		v.Rows = append(v.Rows, deprRunSheetRowOf(row))
	}
	v.More = nextList(ui.AssetHistorySheetFor, q, sheet.NextPageToken)
	v.CSV = ui.AssetHistorySheetCSVFor(sq.values)
	v.Expenses = ui.AssetOrderExpensesFor(url.Values{ui.FieldCompany: {sq.company.String()}, ui.FieldYear: {strconv.Itoa(int(sq.year))}})
}

// deprRunSheetRowOf is a row of the sheet: an asset's by its number and
// description, linked to its page, or a class's by its code and name.
func deprRunSheetRowOf(row gen.AssetHistorySheetRow) ui.DeprRunSheetRow {
	values := deprRunValuesOf(gen.AssetHistorySheetValues{OpeningCost: row.OpeningCost, Acquisitions: row.Acquisitions, Retirements: row.Retirements,
		Transfers: row.Transfers, ClosingCost: row.ClosingCost, OpeningAccumulated: row.OpeningAccumulated, Depreciation: row.Depreciation,
		ImpairmentLosses: row.ImpairmentLosses, ImpairmentReversals: row.ImpairmentReversals, RetirementsAccumulated: row.RetirementsAccumulated,
		TransfersAccumulated: row.TransfersAccumulated, ClosingAccumulated: row.ClosingAccumulated, OpeningNetBookValue: row.OpeningNetBookValue,
		ClosingNetBookValue: row.ClosingNetBookValue})
	if id, ok := row.AssetID.Get(); ok {
		return ui.DeprRunSheetRow{Code: row.AssetNumber.Or(""), Name: row.Description.Or(""), Path: ui.FixedAssetPath(id.String()), Values: values}
	}
	return ui.DeprRunSheetRow{Code: row.ClassCode, Name: row.ClassName.Or(""), Values: values}
}

// deprRunValuesOf are a row's or the totals' amounts in the sheet's
// columns' order (ui.DeprRunValues).
func deprRunValuesOf(x gen.AssetHistorySheetValues) ui.DeprRunValues {
	return ui.DeprRunValues{
		Cost: []ui.Money{moneyOf(x.OpeningCost), moneyOf(x.Acquisitions), moneyOf(x.Retirements), moneyOf(x.Transfers), moneyOf(x.ClosingCost)},
		Accumulated: []ui.Money{moneyOf(x.OpeningAccumulated), moneyOf(x.Depreciation), moneyOf(x.ImpairmentLosses), moneyOf(x.ImpairmentReversals),
			moneyOf(x.RetirementsAccumulated), moneyOf(x.TransfersAccumulated), moneyOf(x.ClosingAccumulated), moneyOf(x.OpeningNetBookValue),
			moneyOf(x.ClosingNetBookValue)},
	}
}

// deprRunSheetColumns are the download's columns: what a row is, then the
// sheet's amounts in their order, and the currency.
var deprRunSheetColumns = []i18n.Key{i18n.DeprRunClass, i18n.DeprRunAsset, i18n.DeprRunDescription, i18n.DeprRunCurrency,
	i18n.DeprRunCsvOpeningCost, i18n.DeprRunAcquisitions, i18n.DeprRunRetirements, i18n.DeprRunTransfers, i18n.DeprRunCsvClosingCost,
	i18n.DeprRunCsvOpeningAccum, i18n.DeprRunDepreciation, i18n.DeprRunImpairment, i18n.DeprRunImpairmentRev, i18n.DeprRunCsvRetirementsAccum,
	i18n.DeprRunCsvTransfersAccum, i18n.DeprRunCsvClosingAccum, i18n.DeprRunNbvOpening, i18n.DeprRunNbvClosing}

// deprRunSheetCSV is the sheet's download: every row the filters select,
// the amounts as the API's decimal strings.
func (s *Server) deprRunSheetCSV(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	back := ui.AssetHistorySheetFor(q)
	f := ui.DeprRunSheetFilters{Company: q.Get(ui.FieldCompany), Ledger: q.Get(ui.FieldLedger), Year: strings.TrimSpace(q.Get(ui.FieldYear)),
		GroupBy: q.Get(ui.FieldDeprRunGroup), Class: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldDeprRunClass)))}
	if f.GroupBy != "asset" {
		f.GroupBy = "class"
	}
	sq, valid := s.deprRunSheetQueryOf(r.Context(), m, &f)
	if !valid {
		s.downloadInvalid(w, r, p, m, i18n.DeprRunNavSheet, back)
		return
	}
	s.download(w, r, p, m, export{file: "asset-history-sheet-" + strconv.Itoa(int(sq.year)), title: i18n.DeprRunNavSheet, filters: sq.values, back: back,
		columns: deprRunSheetColumns,
		read: func(ctx context.Context, token string) ([][]string, string, *failure) {
			res, err := s.API.GetAssetHistorySheet(ctx, sq.params(exportPageSize, token))
			sheet, ok := res.(*gen.AssetHistorySheet)
			if !ok {
				return nil, "", &failure{"getAssetHistorySheet", res, err}
			}
			var rows [][]string
			for _, row := range sheet.Items {
				line := []string{row.ClassCode, row.AssetNumber.Or(""), row.Description.Or(row.ClassName.Or("")), sheet.Currency}
				values := deprRunSheetRowOf(row).Values
				for _, a := range append(values.Cost, values.Accumulated...) {
					line = append(line, a.Amount)
				}
				rows = append(rows, line)
			}
			return rows, sheet.NextPageToken.Or(""), nil
		}})
}

// deprRunExpenses is the report of what invoices expensed on asset
// purchase order items: for a company and year, a page of its items, the
// API's totals and what no item can be given.
func (s *Server) deprRunExpenses(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	var v ui.DeprRunExpenses
	sq, asked := s.deprRunSheetFilters(ctx, m, q, recentCompany(r), &v.Filters)
	// After the filters, which write a default company into q.
	v.Sheet = ui.AssetHistorySheetFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}, ui.FieldYear: {q.Get(ui.FieldYear)}})
	status := http.StatusOK
	if v.Filters.CompanyError != "" || v.Filters.YearError != "" {
		status = http.StatusBadRequest
	}
	if asked {
		params := gen.GetAssetOrderExpensesParams{LegalEntityID: sq.company, FiscalYear: sq.year, PageSize: gen.NewOptInt32(deprRunPageSize)}
		setString(&params.PageToken, q.Get(ui.FieldPage))
		res, err := s.API.GetAssetOrderExpenses(ctx, params)
		report, isReport := res.(*gen.AssetOrderExpenses)
		if !isReport {
			prob, show := s.refusal(w, r, p, "getAssetOrderExpenses", res, err)
			if !show {
				return
			}
			v.Refusal, status = explainIn(i18n.DeprRunProblems, i18n.DeprRunExpensesRefused, prob, m), int(prob.Status)
		} else {
			deprRunExpensesOf(m, &v, report, q)
		}
	}
	s.render(w, r, status, ui.DeprRunExpensesPage(s.page(i18n.DeprRunExpensesTitle, ui.AssetHistorySheetPath, p, m), v))
}

// deprRunExpensesOf fills v with the report the API answered; an order
// links to its page for a person who may read orders.
func deprRunExpensesOf(m me, v *ui.DeprRunExpenses, x *gen.AssetOrderExpenses, q url.Values) {
	v.Head = &ui.DeprRunSheetHead{Company: x.CompanyCode + " " + x.CompanyName, Currency: x.Currency, From: x.StartDate, To: x.EndDate}
	t := x.Totals
	v.Totals = []ui.Money{moneyOf(t.TaxNotRecovered), moneyOf(t.PriceDifference), moneyOf(t.Expensed), moneyOf(t.GrIrCleared)}
	u := x.Unattributed
	v.Unattributed = ui.DeprRunUnattributed{Expensed: moneyOf(u.Expensed), Debits: moneyOf(u.Debits), Credits: moneyOf(u.Credits), Entries: u.Entries}
	for _, it := range x.Items {
		row := ui.DeprRunExpense{Order: it.PurchaseOrderNumber, Item: it.PoItemNo, Description: it.Description, Account: it.AccountNumber + " " + it.AccountName,
			Amounts: []ui.Money{moneyOf(it.TaxNotRecovered), moneyOf(it.PriceDifference), moneyOf(it.Expensed), moneyOf(it.GrIrCleared)}}
		if m.may(permReadOrders) {
			row.OrderPath = ui.PurchaseOrderPath(it.PurchaseOrderID.String())
		}
		v.Rows = append(v.Rows, row)
	}
	v.More = nextList(ui.AssetOrderExpensesFor, q, x.NextPageToken)
}
