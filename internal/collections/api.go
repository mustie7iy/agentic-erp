package collections

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// companies reads the runs' companies, once each: what a run names by id,
// as its consumer reads it (REVIEW.md, API-consumer classes).
func (e *Endpoints) companies(ctx context.Context, runs []Run) (map[uuid.UUID]tenancy.Entity, error) {
	out := map[uuid.UUID]tenancy.Entity{}
	for _, r := range runs {
		if _, ok := out[r.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored run's legal entity exists
		if err != nil {
			return nil, fmt.Errorf("collections: company of dunning run %s: %w", r.ID, err)
		}
		out[r.LegalEntityID] = le
	}
	return out, nil
}

// runToAPI is a run as the API gives it, with its company's code and name.
func runToAPI(r Run, companies map[uuid.UUID]tenancy.Entity) gen.DunningRun {
	le := companies[r.LegalEntityID]
	out := gen.DunningRun{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), LegalEntityID: r.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name, KeyDate: r.KeyDate,
		Status: r.Status, Currency: r.Currency, NoticeCount: r.NoticeCount, ItemCount: r.ItemCount,
		OverdueAmount: apitypes.Money(r.OverdueAmount, r.Currency, r.Exponent), ChargeAmount: apitypes.Money(r.ChargeAmount, r.Currency, r.Exponent),
		InterestAmount: apitypes.Money(r.InterestAmount, r.Currency, r.Exponent), TotalAmount: apitypes.Money(r.Total(), r.Currency, r.Exponent),
		GraceDays: r.GraceDays, MinimumAmount: apitypes.Money(r.MinimumAmount, r.Currency, r.Exponent),
		InterestRatePercent: apitypes.OptString(r.InterestRate), BelowMinimumNoticeCount: r.BelowMinimumCount,
		BelowMinimumAmount: apitypes.Money(r.BelowMinimumAmount, r.Currency, r.Exponent), DisputedItemCount: int32(len(r.Disputed)),
		DisputedAmount: apitypes.Money(r.DisputedLC(), r.Currency, r.Exponent), DisputedItems: make([]gen.DunningRunDisputedItem, len(r.Disputed)),
		BlockedItemCount: int32(len(r.Blocked)), BlockedAmount: apitypes.Money(r.BlockedLC(), r.Currency, r.Exponent),
		BlockedItems: make([]gen.DunningRunBlockedItem, len(r.Blocked)), PromisedItemCount: int32(len(r.Promised)),
		PromisedAmount: apitypes.Money(r.PromisedLC(), r.Currency, r.Exponent), PromisedItems: make([]gen.DunningRunPromisedItem, len(r.Promised)),
		ChargeDocumentCount: r.ChargeCount, CancellationReason: apitypes.OptString(r.CancellationReason)}
	for i, d := range r.Disputed {
		out.DisputedItems[i] = gen.DunningRunDisputedItem{DisputeCaseID: d.CaseID, CustomerID: d.CustomerID, CustomerNumber: d.CustomerNumber,
			FiscalYear: int32(d.FiscalYear), JournalEntryID: d.EntryID, LineNo: d.LineNo, DocumentNumber: d.DocumentNumber,
			Reference: apitypes.OptString(d.Reference), NetDueDate: d.NetDueDate, DaysOverdue: d.DaysOverdue,
			Amount: apitypes.Money(d.Amount, d.Currency, d.Exponent), LocalAmount: apitypes.Money(d.AmountLC, r.Currency, r.Exponent)}
	}
	for i, b := range r.Blocked {
		out.BlockedItems[i] = gen.DunningRunBlockedItem{DunningBlockID: b.BlockID, CustomerID: b.CustomerID, CustomerNumber: b.CustomerNumber,
			FiscalYear: int32(b.FiscalYear), JournalEntryID: b.EntryID, LineNo: b.LineNo, DocumentNumber: b.DocumentNumber,
			Reference: apitypes.OptString(b.Reference), NetDueDate: b.NetDueDate, DaysOverdue: b.DaysOverdue,
			Amount: apitypes.Money(b.Amount, b.Currency, b.Exponent), LocalAmount: apitypes.Money(b.AmountLC, r.Currency, r.Exponent)}
	}
	for i, p := range r.Promised {
		out.PromisedItems[i] = gen.DunningRunPromisedItem{PromiseToPayID: p.PromiseID, PromisedDate: p.PromisedDate, CustomerID: p.CustomerID,
			CustomerNumber: p.CustomerNumber, FiscalYear: int32(p.FiscalYear), JournalEntryID: p.EntryID, LineNo: p.LineNo, DocumentNumber: p.DocumentNumber,
			Reference: apitypes.OptString(p.Reference), NetDueDate: p.NetDueDate, DaysOverdue: p.DaysOverdue,
			Amount: apitypes.Money(p.Amount, p.Currency, p.Exponent), LocalAmount: apitypes.Money(p.AmountLC, r.Currency, r.Exponent)}
	}
	return out
}

