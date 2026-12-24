package leases

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// modificationSelect reads modifications as one relation m with their
// contracts' numbers, companies and currencies: a listing's cursor names
// the modification's id without a table (pagination.Keyset).
const modificationSelect = `SELECT m.id, m.contract_id, m.document_number, m.legal_entity_id, m.schedule_version, m.contract_version,
		m.kind, m.effective_date, m.changes_from, m.first_line_no, m.term_months_before, m.term_months_after, m.payment_before, m.payment_after,
		m.rate_before, m.rate_after, m.liability_before, m.liability_after, m.right_of_use_before, m.right_of_use_after, m.profit_or_loss,
		m.reason, m.currency, m.exponent, m.journal_entry_id, m.journal_entry_year, m.journal_entry_number, m.created_at, m.created_by
	FROM (SELECT d.id, d.contract_id, k.document_number, k.legal_entity_id, d.schedule_version, d.contract_version, d.kind,
			d.effective_date, d.changes_from, d.first_line_no, d.term_months_before, d.term_months_after, d.payment_before, d.payment_after,
			trim_scale(d.rate_before)::text AS rate_before, trim_scale(d.rate_after)::text AS rate_after, d.liability_before,
			d.liability_after, d.right_of_use_before, d.right_of_use_after, d.profit_or_loss, d.reason, k.currency, c.exponent,
			d.journal_entry_id, d.journal_entry_year, d.journal_entry_number, d.created_at, d.created_by
		FROM leases.modification d JOIN leases.contract k ON k.tenant_id = d.tenant_id AND k.id = d.contract_id
		JOIN ref.currency c ON c.code = k.currency) AS m`

func scanModification(row pgx.Row) (Modification, error) {
	var m Modification
	err := row.Scan(m.columns()...)
	return m, errs.Wrapf(err, "scan lease modification")
}

// columns are the modification's fields in modificationSelect's order.
func (m *Modification) columns() []any {
	return []any{&m.ID, &m.ContractID, &m.DocumentNumber, &m.LegalEntityID, &m.ScheduleVersion, &m.ContractVersion, &m.Kind, &m.Effective,
		&m.ChangesFrom, &m.FirstLine, &m.TermBefore, &m.TermAfter, &m.PaymentBefore, &m.PaymentAfter, &m.RateBefore, &m.RateAfter,
		&m.LiabilityBefore, &m.LiabilityAfter, &m.RightOfUseBefore, &m.RightOfUseAfter, &m.ProfitOrLoss, &m.Reason, &m.Currency, &m.Exponent,
		&m.EntryID, &m.EntryYear, &m.EntryNumber, &m.CreatedAt, &m.CreatedBy}
}

// modificationAPI is a modification as the API gives it, every amount in
// the contract's currency, with its company named.
func modificationAPI(m Modification, le tenancy.Entity) gen.LeaseModification {
	a := func(v money.Minor) gen.Money { return apitypes.Money(v, m.Currency, m.Exponent) }
	out := gen.LeaseModification{ID: m.ID, LeaseContractID: m.ContractID, DocumentNumber: m.DocumentNumber, LegalEntityID: m.LegalEntityID,
		CompanyCode: le.Code, CompanyName: le.Name, ScheduleVersion: m.ScheduleVersion, ContractVersion: m.ContractVersion, Kind: m.Kind,
		EffectiveDate: m.Effective, ChangesFrom: m.ChangesFrom, FirstLineNo: m.FirstLine, TermMonthsBefore: m.TermBefore, TermMonthsAfter: m.TermAfter,
		PaymentBefore: a(m.PaymentBefore), PaymentAfter: a(m.PaymentAfter), AnnualDiscountRatePercentBefore: m.RateBefore,
		AnnualDiscountRatePercentAfter: m.RateAfter, LiabilityBefore: a(m.LiabilityBefore), LiabilityAfter: a(m.LiabilityAfter),
		RightOfUseBefore: a(m.RightOfUseBefore), RightOfUseAfter: a(m.RightOfUseAfter), ProfitOrLoss: a(m.ProfitOrLoss),
		Reason: m.Reason, Currency: m.Currency, JournalEntryID: apitypes.OptUUID(m.EntryID), JournalEntryNumber: apitypes.OptString(m.EntryNumber),
		CreatedAt: m.CreatedAt, CreatedBy: m.CreatedBy}
	if m.EntryYear != nil {
		out.JournalEntryYear = gen.NewOptInt32(int32(*m.EntryYear))
	}
	return out
}

// CreateLeaseModification implements POST
// /v1/lease-contracts/{id}/modifications (ADR-0073 §12).
func (e *Endpoints) CreateLeaseModification(ctx context.Context, req *gen.LeaseModificationCreate,
	params gen.CreateLeaseModificationParams) (gen.CreateLeaseModificationRes, error) {
	ch := Change{Kind: req.Kind, Effective: req.EffectiveDate, From: req.ChangesFrom.Or(req.EffectiveDate),
		TermMonths: apitypes.Ptr[int32](req.TermMonths), Rate: apitypes.Ptr[string](req.AnnualDiscountRatePercent), Reason: req.Reason}
	if m, ok := req.PaymentAmount.Get(); ok {
		ch.Payment = &Amount{Value: m.Amount, Currency: m.Currency}
	}
	m, err := e.Modify(ctx, params.ID, etag.IfMatch(params.IfMatch), ch)
	if err != nil {
		return nil, err
	}
	le, err := e.entity(ctx)(m.LegalEntityID)
	if err != nil {
		return nil, err
	}
	return &gen.LeaseModificationHeaders{ETag: gen.NewOptString(etag.Format(m.ContractVersion)),
		Location: gen.NewOptString(fmt.Sprintf("/v1/lease-contracts/%s/modifications?schedule_version=%d", m.ContractID, m.ScheduleVersion)),
		Response: modificationAPI(m, le)}, nil
}

var modificationSort = pagination.Sort{Default: "schedule_version", Fields: []pagination.Field{
	{Name: "schedule_version", Column: "m.schedule_version", Type: "integer"},
}}

// ListLeaseModifications implements GET
// /v1/lease-contracts/{id}/modifications: the contract's modifications by
// schedule version; a contract of a company the caller may not act in is
// not found.
func (e *Endpoints) ListLeaseModifications(ctx context.Context, params gen.ListLeaseModificationsParams) (gen.ListLeaseModificationsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, err := GetContract(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	version := apitypes.Ptr[int32](params.ScheduleVersion)
	scope := fmt.Sprintf("listLeaseModifications|%s|%v", c.ID, params.ScheduleVersion.Value)
	ks, err := e.Pages.Keyset(modificationSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("leases: page of modifications: %w", err)
	}
	query, args := ks.SQL(modificationSelect+` WHERE m.contract_id = $1 AND ($2::int IS NULL OR m.schedule_version = $2)`, []any{c.ID, version})
	rows, _ := tx.Query(ctx, query, args...)
	mods, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Modification, error) { return scanModification(r) })
	if err != nil {
		return nil, fmt.Errorf("leases: list modifications of contract %s: %w", c.DocumentNumber, err)
	}
	items, next, err := apitypes.PageWith(ks, mods, func(m Modification) (string, uuid.UUID) { return fmt.Sprint(m.ScheduleVersion), m.ID },
		func([]Modification) (tenancy.Entity, error) { return e.entity(ctx)(c.LegalEntityID) }, modificationAPI)
	if err != nil {
		return nil, err
	}
	return &gen.LeaseModificationPage{Items: items, NextPageToken: next}, nil
}
