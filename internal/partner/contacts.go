package partner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Contact persons (V231; ADR-0063 As built V231): the people at a customer
// that sales and collections speak to. They are the customer's master
// data, but nothing posts, pays or prints by them, so they are kept by
// their own requests at once, without the approval a partner change
// needs, as a customer's sales data is (ADR-0067 §13). Their names and
// details are personal data (ADR-0079 §9): audited by ids alone, published
// in no event, masked while the partner's personal data is blocked and
// blanked by its deletion run.

func init() {
	problem.RegisterConstraint("contact_person_customer", func() *problem.Problem {
		return problem.Unprocessable("partner.not_customer", "The business partner does not play the customer role; contact persons are kept for customers.")
	})
	// The database's backstop behind openForChange: a deleted partner's
	// personal data is blocked too, so the request is refused before it.
	problem.RegisterConstraint("contact_person_personal_data_deleted", func() *problem.Problem {
		return problem.Conflict("partner.personal_data_blocked", "The business partner's personal data is deleted; its contact persons are neither added nor changed.")
	})
}

// The statuses of a contact person: a person who no longer works with the
// customer is set inactive and kept.
const (
	ContactActive   = "active"
	ContactInactive = "inactive"
)

// ContactPerson is a row of partner.contact_person with its partner's
// number.
type ContactPerson struct {
	ID, PartnerID                      uuid.UUID
	PartnerNumber                      string
	Name                               string
	Function, Department, Email, Phone *string
	Status                             string
	Version                            int32
	CreatedAt, UpdatedAt               time.Time
	CreatedBy, UpdatedBy               uuid.UUID
}

// ContactInput is a contact person to add: a name, and what else is known.
type ContactInput struct {
	Name                               string
	Function, Department, Email, Phone *string
}

// ContactChanges is a merge patch of a contact person: nil leaves a field
// as it is; for the optional fields a non-nil pointer to nil clears it.
type ContactChanges struct {
	Name                               *string
	Function, Department, Email, Phone **string
	Status                             *string
}

// contactSelect reads the partner's number by a subquery rather than a
// join, so the keyset's unqualified id (pagination) names the contact
// person's.
const contactSelect = `SELECT c.id, c.partner_id, (SELECT p.number FROM partner.business_partner p WHERE p.id = c.partner_id), c.name, c.function,
		c.department, c.email, c.phone, c.status, c.version, c.created_at, c.created_by, c.updated_at, c.updated_by
	FROM partner.contact_person c`

func scanContact(row pgx.Row) (ContactPerson, error) {
	var c ContactPerson
	err := row.Scan(&c.ID, &c.PartnerID, &c.PartnerNumber, &c.Name, &c.Function, &c.Department, &c.Email, &c.Phone, &c.Status, &c.Version,
		&c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy)
	return c, errs.Wrapf(err, "scan contact person")
}

