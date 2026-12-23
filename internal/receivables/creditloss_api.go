package receivables

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The API of the allowance for expected credit losses (V020; ADR-0063 As
// built V020): the provision matrix, the proposal of its rates and the
// runs, each naming what it references by number and name (REVIEW.md,
// API-consumer classes).

// CreateCreditLossMatrix implements POST /v1/credit-loss-matrices.
func (e *Endpoints) CreateCreditLossMatrix(ctx context.Context, req *gen.CreditLossMatrixCreate, _ gen.CreateCreditLossMatrixParams) (gen.CreateCreditLossMatrixRes, error) {
	m, err := e.CreateLossMatrix(ctx, LossMatrixInput{LegalEntityID: req.LegalEntityID, Days: req.AgingDays, Rates: req.Rates, Groups: groupsFrom(req.Groups)})
	if err != nil {
		return nil, err
	}
	out, err := e.matrixToAPI(ctx, m)
	if err != nil {
		return nil, err
	}
	return &gen.CreditLossMatrixHeaders{ETag: gen.NewOptString(etag.Format(m.Version)), Location: gen.NewOptString("/v1/credit-loss-matrices/" +
		m.LegalEntityID.String()), Response: out}, nil
}

// GetCreditLossMatrix implements GET /v1/credit-loss-matrices/{legal_entity_id}.
func (e *Endpoints) GetCreditLossMatrix(ctx context.Context, params gen.GetCreditLossMatrixParams) (gen.GetCreditLossMatrixRes, error) {
	m, _, err := e.GetLossMatrix(ctx, params.LegalEntityID)
	if err != nil {
		return nil, err
	}
	out, err := e.matrixToAPI(ctx, m)
	if err != nil {
		return nil, err
	}
	return &gen.GetCreditLossMatrixOKHeaders{ETag: gen.NewOptString(etag.Format(m.Version)), Response: out}, nil
}

// UpdateCreditLossMatrix implements PATCH /v1/credit-loss-matrices/{legal_entity_id}.
func (e *Endpoints) UpdateCreditLossMatrix(ctx context.Context, req *gen.CreditLossMatrixUpdate, params gen.UpdateCreditLossMatrixParams) (gen.UpdateCreditLossMatrixRes, error) {
	ch := LossMatrixChange{Days: req.AgingDays, Rates: req.Rates}
	if req.Groups != nil {
		g := groupsFrom(req.Groups)
		ch.Groups = &g
	}
	m, err := e.UpdateLossMatrix(ctx, params.LegalEntityID, etag.IfMatch(params.IfMatch), ch)
	if err != nil {
		return nil, err
	}
	out, err := e.matrixToAPI(ctx, m)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateCreditLossMatrixOKHeaders{ETag: gen.NewOptString(etag.Format(m.Version)), Response: out}, nil
}

// groupsFrom is the groups a request gives, never nil, so "groups: []"
// replaces the matrix's groups with none.
func groupsFrom(in []gen.CreditLossGroupInput) []LossGroup {
	out := make([]LossGroup, len(in))
	for i, g := range in {
		out[i] = LossGroup{Code: g.Code, Name: g.Name, Rates: g.Rates, Customers: g.CustomerIds}
	}
	return out
}

// matrixToAPI is a matrix as the API shows it: its company by code and
// name, its rates by bucket and its groups' customers by number and name,
// in number order.
func (e *Endpoints) matrixToAPI(ctx context.Context, m LossMatrix) (gen.CreditLossMatrix, error) {
	le, _, err := e.LegalEntities.Entity(ctx, m.LegalEntityID) // a matrix's company exists
	if err != nil {
		return gen.CreditLossMatrix{}, fmt.Errorf("receivables: company of the credit loss matrix %s: %w", m.LegalEntityID, err)
	}
	var ids []uuid.UUID
	for _, g := range m.Groups {
		ids = append(ids, g.Customers...)
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return gen.CreditLossMatrix{}, fmt.Errorf("receivables: customers of the credit loss matrix of %s: %w", le.Code, err)
	}
	out := gen.CreditLossMatrix{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, AgingDays: m.Days, Rates: ratesToAPI(m.Rates, m.Days),
		Groups: make([]gen.CreditLossGroup, len(m.Groups)), Version: m.Version, CreatedAt: m.CreatedAt, CreatedBy: m.CreatedBy, UpdatedAt: m.UpdatedAt,
		UpdatedBy: m.UpdatedBy}
	for i, g := range m.Groups {
		customers := make([]gen.CreditLossGroupCustomer, len(g.Customers))
		for j, c := range g.Customers {
			customers[j] = gen.CreditLossGroupCustomer{CustomerID: c, CustomerNumber: names[c].Number, CustomerName: names[c].Name}
		}
		sortByNumber(customers)
		out.Groups[i] = gen.CreditLossGroup{Code: g.Code, Name: g.Name, Rates: ratesToAPI(g.Rates, m.Days), Customers: customers}
	}
	return out, nil
}

// ratesToAPI is a rate list by bucket, each named as the aging names it.
func ratesToAPI(rates []string, days []int32) []gen.CreditLossRate {
	out := make([]gen.CreditLossRate, len(rates))
	for i, r := range rates {
		name, from, to := ledger.AgingRange(i, days)
		out[i] = gen.CreditLossRate{Bucket: name, DaysFrom: apitypes.OptInt32(from), DaysTo: apitypes.OptInt32(to), RatePercent: r}
	}
	return out
}

// GetCreditLossRateProposal implements GET /v1/credit-loss-rate-proposal.
func (e *Endpoints) GetCreditLossRateProposal(ctx context.Context, params gen.GetCreditLossRateProposalParams) (gen.GetCreditLossRateProposalRes, error) {
	pr, err := e.ProposeLossRates(ctx, LossProposalQuery{LegalEntity: params.LegalEntityID, CohortDate: params.CohortDate,
		ObservedUntil: apitypes.Ptr[time.Time](params.ObservedUntil)})
	if err != nil {
		return nil, err
	}
	le := pr.Company
	out := &gen.CreditLossRateProposal{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, Currency: le.LocalCurrency,
		CohortDate: pr.CohortDate, ObservedUntil: pr.ObservedUntil, AgingDays: pr.Days, Rows: make([]gen.CreditLossProposalRow, len(pr.Rows))}
	if pr.Matrix != nil {
		out.MatrixVersion = gen.NewOptInt32(pr.Matrix.Version)
	}
	money := func(m money.Minor) gen.Money { return apitypes.Money(m, le.LocalCurrency, pr.Exponent) }
	for i, r := range pr.Rows {
		row := gen.CreditLossProposalRow{CustomerCount: r.Customers, Buckets: make([]gen.CreditLossProposalBucket, len(r.Buckets))}
		if r.Group != nil {
			row.GroupCode, row.GroupName = gen.NewOptString(r.Group.Code), gen.NewOptString(r.Group.Name)
		}
		for j, b := range r.Buckets {
			name, from, to := ledger.AgingRange(j, pr.Days)
			row.Buckets[j] = gen.CreditLossProposalBucket{Bucket: name, DaysFrom: apitypes.OptInt32(from), DaysTo: apitypes.OptInt32(to), ItemCount: b.Items,
				OpenAmount: money(b.Open), WrittenOffAmount: money(b.WrittenOff), ProposedRatePercent: apitypes.OptText(b.Proposed),
				CurrentRatePercent: apitypes.OptText(b.Current)}
		}
		out.Rows[i] = row
	}
	return out, nil
}

// CreateCreditLossRun implements POST /v1/credit-loss-runs.
func (e *Endpoints) CreateCreditLossRun(ctx context.Context, req *gen.CreditLossRunCreate, _ gen.CreateCreditLossRunParams) (gen.CreateCreditLossRunRes, error) {
	r, err := e.CreateLossRun(ctx, req.LegalEntityID, req.KeyDate)
	if err != nil {
		return nil, err
	}
	companies, err := e.lossCompanies(ctx, []LossRun{r})
	if err != nil {
		return nil, err
	}
	return &gen.CreditLossRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Location: gen.NewOptString("/v1/credit-loss-runs/" + r.ID.String()),
		Response: lossRunToAPI(r, companies)}, nil
}

