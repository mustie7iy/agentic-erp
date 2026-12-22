package payments

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// runToAPI is run r, its house bank named by its code from codes.
func runToAPI(r Run, codes map[uuid.UUID]string) gen.PaymentRun {
	out := gen.PaymentRun{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), DocumentNumber: r.DocumentNumber, LegalEntityID: r.LegalEntityID, HouseBankID: apitypes.OptUUID(r.HouseBankID),
		RunDate: r.RunDate, DueBy: r.DueBy, TotalAmount: apitypes.Money(r.Total, r.Currency, r.Exponent), Status: r.Status, ProposedBy: r.ProposedBy,
		DecidedBy: apitypes.OptUUID(r.DecidedBy), OperationID: apitypes.OptUUID(r.OperationID), ReleaseOperationID: apitypes.OptUUID(r.ReleaseOpID)}
	if r.HouseBankID != nil {
		out.HouseBankCode.SetTo(codes[*r.HouseBankID])
	}
	if r.DecidedAt != nil {
		out.DecidedAt.SetTo(*r.DecidedAt)
	}
	if a := r.Release; a != nil {
		out.ReleaseApproval.SetTo(gen.PaymentRunReleaseApproval{RequestID: a.RequestID, Status: a.Status,
			RequestedTotal: apitypes.Money(a.Total, r.Currency, r.Exponent), ApprovedBy: apitypes.OptUUID(a.ApprovedBy)})
		if a.ApprovedAt != nil {
			out.ReleaseApproval.Value.ApprovedAt.SetTo(*a.ApprovedAt)
		}
	}
	return out
}

// bankOfRun is the house bank of run r: nil for a run proposed without one.
func bankOfRun(r Run) *uuid.UUID { return r.HouseBankID }

func runOK(ctx context.Context, r Run) (*gen.RejectPaymentRunOKHeaders, error) {
	out, err := withBank(ctx, r, bankOfRun, runToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: payment run %s: %w", r.ID, err)
	}
	return &gen.RejectPaymentRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

// paymentToAPI is payment p of run r, named by refs; a payment that names
// no house bank is paid by its run's. Its supplier's bank account is given
// only when refs hold it, that is to a caller who may read business
// partners (mayShowAccounts).
func paymentToAPI(p Payment, r Run, refs paymentRefs) gen.Payment {
	currency, exp, numbers := r.Currency, r.Exponent, refs.numbers
	out := gen.Payment{ID: p.ID, CreatedAt: p.CreatedAt, CreatedBy: p.CreatedBy, PaymentRunID: p.RunID, SupplierID: p.SupplierID, SupplierName: refs.suppliers[p.SupplierID].Name,
		BankAccountID: p.BankAccountID, Amount: apitypes.Money(p.Amount, currency, exp),
		DiscountAmount: gen.NewOptMoney(apitypes.Money(p.Discount, currency, exp)), WithholdingAmount: gen.NewOptMoney(apitypes.Money(p.Withholding, currency, exp)),
		EndToEndID: p.EndToEndID, JournalEntryID: apitypes.OptUUID(p.JournalEntryID), Kind: gen.NewOptString(p.Kind),
		DownPaymentRequestID: apitypes.OptUUID(p.RequestID), HouseBankID: apitypes.OptUUID(bankOf(r, p)), Items: make([]gen.PaymentItem, len(p.Items))}
	if account, ok := refs.accounts[p.BankAccountID]; ok {
		out.BankAccountLast4.SetTo(account.AccountLast4)
		out.BankAccountScheme.SetTo(account.AccountScheme)
		out.BankAccountHolderName.SetTo(account.HolderName)
		out.BankAccountBic = apitypes.OptString(account.BIC)
		out.BankAccountInstitutionNumber = apitypes.OptString(account.InstitutionNumber)
		out.BankAccountTransitNumber = apitypes.OptString(account.TransitNumber)
	}
	if bank := bankOf(r, p); bank != nil {
		out.HouseBankCode.SetTo(refs.houseBanks[*bank])
	}
	if p.JournalEntryID != nil {
		out.JournalEntryNumber.SetTo(numbers[*p.JournalEntryID])
	}
	if p.Method != nil {
		out.PaymentMethod.SetTo(*p.Method)
		out.PaymentMethodSource.SetTo(methodSource(p))
	}
	if p.DiscountUntil != nil {
		out.DiscountUntil.SetTo(*p.DiscountUntil)
	}
	if p.RequestID != nil {
		out.DownPaymentRequestNumber.SetTo(numbers[*p.RequestID])
	}
	if p.RefundID != nil {
		out.CustomerRefundID.SetTo(*p.RefundID)
		out.CustomerRefundNumber.SetTo(numbers[*p.RefundID])
	}
	for i, it := range p.Items {
		out.Items[i] = gen.PaymentItem{FiscalYear: int32(it.FiscalYear), JournalEntryID: it.EntryID, DocumentNumber: numbers[it.EntryID], LineNo: it.LineNo,
			Amount: apitypes.Money(it.Amount, currency, exp), DiscountAmount: gen.NewOptMoney(apitypes.Money(it.Discount, currency, exp)),
			WithholdingAmount: gen.NewOptMoney(apitypes.Money(it.Withholding, currency, exp)), DueDate: it.DueDate.Time, IsActive: it.Active}
	}
	return out
}

// methodSource is why a payment is paid by its method: its items fix it
// (`item`), it pays a refund, whose named method or else the run order's
// first decides (`refund`, V011), or the company's run order chose it
// (`run_order`).
func methodSource(p Payment) string {
	switch {
	case p.MethodFixed:
		return "item"
	case p.Kind == KindRefund:
		return "refund"
	}
	return "run_order"
}

// fileToAPI is bank file f, its house bank named by its code from codes.
func fileToAPI(f BankFile, codes map[uuid.UUID]string) gen.BankFile {
	out := gen.BankFile{ID: f.ID, Version: f.Version, CreatedAt: f.CreatedAt, CreatedBy: f.CreatedBy, UpdatedAt: f.UpdatedAt,
		PaymentRunID: f.RunID, HouseBankID: gen.NewOptUUID(f.HouseBankID), HouseBankCode: gen.NewOptString(codes[f.HouseBankID]), Format: f.Format, Status: f.Status}
	if f.Method != nil {
		out.PaymentMethod.SetTo(*f.Method)
	}
	return out
}

// ProposePaymentRun implements POST /v1/payment-runs:propose.
func (e *Endpoints) ProposePaymentRun(ctx context.Context, req *gen.PaymentRunPropose, _ gen.ProposePaymentRunParams) (gen.ProposePaymentRunRes, error) {
	op, err := e.ProposeRun(ctx, Proposal{LegalEntityID: req.LegalEntityID, HouseBankID: apitypes.Ptr[uuid.UUID](req.HouseBankID), Currency: req.Currency.Value,
		RunDate: req.RunDate, DueBy: req.DueBy})
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: operations.ToAPI(op)}, nil
}

