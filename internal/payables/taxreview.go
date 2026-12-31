package payables

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Input tax charged by a non-resident simplified registration is not
// claimed without a person's review (ADR-0088; product owner 2026-12-30,
// unsigned). The review is the hold and release invoices already have: the
// invoice lands on hold, a person who may release it releases it, and it
// does not post until one has. No tax is calculated another way: whether
// the tax may be claimed is the person's to say, who changes the invoice's
// tax codes when it may not.

// nonResidentClaim is the scheme of the supplier's non-resident simplified
// registration when a document of the kind claims input tax of it, "" for
// none: a document without tax claims nothing, and a credit reduces a claim.
func (e *Endpoints) nonResidentClaim(ctx context.Context, supplier uuid.UUID, kind string, tax money.Minor) (string, error) {
	if tax <= 0 || kind == KindCreditMemo || kind == KindSubsequentCredit {
		return "", nil
	}
	scheme, err := e.TaxNumbers.NonResidentRegistration(ctx, supplier)
	if err != nil {
		return "", fmt.Errorf("payables: tax registration of supplier %s: %w", supplier, err)
	}
	return scheme, nil
}

// invoiceClaim is nonResidentClaim of an invoice: "" too when none of its
// tax would be claimed, its codes' whole tax being a cost (a provincial
// sales tax, a blocked input tax), so that nothing unclaimed holds an
// invoice back.
func (e *Endpoints) invoiceClaim(ctx context.Context, tx pgx.Tx, v Invoice) (string, error) {
	scheme, err := e.nonResidentClaim(ctx, v.SupplierID, v.Kind, v.Tax)
	if err != nil || scheme == "" {
		return "", err
	}
	claims, err := e.recoversTax(ctx, tx, v)
	if err != nil || !claims {
		return "", err
	}
	return scheme, nil
}

// recoversTax is whether a code the invoice's tax posts at (codedItems)
// recovers any of it on the invoice's tax date. A code not known then
// counts as recovering, and so does tax no code explains, which posts
// whole to the input tax account.
func (e *Endpoints) recoversTax(ctx context.Context, tx pgx.Tx, v Invoice) (bool, error) {
	taxDate, err := taxDateOf(ctx, tx, v.TaxDate, v.InvoiceDate, v.ReferenceInvoiceID)
	if err != nil {
		return false, err
	}
	coded := codedItems(v)
	for _, i := range coded {
		code, ok, err := e.Accounts.TaxCode(ctx, v.LegalEntityID, *v.Items[i].TaxCode, taxDate)
		if err != nil {
			return false, fmt.Errorf("payables: tax code %s of an invoice of supplier %s: %w", *v.Items[i].TaxCode, v.SupplierID, err)
		}
		if !ok || slices.ContainsFunc(code.Components, func(c ledger.TaxComponent) bool { return c.RecoverablePct != "0" }) {
			return true, nil
		}
	}
	return len(coded) == 0, nil
}

// taxReviewHold opens the reason an invoice is on hold for the review: the
// release of an invoice whose reason says it is the review.
const taxReviewHold = "Input tax review: "

// taxReviewReason is the reason of a hold that is also for the review.
func taxReviewReason(given *string, scheme string) *string {
	reason := taxReviewHold + "the supplier's " + scheme + " number is a non-resident simplified registration; release the invoice once a person has reviewed whether its input tax may be claimed."
	if given != nil {
		reason = *given + " " + reason
	}
	return &reason
}

// holdForTaxReview puts a new invoice that claims input tax of a
// non-resident simplified registration on hold, saying why after any other
// reason it is held for.
func (e *Endpoints) holdForTaxReview(ctx context.Context, tx pgx.Tx, in *newInvoice, c checked) error {
	scheme, err := e.invoiceClaim(ctx, tx, Invoice{LegalEntityID: in.LegalEntityID, SupplierID: in.SupplierID, InvoiceDate: in.InvoiceDate, TaxDate: in.TaxDate,
		ReferenceInvoiceID: in.ReferenceInvoiceID, Kind: c.kind, Tax: c.tax, Items: c.items})
	if err != nil || scheme == "" {
		return err
	}
	in.status, in.holdReason = OnHold, taxReviewReason(in.holdReason, scheme)
	return nil
}

