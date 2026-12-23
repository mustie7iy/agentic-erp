package receivables

import (
	"context"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
)

// The API of posting, reversing and reporting a credit loss run (V020
// slice 2; ADR-0063 As built V020).

// PostCreditLossRun implements POST /v1/credit-loss-runs/{id}:post.
func (e *Endpoints) PostCreditLossRun(ctx context.Context, params gen.PostCreditLossRunParams) (gen.PostCreditLossRunRes, error) {
	r, err := e.PostLossRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	companies, err := e.lossCompanies(ctx, []LossRun{r})
	if err != nil {
		return nil, err
	}
	return &gen.PostCreditLossRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: lossRunToAPI(r, companies)}, nil
}

// ReverseCreditLossRun implements POST /v1/credit-loss-runs/{id}:reverse.
func (e *Endpoints) ReverseCreditLossRun(ctx context.Context, req *gen.CreditLossRunReverse,
	params gen.ReverseCreditLossRunParams) (gen.ReverseCreditLossRunRes, error) {
	r, err := e.ReverseLossRun(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	companies, err := e.lossCompanies(ctx, []LossRun{r})
	if err != nil {
		return nil, err
	}
	return &gen.PostCreditLossRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: lossRunToAPI(r, companies)}, nil
}

// GetCreditLossRunReport implements GET /v1/credit-loss-runs/{id}/report.
func (e *Endpoints) GetCreditLossRunReport(ctx context.Context, params gen.GetCreditLossRunReportParams) (gen.GetCreditLossRunReportRes, error) {
	r, rep, err := LossRunReport(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	companies, err := e.lossCompanies(ctx, []LossRun{r})
	if err != nil {
		return nil, err
	}
	le := companies[r.LegalEntityID]
	m := func(v money.Minor) gen.Money { return apitypes.Money(v, r.Currency, r.Exponent) }
	out := &gen.CreditLossRunReport{CreditLossRunID: r.ID, LegalEntityID: r.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name, KeyDate: r.KeyDate,
		Status: r.Status, MatrixVersion: r.MatrixVersion, AgingDays: r.Days, Currency: r.Currency, CustomerCount: r.Customers, ItemCount: r.Items,
		OpenAmount: m(r.Open), CreditApplied: m(r.Credit), BaseAmount: m(r.Base), Rows: make([]gen.CreditLossRunReportRow, len(rep.Rows)),
		Allowance: m(r.Allowance), Change: m(rep.Movement.Change), Posted: rep.Movement.Posted}
	for i, row := range rep.Rows {
		name, from, to := ledger.AgingRange(row.Bucket, r.Days)
		out.Rows[i] = gen.CreditLossRunReportRow{Bucket: name, DaysFrom: apitypes.OptInt32(from), DaysTo: apitypes.OptInt32(to),
			GroupCode: apitypes.OptText(row.Group), CustomerCount: row.Customers, ItemCount: row.Items, OpenAmount: m(row.Open),
			CreditApplied: m(row.Credit), BaseAmount: m(row.Base), RatePercent: row.Rate, Allowance: m(row.Allowance)}
	}
	if prev := rep.Movement.Previous; prev != nil {
		out.PreviousRunID = gen.NewOptUUID(prev.ID)
		out.PreviousKeyDate = gen.NewOptDate(prev.KeyDate)
		out.PreviousAllowance = gen.NewOptMoney(m(prev.Allowance))
	}
	return out, nil
}