// GetPaymentRun implements GET /v1/payment-runs/{id}.
func (e *Endpoints) GetPaymentRun(ctx context.Context, params gen.GetPaymentRunParams) (gen.GetPaymentRunRes, error) {
	r, err := GetRun(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := withBank(ctx, r, bankOfRun, runToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: payment run %s: %w", r.ID, err)
	}
	return &gen.PaymentRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

var runSort = pagination.Sort{Default: "run_date", Fields: []pagination.Field{
	{Name: "run_date", Column: "r.run_date", Type: "date"}, {Name: "document_number", Column: "r.document_number", Type: "text"},
}}

// ListPaymentRuns implements GET /v1/payment-runs.
func (e *Endpoints) ListPaymentRuns(ctx context.Context, params gen.ListPaymentRunsParams) (gen.ListPaymentRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, from, to := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[time.Time](params.RunDateFrom), apitypes.Ptr[time.Time](params.RunDateTo)
	scope := fmt.Sprintf("listPaymentRuns|%s|%s|%s|%v|%v", le, params.Status.Value, params.DocumentNumber.Value, from, to)
	ks, err := e.Pages.Keyset(runSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(runSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4 = '' OR r.status = $4) AND ($5 = '' OR r.document_number = $5) AND ($6::date IS NULL OR r.run_date >= $6)
		AND ($7::date IS NULL OR r.run_date <= $7)`, []any{access.All, access.IDs, le, params.Status.Value, params.DocumentNumber.Value, from, to})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) { return scanRun(r) })
	if err != nil {
		return nil, fmt.Errorf("payments: list payment runs: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, runs, func(r Run) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return r.DocumentNumber, r.ID
		}
		return r.RunDate.Format(time.DateOnly), r.ID
	}, banksOf(ctx, bankOfRun), runToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: list payment runs: %w", err)
	}
	return &gen.PaymentRunPage{Items: items, NextPageToken: next}, nil
}

// ReleasePaymentRun implements POST /v1/payment-runs/{id}:release.
func (e *Endpoints) ReleasePaymentRun(ctx context.Context, req gen.OptDecisionInput, params gen.ReleasePaymentRunParams) (gen.ReleasePaymentRunRes, error) {
	op, err := e.StartRelease(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Value.Comment.Value)
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: operations.ToAPI(op)}, nil
}

// SubmitPaymentRun implements POST /v1/payment-runs/{id}:submit.
func (e *Endpoints) SubmitPaymentRun(ctx context.Context, params gen.SubmitPaymentRunParams) (gen.SubmitPaymentRunRes, error) {
	r, err := e.SubmitRelease(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return runOK(ctx, r)
}

// RejectPaymentRun implements POST /v1/payment-runs/{id}:reject.
func (e *Endpoints) RejectPaymentRun(ctx context.Context, req *gen.ReasonInput, params gen.RejectPaymentRunParams) (gen.RejectPaymentRunRes, error) {
	r, err := e.RejectRun(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return runOK(ctx, r)
}

var byID = pagination.Sort{Default: "id", Fields: []pagination.Field{{Name: "id", Column: "id", Type: "uuid"}}}

func idKey[T any](id func(T) uuid.UUID) func(T) (string, uuid.UUID) {
	return func(v T) (string, uuid.UUID) { return id(v).String(), id(v) }
}

// ListPayments implements GET /v1/payment-runs/{id}/payments.
func (e *Endpoints) ListPayments(ctx context.Context, params gen.ListPaymentsParams) (gen.ListPaymentsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	sup := apitypes.Ptr[uuid.UUID](params.SupplierID)
	ks, err := e.Pages.Keyset(byID, fmt.Sprintf("listPayments|%s|%s", params.ID, sup), apitypes.Page(gen.OptString{}, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	r, err := get(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT * FROM (`+paymentSelect+` WHERE p.payment_run_id = $1 AND NOT `+dropped+` AND ($2::uuid IS NULL OR p.supplier_id = $2)) p WHERE true`,
		[]any{r.ID, sup})
	rows, _ := tx.Query(ctx, q, args...)
	pays, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Payment, error) { return scanPayment(row) })
	if err != nil {
		return nil, fmt.Errorf("payments: list payments of run %s: %w", r.ID, err)
	}
	page, next := pagination.Page(ks, pays, idKey(func(p Payment) uuid.UUID { return p.ID }))
	shown, err := mayShowAccounts(ctx, page)
	if err != nil {
		return nil, fmt.Errorf("payments: list payments of run %s: %w", r.ID, err)
	}
	refs, err := e.paymentRefs(ctx, r, page, shown)
	if err != nil {
		return nil, fmt.Errorf("payments: list payments of run %s: %w", r.ID, err)
	}
	out := gen.PaymentPage{Items: make([]gen.Payment, len(page))}
	for i, p := range page {
		out.Items[i] = paymentToAPI(p, r, refs)
	}
	if next != "" {
		out.NextPageToken.SetTo(next)
	}
	return &out, nil
}

// supplierNames names the suppliers of a page's rows (a run's payments or
// its exclusions), one call for the page; a supplier the partner context
// does not hold is an error, never a row shown without its supplier's
// name. supplier gives a row's supplier and how the error names the row.
func supplierNames[T any](ctx context.Context, payees Payees, rows []T, supplier func(T) (uuid.UUID, string)) (map[uuid.UUID]partner.Named, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i], _ = supplier(row) // the row's label is only for the error below
	}
	names, err := payees.Names(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id, what := supplier(row)
		if _, ok := names[id]; !ok {
			return nil, fmt.Errorf("supplier %s of %s is not a business partner", id, what)
		}
	}
	return names, nil
}

