package leases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// references is what contracts name by id, as their consumer reads it
// (REVIEW.md, API-consumer classes): their companies, lessors and cost
// centers.
type references struct {
	companies   map[uuid.UUID]tenancy.Entity
	lessors     map[uuid.UUID]partner.Named
	costCenters map[uuid.UUID]ledger.CostCenterRef
}

// references reads the contracts' companies, once each, their lessors'
// numbers and names and their cost centers' codes.
func (e *Endpoints) references(ctx context.Context, contracts []Contract) (references, error) {
	companies := make([]uuid.UUID, len(contracts))
	lessors, centers := make([]uuid.UUID, len(contracts)), make([]uuid.UUID, len(contracts))
	for i, c := range contracts {
		companies[i], lessors[i], centers[i] = c.LegalEntityID, c.LessorID, c.CostCenterID
	}
	return e.referencesOf(ctx, companies, lessors, centers)
}

// referencesOf reads the companies, once each, the lessors' numbers and
// names and the cost centers' codes.
func (e *Endpoints) referencesOf(ctx context.Context, companies, lessors, centers []uuid.UUID) (references, error) {
	refs := references{companies: map[uuid.UUID]tenancy.Entity{}}
	for _, id := range companies {
		if _, ok := refs.companies[id]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, id) // a stored contract's or run's legal entity exists
		if err != nil {
			return references{}, fmt.Errorf("leases: company %s: %w", id, err)
		}
		refs.companies[id] = le
	}
	var err error
	if refs.lessors, err = e.Partners.Names(ctx, lessors); err != nil {
		return references{}, fmt.Errorf("leases: %d lessors: %w", len(lessors), err)
	}
	if refs.costCenters, err = e.CostCenters.CostCenterRefs(ctx, centers); err != nil {
		return references{}, fmt.Errorf("leases: %d cost centers: %w", len(centers), err)
	}
	return refs, nil
}

// contractAPI is a contract as the API gives it, with what it names by
// id and every amount in its currency.
func contractAPI(c Contract, refs references) gen.LeaseContract {
	le, lessor := refs.companies[c.LegalEntityID], refs.lessors[c.LessorID]
	out := gen.LeaseContract{ID: c.ID, Version: c.Version, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy, UpdatedAt: c.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(c.UpdatedBy), DocumentNumber: c.DocumentNumber, LegalEntityID: c.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, LessorID: c.LessorID, LessorNumber: lessor.Number, LessorName: lessor.Name, CommencementDate: c.CommencementDate,
		EndDate: c.Terms().End(), TermMonths: c.TermMonths, PaymentAmount: apitypes.Money(c.PaymentAmount, c.Currency, c.Exponent),
		PaymentFrequency: c.Frequency, PaymentTiming: c.Timing, AnnualDiscountRatePercent: c.AnnualRate, CostCenterID: c.CostCenterID,
		CostCenterCode: refs.costCenters[c.CostCenterID].Code, Currency: c.Currency, PaymentCount: c.PaymentCount,
		TotalPayments: apitypes.Money(c.Total, c.Currency, c.Exponent), Status: c.Status,
		JournalEntryID: apitypes.OptUUID(c.EntryID), JournalEntryNumber: apitypes.OptString(c.EntryNumber), ScheduleVersion: c.ScheduleVersion,
		PaymentPosting: c.PaymentPosting}
	if c.Liability != nil {
		out.LeaseLiability = gen.NewOptMoney(apitypes.Money(*c.Liability, c.Currency, c.Exponent))
		out.RightOfUseAsset = gen.NewOptMoney(apitypes.Money(*c.RightOfUse, c.Currency, c.Exponent))
		out.JournalEntryYear = gen.NewOptInt32(int32(*c.EntryYear))
	}
	if c.Payments != nil {
		out.Payments = make([]gen.LeasePayment, len(c.Payments))
		for i, p := range c.Payments {
			out.Payments[i] = gen.LeasePayment{PaymentNo: p.No, DueDate: p.Due, Amount: apitypes.Money(p.Amount, c.Currency, c.Exponent)}
			if q := p.Posting; q != nil {
				out.Payments[i].Posting = gen.NewOptLeasePaymentPosting(gen.LeasePaymentPosting{LeaseRunID: q.RunID, JournalEntryID: q.EntryID,
					JournalEntryYear: int32(q.EntryYear), JournalEntryNumber: q.EntryNumber})
			}
		}
	}
	return out
}

// answer is a contract as an action answers it.
func (e *Endpoints) answer(ctx context.Context, c Contract) (gen.LeaseContract, error) {
	refs, err := e.references(ctx, []Contract{c})
	if err != nil {
		return gen.LeaseContract{}, err
	}
	return contractAPI(c, refs), nil
}