// CreateDunningRun implements POST /v1/dunning-runs.
func (e *Endpoints) CreateDunningRun(ctx context.Context, req *gen.DunningRunCreate, _ gen.CreateDunningRunParams) (gen.CreateDunningRunRes, error) {
	r, err := e.ProposeRun(ctx, RunInput{LegalEntityID: req.LegalEntityID, KeyDate: req.KeyDate})
	if err != nil {
		return nil, err
	}
	companies, err := e.companies(ctx, []Run{r})
	if err != nil {
		return nil, err
	}
	return &gen.DunningRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Location: gen.NewOptString("/v1/dunning-runs/" + r.ID.String()),
		Response: runToAPI(r, companies)}, nil
}

// ConfirmDunningRun implements POST /v1/dunning-runs/{id}:confirm.
func (e *Endpoints) ConfirmDunningRun(ctx context.Context, params gen.ConfirmDunningRunParams) (gen.ConfirmDunningRunRes, error) {
	r, err := e.ConfirmRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	companies, err := e.companies(ctx, []Run{r})
	if err != nil {
		return nil, err
	}
	return &gen.CancelDunningRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: runToAPI(r, companies)}, nil
}

// CancelDunningRun implements POST /v1/dunning-runs/{id}:cancel.
func (e *Endpoints) CancelDunningRun(ctx context.Context, req *gen.DunningRunCancel, params gen.CancelDunningRunParams) (gen.CancelDunningRunRes, error) {
	r, err := e.CancelRun(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	companies, err := e.companies(ctx, []Run{r})
	if err != nil {
		return nil, err
	}
	return &gen.CancelDunningRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: runToAPI(r, companies)}, nil
}

// GetDunningRun implements GET /v1/dunning-runs/{id}.
func (e *Endpoints) GetDunningRun(ctx context.Context, params gen.GetDunningRunParams) (gen.GetDunningRunRes, error) {
	r, err := GetRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	companies, err := e.companies(ctx, []Run{r})
	if err != nil {
		return nil, err
	}
	return &gen.GetDunningRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: runToAPI(r, companies)}, nil
}

var runSort = pagination.Sort{Default: "key_date", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "key_date", Column: "r.key_date", Type: "date"},
}}

