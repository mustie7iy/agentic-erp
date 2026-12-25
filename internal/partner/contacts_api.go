package partner

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func contactToAPI(c ContactPerson) gen.ContactPerson {
	return gen.ContactPerson{ID: c.ID, Version: c.Version, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy, UpdatedAt: c.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(c.UpdatedBy), PartnerID: c.PartnerID, PartnerNumber: c.PartnerNumber, Name: c.Name,
		Function: apitypes.OptString(c.Function), Department: apitypes.OptString(c.Department), Email: apitypes.OptString(c.Email),
		Phone: apitypes.OptString(c.Phone), Status: c.Status}
}

// contactShown is how the caller reads the partner's contact persons:
// masked while its personal data is blocked and the caller may not read
// it (readsBlocked). An unknown partner is not found.
func contactShown(ctx context.Context, tx pgx.Tx, partnerID uuid.UUID) (func(ContactPerson) ContactPerson, error) {
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT personal_data_blocked_at IS NOT NULL AND personal_data_deleted_at IS NULL FROM partner.business_partner WHERE id = $1`,
		partnerID).Scan(&blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem.NotFoundOf("business partner")
	}
	if err != nil {
		return nil, fmt.Errorf("partner: find business partner %s: %w", partnerID, err)
	}
	full, err := readsBlocked(ctx, blocked)
	if err != nil {
		return nil, err
	}
	if full {
		return func(c ContactPerson) ContactPerson { return c }, nil
	}
	return maskedContact, nil
}

// CreateContactPerson implements POST /v1/business-partners/{id}/contact-persons.
func (e *Endpoints) CreateContactPerson(ctx context.Context, req *gen.ContactPersonCreate, params gen.CreateContactPersonParams) (gen.CreateContactPersonRes, error) {
	c, err := AddContact(ctx, params.ID, ContactInput{Name: req.Name, Function: apitypes.Ptr[string](req.Function),
		Department: apitypes.Ptr[string](req.Department), Email: apitypes.Ptr[string](req.Email), Phone: apitypes.Ptr[string](req.Phone)})
	if err != nil {
		return nil, err
	}
	return &gen.ContactPersonHeaders{ETag: gen.NewOptString(etag.Format(c.Version)),
		Location: gen.NewOptString("/v1/business-partners/" + c.PartnerID.String() + "/contact-persons/" + c.ID.String()), Response: contactToAPI(c)}, nil
}

// GetContactPerson implements GET /v1/business-partners/{id}/contact-persons/{contact_person_id}.
// The ETag is the contact person's version as stored, whoever reads it,
// as a change matches it.
func (e *Endpoints) GetContactPerson(ctx context.Context, params gen.GetContactPersonParams) (gen.GetContactPersonRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	show, err := contactShown(ctx, tx, params.ID)
	if err != nil {
		return nil, err
	}
	c, err := getContact(ctx, tx, params.ID, params.ContactPersonID, false)
	if err != nil {
		return nil, err
	}
	return &gen.GetContactPersonOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: contactToAPI(show(c))}, nil
}

// UpdateContactPerson implements PATCH /v1/business-partners/{id}/contact-persons/{contact_person_id}.
func (e *Endpoints) UpdateContactPerson(ctx context.Context, req *gen.ContactPersonUpdate, params gen.UpdateContactPersonParams) (gen.UpdateContactPersonRes, error) {
	c, err := ChangeContact(ctx, params.ID, params.ContactPersonID, etag.IfMatch(params.IfMatch), ContactChanges{Name: apitypes.Ptr[string](req.Name),
		Function: apitypes.OptNilString(req.Function), Department: apitypes.OptNilString(req.Department), Email: apitypes.OptNilString(req.Email),
		Phone: apitypes.OptNilString(req.Phone), Status: apitypes.Ptr[string](req.Status)})
	if err != nil {
		return nil, err
	}
	return &gen.UpdateContactPersonOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: contactToAPI(c)}, nil
}

var contactSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "c.created_at", Type: "timestamptz"}}}

// ListContactPersons implements GET /v1/business-partners/{id}/contact-persons:
// the partner's contact persons in the order they were added, so that a
// page token holds an instant and an id, never a name.
func (e *Endpoints) ListContactPersons(ctx context.Context, params gen.ListContactPersonsParams) (gen.ListContactPersonsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(contactSort, "listContactPersons|"+params.ID.String()+"|"+params.Status.Value,
		apitypes.Page(gen.OptString{}, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	show, err := contactShown(ctx, tx, params.ID)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(contactSelect+` WHERE c.partner_id = $1 AND ($2 = '' OR c.status = $2)`, []any{params.ID, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContactPerson, error) { return scanContact(r) })
	if err != nil {
		return nil, fmt.Errorf("partner: list contact persons of business partner %s: %w", params.ID, err)
	}
	items, next := apitypes.PageOf(ks, cs, func(c ContactPerson) (string, uuid.UUID) { return pagination.Instant(c.CreatedAt), c.ID },
		func(c ContactPerson) gen.ContactPerson { return contactToAPI(show(c)) })
	return &gen.ContactPersonPage{Items: items, NextPageToken: next}, nil
}
