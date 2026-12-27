package partner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Payers answers receivables' question of which customers a payment came
// from (receipt proposals, ADR-0063 As built V008), in the request's
// transaction. A bank account is never opened for it: the payer's account
// as the bank statement gives it is fingerprinted under the tenant's key
// and compared with the stored fingerprints (ADR-0010).
type Payers struct {
	Keys *fieldcrypt.Keyring
}

// Customers returns the business partners with the customer role that a
// payment from one of the accounts, or by one of the names, came from:
// those with a bank account valid on the date whose number is one of the
// accounts; when there is none, those whose name, or the holder's name of
// such a bank account, is one of the names, whatever the case. An account
// tells more than a name, so names are read only when no account is
// known. Only active partners are named: one waiting for its approval or
// blocked takes no payment, and one whose personal data is blocked is
// not processed for new business (ADR-0079). The ids are in order.
func (p Payers) Customers(ctx context.Context, on time.Time, accounts, names []string) ([]uuid.UUID, error) {
	tx, pr, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	var prints []string
	for _, a := range accounts {
		print, err := p.Keys.Fingerprint(ctx, pr.TenantID, fieldcrypt.Normalize(a)) // as a partner's own was (checkAccount)
		if err != nil {
			return nil, fmt.Errorf("partner: fingerprint a payer's account: %w", err)
		}
		prints = append(prints, print)
	}
	ids, err := payers(ctx, tx, `b.account_fingerprint = ANY($2)`, on, prints)
	if err != nil || len(ids) > 0 {
		return ids, err
	}
	var lower []string
	for _, n := range names {
		lower = append(lower, strings.ToLower(strings.TrimSpace(n)))
	}
	return payers(ctx, tx, `(lower(btrim(bp.name)) = ANY($2) OR lower(btrim(b.holder_name)) = ANY($2))`, on, lower)
}

// payers are the customers the condition on the partner bp and its bank
// account b valid on the date, if any, holds for.
func payers(ctx context.Context, tx pgx.Tx, condition string, on time.Time, values []string) ([]uuid.UUID, error) {
	if len(values) == 0 {
		return nil, nil
	}
	rows, _ := tx.Query(ctx, `SELECT DISTINCT bp.id FROM partner.business_partner bp
		JOIN partner.partner_role r ON r.tenant_id = bp.tenant_id AND r.partner_id = bp.id AND r.role = 'customer'
		LEFT JOIN partner.bank_account b ON b.tenant_id = bp.tenant_id AND b.partner_id = bp.id AND b.ended_at IS NULL
			AND b.valid_from <= $1 AND (b.valid_to IS NULL OR b.valid_to > $1)
		WHERE bp.status = 'active' AND bp.personal_data_blocked_at IS NULL AND `+condition+` ORDER BY bp.id`, on, values)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("partner: the customers a payment came from: %w", err)
	}
	return ids, nil
}