// ListPaymentExclusions implements GET /v1/payment-runs/{id}/exclusions.
func (e *Endpoints) ListPaymentExclusions(ctx context.Context, params gen.ListPaymentExclusionsParams) (gen.ListPaymentExclusionsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(byID, "listPaymentExclusions|"+params.ID.String(), apitypes.Page(gen.OptString{}, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	r, err := get(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	exs, err := exclusionsOf(ctx, tx, ks, r.ID)
	if err != nil {
		return nil, err
	}
	page, next := pagination.Page(ks, exs, idKey(func(x Exclusion) uuid.UUID { return x.ID }))
	refs, err := e.exclusionRefs(ctx, page)
	if err != nil {
		return nil, fmt.Errorf("payments: list exclusions of run %s: %w", r.ID, err)
	}
	out := gen.PaymentExclusionPage{Items: make([]gen.PaymentExclusion, len(page))}
	for i, x := range page {
		out.Items[i] = exclusionToAPI(x, r, refs)
	}
	if next != "" {
		out.NextPageToken.SetTo(next)
	}
	return &out, nil
}

// exclusionsOf reads the exclusions of run, in the keyset's order: the
// suppliers' items, keyed by supplier as before, the requests left out
// (T46c), keyed by request, the suppliers' items fixing a payment method,
// keyed by their row, and the refunds left out (V011), keyed by refund,
// their customer in supplier_id.
func exclusionsOf(ctx context.Context, tx pgx.Tx, ks *pagination.Keyset, run uuid.UUID) ([]Exclusion, error) {
	q, args := ks.SQL(`SELECT id, supplier_id, request_id, reason_code, amount, tax_code, request_tax_rate, run_tax_rate, payment_method, refund_id FROM (
		SELECT supplier_id AS id, supplier_id, NULL::uuid AS request_id, reason_code, amount, NULL AS tax_code, NULL AS request_tax_rate,
			NULL AS run_tax_rate, NULL AS payment_method, NULL::uuid AS refund_id FROM payments.payment_exclusion WHERE payment_run_id = $1
		UNION ALL
		SELECT down_payment_request_id, supplier_id, down_payment_request_id, reason_code, amount, tax_code, trim_scale(request_tax_rate)::text,
			trim_scale(run_tax_rate)::text, NULL, NULL FROM payments.request_exclusion WHERE payment_run_id = $1
		UNION ALL
		SELECT id, supplier_id, NULL, reason_code, amount, NULL, NULL, NULL, payment_method, NULL FROM payments.method_exclusion WHERE payment_run_id = $1
		UNION ALL
		SELECT customer_refund_id, customer_id, NULL, reason_code, amount, NULL, NULL, NULL, NULL, customer_refund_id
		FROM payments.refund_exclusion WHERE payment_run_id = $1) x
		WHERE true`, []any{run})
	rows, _ := tx.Query(ctx, q, args...)
	exs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Exclusion, error) {
		var x Exclusion
		return x, errs.Wrapf(row.Scan(&x.ID, &x.SupplierID, &x.RequestID, &x.Reason, &x.Amount, &x.TaxCode, &x.RequestTaxRate, &x.RunTaxRate, &x.Method,
			&x.RefundID), "scan exclusion")
	})
	if err != nil {
		return nil, fmt.Errorf("payments: read the exclusions of run %s: %w", run, err)
	}
	return exs, nil
}

// exclusionRefs are what a page of exclusions references, keyed by id: the
// partners' names and the numbers of the requests and refunds left out.
type exclusionRefs struct {
	names             map[uuid.UUID]partner.Named
	requests, refunds map[uuid.UUID]string
}

// exclusionRefs reads them, one call to each context for the page.
func (e *Endpoints) exclusionRefs(ctx context.Context, page []Exclusion) (exclusionRefs, error) {
	var refs exclusionRefs
	var err error
	if refs.names, err = supplierNames(ctx, e.Payees, page, func(x Exclusion) (uuid.UUID, string) { return x.SupplierID, "exclusion " + x.ID.String() }); err != nil {
		return refs, err
	}
	if refs.requests, err = idref.Resolve(ctx, e.DownPayments.Numbers, idref.Of(page, func(x Exclusion) *uuid.UUID { return x.RequestID }), requestRef); err != nil {
		return refs, err
	}
	refs.refunds, err = idref.Resolve(ctx, e.Refunds.Numbers, idref.Of(page, func(x Exclusion) *uuid.UUID { return x.RefundID }), refundRef)
	return refs, err
}

// exclusionToAPI is exclusion x of run r as the API shows it.
func exclusionToAPI(x Exclusion, r Run, refs exclusionRefs) gen.PaymentExclusion {
	out := gen.PaymentExclusion{SupplierID: x.SupplierID, SupplierName: refs.names[x.SupplierID].Name, DownPaymentRequestID: apitypes.OptUUID(x.RequestID),
		ReasonCode: x.Reason, Amount: apitypes.Money(x.Amount, r.Currency, r.Exponent), PaymentMethod: apitypes.OptString(x.Method),
		TaxCode: apitypes.OptString(x.TaxCode)}
	if x.RequestID != nil {
		out.DownPaymentRequestNumber.SetTo(refs.requests[*x.RequestID])
	}
	if x.RefundID != nil {
		out.CustomerRefundID.SetTo(*x.RefundID)
		out.CustomerRefundNumber.SetTo(refs.refunds[*x.RefundID])
	}
	if x.RequestTaxRate != nil {
		out.RequestTaxRatePercent.SetTo(gen.Decimal(*x.RequestTaxRate))
	}
	if x.RunTaxRate != nil {
		out.RunDateTaxRatePercent.SetTo(gen.Decimal(*x.RunTaxRate))
	}
	return out
}

// paymentRefs are what a page's payments reference, each keyed by id: the
// suppliers' names, the document numbers of the down payment requests and
// journal entries (the payments' postings and their items'), the house
// banks' codes, and the suppliers' bank accounts, masked; none for a
// caller who may not use partner.ReadPermission (mayShowAccounts).
type paymentRefs struct {
	suppliers           map[uuid.UUID]partner.Named
	numbers, houseBanks map[uuid.UUID]string
	accounts            map[uuid.UUID]partner.BankAccount
}

// paymentRefs reads what the page's payments of run r reference, one call
// to each context for the page; the suppliers' bank accounts only when
// shown (mayShowAccounts).
func (e *Endpoints) paymentRefs(ctx context.Context, r Run, page []Payment, shown bool) (paymentRefs, error) {
	var refs paymentRefs
	var err error
	if refs.suppliers, err = supplierNames(ctx, e.Payees, page, func(p Payment) (uuid.UUID, string) { return p.SupplierID, "payment " + p.ID.String() }); err != nil {
		return refs, err
	}
	if refs.numbers, err = e.paymentNumbers(ctx, page); err != nil {
		return refs, err
	}
	if shown {
		accounts := make([]uuid.UUID, len(page))
		for i, p := range page {
			accounts[i] = p.BankAccountID
		}
		if refs.accounts, err = idref.Resolve(ctx, e.Payees.BankAccounts, accounts, accountRef); err != nil {
			return refs, err
		}
	}
	refs.houseBanks, err = bankCodes(ctx, page, func(p Payment) *uuid.UUID { return bankOf(r, p) })
	return refs, err
}

// mayShowAccounts tells whether a page's payments show their suppliers'
// bank accounts: only to a caller who may use partner.ReadPermission, as
// Authorize decides it (held, and not barred by a segregation-of-duties
// rule). Any other caller, person or agent, gets the payments without
// their bank details rather than a refusal, and the accounts are not read
// (product owner 2026-11-02, T45e; 04 §4.4). The permission is read only
// for a page with payments.
func mayShowAccounts(ctx context.Context, page []Payment) (bool, error) {
	if len(page) == 0 {
		return false, nil
	}
	return authz.MayUse(ctx, partner.ReadPermission)
}

// paymentNumbers gives the document numbers of the down payment requests,
// the customer refunds and the journal entries a page's payments reference (their postings and
// their open items'), keyed by id: one call to each context for the page.
func (e *Endpoints) paymentNumbers(ctx context.Context, page []Payment) (map[uuid.UUID]string, error) {
	requests, err := idref.Resolve(ctx, e.DownPayments.Numbers, idref.Of(page, func(p Payment) *uuid.UUID { return p.RequestID }), requestRef)
	if err != nil {
		return nil, err
	}
	refunds, err := idref.Resolve(ctx, e.Refunds.Numbers, idref.Of(page, func(p Payment) *uuid.UUID { return p.RefundID }), refundRef)
	if err != nil {
		return nil, err
	}
	entries := idref.Of(page, func(p Payment) *uuid.UUID { return p.JournalEntryID })
	for _, p := range page {
		for _, it := range p.Items {
			entries = append(entries, it.EntryID)
		}
	}
	numbers, err := idref.Resolve(ctx, e.OpenItems.Numbers, entries, entryRef)
	if err != nil {
		return nil, err
	}
	maps.Copy(numbers, requests)
	maps.Copy(numbers, refunds)
	return numbers, nil
}

// houseBankCodes returns the house banks' codes, keyed by id: what a
// payment shows beside its house bank's id. An id that names no house bank
// is left out.
func houseBankCodes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT id, code FROM payments.house_bank WHERE id = ANY($1)`, ids)
	out := map[uuid.UUID]string{}
	var id uuid.UUID
	var code string
	if _, err = pgx.ForEachRow(rows, []any{&id, &code}, func() error { out[id] = code; return nil }); err != nil {
		return nil, fmt.Errorf("payments: codes of %d house banks: %w", len(ids), err)
	}
	return out, nil
}

// bankCodes gives the codes of the house banks rows name (bank giving a
// row's, or nil), keyed by id: one query for them, none when none is named.
// A bank the table does not hold is an error, never a row shown without
// its bank's code.
func bankCodes[R any](ctx context.Context, rows []R, bank func(R) *uuid.UUID) (map[uuid.UUID]string, error) {
	return idref.Resolve(ctx, houseBankCodes, idref.Of(rows, bank), houseBankRef)
}

// banksOf is bankCodes as apitypes.PageWith reads it for a page's rows.
func banksOf[R any](ctx context.Context, bank func(R) *uuid.UUID) func([]R) (map[uuid.UUID]string, error) {
	return func(rows []R) (map[uuid.UUID]string, error) { return bankCodes(ctx, rows, bank) }
}

// withBank is row as toAPI shows it, its house bank (bank gives it, or
// nil) named by its code: a single read's one query.
func withBank[R, A any](ctx context.Context, row R, bank func(R) *uuid.UUID, toAPI func(R, map[uuid.UUID]string) A) (A, error) {
	codes, err := bankCodes(ctx, []R{row}, bank)
	if err != nil {
		var none A
		return none, err
	}
	return toAPI(row, codes), nil
}

// bankOfFile and bankOfStatement are the house bank a bank file pays from and
// the one a statement is of.
func bankOfFile(f BankFile) *uuid.UUID       { return &f.HouseBankID }
func bankOfStatement(s Statement) *uuid.UUID { return &s.HouseBankID }

// A referenced object's kind and the context that holds it, as an error
// names an object missing from it.
var (
	supplierRef  = idref.Kind{Name: "supplier", Context: "partner"}
	requestRef   = idref.Kind{Name: "down payment request", Context: "payables"}
	refundRef    = idref.Kind{Name: "customer refund", Context: "receivables"}
	entryRef     = idref.Kind{Name: "journal entry", Context: "ledger"}
	accountRef   = idref.Kind{Name: "bank account", Context: "partner"}
	houseBankRef = idref.Kind{Name: "house bank", Context: "payments"}
)

// GetBankFile implements GET /v1/bank-files/{id}.
func (e *Endpoints) GetBankFile(ctx context.Context, params gen.GetBankFileParams) (gen.GetBankFileRes, error) {
	f, err := GetFile(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := withBank(ctx, f, bankOfFile, fileToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: bank file %s: %w", f.ID, err)
	}
	return &gen.BankFileHeaders{ETag: gen.NewOptString(etag.Format(f.Version)), Response: out}, nil
}

var fileSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "f.created_at", Type: "timestamptz"}}}

// ListBankFiles implements GET /v1/bank-files.
func (e *Endpoints) ListBankFiles(ctx context.Context, params gen.ListBankFilesParams) (gen.ListBankFilesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	run := apitypes.Ptr[uuid.UUID](params.PaymentRunID)
	ks, err := e.Pages.Keyset(fileSort, fmt.Sprintf("listBankFiles|%s|%s", run, params.Status.Value), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT * FROM (`+fileSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR f.payment_run_id = $3)
		AND ($4 = '' OR f.status = $4)) f WHERE true`, []any{access.All, access.IDs, run, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	files, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (BankFile, error) { return scanFile(r) })
	if err != nil {
		return nil, fmt.Errorf("payments: list bank files: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, files, func(f BankFile) (string, uuid.UUID) {
		return pagination.Instant(f.CreatedAt), f.ID
	}, banksOf(ctx, bankOfFile), fileToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: list bank files: %w", err)
	}
	return &gen.BankFilePage{Items: items, NextPageToken: next}, nil
}

// GetBankFileContent implements GET /v1/bank-files/{id}/content.
func (e *Endpoints) GetBankFileContent(ctx context.Context, params gen.GetBankFileContentParams) (gen.GetBankFileContentRes, error) {
	content, err := e.FileContent(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.GetBankFileContentOK{Data: bytes.NewReader(content)}, nil
}

// ReportBankFileStatus implements POST /v1/bank-files/{id}:report.
func (e *Endpoints) ReportBankFileStatus(ctx context.Context, req *gen.BankStatusReport, params gen.ReportBankFileStatusParams) (gen.ReportBankFileStatusRes, error) {
	f, err := ReportFile(ctx, params.ID, etag.IfMatch(params.IfMatch), string(req.Outcome), req.Reference.Value, req.Reason.Value)
	if err != nil {
		return nil, err
	}
	out, err := withBank(ctx, f, bankOfFile, fileToAPI)
	if err != nil {
		return nil, fmt.Errorf("payments: bank file %s: %w", f.ID, err)
	}
	return &gen.ReportBankFileStatusOKHeaders{ETag: gen.NewOptString(etag.Format(f.Version)), Response: out}, nil
}

// TransmitBankFile implements POST /v1/bank-files/{id}:transmit.
func (e *Endpoints) TransmitBankFile(ctx context.Context, params gen.TransmitBankFileParams) (gen.TransmitBankFileRes, error) {
	op, err := e.TransmitFile(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: operations.ToAPI(op)}, nil
}

// statementsMasked reports whether statements are shown to the caller with
// bank accounts masked, as partner bank accounts are shown (T49g): to an
// agent, and to a caller the request does not name (fail closed). People
// and integrations, which import and reconcile statements (ADR-0047), see
// the accounts; this is payments' own rule, not reqctx.Masked's people-only
// one for personal data.
func statementsMasked(ctx context.Context) bool {
	p, ok := reqctx.PrincipalFrom(ctx)
	return !ok || p.Kind == reqctx.KindAgent
}

// statementToAPI is the statement as the caller sees it: masked when
// statementsMasked says so, its house bank named by its code from codes.
func statementToAPI(s Statement, masked bool, codes map[uuid.UUID]string) gen.BankStatement {
	out := gen.BankStatement{ID: s.ID, Version: s.Version, CreatedAt: s.CreatedAt, CreatedBy: s.CreatedBy, UpdatedAt: s.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(s.UpdatedBy), HouseBankID: s.HouseBankID, HouseBankCode: codes[s.HouseBankID], LegalEntityID: s.LegalEntityID, Format: s.Format,
		FileSHA256: sha256Hex(s.FileSHA256), FilePosition: s.FilePosition, StatementRef: s.Ref, Sequence: s.Sequence, Account: s.Account,
		OpeningBalance: apitypes.Money(s.Opening, s.Currency, s.Exponent), OpeningDate: s.OpeningDate,
		ClosingBalance: apitypes.Money(s.Closing, s.Currency, s.Exponent), ClosingDate: s.ClosingDate, LineCount: s.LineCount,
		PreviousStatementID: apitypes.OptUUID(s.PreviousID), Status: s.Status, ReconciledBy: apitypes.OptUUID(s.ReconciledBy)}
	if s.ReconciledAt != nil {
		out.ReconciledAt.SetTo(*s.ReconciledAt)
	}
	if s.GapAcceptedAt != nil {
		out.GapAcceptedAt.SetTo(*s.GapAcceptedAt)
	}
	out.GapAcceptedBy, out.GapReason = apitypes.OptUUID(s.GapAcceptedBy), apitypes.OptString(s.GapReason)
	if masked {
		out.Account = "****" + fieldcrypt.Last4(s.Account)
	}
	if s.MessageID != nil {
		out.MessageID.SetTo(*s.MessageID)
	}
	if s.Lines != nil { // read with the statement: [] when it has none
		out.Lines = make([]gen.BankStatementLine, 0, len(s.Lines))
	}
	for _, l := range s.Lines {
		out.Lines = append(out.Lines, lineToAPI(l, s, masked))
	}
	return out
}

func lineToAPI(l StatementLine, s Statement, masked bool) gen.BankStatementLine {
	line := gen.BankStatementLine{LineNo: l.LineNo, Amount: apitypes.Money(l.Amount, s.Currency, s.Exponent), IsReversal: l.Reversal,
		BookingDate: l.BookingDate, ValueDate: l.ValueDate, TransactionCode: l.TransactionCode, BankReference: l.BankReference,
		OwnerReference: l.OwnerReference, Text: l.Text, Status: l.Status, Transactions: make([]gen.BankStatementTransaction, len(l.Details))}
	for i, d := range l.Details {
		t := gen.BankStatementTransaction{Amount: apitypes.Money(d.Amount, s.Currency, s.Exponent),
			MessageID: apitypes.OptText(d.MessageID), PaymentInformationID: apitypes.OptText(d.PaymentInfoID), InstructionID: apitypes.OptText(d.InstructionID),
			EndToEndID: apitypes.OptText(d.EndToEndID), TransactionCode: apitypes.OptText(d.TransactionCode), CounterpartyName: apitypes.OptText(d.CounterpartyName),
			CounterpartyIban: apitypes.OptText(d.CounterpartyIBAN), CounterpartyAccount: apitypes.OptText(d.CounterpartyAccount), CounterpartyBic: apitypes.OptText(d.CounterpartyBIC),
			Remittance: apitypes.OptText(d.Remittance), CounterpartyAccountLast4: apitypes.OptText(fieldcrypt.Last4(d.counterpartyAccount()))}
		if masked {
			t.CounterpartyIban, t.CounterpartyAccount = gen.OptString{}, gen.OptString{}
		}
		line.Transactions[i] = t
	}
	return line
}

// statementOut is statement s as the caller sees it (statementToAPI), its
// house bank's code read for it.
func (e *Endpoints) statementOut(ctx context.Context, s Statement) (gen.BankStatement, error) {
	masked := statementsMasked(ctx)
	out, err := withBank(ctx, s, bankOfStatement, func(s Statement, codes map[uuid.UUID]string) gen.BankStatement {
		return statementToAPI(s, masked, codes)
	})
	if err != nil {
		return gen.BankStatement{}, fmt.Errorf("payments: bank statement %s: %w", s.ID, err)
	}
	return out, nil
}

// ImportBankStatements implements POST /v1/bank-statements.
func (e *Endpoints) ImportBankStatements(ctx context.Context, req *gen.BankStatementUploadMultipart, _ gen.ImportBankStatementsParams) (gen.ImportBankStatementsRes, error) {
	statements, sum, created, err := e.ImportStatements(ctx, req.HouseBankID, req.Format, []byte(req.File))
	if err != nil {
		return nil, err
	}
	codes, err := bankCodes(ctx, statements, bankOfStatement)
	if err != nil {
		return nil, fmt.Errorf("payments: import bank statements: %w", err)
	}
	out := gen.BankStatementImport{FileSHA256: sha256Hex(sum), Statements: make([]gen.BankStatement, len(statements))}
	for i, s := range statements {
		out.Statements[i] = statementToAPI(s, false, codes) // agents import nothing
	}
	if created {
		return &gen.ImportBankStatementsCreated{Response: out}, nil
	}
	return &gen.ImportBankStatementsOK{Response: out}, nil
}

// GetBankStatement implements GET /v1/bank-statements/{id}.
func (e *Endpoints) GetBankStatement(ctx context.Context, params gen.GetBankStatementParams) (gen.GetBankStatementRes, error) {
	s, err := GetStatement(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.statementOut(ctx, s)
	if err != nil {
		return nil, err
	}
	return &gen.BankStatementHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: out}, nil
}

// GetBankStatementFile implements GET /v1/bank-statements/{id}/file.
func (e *Endpoints) GetBankStatementFile(ctx context.Context, params gen.GetBankStatementFileParams) (gen.GetBankStatementFileRes, error) {
	content, err := e.StatementFile(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.GetBankStatementFileOK{Data: bytes.NewReader(content)}, nil
}

var statementSort = pagination.Sort{Default: "closing_date", Fields: []pagination.Field{{Name: "closing_date", Column: "s.closing_date", Type: "date"}}}

// ListBankStatements implements GET /v1/bank-statements.
func (e *Endpoints) ListBankStatements(ctx context.Context, params gen.ListBankStatementsParams) (gen.ListBankStatementsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, bank := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.HouseBankID)
	scope := fmt.Sprintf("listBankStatements|%s|%s|%s", le, bank, params.Status.Value)
	ks, err := e.Pages.Keyset(statementSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(statementSelect+` WHERE ($1 OR s.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR s.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR s.house_bank_id = $4) AND ($5 = '' OR s.status = $5)`, []any{access.All, access.IDs, le, bank, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	statements, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Statement, error) { return scanStatement(r) })
	if err != nil {
		return nil, fmt.Errorf("payments: list bank statements: %w", err)
	}
	masked := statementsMasked(ctx)
	items, next, err := apitypes.PageWith(ks, statements, func(s Statement) (string, uuid.UUID) { return s.ClosingDate.Format(time.DateOnly), s.ID },
		banksOf(ctx, bankOfStatement), func(s Statement, codes map[uuid.UUID]string) gen.BankStatement {
			return statementToAPI(s, masked, codes)
		})
	if err != nil {
		return nil, fmt.Errorf("payments: list bank statements: %w", err)
	}
	return &gen.BankStatementPage{Items: items, NextPageToken: next}, nil
}

// MatchBankStatement implements POST /v1/bank-statements/{id}:match.
func (e *Endpoints) MatchBankStatement(ctx context.Context, params gen.MatchBankStatementParams) (gen.MatchBankStatementRes, error) {
	s, err := e.MatchStatement(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.statementOut(ctx, s)
	if err != nil {
		return nil, err
	}
	// ogen names the response both operations share after the first.
	return &gen.AcceptBankStatementGapOKHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: out}, nil
}

// AcceptBankStatementGap implements POST /v1/bank-statements/{id}:acceptGap.
func (e *Endpoints) AcceptBankStatementGap(ctx context.Context, req *gen.ReasonInput, params gen.AcceptBankStatementGapParams) (gen.AcceptBankStatementGapRes, error) {
	s, err := e.AcceptGap(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, err := e.statementOut(ctx, s)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptBankStatementGapOKHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: out}, nil
}

func matchToAPI(m Match) gen.StatementMatch {
	out := gen.StatementMatch{ID: m.ID, Version: m.Version, CreatedAt: m.CreatedAt, CreatedBy: m.CreatedBy, UpdatedAt: m.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(m.UpdatedBy), BankStatementID: m.StatementID, LineNo: m.LineNo, Kind: m.Kind, Reason: m.Reason, Status: m.Status,
		Targets: make([]gen.StatementMatchTarget, len(m.Targets))}
	if m.Rule != nil {
		out.Rule.SetTo(*m.Rule)
	}
	if m.PostingDate != nil {
		out.PostingDate.SetTo(*m.PostingDate)
	}
	out.PostingReason, out.ApprovalRequestID, out.JournalEntryID = apitypes.OptString(m.PostingReason), apitypes.OptUUID(m.ApprovalRequestID), apitypes.OptUUID(m.JournalEntryID)
	if m.JournalEntryYear != nil {
		out.JournalEntryYear.SetTo(int32(*m.JournalEntryYear))
	}
	out.SessionID, out.Proposal, out.Outcome = apitypes.OptUUID(m.SessionID), apitypes.OptString(m.Proposal), apitypes.OptString(m.Outcome)
	for i, t := range m.Targets {
		out.Targets[i] = gen.StatementMatchTarget{Candidate: int32(t.Candidate), PaymentID: apitypes.OptUUID(t.PaymentID), BankFileID: apitypes.OptUUID(t.BankFileID)}
		if t.PostingRule != nil {
			out.Targets[i].PostingRule.SetTo(*t.PostingRule)
		}
		if t.Incoming {
			out.Targets[i].Incoming.SetTo(true)
		}
	}
	return out
}

// ListBankStatementMatches implements GET /v1/bank-statements/{id}/matches.
func (e *Endpoints) ListBankStatementMatches(ctx context.Context, params gen.ListBankStatementMatchesParams) (gen.ListBankStatementMatchesRes, error) {
	matches, err := StatementMatches(ctx, params.ID, params.LineNo.Value)
	if err != nil {
		return nil, err
	}
	out := gen.StatementMatchList{Items: make([]gen.StatementMatch, len(matches))}
	for i, m := range matches {
		out.Items[i] = matchToAPI(m)
	}
	return &out, nil
}

// MatchBankStatementLine implements POST /v1/bank-statements/{id}/lines/{line_no}:match.
func (e *Endpoints) MatchBankStatementLine(ctx context.Context, req *gen.StatementLineMatchInput, params gen.MatchBankStatementLineParams) (gen.MatchBankStatementLineRes, error) {
	m, err := e.MatchLine(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch), ManualMatch{PaymentIDs: req.PaymentIds, PostingRule: req.PostingRule.Value,
		Incoming: req.Incoming.Value, Reason: req.Reason})
	if err != nil {
		return nil, err
	}
	return &gen.StatementMatchHeaders{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

// ExcludeBankStatementLine implements POST /v1/bank-statements/{id}/lines/{line_no}:exclude.
func (e *Endpoints) ExcludeBankStatementLine(ctx context.Context, req *gen.ReasonInput, params gen.ExcludeBankStatementLineParams) (gen.ExcludeBankStatementLineRes, error) {
	m, err := e.ExcludeLine(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.StatementMatchHeaders{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

// PostBankStatementLine implements POST /v1/bank-statements/{id}/lines/{line_no}:post.
func (e *Endpoints) PostBankStatementLine(ctx context.Context, req gen.OptStatementLinePostInput, params gen.PostBankStatementLineParams) (gen.PostBankStatementLineRes, error) {
	m, err := e.PostLine(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch),
		LinePosting{Date: apitypes.Ptr[time.Time](req.Value.PostingDate), Reason: req.Value.Reason.Value})
	if err != nil {
		return nil, err
	}
	return &gen.StatementMatchHeaders{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

// ProposeBankStatementLine implements POST /v1/bank-statements/{id}/lines/{line_no}:propose.
func (e *Endpoints) ProposeBankStatementLine(ctx context.Context, req *gen.StatementLineProposalInput, params gen.ProposeBankStatementLineParams) (gen.ProposeBankStatementLineRes, error) {
	m, created, err := e.ProposeLine(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch), LineProposal{SessionID: req.SessionID,
		PaymentIDs: req.PaymentIds, PostingRule: req.PostingRule.Value, Exclude: req.Exclude.Value, Reason: req.Reason})
	if err != nil {
		return nil, err
	}
	if !created {
		return &gen.ProposeBankStatementLineOK{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
	}
	return &gen.ProposeBankStatementLineCreated{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

// AcceptBankStatementLineProposal implements POST /v1/bank-statements/{id}/lines/{line_no}:accept.
func (e *Endpoints) AcceptBankStatementLineProposal(ctx context.Context, req gen.OptStatementLineProposalAccept, params gen.AcceptBankStatementLineProposalParams) (gen.AcceptBankStatementLineProposalRes, error) {
	m, err := e.AcceptProposal(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch), req.Value.Comment.Value)
	if err != nil {
		return nil, err
	}
	return &gen.StatementMatchHeaders{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

// RejectBankStatementLineProposal implements POST /v1/bank-statements/{id}/lines/{line_no}:reject.
func (e *Endpoints) RejectBankStatementLineProposal(ctx context.Context, req *gen.ReasonInput, params gen.RejectBankStatementLineProposalParams) (gen.RejectBankStatementLineProposalRes, error) {
	m, err := e.RejectProposal(ctx, params.ID, params.LineNo, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	return &gen.StatementMatchHeaders{ETag: gen.NewOptString(etag.Format(m.StatementVersion)), Response: matchToAPI(m)}, nil
}

var houseBankSort = pagination.Sort{Default: "code", Fields: []pagination.Field{{Name: "code", Column: "h.code", Type: "text"}}}

// ListHouseBanks implements GET /v1/house-banks: the house banks of the
// legal entities the caller may access, the account by its last four
// characters.
func (e *Endpoints) ListHouseBanks(ctx context.Context, params gen.ListHouseBanksParams) (gen.ListHouseBanksRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le := apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	ks, err := e.Pages.Keyset(houseBankSort, fmt.Sprintf("listHouseBanks|%s", le), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT h.id, h.legal_entity_id, h.code, h.currency, h.iban_last4, h.bic, h.status, h.institution_number, h.transit_number
		FROM payments.house_bank h WHERE ($1 OR h.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR h.legal_entity_id = $3)`, []any{access.All, access.IDs, le})
	rows, _ := tx.Query(ctx, q, args...)
	banks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gen.HouseBank, error) {
		var b gen.HouseBank
		var institution, transit *string // a Canadian bank's routing (T45d); NULL for an IBAN
		err := r.Scan(&b.ID, &b.LegalEntityID, &b.Code, &b.Currency, &b.AccountLast4, &b.Bic, &b.Status, &institution, &transit)
		b.InstitutionNumber, b.TransitNumber = apitypes.OptString(institution), apitypes.OptString(transit)
		return b, errs.Wrapf(err, "scan house bank")
	})
	if err != nil {
		return nil, fmt.Errorf("payments: list house banks: %w", err)
	}
	items, next := apitypes.PageOf(ks, banks, func(b gen.HouseBank) (string, uuid.UUID) { return b.Code, b.ID }, func(b gen.HouseBank) gen.HouseBank { return b })
	return &gen.HouseBankPage{Items: items, NextPageToken: next}, nil
}