// getContact reads a contact person of the partner, FOR UPDATE with lock;
// one of another partner is not found, as one that does not exist.
func getContact(ctx context.Context, tx pgx.Tx, partnerID, id uuid.UUID, lock bool) (ContactPerson, error) {
	q := contactSelect + ` WHERE c.id = $1 AND c.partner_id = $2`
	if lock {
		q += ` FOR UPDATE OF c`
	}
	c, err := scanContact(tx.QueryRow(ctx, q, id, partnerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, problem.NotFoundOf("contact person")
	}
	if err != nil {
		return c, fmt.Errorf("partner: read contact person %s of business partner %s: %w", id, partnerID, err)
	}
	return c, nil
}

// AddContact adds a contact person to a customer (V231). The partner is
// held FOR NO KEY UPDATE and one whose personal data is blocked refused
// (openForChange), so a block or a deletion run and the addition wait for
// one another; the customer role is the database's rule
// (contact_person_customer: 422 partner.not_customer).
func AddContact(ctx context.Context, partnerID uuid.UUID, in ContactInput) (ContactPerson, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ContactPerson{}, err
	}
	if err := contactTexts(&in.Name, in.Function, in.Department, in.Phone); err != nil {
		return ContactPerson{}, err
	}
	if err := openForChange(ctx, tx, partnerID); err != nil {
		return ContactPerson{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO partner.contact_person (tenant_id, id, partner_id, name, function, department, email, phone, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`, p.TenantID, id, partnerID, in.Name, in.Function, in.Department, in.Email, in.Phone, p.ID); err != nil {
		return ContactPerson{}, fmt.Errorf("partner: add a contact person to business partner %s: %w", partnerID, err)
	}
	c, err := getContact(ctx, tx, partnerID, id, false)
	if err != nil {
		return ContactPerson{}, err
	}
	return c, audit.Record(ctx, "partner.contact_person.create", "partner.contact_person", id,
		map[string]any{"partner_id": partnerID, "fields": contactFields(c)})
}

// ChangeContact changes a contact person of the partner with the caller's
// version of it (ADR-0008): the partner is held as AddContact holds it,
// then the contact person FOR UPDATE, always in that order, as a deletion
// run takes them. A change that leaves it as it is is refused (422
// partner.no_changes). The audit record names the fields changed, never
// their values.
func ChangeContact(ctx context.Context, partnerID, id uuid.UUID, ifMatch func(int32) error, ch ContactChanges) (ContactPerson, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ContactPerson{}, err
	}
	if err := checkContactChanges(ch); err != nil {
		return ContactPerson{}, err
	}
	if err := openForChange(ctx, tx, partnerID); err != nil {
		return ContactPerson{}, err
	}
	before, err := getContact(ctx, tx, partnerID, id, true)
	if err != nil {
		return ContactPerson{}, err
	}
	if err := ifMatch(before.Version); err != nil {
		return ContactPerson{}, err
	}
	after, fields := changedContact(before, ch)
	if len(fields) == 0 {
		return ContactPerson{}, problem.Unprocessable("partner.no_changes", "The change would leave the contact person as it is.")
	}
	if _, err := tx.Exec(ctx, `UPDATE partner.contact_person SET name = $2, function = $3, department = $4, email = $5, phone = $6, status = $7,
			version = version + 1, updated_by = $8 WHERE id = $1`,
		id, after.Name, after.Function, after.Department, after.Email, after.Phone, after.Status, p.ID); err != nil {
		return ContactPerson{}, fmt.Errorf("partner: change contact person %s of business partner %s: %w", id, partnerID, err)
	}
	c, err := getContact(ctx, tx, partnerID, id, false)
	if err != nil {
		return ContactPerson{}, err
	}
	return c, audit.Record(ctx, "partner.contact_person.change", "partner.contact_person", id,
		map[string]any{"partner_id": partnerID, "status": c.Status, "status_before": before.Status, "changed_fields": fields})
}

// checkContactChanges refuses texts of white space alone and a status of
// neither kind (422 request.validation_failed naming the field).
func checkContactChanges(ch ContactChanges) error {
	if ch.Status != nil && *ch.Status != ContactActive && *ch.Status != ContactInactive {
		return problem.Unprocessable("request.validation_failed", "The request is not valid: status is active or inactive.",
			problem.FieldError{Field: "status", Code: "invalid", Message: "active or inactive"})
	}
	return contactTexts(ch.Name, deref(ch.Function), deref(ch.Department), deref(ch.Phone))
}

// deref is the new value of an optional field a patch sets, nil when it
// leaves or clears it.
func deref(v **string) *string {
	if v == nil {
		return nil
	}
	return *v
}

// contactTexts refuses a name, function, department or telephone number
// of white space alone (an e-mail address is checked by its format).
func contactTexts(name, function, department, phone *string) error {
	for _, f := range []struct {
		field string
		value *string
	}{{"name", name}, {"function", function}, {"department", department}, {"phone", phone}} {
		if f.value == nil {
			continue
		}
		if err := problem.RequireText(f.field, *f.value); err != nil {
			return err
		}
	}
	return nil
}

// changedContact is the contact person as the patch leaves it, with the
// names of the fields it changes, in the contract's order.
func changedContact(c ContactPerson, ch ContactChanges) (ContactPerson, []string) {
	var fields []string
	if ch.Name != nil && *ch.Name != c.Name {
		c.Name, fields = *ch.Name, append(fields, "name")
	}
	for _, f := range []struct {
		field string
		to    **string
		cur   **string
	}{{"function", ch.Function, &c.Function}, {"department", ch.Department, &c.Department}, {"email", ch.Email, &c.Email}, {"phone", ch.Phone, &c.Phone}} {
		if f.to != nil && !apitypes.SamePtr(*f.to, *f.cur) {
			*f.cur, fields = *f.to, append(fields, f.field)
		}
	}
	if ch.Status != nil && *ch.Status != c.Status {
		c.Status, fields = *ch.Status, append(fields, "status")
	}
	return c, fields
}

// contactFields names the optional fields a contact person holds, for its
// audit record: which details were given, never what they are.
func contactFields(c ContactPerson) []string {
	fields := []string{"name"}
	for _, f := range []struct {
		field string
		v     *string
	}{{"function", c.Function}, {"department", c.Department}, {"email", c.Email}, {"phone", c.Phone}} {
		if f.v != nil {
			fields = append(fields, f.field)
		}
	}
	return fields
}

// maskedContact is a contact person of a partner whose personal data is
// blocked, as a caller who may not read it sees it.
func maskedContact(c ContactPerson) ContactPerson {
	c.Name = MaskedText
	for _, v := range []**string{&c.Function, &c.Department, &c.Email, &c.Phone} {
		if *v != nil {
			masked := MaskedText
			*v = &masked
		}
	}
	return c
}