// heldFor is the reason a person's hold is kept with: theirs, and the
// review's when the invoice waits for one, so that who releases it reads
// what the release says.
func (e *Endpoints) heldFor(ctx context.Context, tx pgx.Tx, v Invoice, reason string) (*string, error) {
	scheme, err := e.inputTaxUnreviewed(ctx, tx, v)
	if err != nil || scheme == "" {
		return &reason, err
	}
	return taxReviewReason(&reason, scheme), nil
}

// inputTaxUnreviewed is the scheme of the supplier's non-resident
// registration while the invoice claims input tax of it that no person has
// reviewed, "" otherwise.
func (e *Endpoints) inputTaxUnreviewed(ctx context.Context, tx pgx.Tx, v Invoice) (string, error) {
	scheme, err := e.invoiceClaim(ctx, tx, v)
	if err != nil || scheme == "" {
		return "", err
	}
	var reviewed *time.Time
	if err := tx.QueryRow(ctx, `SELECT input_tax_reviewed_at FROM payables.supplier_invoice WHERE id = $1`, v.ID).Scan(&reviewed); err != nil {
		return "", fmt.Errorf("payables: read the input tax review of invoice %s: %w", v.ID, err)
	}
	if reviewed != nil {
		return "", nil
	}
	return scheme, nil
}

// requireInputTaxReview refuses to post an invoice whose input tax waits
// for a review: one released by an agent or by an approved match exception,
// or whose supplier got the registration after it was entered.
func (e *Endpoints) requireInputTaxReview(ctx context.Context, tx pgx.Tx, v Invoice) error {
	scheme, err := e.inputTaxUnreviewed(ctx, tx, v)
	if err != nil || scheme == "" {
		return err
	}
	return problem.Conflict("payables.input_tax_review_required", "The supplier's "+scheme+" number is a non-resident simplified registration: its input tax is "+
		"claimed only after a person's review. Put the invoice on hold and release it once it is reviewed.")
}

// reviewInputTax records the person releasing the invoice as who reviewed
// its input tax, when it was on hold for that; an agent's or a service's
// release is no review.
func reviewInputTax(ctx context.Context, tx pgx.Tx, p reqctx.Principal, v Invoice) (bool, error) {
	if p.Kind != reqctx.KindHuman || !strings.Contains(*v.HoldReason, taxReviewHold) {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE payables.supplier_invoice SET input_tax_reviewed_at = now(), input_tax_reviewed_by = $2, version = version + 1, updated_by = $2
		WHERE id = $1`, v.ID, p.ID); err != nil {
		return false, fmt.Errorf("payables: record the input tax review of invoice %s: %w", v.ID, err)
	}
	return true, nil
}

// requireNoTaxClaim refuses a down payment request that claims input tax
// of a non-resident simplified registration: a request has no hold, and
// paying it would claim the tax before anyone reviewed it.
func (e *Endpoints) requireNoTaxClaim(ctx context.Context, supplier uuid.UUID, tax money.Minor) error {
	scheme, err := e.nonResidentClaim(ctx, supplier, KindInvoice, tax)
	if err != nil || scheme == "" {
		return err
	}
	return problem.Conflict("payables.input_tax_review_required", "The supplier's "+scheme+" number is a non-resident simplified registration: its input tax is "+
		"claimed only after a person's review. Request the down payment without a tax code; the tax is claimed with the invoice.")
}

// withTaxReview is the decision on a matched invoice: one that would post
// automatically is reviewed instead while its input tax waits for it.
func (e *Endpoints) withTaxReview(ctx context.Context, tx pgx.Tx, v Invoice, d Verdict) (Verdict, error) {
	if d.Outcome != DecisionAutoPost {
		return d, nil
	}
	scheme, err := e.inputTaxUnreviewed(ctx, tx, v)
	if err != nil || scheme == "" {
		return d, err
	}
	return Verdict{DecisionReview, "the supplier's " + scheme + " number is a non-resident simplified registration: its input tax waits for a review"}, nil
}
