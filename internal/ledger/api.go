package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func entryToAPI(e Entry) gen.JournalEntry {
	out := gen.JournalEntry{
		ID: e.ID, LegalEntityID: e.LegalEntityID, LedgerID: e.LedgerID, LeadingLedger: e.Leading, FiscalYear: int32(e.FiscalYear), FiscalPeriod: int32(e.FiscalPeriod),
		DocumentType: e.DocumentType, DocumentNumber: e.DocumentNumber, DocumentDate: e.DocumentDate, PostingDate: e.PostingDate,
		Currency: e.CurrencyTC, LocalCurrency: e.CurrencyLC, GroupCurrency: e.CurrencyGC, RateTcLc: gen.Decimal(e.RateTCLC),
		RateLcGc: gen.Decimal(e.RateLCGC), Reference: apitypes.OptString(e.Reference), HeaderText: apitypes.OptString(e.HeaderText),
		SourceContext: e.SourceContext, SourceDocumentID: apitypes.OptUUID(e.SourceDocumentID), ReversalOfID: apitypes.OptUUID(e.ReversalOfID),
		ReversedByID: apitypes.OptUUID(e.ReversedByID), PostingGroupID: apitypes.OptUUID(e.PostingGroupID), LedgerGroupID: apitypes.OptUUID(e.LedgerGroupID),
		PostedAt: e.PostedAt, PostedBy: e.PostedBy, Lines: make([]gen.JournalLine, len(e.Lines)),
	}
	for i, l := range e.Lines {
		line := gen.JournalLine{LineNo: l.LineNo, AccountID: l.AccountID, Amount: apitypes.Money(l.TC, e.CurrencyTC, e.ExpTC),
			AmountLc: apitypes.Money(l.LC, e.CurrencyLC, e.ExpLC), AmountGc: apitypes.Money(l.GC, e.CurrencyGC, e.ExpGC), PartnerID: apitypes.OptUUID(l.PartnerID),
			TaxCode: apitypes.OptString(l.TaxCode), LineText: apitypes.OptString(l.Text), PurchaseOrderID: apitypes.OptUUID(l.PurchaseOrderID),
			TaxJurisdiction: apitypes.OptString(l.TaxJurisdiction), CostCenterID: apitypes.OptUUID(l.CostCenterID),
			CostCenterCode: apitypes.OptString(l.CostCenterCode), ProfitCenterID: apitypes.OptUUID(l.ProfitCenterID),
			ProfitCenterCode: apitypes.OptString(l.ProfitCenterCode), SegmentID: apitypes.OptUUID(l.SegmentID), SegmentCode: apitypes.OptString(l.SegmentCode),
			TradingPartner: tradingPartnerRef(l.TradingPartnerID), InternalOrderID: apitypes.OptUUID(l.InternalOrderID)}
		if l.Quantity != nil {
			line.Quantity.SetTo(gen.Quantity{Value: *l.Quantity, Unit: *l.Unit})
		}
		if l.POItemNo != nil {
			line.PoItemNo.SetTo(*l.POItemNo)
		}
		line.SpecialGl = apitypes.OptString(l.SpecialGL)
		if ps := l.ProfitabilitySegment; ps != nil {
			line.ProfitabilitySegment.SetTo(gen.ProfitabilitySegment{ID: ps.ID, CustomerID: apitypes.OptUUID(ps.CustomerID), ItemKey: apitypes.OptString(ps.ItemKey),
				Region: apitypes.OptString(ps.Region), SalesOrganizationID: apitypes.OptUUID(ps.SalesOrganizationID), ProductGroup: apitypes.OptString(ps.ProductGroup)})
		}
		if l.TaxBase != nil {
			line.TaxBase.SetTo(apitypes.Money(*l.TaxBase, e.CurrencyTC, e.ExpTC))
			line.TaxBaseLc.SetTo(apitypes.Money(*l.TaxBaseLC, e.CurrencyLC, e.ExpLC))
		}
		out.Lines[i] = line
	}
	if e.TaxDate != nil {
		out.TaxDate.SetTo(*e.TaxDate)
	}
	out.TaxDocument = taxDocumentToAPI(e.TaxDocument)
	return out
}

func periodToAPI(p Period) gen.FiscalPeriod {
	return gen.FiscalPeriod{ID: p.ID, LegalEntityID: p.LegalEntityID, LedgerID: p.LedgerID, CalendarID: p.CalendarID, FiscalYear: int32(p.FiscalYear),
		Period: int32(p.Period), StartDate: p.StartDate, EndDate: p.EndDate, IsSpecial: p.IsSpecial, Status: p.Status, Version: p.Version,
		UpdatedAt: p.UpdatedAt, UpdatedBy: p.UpdatedBy, UnlockRequestID: apitypes.OptUUID(p.UnlockRequestID)}
}

