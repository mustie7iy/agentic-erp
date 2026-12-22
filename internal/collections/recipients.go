package collections

import (
	"context"
	"fmt"
	"net/mail"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func init() {
	// A second address of a customer in a company (migration 000621).
	problem.RegisterConstraint("dunning_recipient_once", func() *problem.Problem {
		return problem.Conflict("collections.recipient_exists", "The customer has a dunning address in the company already: it is changed "+
			"(updateDunningRecipient), not added again.")
	})
}

// Recipient is a row of collections.dunning_recipient (V071, ADR-0065 As
// built): the address a company's dunning letters to a customer are
// e-mailed to. CustomerNumber is the customer's when it was added.
type Recipient struct {
	ID             uuid.UUID
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	CustomerNumber string
	Email          string
	Version        int32
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
	UpdatedAt      time.Time
	UpdatedBy      uuid.UUID
}

const recipientSelect = `SELECT r.id, r.legal_entity_id, r.customer_id, r.customer_number, r.email, r.version, r.created_at, r.created_by,
		r.updated_at, r.updated_by
	FROM collections.dunning_recipient r`

func scanRecipient(row pgx.Row) (Recipient, error) {
	var r Recipient
	err := row.Scan(&r.ID, &r.LegalEntityID, &r.CustomerID, &r.CustomerNumber, &r.Email, &r.Version, &r.CreatedAt, &r.CreatedBy, &r.UpdatedAt, &r.UpdatedBy)
	return r, errs.Wrapf(err, "scan dunning recipient")
}

// recipientEmail refuses what is not an address alone, as an envelope
// holds it: no name, no angle brackets, at most 254 characters.
func recipientEmail(s string) error {
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s || len(s) > 254 {
		return problem.Invalid("collections.invalid_email", "email", "An e-mail address alone, such as ap@example.com: no name, at most 254 characters.")
	}
	return nil
}

// readRecipient reads a recipient of a legal entity the caller may act in,
// under its row lock when forUpdate (ADR-0008); another company's is not
// found.
func readRecipient(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Recipient, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Recipient{}, fmt.Errorf("collections: company access for dunning recipient %s: %w", id, err)
	}
	q := recipientSelect + ` WHERE r.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF r`
	}
	r, err := scanRecipient(tx.QueryRow(ctx, q, id))
	if err := authz.Visible(err, access, r.LegalEntityID, problem.NotFoundOf("dunning recipient"), "collections: read dunning recipient %s",
		id); err != nil {
		return Recipient{}, err
	}
	return r, nil
}

// RecipientInput is a dunning address as a client adds it.
type RecipientInput struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	Email         string
}

// AddRecipient adds the address a company's dunning letters to a customer
// are e-mailed to (V071): the company one the caller may act in, the
// customer a business partner of the tenant. A customer has one address
// per company, a second refused by the database, 409
// collections.recipient_exists. Audited; no event.
func (e *Endpoints) AddRecipient(ctx context.Context, in RecipientInput) (Recipient, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Recipient{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Recipient{}, fmt.Errorf("collections: company access: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, in.LegalEntityID, "legal_entity_id")
	if err != nil {
		return Recipient{}, fmt.Errorf("collections: legal entity of a dunning recipient: %w", err)
	}
	number, err := e.namedCustomer(ctx, in.CustomerID)
	if err != nil {
		return Recipient{}, err
	}
	if err := recipientEmail(in.Email); err != nil {
		return Recipient{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO collections.dunning_recipient (tenant_id, id, legal_entity_id, customer_id, customer_number, email,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`, p.TenantID, id, le.ID, in.CustomerID, number, in.Email, p.ID); err != nil {
		return Recipient{}, fmt.Errorf("collections: add the dunning address of customer %s: %w", number, err)
	}
	r, err := readRecipient(ctx, tx, id, false)
	if err != nil {
		return Recipient{}, err
	}
	return r, recordRecipient(ctx, "collections.dunning_recipient.create", r)
}

// ChangeRecipient changes a customer's dunning address at the version the
// caller read (ADR-0008). An address the same as it is changes nothing
// and is answered as it is. E-mails queued already keep the address they
// were queued with; a failed one is sent again to the new address when its
// run is sent again. Audited; no event.
func (e *Endpoints) ChangeRecipient(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, email string) (Recipient, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Recipient{}, err
	}
	r, err := readRecipient(ctx, tx, id, true)
	if err != nil {
		return Recipient{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return Recipient{}, err
	}
	if err := recipientEmail(email); err != nil {
		return Recipient{}, err
	}
	if email == r.Email {
		return r, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE collections.dunning_recipient SET email = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		id, email, p.ID); err != nil {
		return Recipient{}, fmt.Errorf("collections: change dunning recipient %s: %w", id, err)
	}
	changed, err := readRecipient(ctx, tx, id, false)
	if err != nil {
		return Recipient{}, err
	}
	return changed, recordRecipient(ctx, "collections.dunning_recipient.update", changed)
}

// recordRecipient writes a recipient's audit record. The address is
// personal data, kept on the row the erasure of the customer's data
// reaches (records.Inventory), not copied into the audit trail, which says
// that it was added or changed.
func recordRecipient(ctx context.Context, action string, r Recipient) error {
	detail := map[string]any{"legal_entity_id": r.LegalEntityID, "customer_id": r.CustomerID, "customer_number": r.CustomerNumber, "version": r.Version}
	return audit.Record(ctx, action, "collections.dunning_recipient", r.ID, detail)
}

// recipientsOf are the company's dunning addresses of the customers, by
// customer.
func recipientsOf(ctx context.Context, tx pgx.Tx, le uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, _ := tx.Query(ctx, `SELECT customer_id, email FROM collections.dunning_recipient WHERE legal_entity_id = $1 AND customer_id = ANY($2)`,
		le, customers)
	out := map[uuid.UUID]string{}
	var customer uuid.UUID
	var email string
	_, err := pgx.ForEachRow(rows, []any{&customer, &email}, func() error {
		out[customer] = email
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("collections: dunning addresses of company %s: %w", le, err)
	}
	return out, nil
}