// GetCreditLossRun implements GET /v1/credit-loss-runs/{id}.
func (e *Endpoints) GetCreditLossRun(ctx context.Context, params gen.GetCreditLossRunParams) (gen.GetCreditLossRunRes, error) {
	r, err := GetLossRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	companies, err := e.lossCompanies(ctx, []LossRun{r})
	if err != nil {
		return nil, err
	}
	return &gen.GetCreditLossRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: lossRunToAPI(r, companies)}, nil
}

var lossRunSort = pagination.Sort{Default: "key_date", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "key_date", Column: "r.key_date", Type: "date"},
}}

// ListCreditLossRuns implements GET /v1/credit-loss-runs: the runs of the
// companies the caller may act in, the latest key date first.
func (e *Endpoints) ListCreditLossRuns(ctx context.Context, params gen.ListCreditLossRunsParams) (gen.ListCreditLossRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le := apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	ks, err := e.Pages.Keyset(lossRunSort, fmt.Sprintf("listCreditLossRuns|%s", idText(le)), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("receivables: page of credit loss runs: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("receivables: company access for credit loss runs: %w", err)
	}
	q, args := ks.SQL(`SELECT * FROM (`+lossRunSelect+`) r WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)`,
		[]any{access.All, access.IDs, le})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (LossRun, error) { return scanLossRun(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: list credit loss runs: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, runs, func(r LossRun) (string, uuid.UUID) { return r.KeyDate.Format(time.DateOnly), r.ID },
		func(page []LossRun) (map[uuid.UUID]tenancy.Entity, error) { return e.lossCompanies(ctx, page) }, lossRunToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.CreditLossRunPage{Items: items, NextPageToken: next}, nil
}

// lossCompanies reads the runs' companies, once each.
func (e *Endpoints) lossCompanies(ctx context.Context, runs []LossRun) (map[uuid.UUID]tenancy.Entity, error) {
	out := map[uuid.UUID]tenancy.Entity{}
	for _, r := range runs {
		if _, ok := out[r.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a run's company exists
		if err != nil {
			return nil, fmt.Errorf("receivables: company of credit loss run %s: %w", r.ID, err)
		}
		out[r.LegalEntityID] = le
	}
	return out, nil
}

// lossRunToAPI is a run as the API shows it, with its company by code and
// name and every bucket's sums.
func lossRunToAPI(r LossRun, companies map[uuid.UUID]tenancy.Entity) gen.CreditLossRun {
	le := companies[r.LegalEntityID]
	m := func(v money.Minor) gen.Money { return apitypes.Money(v, r.Currency, r.Exponent) }
	out := gen.CreditLossRun{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), LegalEntityID: r.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name, KeyDate: r.KeyDate,
		Status: r.Status, MatrixVersion: r.MatrixVersion, AgingDays: r.Days, Currency: r.Currency, CustomerCount: r.Customers, ItemCount: r.Items,
		OpenAmount: m(r.Open), CreditApplied: m(r.Credit), BaseAmount: m(r.Base), Allowance: m(r.Allowance),
		Buckets: make([]gen.CreditLossRunBucket, len(r.Buckets))}
	for i, b := range r.Buckets {
		name, from, to := ledger.AgingRange(i, r.Days)
		out.Buckets[i] = gen.CreditLossRunBucket{Bucket: name, DaysFrom: apitypes.OptInt32(from), DaysTo: apitypes.OptInt32(to), ItemCount: b.Items,
			OpenAmount: m(b.Open), CreditApplied: m(b.Credit), BaseAmount: m(b.Base), Allowance: m(b.Allowance)}
	}
	if p := r.Posting; p != nil {
		out.Posting = gen.NewOptCreditLossRunPosting(gen.CreditLossRunPosting{PreviousRunID: apitypes.OptUUID(p.PreviousRunID),
			PreviousKeyDate: apitypes.OptDate(p.PreviousKeyDate), PreviousAllowance: m(p.Previous), Change: m(p.Change),
			JournalEntryID: apitypes.OptUUID(p.EntryID), JournalEntryNumber: apitypes.OptText(p.DocumentNumber), PostedAt: p.At, PostedBy: p.By})
	}
	if v := r.Reversal; v != nil {
		out.Reversal = gen.NewOptCreditLossRunReversal(gen.CreditLossRunReversal{JournalEntryID: apitypes.OptUUID(v.EntryID),
			JournalEntryNumber: apitypes.OptText(v.DocumentNumber), Reason: v.Reason, ReversedAt: v.At, ReversedBy: v.By})
	}
	return out
}

// ListCreditLossRunCustomers implements GET
// /v1/credit-loss-runs/{id}/customers: a page of the run's customers by
// id, each with its lines.
func (e *Endpoints) ListCreditLossRunCustomers(ctx context.Context, params gen.ListCreditLossRunCustomersParams) (gen.ListCreditLossRunCustomersRes, error) {
	r, err := GetLossRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	page, err := e.LossRunCustomers(ctx, r, params.PageSize.Value, params.PageSize.Set, apitypes.Ptr[string](params.PageToken))
	if err != nil {
		return nil, err
	}
	out := &gen.CreditLossRunCustomerPage{Items: make([]gen.CreditLossRunCustomer, len(page.Customers)), NextPageToken: apitypes.OptText(page.Next)}
	m := func(v money.Minor) gen.Money { return apitypes.Money(v, r.Currency, r.Exponent) }
	for i, c := range page.Customers {
		row := gen.CreditLossRunCustomer{CustomerID: c.ID, CustomerNumber: c.Number, CustomerName: c.Name, GroupCode: apitypes.OptText(c.Group),
			ItemCount: c.Total.Items, OpenAmount: m(c.Total.Open), CreditApplied: m(c.Total.Credit), BaseAmount: m(c.Total.Base),
			Allowance: m(c.Total.Allowance), Lines: make([]gen.CreditLossRunLine, len(c.Lines))}
		for j, l := range c.Lines {
			name, from, to := ledger.AgingRange(l.Bucket, r.Days)
			row.Lines[j] = gen.CreditLossRunLine{Bucket: name, DaysFrom: apitypes.OptInt32(from), DaysTo: apitypes.OptInt32(to), ItemCount: l.Items,
				OpenAmount: m(l.Open), CreditApplied: m(l.Credit), BaseAmount: m(l.Base), RatePercent: l.Rate, Allowance: m(l.Allowance)}
		}
		out.Items[i] = row
	}
	return out, nil
}

// sortByNumber orders a group's customers by number, then id.
func sortByNumber(cs []gen.CreditLossGroupCustomer) {
	slices.SortFunc(cs, func(a, b gen.CreditLossGroupCustomer) int {
		return cmp.Or(cmp.Compare(a.CustomerNumber, b.CustomerNumber), bytes.Compare(a.CustomerID[:], b.CustomerID[:]))
	})
}