// ListDunningRuns implements GET /v1/dunning-runs: the runs of the
// companies the caller may act in, the latest key date first.
func (e *Endpoints) ListDunningRuns(ctx context.Context, params gen.ListDunningRunsParams) (gen.ListDunningRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le := apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	from, to := apitypes.Ptr[time.Time](params.KeyDateFrom), apitypes.Ptr[time.Time](params.KeyDateTo)
	scope := fmt.Sprintf("listDunningRuns|%s|%s|%v|%v", le, params.Status.Value, from, to)
	ks, err := e.Pages.Keyset(runSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("collections: page of dunning runs: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("collections: company access for dunning runs: %w", err)
	}
	q, args := ks.SQL(runSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4 = '' OR r.status = $4) AND ($5::date IS NULL OR r.key_date >= $5) AND ($6::date IS NULL OR r.key_date <= $6)`,
		[]any{access.All, access.IDs, le, params.Status.Value, from, to})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) { return scanRun(r) })
	if err != nil {
		return nil, fmt.Errorf("collections: list dunning runs: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, runs, func(r Run) (string, uuid.UUID) { return r.KeyDate.Format(time.DateOnly), r.ID },
		func(page []Run) (map[uuid.UUID]tenancy.Entity, error) { return e.companies(ctx, page) }, runToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.DunningRunPage{Items: items, NextPageToken: next}, nil
}

// shown is what a page of notices is shown with: their run, whose
// currency their amounts are in, and their customers' names.
type shown struct {
	run       Run
	customers map[uuid.UUID]partner.Named
}

// noticeToAPI is a notice as the API gives it: its customer by number and
// name, its amount in the run's currency and each item's in its own, and
// the debit memo it was charged with (T76h).
func noticeToAPI(n Notice, s shown) gen.DunningNotice {
	out := gen.DunningNotice{ID: n.ID, DunningRunID: n.RunID, CustomerID: n.CustomerID, CustomerNumber: n.CustomerNumber,
		CustomerName: s.customers[n.CustomerID].Name, Level: n.Level, ItemCount: n.ItemCount,
		OverdueAmount:  apitypes.Money(n.OverdueAmount, s.run.Currency, s.run.Exponent),
		ChargeAmount:   apitypes.Money(n.ChargeAmount, s.run.Currency, s.run.Exponent),
		InterestAmount: apitypes.Money(n.InterestAmount, s.run.Currency, s.run.Exponent),
		TotalAmount:    apitypes.Money(n.Total(), s.run.Currency, s.run.Exponent), Items: make([]gen.DunningNoticeItem, len(n.Items))}
	for i, it := range n.Items {
		out.Items[i] = gen.DunningNoticeItem{ItemNo: it.ItemNo, FiscalYear: int32(it.FiscalYear), JournalEntryID: it.EntryID, LineNo: it.LineNo,
			DocumentNumber: it.DocumentNumber, Reference: apitypes.OptString(it.Reference), DocumentDate: it.DocumentDate, NetDueDate: it.NetDueDate,
			DaysOverdue: it.DaysOverdue, Amount: apitypes.Money(it.Amount, it.Currency, it.Exponent),
			LocalAmount:   apitypes.Money(it.AmountLC, s.run.Currency, s.run.Exponent),
			PreviousLevel: it.PreviousLevel, Level: it.Level, InterestAmount: apitypes.Money(it.InterestAmount, s.run.Currency, s.run.Exponent)}
	}
	if c := n.Charge; c != nil {
		out.ChargeDocument.SetTo(chargeToAPI(*c))
	}
	return out
}

// chargeToAPI is the debit memo a notice was charged with as the API
// gives it: posted, or reversed with its reversal (T76i).
func chargeToAPI(c Charge) gen.DunningChargeDocument {
	out := gen.DunningChargeDocument{CustomerInvoiceID: c.InvoiceID, CustomerInvoiceNumber: c.InvoiceNumber, JournalEntryID: c.EntryID,
		JournalEntryYear: int32(c.EntryYear), PostingDate: c.PostingDate, Status: "posted"}
	if r := c.Reversal; r != nil {
		out.Status = "reversed"
		out.ReversalEntryID.SetTo(r.EntryID)
		out.ReversalEntryYear.SetTo(int32(r.EntryYear))
		out.ReversalDate.SetTo(r.Date)
	}
	return out
}

var noticeSort = pagination.Sort{Default: "customer_number", Fields: []pagination.Field{
	{Name: "customer_number", Column: "customer_number", Type: "text"},
}}

// ListDunningNotices implements GET /v1/dunning-runs/{id}/notices: the
// notices of a run of a company the caller may act in, by customer
// number, each with its items.
func (e *Endpoints) ListDunningNotices(ctx context.Context, params gen.ListDunningNoticesParams) (gen.ListDunningNoticesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	run, err := GetRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	customer, level := apitypes.Ptr[uuid.UUID](params.CustomerID), apitypes.Ptr[int32](params.Level)
	scope := fmt.Sprintf("listDunningNotices|%s|%s|%v", run.ID, customer, params.Level)
	ks, err := e.Pages.Keyset(noticeSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("collections: page of dunning notices: %w", err)
	}
	q, args := ks.SQL(noticeSelect+` WHERE dunning_run_id = $1 AND ($2::uuid IS NULL OR customer_id = $2) AND ($3::int IS NULL OR level = $3)`,
		[]any{run.ID, customer, level})
	rows, _ := tx.Query(ctx, q, args...)
	notices, err := pgx.CollectRows(rows, scanNotice)
	if err != nil {
		return nil, fmt.Errorf("collections: list the notices of dunning run %s: %w", run.ID, err)
	}
	out, next, err := apitypes.PageWith(ks, notices, func(n Notice) (string, uuid.UUID) { return n.CustomerNumber, n.ID },
		func(page []Notice) (shown, error) { return e.shown(ctx, tx, run, page) }, noticeToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.DunningNoticePage{Items: out, NextPageToken: next}, nil
}

// shown reads what the page's notices are shown with: their items and
// the debit memos they were charged with, given to them, and their
// customers' names.
func (e *Endpoints) shown(ctx context.Context, tx pgx.Tx, run Run, page []Notice) (shown, error) {
	if err := items(ctx, tx, page); err != nil {
		return shown{}, err
	}
	if err := charged(ctx, tx, page); err != nil {
		return shown{}, err
	}
	customers := make([]uuid.UUID, len(page))
	for i, n := range page {
		customers[i] = n.CustomerID
	}
	names, err := e.Partners.Names(ctx, customers)
	if err != nil {
		return shown{}, fmt.Errorf("collections: customers of %d dunning notices: %w", len(page), err)
	}
	return shown{run: run, customers: names}, nil
}

// GetCollectionWorklist implements GET /v1/collection-worklist: a
// company's customers with items overdue on the key date, the largest
// overdue amount first, one page of them with the worklist's totals.
func (e *Endpoints) GetCollectionWorklist(ctx context.Context, params gen.GetCollectionWorklistParams) (gen.GetCollectionWorklistRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	size, err := pagination.Size(params.PageSize.Value, params.PageSize.Set)
	if err != nil {
		return nil, err
	}
	collector := apitypes.MeOrID(params.Collector, p.ID)
	w, err := e.WorklistOf(ctx, params.LegalEntityID, params.KeyDate, collector)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("getCollectionWorklist|%s|%s|%s", params.LegalEntityID, params.KeyDate.Format(time.DateOnly), collector)
	page, next, err := e.page(w, scope, size, params.PageToken.Value, params.PageToken.Set)
	if err != nil {
		return nil, err
	}
	if err := e.describe(ctx, tx, w, page); err != nil {
		return nil, err
	}
	amount := func(m money.Minor) gen.Money { return apitypes.Money(m, w.Company.LocalCurrency, w.Exponent) }
	out := &gen.CollectionWorklist{LegalEntityID: w.Company.ID, CompanyCode: w.Company.Code, CompanyName: w.Company.Name, KeyDate: w.KeyDate,
		Currency: w.Company.LocalCurrency, CustomerCount: int32(len(w.Customers)), OpenAmount: amount(w.Open), OverdueAmount: amount(w.Overdue),
		DisputedAmount: amount(w.Disputed), OpenDisputeCases: w.DisputedCases, PromisedAmount: amount(w.Promised),
		ResubmissionCount: w.Resubmitted, ResubmissionOverdueAmount: amount(w.ResubmittedOverdue),
		Items: make([]gen.CollectionWorklistCustomer, len(page))}
	for i, c := range page {
		out.Items[i] = gen.CollectionWorklistCustomer{CustomerID: c.CustomerID, CustomerNumber: c.Number, CustomerName: c.Name,
			OpenAmount: amount(c.Open), OverdueAmount: amount(c.Overdue), OldestDueDate: c.OldestDue, DunningLevel: c.Level,
			LastDunningDate: apitypes.OptDate(c.LastDunned), DisputedAmount: amount(c.Disputed), OpenDisputeCases: c.DisputedCases,
			PromisedAmount: amount(c.Promised), OpenPromises: c.OpenPromises, NextPromisedDate: apitypes.OptDate(c.NextPromised),
			BrokenPromises: c.BrokenPromises}
		if c.LastContact != nil {
			out.Items[i].LastContactedAt.SetTo(c.LastContact.At)
			out.Items[i].LastContactOutcome.SetTo(c.LastContact.Outcome)
			out.Items[i].LastContactOutcomeName.SetTo(c.LastContact.OutcomeName)
			out.Items[i].ResubmissionDate = apitypes.OptDate(c.LastContact.Resubmission)
		}
		if c.Collector != nil {
			out.Items[i].CollectorID.SetTo(c.Collector.ID)
			out.Items[i].CollectorName.SetTo(c.Collector.Name)
			out.Items[i].CollectorActive.SetTo(c.Collector.Active)
		}
	}
	if next != "" {
		out.NextPageToken.SetTo(next)
	}
	return out, nil
}