func accountToAPI(a Account) gen.Account {
	out := gen.Account{ID: a.ID, Version: a.Version, CreatedAt: a.CreatedAt, CreatedBy: a.CreatedBy, UpdatedAt: a.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(a.UpdatedBy), ChartID: a.ChartID, Number: a.Number, Name: a.Name, AccountType: a.AccountType,
		IsBalanceSheet: a.IsBalanceSheet, ReconciliationKind: a.ReconciliationKind, Status: a.Status,
		CompanySettings: make([]gen.CompanyAccountSettings, len(a.Settings))}
	for i, s := range a.Settings {
		out.CompanySettings[i] = gen.CompanyAccountSettings{LegalEntityID: s.LegalEntityID, IsPostingBlocked: s.IsPostingBlocked,
			IsOpenItemManaged: s.IsOpenItemManaged, DeterminationKeys: s.DeterminationKeys}
	}
	return out
}

func rateToAPI(r Rate) gen.ExchangeRate {
	return gen.ExchangeRate{ID: r.ID, RateType: r.RateType, FromCurrency: r.FromCurrency, ToCurrency: r.ToCurrency, ValidFrom: r.ValidFrom,
		Rate: gen.Decimal(r.Rate), Source: r.Source, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy}
}

func clearingToAPI(c Clearing) gen.Clearing {
	out := gen.Clearing{ID: c.ID, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy, LegalEntityID: c.LegalEntityID, ClearingDate: c.ClearingDate,
		ClearingEntryID: c.EntryID, Items: make([]gen.ClearingItemRef, len(c.Items)), ResetAt: apitypes.OptDateTime(c.ResetAt), ResetBy: apitypes.OptUUID(c.ResetBy)}
	for i, it := range c.Items {
		out.Items[i] = gen.ClearingItemRef{FiscalYear: int32(it.FiscalYear), JournalEntryID: it.EntryID, LineNo: it.LineNo}
	}
	return out
}