// CreateLeaseContract implements POST /v1/lease-contracts.
func (e *Endpoints) CreateLeaseContract(ctx context.Context, req *gen.LeaseContractCreate, _ gen.CreateLeaseContractParams) (gen.CreateLeaseContractRes, error) {
	c, err := e.Create(ctx, Input{LegalEntityID: req.LegalEntityID, LessorID: req.LessorID, CostCenterID: req.CostCenterID,
		Commencement: req.CommencementDate, TermMonths: req.TermMonths, Payment: Amount{Value: req.PaymentAmount.Amount, Currency: req.PaymentAmount.Currency},
		Frequency: req.PaymentFrequency, Timing: req.PaymentTiming, Rate: req.AnnualDiscountRatePercent,
		PaymentPosting: req.PaymentPosting.Or(PostedByInvoice)})
	if err != nil {
		return nil, err
	}
	out, err := e.answer(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.LeaseContractHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Location: gen.NewOptString("/v1/lease-contracts/" + c.ID.String()),
		Response: out}, nil
}

// GetLeaseContract implements GET /v1/lease-contracts/{id}.
func (e *Endpoints) GetLeaseContract(ctx context.Context, params gen.GetLeaseContractParams) (gen.GetLeaseContractRes, error) {
	c, err := GetContract(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.answer(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.GetLeaseContractOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: out}, nil
}

// ActivateLeaseContract implements POST /v1/lease-contracts/{id}:activate.
func (e *Endpoints) ActivateLeaseContract(ctx context.Context, params gen.ActivateLeaseContractParams) (gen.ActivateLeaseContractRes, error) {
	c, err := e.Activate(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.answer(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateLeaseContractOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: out}, nil
}

// UpdateLeaseContract implements PATCH /v1/lease-contracts/{id}: a
// contract entered wrong corrected (ADR-0073 §10).
func (e *Endpoints) UpdateLeaseContract(ctx context.Context, req *gen.LeaseContractUpdate, params gen.UpdateLeaseContractParams) (gen.UpdateLeaseContractRes, error) {
	corr := Correction{LessorID: apitypes.Ptr[uuid.UUID](req.LessorID), CostCenterID: apitypes.Ptr[uuid.UUID](req.CostCenterID),
		Commencement: apitypes.Ptr[time.Time](req.CommencementDate), TermMonths: apitypes.Ptr[int32](req.TermMonths),
		Frequency: apitypes.Ptr[string](req.PaymentFrequency), Timing: apitypes.Ptr[string](req.PaymentTiming),
		Rate: apitypes.Ptr[string](req.AnnualDiscountRatePercent), Reason: apitypes.Ptr[string](req.Reason),
		PaymentPosting: apitypes.Ptr[string](req.PaymentPosting)}
	if m, ok := req.PaymentAmount.Get(); ok {
		corr.Payment = &Amount{Value: m.Amount, Currency: m.Currency}
	}
	c, err := e.Correct(ctx, params.ID, etag.IfMatch(params.IfMatch), corr)
	if err != nil {
		return nil, err
	}
	out, err := e.answer(ctx, c)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateLeaseContractOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: out}, nil
}

// GetLeaseSchedule implements GET /v1/lease-contracts/{id}/schedule: a
// draft's computed on read, an active contract's as stored.
func (e *Endpoints) GetLeaseSchedule(ctx context.Context, params gen.GetLeaseScheduleParams) (gen.GetLeaseScheduleRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, err := GetContract(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	s, err := c.Schedule(ctx, tx)
	if err != nil {
		return nil, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, c.LegalEntityID) // a stored contract's legal entity exists
	if err != nil {
		return nil, fmt.Errorf("leases: company of contract %s: %w", c.ID, err)
	}
	return scheduleAPI(c, le, s), nil
}

// scheduleAPI is a schedule as the API gives it, every amount in the
// contract's currency, with its totals.
func scheduleAPI(c Contract, le tenancy.Entity, s Schedule) *gen.LeaseSchedule {
	m := func(a money.Minor) gen.Money { return apitypes.Money(a, c.Currency, c.Exponent) }
	t := c.Terms()
	out := &gen.LeaseSchedule{LeaseContractID: c.ID, DocumentNumber: c.DocumentNumber, LegalEntityID: c.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, Status: c.Status, Currency: c.Currency, CommencementDate: c.CommencementDate, PaymentTiming: c.Timing,
		PaymentsPerYear: int32(t.perYear()), AnnualDiscountRatePercent: c.AnnualRate, LeaseLiability: m(s.Liability),
		CommencementPayment: m(s.CommencementPayment), RightOfUseAsset: m(s.RightOfUse), Lines: make([]gen.LeaseScheduleLine, len(s.Lines)),
		ScheduleVersion: c.ScheduleVersion}
	var interest, depreciation money.Minor
	for i, l := range s.Lines {
		out.Lines[i] = gen.LeaseScheduleLine{LineNo: l.No, PeriodStart: l.Start, PeriodEnd: l.End, PaymentDate: l.PaymentDate, OpeningLiability: m(l.Opening),
			Payment: m(l.Payment), Interest: m(l.Interest), ClosingLiability: m(l.Closing), Depreciation: m(l.Depreciation),
			RightOfUseClosing: m(l.RightOfUseCarrying)}
		interest += l.Interest
		depreciation += l.Depreciation
	}
	out.Totals = gen.LeaseScheduleTotals{Payments: m(c.Total), Interest: m(interest), Depreciation: m(depreciation)}
	return out
}

var contractSort = pagination.Sort{Default: "document_number", Fields: []pagination.Field{
	{Name: "document_number", Column: "k.document_number", Type: "text"},
}}

// ListLeaseContracts implements GET /v1/lease-contracts: the contracts of
// the companies the caller may act in, by number, without their payments.
func (e *Endpoints) ListLeaseContracts(ctx context.Context, params gen.ListLeaseContractsParams) (gen.ListLeaseContractsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, lessor := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.LessorID)
	scope := fmt.Sprintf("listLeaseContracts|%s|%s|%s", le, lessor, params.Status.Value)
	ks, err := e.Pages.Keyset(contractSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("leases: page of contracts: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("leases: company access for contracts: %w", err)
	}
	query, args := ks.SQL(listSelect+` WHERE ($1 OR k.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR k.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR k.lessor_id = $4) AND ($5 = '' OR k.status = $5)`,
		[]any{access.All, access.IDs, le, lessor, params.Status.Value})
	rows, _ := tx.Query(ctx, query, args...)
	contracts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contract, error) { return scanContract(r) })
	if err != nil {
		return nil, fmt.Errorf("leases: list contracts: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, contracts, func(c Contract) (string, uuid.UUID) { return c.DocumentNumber, c.ID },
		func(page []Contract) (references, error) { return e.references(ctx, page) }, contractAPI)
	if err != nil {
		return nil, err
	}
	return &gen.LeaseContractPage{Items: items, NextPageToken: next}, nil
}

// GetLeaseLiabilitySplit implements GET /v1/lease-liability-split: the
// lease liability at a key date split into current and non-current, by
// contract, reconciled to the lease liability account (ADR-0073 §11).
func (e *Endpoints) GetLeaseLiabilitySplit(ctx context.Context, params gen.GetLeaseLiabilitySplitParams) (gen.GetLeaseLiabilitySplitRes, error) {
	s, err := e.LiabilitySplit(ctx, params.LegalEntityID, apitypes.Ptr[uuid.UUID](params.LedgerID), params.KeyDate)
	if err != nil {
		return nil, err
	}
	companies, lessors, centers := make([]uuid.UUID, len(s.Lines)), make([]uuid.UUID, len(s.Lines)), make([]uuid.UUID, len(s.Lines))
	for i, l := range s.Lines {
		companies[i], lessors[i], centers[i] = s.Company.ID, l.LessorID, l.CostCenterID
	}
	refs, err := e.referencesOf(ctx, companies, lessors, centers)
	if err != nil {
		return nil, err
	}
	return splitAPI(s, refs), nil
}

// splitAPI is a split as the API gives it, every amount in the company's
// local currency, with what it names by id.
func splitAPI(s Split, refs references) *gen.LeaseLiabilitySplit {
	m := func(a money.Minor) gen.Money { return apitypes.Money(a, s.Company.LocalCurrency, s.Exponent) }
	out := &gen.LeaseLiabilitySplit{
		LegalEntityID: s.Company.ID, CompanyCode: s.Company.Code, CompanyName: s.Company.Name,
		LedgerID: s.Ledger.ID, LedgerCode: s.Ledger.Code, LedgerName: s.Ledger.Name,
		KeyDate: s.KeyDate, CurrentUntil: s.Until, Currency: s.Company.LocalCurrency,
		Items: make([]gen.LeaseLiabilitySplitItem, len(s.Lines)),
		Totals: gen.LeaseLiabilitySplitTotals{
			Liability: m(s.Liability), Current: m(s.Current), NonCurrent: m(s.NonCurrent), InterestNotPosted: m(s.InterestNotPosted),
		},
		Reconciliation: gen.LeaseLiabilityReconciliation{
			AccountID: s.Account.ID, AccountNumber: s.Account.Number, AccountName: s.Account.Name,
			AccountBalance: m(s.AccountBalance), PostedLiability: m(s.PostedLiability), Difference: m(s.Difference),
		},
	}
	for i, l := range s.Lines {
		lessor := refs.lessors[l.LessorID]
		out.Items[i] = gen.LeaseLiabilitySplitItem{
			LeaseContractID: l.ContractID, DocumentNumber: l.DocumentNumber,
			LessorID: l.LessorID, LessorNumber: lessor.Number, LessorName: lessor.Name,
			CostCenterID: l.CostCenterID, CostCenterCode: refs.costCenters[l.CostCenterID].Code,
			CommencementDate: l.Terms.Commencement, EndDate: l.Terms.End(),
			Liability: m(l.Liability), Current: m(l.Current), NonCurrent: m(l.NonCurrent), InterestNotPosted: m(l.InterestNotPosted),
		}
	}
	return out
}