// GetBankStatementRules implements GET /v1/bank-statements/{id}/rules: the
// posting and matching rules of the statement's company.
func (e *Endpoints) GetBankStatementRules(ctx context.Context, params gen.GetBankStatementRulesParams) (gen.GetBankStatementRulesRes, error) {
	s, _, err := visibleStatement(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	co, err := e.statementCompany(ctx, s.LegalEntityID)
	if err != nil {
		return nil, err
	}
	out := gen.BankStatementRules{PostingRules: []gen.BankStatementRulesPostingRulesItem{}, MatchingRules: []gen.BankStatementRulesMatchingRulesItem{}}
	if co == nil {
		return &out, nil
	}
	for _, r := range co.BankStatements.PostingRules {
		out.PostingRules = append(out.PostingRules, gen.BankStatementRulesPostingRulesItem{TransactionCode: r.TransactionCode, Description: r.Description, Account: r.Account})
	}
	for _, r := range co.BankStatements.MatchingRules {
		m := gen.BankStatementRulesMatchingRulesItem{Kind: r.Kind, AmountTolerance: apitypes.OptText(r.AmountTolerance)}
		if r.Kind == config.MatchAmount {
			m.DateWindowDays, m.Counterparty = gen.NewOptInt32(int32(r.DateWindowDays)), gen.NewOptBool(r.Counterparty)
		}
		out.MatchingRules = append(out.MatchingRules, m)
	}
	return &out, nil
}

// GetBankReconciliation implements GET /v1/house-banks/{id}/reconciliation:
// one page of the house bank's reconciliation report (T49h).
func (e *Endpoints) GetBankReconciliation(ctx context.Context, params gen.GetBankReconciliationParams) (gen.GetBankReconciliationRes, error) {
	from, to := apitypes.Ptr[time.Time](params.ClosingDateFrom), apitypes.Ptr[time.Time](params.ClosingDateTo)
	scope := fmt.Sprintf("getBankReconciliation|%s|%v|%v|%s", params.ID, from, to, params.LineStatus.Value)
	ks, err := e.Pages.Keyset(statementSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	r, err := e.BankReconciliation(ctx, params.ID, ReconciliationQuery{From: from, To: to, LineStatus: params.LineStatus.Value, Page: ks})
	if err != nil {
		return nil, err
	}
	amount := func(m money.Minor) gen.Money { return apitypes.Money(m, r.Currency, r.Exponent) }
	out := gen.BankReconciliation{HouseBankID: r.HouseBankID, HouseBankCode: r.HouseBankCode, LegalEntityID: r.LegalEntityID, Currency: r.Currency,
		ClosingDateFrom: apitypes.OptDate(r.From), ClosingDateTo: apitypes.OptDate(r.To), Items: make([]gen.BankReconciliationStatement, len(r.Statements)),
		Summary: gen.BankReconciliationSummary{Statements: r.Summary.Statements, OpeningDate: apitypes.OptDate(r.Summary.OpeningDate), Lines: lineCounts(r.Summary.Counts)}}
	if r.Summary.Opening != nil {
		out.Summary.OpeningBalance.SetTo(amount(*r.Summary.Opening))
	}
	if r.Summary.Figures != nil {
		out.Summary.Figures.SetTo(figuresToAPI(*r.Summary.Figures, amount))
	}
	for i, s := range r.Statements {
		st := gen.BankReconciliationStatement{BankStatementID: s.Statement.ID, StatementRef: s.Statement.Ref, Sequence: s.Statement.Sequence,
			Status: s.Statement.Status, OpeningDate: s.Statement.OpeningDate, OpeningBalance: amount(s.Statement.Opening),
			Figures: figuresToAPI(s.Figures, amount), LineCounts: lineCounts(s.Counts), Lines: make([]gen.BankReconciliationLine, len(s.Lines))}
		for j, l := range s.Lines {
			st.Lines[j] = reconciledLineToAPI(l, amount)
		}
		out.Items[i] = st
	}
	if r.NextPageToken != "" {
		out.NextPageToken.SetTo(r.NextPageToken)
	}
	return &out, nil
}

func figuresToAPI(f Figures, amount func(money.Minor) gen.Money) gen.BankReconciliationFigures {
	out := gen.BankReconciliationFigures{AsOf: f.AsOf, ClosingBalance: amount(f.Closing), Excluded: amount(f.Excluded), InTransit: amount(f.InTransit),
		PostedLater: amount(f.PostedLater)}
	if f.Ledger != nil {
		out.LedgerBalance.SetTo(amount(*f.Ledger))
		out.Unexplained.SetTo(amount(*f.Unexplained()))
	}
	return out
}

func lineCounts(c LineCounts) gen.BankReconciliationLineCounts {
	return gen.BankReconciliationLineCounts{Unmatched: c["unmatched"], Proposed: c["proposed"], Matched: c[MatchMatched], Excluded: c[MatchExcluded],
		PendingApproval: c["pending_approval"], Posted: c["posted"]}
}

func reconciledLineToAPI(l ReconciledLine, amount func(money.Minor) gen.Money) gen.BankReconciliationLine {
	out := gen.BankReconciliationLine{LineNo: l.LineNo, BookingDate: l.BookingDate, Amount: amount(l.Amount), IsReversal: l.Reversal,
		TransactionCode: l.TransactionCode, Status: l.Status, MatchID: apitypes.OptUUID(l.MatchID), MatchKind: apitypes.OptString(l.MatchKind),
		MatchRule: apitypes.OptString(l.MatchRule), MatchStatus: apitypes.OptString(l.MatchStatus), PostingDate: apitypes.OptDate(l.PostingDate),
		JournalEntryID: apitypes.OptUUID(l.JournalEntryID), ApprovalRequestID: apitypes.OptUUID(l.ApprovalRequestID),
		ProposalOutcome: apitypes.OptString(l.ProposalOutcome)}
	if l.Incoming {
		out.Incoming.SetTo(true)
	}
	if l.JournalEntryYear != nil {
		out.JournalEntryYear.SetTo(int32(*l.JournalEntryYear))
	}
	return out
}