// GetAccount implements GET /v1/accounts/{id}.
func (e *Endpoints) GetAccount(ctx context.Context, params gen.GetAccountParams) (gen.GetAccountRes, error) {
	a, err := GetAccount(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.AccountHeaders{ETag: gen.NewOptString(etag.Format(a.Version)), Response: accountToAPI(a)}, nil
}

var accountSort = pagination.Sort{Default: "number", Fields: []pagination.Field{{Name: "number", Column: "a.number", Type: "text"}}}

// ListAccounts implements GET /v1/accounts.
func (e *Endpoints) ListAccounts(ctx context.Context, params gen.ListAccountsParams) (gen.ListAccountsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("listAccounts|%s|%s|%s|%s", apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.ChartID), params.Number.Value, params.Status.Value)
	ks, err := e.Pages.Keyset(accountSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(accountSelect+` WHERE ($3::uuid IS NULL OR EXISTS (SELECT FROM ledger.company_account ca WHERE ca.tenant_id = a.tenant_id
			AND ca.account_id = a.id AND ca.legal_entity_id = $3 AND ($1 OR $3 = ANY($2))))
		AND ($4::uuid IS NULL OR a.chart_id = $4) AND ($5 = '' OR a.number = $5) AND ($6 = '' OR a.status = $6)`,
		[]any{access.All, access.IDs, apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.ChartID), params.Number.Value, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	accounts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Account, error) { return scanAccount(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list accounts: %w", err)
	}
	accounts, next := pagination.Page(ks, accounts, func(a Account) (string, uuid.UUID) { return a.Number, a.ID })
	page := gen.AccountPage{Items: make([]gen.Account, len(accounts))}
	for i, a := range accounts {
		page.Items[i] = accountToAPI(a)
	}
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	return &page, nil
}

// GetFiscalPeriod implements GET /v1/fiscal-periods/{id}.
func (e *Endpoints) GetFiscalPeriod(ctx context.Context, params gen.GetFiscalPeriodParams) (gen.GetFiscalPeriodRes, error) {
	p, err := GetPeriod(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.FiscalPeriodHeaders{ETag: gen.NewOptString(etag.Format(p.Version)), Response: periodToAPI(p)}, nil
}

var periodSort = pagination.Sort{Default: "fiscal_year", Fields: []pagination.Field{
	{Name: "fiscal_year", Column: "fiscal_year", Type: "smallint"}, {Name: "period", Column: "period", Type: "smallint"},
}}

// ListFiscalPeriods implements GET /v1/fiscal-periods.
func (e *Endpoints) ListFiscalPeriods(ctx context.Context, params gen.ListFiscalPeriodsParams) (gen.ListFiscalPeriodsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("listFiscalPeriods|%s|%s|%d|%s", apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.LedgerID),
		params.FiscalYear.Value, params.Status.Value)
	ks, err := e.Pages.Keyset(periodSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(periodSelect+` WHERE ($1 OR legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR legal_entity_id = $3)
		AND ($4::uuid IS NULL OR ledger_id = $4) AND ($5::smallint IS NULL OR fiscal_year = $5) AND ($6 = '' OR status = $6)`,
		[]any{access.All, access.IDs, apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.LedgerID), apitypes.Ptr[int32](params.FiscalYear), params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	periods, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Period, error) { return scanPeriod(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list fiscal periods: %w", err)
	}
	periods, next := pagination.Page(ks, periods, func(p Period) (string, uuid.UUID) {
		if ks.Field() == "period" {
			return fmt.Sprint(p.Period), p.ID
		}
		return fmt.Sprint(p.FiscalYear), p.ID
	})
	page := gen.FiscalPeriodPage{Items: make([]gen.FiscalPeriod, len(periods))}
	for i, p := range periods {
		page.Items[i] = periodToAPI(p)
	}
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	return &page, nil
}

// OpenFiscalPeriod implements POST /v1/fiscal-periods/{id}:open.
func (e *Endpoints) OpenFiscalPeriod(ctx context.Context, params gen.OpenFiscalPeriodParams) (gen.OpenFiscalPeriodRes, error) {
	p, err := OpenPeriod(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.CloseFiscalPeriodOKHeaders{ETag: gen.NewOptString(etag.Format(p.Version)), Response: periodToAPI(p)}, nil
}

// CloseFiscalPeriod implements POST /v1/fiscal-periods/{id}:close.
func (e *Endpoints) CloseFiscalPeriod(ctx context.Context, params gen.CloseFiscalPeriodParams) (gen.CloseFiscalPeriodRes, error) {
	p, err := ClosePeriod(ctx, e.Releases, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.CloseFiscalPeriodOKHeaders{ETag: gen.NewOptString(etag.Format(p.Version)), Response: periodToAPI(p)}, nil
}

// LockFiscalPeriod implements POST /v1/fiscal-periods/{id}:lock.
func (e *Endpoints) LockFiscalPeriod(ctx context.Context, params gen.LockFiscalPeriodParams) (gen.LockFiscalPeriodRes, error) {
	p, err := LockPeriod(ctx, e.Releases, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.CloseFiscalPeriodOKHeaders{ETag: gen.NewOptString(etag.Format(p.Version)), Response: periodToAPI(p)}, nil
}

// UnlockFiscalPeriod implements POST /v1/fiscal-periods/{id}:unlock.
func (e *Endpoints) UnlockFiscalPeriod(ctx context.Context, req *gen.ReasonInput, params gen.UnlockFiscalPeriodParams) (gen.UnlockFiscalPeriodRes, error) {
	p, err := RequestUnlock(ctx, e.Approvals, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.CloseFiscalPeriodOKHeaders{ETag: gen.NewOptString(etag.Format(p.Version)), Response: periodToAPI(p)}, nil
}

// newEntry is the manual entry a create request describes.
func newEntry(req *gen.JournalEntryCreate) NewEntry {
	in := NewEntry{LegalEntityID: req.LegalEntityID, LedgerID: apitypes.Ptr[uuid.UUID](req.LedgerID), LedgerGroup: apitypes.Ptr[string](req.LedgerGroup),
		DocumentType: req.DocumentType.Or("SA"), DocumentDate: req.DocumentDate, PostingDate: req.PostingDate, TaxDate: apitypes.Ptr[time.Time](req.TaxDate),
		Currency: req.Currency, Reference: apitypes.Ptr[string](req.Reference),
		HeaderText: apitypes.Ptr[string](req.HeaderText), Lines: make([]NewLine, len(req.Lines)), special: specialOf(req.FiscalPeriod),
		TaxDocument: taxDocumentIn(req.TaxDocument)}
	for i, l := range req.Lines {
		line := NewLine{InternalOrderID: apitypes.Ptr[uuid.UUID](l.InternalOrderID), AccountID: l.AccountID, Amount: l.Amount.Amount, Currency: l.Amount.Currency, PartnerID: apitypes.Ptr[uuid.UUID](l.PartnerID),
			TaxCode: apitypes.Ptr[string](l.TaxCode), Text: apitypes.Ptr[string](l.LineText), TaxJurisdiction: apitypes.Ptr[string](l.TaxJurisdiction),
			CostCenterID: apitypes.Ptr[uuid.UUID](l.CostCenterID), ProfitCenterID: apitypes.Ptr[uuid.UUID](l.ProfitCenterID),
			SegmentID: apitypes.Ptr[uuid.UUID](l.SegmentID), TradingPartnerID: apitypes.Ptr[uuid.UUID](l.TradingPartnerID)}
		if q, ok := l.Quantity.Get(); ok {
			line.Quantity, line.Unit = &q.Value, &q.Unit
		}
		if b, ok := l.TaxBase.Get(); ok {
			line.TaxBase, line.TaxBaseCurrency = &b.Amount, b.Currency
		}
		if ps, ok := l.ProfitabilitySegment.Get(); ok {
			line.Profitability = &Characteristics{CustomerID: apitypes.Ptr[uuid.UUID](ps.CustomerID), ItemKey: apitypes.Ptr[string](ps.ItemKey),
				Region: apitypes.Ptr[string](ps.Region), SalesOrganizationID: apitypes.Ptr[uuid.UUID](ps.SalesOrganizationID),
				ProductGroup: apitypes.Ptr[string](ps.ProductGroup)}
		}
		in.Lines[i] = line
	}
	return in
}

// PostJournalEntry implements POST /v1/journal-entries.
// A service principal's entry above its company's service posting limit
// is parked instead and answered 200 with the parked entry (T61n). Agents
// propose entries by parking them (postDirect refuses them).
func (e *Endpoints) PostJournalEntry(ctx context.Context, req *gen.JournalEntryCreate, _ gen.PostJournalEntryParams) (gen.PostJournalEntryRes, error) {
	je, parked, err := e.postDirect(ctx, newEntry(req))
	if err != nil {
		return nil, err
	}
	if parked != nil {
		return e.parkedHeaders(ctx, *parked)
	}
	rep := entryToAPI(je)
	tag := apitypes.ETagOf(rep) // the entry's, before its trading partners' names and its orders' codes as they are now
	if err := e.nameLines(ctx, &rep); err != nil {
		return nil, err
	}
	return &gen.JournalEntryHeaders{ETag: tag, Location: gen.NewOptString("/v1/journal-entries/" + je.ID.String()), Response: rep}, nil
}

// GetJournalEntry implements GET /v1/journal-entries/{id}.
func (e *Endpoints) GetJournalEntry(ctx context.Context, params gen.GetJournalEntryParams) (gen.GetJournalEntryRes, error) {
	je, err := GetEntry(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	rep := entryToAPI(je)
	tag := apitypes.ETagOf(rep) // the entry's, before the partners' and trading partners' names and its orders' codes as they are now
	if err := e.nameLines(ctx, &rep); err != nil {
		return nil, err
	}
	partners := make([]gen.OptUUID, len(rep.Lines))
	for i, l := range rep.Lines {
		partners[i] = l.PartnerID
	}
	if rep.Expanded, err = e.expandPartners(ctx, params.Expand, partners); err != nil {
		return nil, err
	}
	return &gen.GetJournalEntryOKHeaders{ETag: tag, Response: rep}, nil
}

var entrySort = pagination.Sort{Default: "posting_date", Fields: []pagination.Field{
	{Name: "posting_date", Column: "e.posting_date", Type: "date"}, {Name: "document_number", Column: "e.document_number", Type: "text"},
}}

// ListJournalEntries implements GET /v1/journal-entries: the entries of
// one ledger, the leading ledger by default, so a posting's copies in the
// parallel ledgers are listed only when their ledger is asked for and
// readers that sum the list (analytics) see each posting once (ADR-0045).
func (e *Endpoints) ListJournalEntries(ctx context.Context, params gen.ListJournalEntriesParams) (gen.ListJournalEntriesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("listJournalEntries|%s|%s|%v|%v|%d|%s|%s|%s|%s|%s|%s|%d|%s", apitypes.Ptr[uuid.UUID](params.LegalEntityID), params.DocumentNumber.Value,
		apitypes.Ptr[time.Time](params.PostingDateFrom), apitypes.Ptr[time.Time](params.PostingDateTo), params.FiscalYear.Value, params.SourceContext.Value,
		apitypes.Ptr[uuid.UUID](params.SourceDocumentID), apitypes.Ptr[uuid.UUID](params.LedgerID), apitypes.Ptr[uuid.UUID](params.CostCenterID),
		apitypes.Ptr[uuid.UUID](params.ProfitCenterID), apitypes.Ptr[uuid.UUID](params.AccountID), params.FiscalPeriod.Value,
		apitypes.Ptr[uuid.UUID](params.TradingPartnerID))
	ks, err := e.Pages.Keyset(entrySort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	ledgerID, found, err := ledgerOrLeading(ctx, tx, apitypes.Ptr[uuid.UUID](params.LedgerID))
	if err != nil {
		return nil, err
	}
	if !found { // a ledger the tenant does not have holds no entries
		return &gen.JournalEntryPage{Items: []gen.JournalEntry{}}, nil
	}
	where, args := entryFilter(params, ledgerID)
	// The page is chosen in a subquery, so the lines' per-entry cost does
	// not reach the scan's choice of index, which it once tipped to the page
	// index without the ledger (ADR-0045 As built finfix).
	pageSQL := ks.SQL
	if pageIndexServes(params) {
		pageSQL = ks.FirstRowsSQL
	}
	pageQuery, args := pageSQL(`SELECT e.* FROM ledger.journal_entry e WHERE ($1 OR e.legal_entity_id = ANY($2))`+where,
		append([]any{access.All, access.IDs}, args...))
	rows, _ := tx.Query(ctx, entryColumns+` FROM (`+pageQuery+`) e`+entryJoins+` ORDER BY `+ks.Order(), args...)
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) { return scanEntry(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list journal entries: %w", err)
	}
	entries, next := pagination.Page(ks, entries, func(je Entry) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return je.DocumentNumber, je.ID
		}
		return je.PostingDate.Format(time.DateOnly), je.ID
	})
	page := gen.JournalEntryPage{Items: make([]gen.JournalEntry, len(entries))}
	reps := make([]*gen.JournalEntry, len(entries))
	for i, je := range entries {
		page.Items[i] = entryToAPI(je)
		reps[i] = &page.Items[i]
	}
	if err := e.nameLines(ctx, reps...); err != nil {
		return nil, err
	}
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	return &page, nil
}

// pageIndexServes reports whether a ledger page index (000477, 000478)
// serves every condition of a company's list: the company and the ledger
// and nothing else. Its page is then planned for its first rows
// (FirstRowsSQL): the planner multiplies the tenant's, the company's and
// the ledger's frequencies as if independent, and in a journal many
// tenants share it estimated a company's ledger of 2,000 entries at 49,
// below a page, where reading them all and sorting them cost it no more
// than walking the page index (TestListReadsOnlyItsPageInASharedJournal,
// ADR-0045 As built flaky). With another condition the walk tests it entry
// by entry and a sort of the entries it picks may be right, so the page
// is planned for the rows it expects.
func pageIndexServes(params gen.ListJournalEntriesParams) bool {
	return params.LegalEntityID.Set && !params.DocumentNumber.Set && !params.PostingDateFrom.Set && !params.PostingDateTo.Set &&
		!params.SourceContext.Set && !params.SourceDocumentID.Set && !params.CostCenterID.Set && !params.ProfitCenterID.Set &&
		!params.AccountID.Set && !params.TradingPartnerID.Set && !params.FiscalPeriod.Set
}

// entryFilter is the condition and the arguments (from $3) of the journal
// entries' filters.
//
// The ledger is a plain condition, e.ledger_id = $10: the ledger page
// indexes (000477 to 000479) lead with the company and the ledger, so a
// page reads only its ledger's entries (TestListReadsOnlyItsLedgersPage,
// T52). The caller resolves the ledger, the one asked for or the leading
// one (ledgerOrLeading), before the query: as coalesce($10, the leading
// ledger) the cached statement's generic plan took an index without the
// ledger (ADR-0045 As built finfix).
//
// An account is asked by a condition of its own, added only when one is
// named: PostgreSQL turns an EXISTS into a join before it folds
// "$n IS NULL OR", so as an optional condition it is tested entry by
// entry along the page index, which for an account on a few entries
// reads the whole period. As a plain EXISTS the planner chooses between
// the page indexes, for an account on many entries, and the account's
// lines (journal_line_account, 000005) sorted, for one on a few
// (TestJournalEntriesByAccountBudget). Its line carries the entry's
// company and period, so that index serves it in full.
func entryFilter(params gen.ListJournalEntriesParams, ledgerID uuid.UUID) (string, []any) {
	where := ` AND ($3::uuid IS NULL OR e.legal_entity_id = $3)
		AND ($4 = '' OR e.document_number = $4) AND ($5::date IS NULL OR e.posting_date >= $5) AND ($6::date IS NULL OR e.posting_date <= $6)
		AND ($7::smallint IS NULL OR e.fiscal_year = $7) AND ($8 = '' OR e.source_context = $8) AND ($9::uuid IS NULL OR e.source_document_id = $9)
		AND e.ledger_id = $10
		AND ($11::uuid IS NULL OR EXISTS (SELECT FROM ledger.journal_line l WHERE l.tenant_id = e.tenant_id AND l.fiscal_year = e.fiscal_year
			AND l.journal_entry_id = e.id AND l.cost_center_id = $11))
		AND ($12::uuid IS NULL OR EXISTS (SELECT FROM ledger.journal_line l WHERE l.tenant_id = e.tenant_id AND l.fiscal_year = e.fiscal_year
			AND l.journal_entry_id = e.id AND l.profit_center_id = $12))
		AND ($13::smallint IS NULL OR e.fiscal_period = $13)`
	args := []any{apitypes.Ptr[uuid.UUID](params.LegalEntityID), params.DocumentNumber.Value, apitypes.Ptr[time.Time](params.PostingDateFrom),
		apitypes.Ptr[time.Time](params.PostingDateTo), apitypes.Ptr[int32](params.FiscalYear), params.SourceContext.Value,
		apitypes.Ptr[uuid.UUID](params.SourceDocumentID), ledgerID, apitypes.Ptr[uuid.UUID](params.CostCenterID),
		apitypes.Ptr[uuid.UUID](params.ProfitCenterID), apitypes.Ptr[int32](params.FiscalPeriod)}
	if account, ok := params.AccountID.Get(); ok {
		where += ` AND EXISTS (SELECT FROM ledger.journal_line l WHERE l.tenant_id = e.tenant_id AND l.fiscal_year = e.fiscal_year
			AND l.journal_entry_id = e.id AND l.legal_entity_id = e.legal_entity_id AND l.fiscal_period = e.fiscal_period AND l.account_id = $` +
			fmt.Sprint(len(args)+3) + `)`
		args = append(args, account)
	}
	// A trading partner is asked as an account is, for the same reason:
	// its lines (journal_line_by_trading_partner, 000221) carry the entry's
	// company and period.
	if partner, ok := params.TradingPartnerID.Get(); ok {
		where += ` AND EXISTS (SELECT FROM ledger.journal_line l WHERE l.tenant_id = e.tenant_id AND l.fiscal_year = e.fiscal_year
			AND l.journal_entry_id = e.id AND l.legal_entity_id = e.legal_entity_id AND l.fiscal_period = e.fiscal_period AND l.trading_partner_id = $` +
			fmt.Sprint(len(args)+3) + `)`
		args = append(args, partner)
	}
	return where, args
}

// ReverseJournalEntry implements POST /v1/journal-entries/{id}:reverse.
func (e *Endpoints) ReverseJournalEntry(ctx context.Context, req gen.OptJournalEntryReverse, params gen.ReverseJournalEntryParams) (gen.ReverseJournalEntryRes, error) {
	check := func(orig Entry) error {
		if err := etag.Match(params.IfMatch, etag.Of(new(entryToAPI(orig)))); err != nil {
			return err
		}
		return requireOwnEntry(orig)
	}
	rev, err := e.reverseManually(ctx, params.ID, check, apitypes.Ptr[time.Time](req.Value.PostingDate), specialOf(req.Value.FiscalPeriod),
		apitypes.Ptr[string](req.Value.HeaderText))
	if err != nil {
		return nil, err
	}
	rep := entryToAPI(rev)
	tag := apitypes.ETagOf(rep) // the entry's, before its trading partners' names and its orders' codes as they are now
	if err := e.nameLines(ctx, &rep); err != nil {
		return nil, err
	}
	return &gen.ReverseJournalEntryOKHeaders{ETag: tag, Response: rep}, nil
}

var openItemSort = pagination.Sort{Default: "posting_date", Fields: []pagination.Field{{Name: "posting_date", Column: "posting_date", Type: "date"}}}

// ListOpenItems implements GET /v1/open-items.
func (e *Endpoints) ListOpenItems(ctx context.Context, params gen.ListOpenItemsParams) (gen.ListOpenItemsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	days, err := agingDays(params)
	if err != nil {
		return nil, err
	}
	// The page token is bound to the filters (the aging's parameters
	// bear on the first page alone).
	scope := fmt.Sprintf("listOpenItems|%v|%v|%v|%v|%v|%v", params.LegalEntityID, params.PartnerID, params.AccountID, params.PostingDateTo, params.DueDateTo,
		params.SpecialGl)
	ks, err := e.Pages.Keyset(openItemSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	filters := []any{access.All, access.IDs, apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.PartnerID),
		apitypes.Ptr[uuid.UUID](params.AccountID), apitypes.Ptr[time.Time](params.PostingDateTo), apitypes.Ptr[time.Time](params.DueDateTo),
		apitypes.Ptr[string](params.SpecialGl)}
	q, args := ks.SQL(openItemSelect+openItemFilters+`) o WHERE true`, filters)
	rows, _ := tx.Query(ctx, q, args...)
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpenItem, error) { return scanOpenItem(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list open items: %w", err)
	}
	items, next := pagination.Page(ks, items, func(o OpenItem) (string, uuid.UUID) { return o.PostingDate.Format(time.DateOnly), o.ID })
	page := gen.OpenItemPage{Items: make([]gen.OpenItem, len(items))}
	for i, o := range items {
		page.Items[i] = gen.OpenItem{FiscalYear: int32(o.FiscalYear), JournalEntryID: o.EntryID, LineNo: o.LineNo, LegalEntityID: o.LegalEntityID,
			AccountID: o.AccountID, PartnerID: apitypes.OptUUID(o.PartnerID), PostingDate: o.PostingDate, Amount: apitypes.Money(o.TC, o.CurrencyTC, o.ExpTC),
			AmountLc: apitypes.Money(o.LC, o.CurrencyLC, o.ExpLC), DocumentNumber: o.DocumentNumber, Reference: apitypes.OptString(o.Reference),
			SpecialGl: apitypes.OptString(o.SpecialGL), PaymentMethod: apitypes.OptString(o.PaymentMethod)}
		if o.Terms != nil {
			page.Items[i].PaymentTerms.SetTo(TermsToAPI(*o.Terms))
		}
	}
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	// The aging reads every item the filters select: the first page
	// carries it, the next ones need not.
	if key, ok := params.AgingKeyDate.Get(); ok && !params.PageToken.Set {
		if page.Aging, err = aging(ctx, tx, filters, key, days); err != nil {
			return nil, err
		}
	}
	return &page, nil
}

// openItemFilters are listOpenItems' filters on openItemSelect's inner
// query: $3 the legal entity, $4 the partner, $5 the account, $6 the last
// posting date, $7 the last net due date, which an item without terms
// has none of, and $8 the special G/L indicator (T73e4: a supplier's down
// payments, which an invoice's clearing chooses from).
const openItemFilters = ` AND ($3::uuid IS NULL OR l.legal_entity_id = $3) AND ($4::uuid IS NULL OR l.partner_id = $4)
		AND ($5::uuid IS NULL OR l.account_id = $5) AND ($6::date IS NULL OR l.posting_date <= $6)
		AND ($7::date IS NULL OR t.baseline_date + t.net_days <= $7) AND ($8::text IS NULL OR l.special_gl = $8)`

// TermsToAPI is payment terms as the API shows them: the net due date
// and each discount's last day.
func TermsToAPI(t ItemTerms) gen.ItemPaymentTerms {
	out := gen.ItemPaymentTerms{Code: t.PaymentTermCode, BaselineDate: t.BaselineDate, NetDueDate: t.NetDueDate(), Discounts: []gen.CashDiscountTier{}}
	for _, d := range t.Discounts {
		out.Discounts = append(out.Discounts, gen.CashDiscountTier{Until: t.Until(d), Percent: d.Percent})
	}
	return out
}

var balanceSort = pagination.Sort{Default: "account_id", Fields: []pagination.Field{
	{Name: "account_id", Column: "account_id", Type: "uuid"}, {Name: "fiscal_period", Column: "fiscal_period", Type: "smallint"},
}}

// ListBalances implements GET /v1/balances: the trial balance of a legal
// entity and fiscal year, per account, period and transaction currency.
// A legal entity the caller cannot act in, or without a ledger, has none.
func (e *Endpoints) ListBalances(ctx context.Context, params gen.ListBalancesParams) (gen.ListBalancesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	period, account := apitypes.Ptr[int32](params.FiscalPeriod), apitypes.Ptr[uuid.UUID](params.AccountID)
	scope := fmt.Sprintf("listBalances|%s|%s|%d|%v|%s", params.LegalEntityID, apitypes.Ptr[uuid.UUID](params.LedgerID), params.FiscalYear, params.FiscalPeriod, account)
	ks, err := e.Pages.Keyset(balanceSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	empty := &gen.BalancePage{Items: []gen.Balance{}}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	le, ok, err := e.LegalEntities.Entity(ctx, params.LegalEntityID)
	if err != nil {
		return nil, err
	}
	if !ok || !access.Allows(le.ID) {
		return empty, nil
	}
	ledger, ok, err := ledgerOrLeading(ctx, tx, apitypes.Ptr[uuid.UUID](params.LedgerID))
	if err != nil || !ok {
		return empty, err
	}
	group, err := e.LegalEntities.GroupCurrency(ctx)
	if err != nil {
		return nil, err
	}
	exps, err := exponents(ctx, tx, le.LocalCurrency, group)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(balanceSelect+` WHERE true`, []any{le.ID, []uuid.UUID{ledger}, params.FiscalYear, period, account})
	rows, _ := tx.Query(ctx, q, args...)
	balances, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Balance, error) { return scanBalance(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list balances %s: %w", le.ID, err)
	}
	balances, next := pagination.Page(ks, balances, func(b Balance) (string, uuid.UUID) {
		if ks.Field() == "fiscal_period" {
			return fmt.Sprint(b.FiscalPeriod), b.ID
		}
		return b.AccountID.String(), b.ID
	})
	page := balancesToAPI(balances, ledger, le, params.FiscalYear, group, exps)
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	return &page, nil
}

// balancesToAPI renders balances of a ledger and fiscal year with their
// amounts in transaction, local and group currency.
func balancesToAPI(balances []Balance, ledger uuid.UUID, le tenancy.Entity, fiscalYear int32, group string, exps map[string]int) gen.BalancePage {
	page := gen.BalancePage{Items: make([]gen.Balance, len(balances))}
	for i, b := range balances {
		lc, gc := exps[le.LocalCurrency], exps[group]
		page.Items[i] = gen.Balance{LedgerID: ledger, LegalEntityID: le.ID, AccountID: b.AccountID, FiscalYear: fiscalYear,
			FiscalPeriod: int32(b.FiscalPeriod), Currency: b.CurrencyTC, Debit: apitypes.Money(b.DebitTC, b.CurrencyTC, b.ExpTC),
			Credit: apitypes.Money(b.CreditTC, b.CurrencyTC, b.ExpTC), DebitLc: apitypes.Money(b.DebitLC, le.LocalCurrency, lc),
			CreditLc: apitypes.Money(b.CreditLC, le.LocalCurrency, lc), DebitGc: apitypes.Money(b.DebitGC, group, gc), CreditGc: apitypes.Money(b.CreditGC, group, gc),
			UpdatedAt: b.UpdatedAt}
	}
	return page
}

// CreateExchangeRate implements POST /v1/exchange-rates.
func (e *Endpoints) CreateExchangeRate(ctx context.Context, req *gen.ExchangeRateCreate, _ gen.CreateExchangeRateParams) (gen.CreateExchangeRateRes, error) {
	r, err := CreateRate(ctx, NewRate{RateType: req.RateType, FromCurrency: req.FromCurrency, ToCurrency: req.ToCurrency, ValidFrom: req.ValidFrom,
		Rate: string(req.Rate), Source: req.Source})
	if err != nil {
		return nil, err
	}
	rep := rateToAPI(r)
	return &gen.ExchangeRateHeaders{ETag: apitypes.ETagOf(rep), Location: gen.NewOptString("/v1/exchange-rates/" + r.ID.String()), Response: rep}, nil
}

// GetExchangeRate implements GET /v1/exchange-rates/{id}.
func (e *Endpoints) GetExchangeRate(ctx context.Context, params gen.GetExchangeRateParams) (gen.GetExchangeRateRes, error) {
	r, err := GetRate(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	rep := rateToAPI(r)
	return &gen.GetExchangeRateOKHeaders{ETag: apitypes.ETagOf(rep), Response: rep}, nil
}

var rateSort = pagination.Sort{Default: "valid_from", Fields: []pagination.Field{{Name: "valid_from", Column: "valid_from", Type: "date"}}}

// ListExchangeRates implements GET /v1/exchange-rates. With valid_on, each
// rate type and pair contributes the rate in effect on that date.
func (e *Endpoints) ListExchangeRates(ctx context.Context, params gen.ListExchangeRatesParams) (gen.ListExchangeRatesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	on := apitypes.Ptr[time.Time](params.ValidOn)
	scope := fmt.Sprintf("listExchangeRates|%s|%s|%s|%v", params.RateType.Value, params.FromCurrency.Value, params.ToCurrency.Value, on)
	ks, err := e.Pages.Keyset(rateSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	distinct, order := "", ""
	if on != nil {
		distinct, order = "DISTINCT ON (rate_type, from_currency, to_currency)", "ORDER BY rate_type, from_currency, to_currency, valid_from DESC"
	}
	q, args := ks.SQL(`SELECT * FROM (SELECT `+distinct+` `+rateColumns+` FROM ledger.exchange_rate
		WHERE ($1 = '' OR rate_type = $1) AND ($2 = '' OR from_currency = $2) AND ($3 = '' OR to_currency = $3) AND ($4::date IS NULL OR valid_from <= $4)
		`+order+`) r WHERE true`, []any{params.RateType.Value, params.FromCurrency.Value, params.ToCurrency.Value, on})
	rows, _ := tx.Query(ctx, q, args...)
	rates, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Rate, error) { return scanRate(r) })
	if err != nil {
		return nil, fmt.Errorf("ledger: list exchange rates: %w", err)
	}
	rates, next := pagination.Page(ks, rates, func(r Rate) (string, uuid.UUID) { return r.ValidFrom.Format(time.DateOnly), r.ID })
	page := gen.ExchangeRatePage{Items: make([]gen.ExchangeRate, len(rates))}
	for i, r := range rates {
		page.Items[i] = rateToAPI(r)
	}
	if next != "" {
		page.NextPageToken.SetTo(next)
	}
	return &page, nil
}

// CreateClearing implements POST /v1/clearings.
func (e *Endpoints) CreateClearing(ctx context.Context, req *gen.ClearingCreate, _ gen.CreateClearingParams) (gen.CreateClearingRes, error) {
	refs := make([]ItemRef, len(req.Items))
	for i, it := range req.Items {
		refs[i] = ItemRef{FiscalYear: int16(it.FiscalYear), EntryID: it.JournalEntryID, LineNo: it.LineNo}
	}
	c, err := e.createClearing(ctx, req.LegalEntityID, req.ClearingDate, refs)
	if err != nil {
		return nil, err
	}
	rep := clearingToAPI(c)
	return &gen.ClearingHeaders{ETag: apitypes.ETagOf(rep), Location: gen.NewOptString("/v1/clearings/" + c.ID.String()), Response: rep}, nil
}

// GetClearing implements GET /v1/clearings/{id}.
func (e *Endpoints) GetClearing(ctx context.Context, params gen.GetClearingParams) (gen.GetClearingRes, error) {
	c, err := GetClearing(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	rep := clearingToAPI(c)
	return &gen.GetClearingOKHeaders{ETag: apitypes.ETagOf(rep), Response: rep}, nil
}

var clearingSort = pagination.Sort{Default: "clearing_date", Fields: []pagination.Field{{Name: "clearing_date", Column: "c.clearing_date", Type: "date"}}}

// ListClearings implements GET /v1/clearings.
func (e *Endpoints) ListClearings(ctx context.Context, params gen.ListClearingsParams) (gen.ListClearingsRes, error) {
	l := entityList{sort: clearingSort, name: "listClearings", query: clearingSelect, column: "c.legal_entity_id", condition: shownClearing}
	l.filter(params.LegalEntityID, params.OrderBy, params.PageSize, params.PageToken)
	page := gen.ClearingPage{}
	var err error
	page.Items, page.NextPageToken, err = listOfEntities(ctx, e, l, scanClearing,
		func(c Clearing) (string, uuid.UUID) { return c.ClearingDate.Format(time.DateOnly), c.ID }, clearingToAPI)
	if err != nil {
		return nil, err
	}
	return &page, nil
}

// entityList asks for one page of a list of legal entities' documents.
type entityList struct {
	sort        pagination.Sort
	name        string // the operation, which binds page tokens with the filter
	page        pagination.Request
	legalEntity *uuid.UUID // the filter, if any
	query       string     // the select, without WHERE
	column      string     // its legal entity column
	condition   string     // a further SQL condition the rows meet, if any
}

// filter sets the list's legal entity filter and page from a request.
func (l *entityList) filter(legalEntity gen.OptUUID, orderBy gen.OptString, size gen.OptInt32, token gen.OptString) {
	l.legalEntity, l.page = apitypes.Ptr[uuid.UUID](legalEntity), apitypes.Page(orderBy, size, token)
}

// listOfEntities reads one page of a list, of the legal entities the
// caller may act in and of the filter's when set.
func listOfEntities[R, A any](ctx context.Context, e *Endpoints, l entityList, scan func(pgx.Row) (R, error), key func(R) (string, uuid.UUID),
	toAPI func(R) A) ([]A, gen.OptString, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, gen.OptString{}, err
	}
	ks, err := e.Pages.Keyset(l.sort, fmt.Sprintf("%s|%s", l.name, l.legalEntity), l.page)
	if err != nil {
		return nil, gen.OptString{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, gen.OptString{}, err
	}
	where := ` WHERE ($1 OR ` + l.column + ` = ANY($2)) AND ($3::uuid IS NULL OR ` + l.column + ` = $3)`
	if l.condition != "" {
		where += ` AND ` + l.condition
	}
	q, args := ks.SQL(l.query+where, []any{access.All, access.IDs, l.legalEntity})
	rows, _ := tx.Query(ctx, q, args...)
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (R, error) { return scan(r) })
	if err != nil {
		return nil, gen.OptString{}, fmt.Errorf("ledger: %s: %w", l.name, err)
	}
	items, next := apitypes.PageOf(ks, got, key, toAPI)
	return items, next, nil
}
