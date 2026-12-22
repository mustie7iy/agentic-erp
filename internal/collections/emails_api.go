package collections

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// emailToAPI is a notice as an e-mail as the API gives it.
func emailToAPI(m Email) gen.DunningEmail {
	item := gen.DunningEmail{ID: apitypes.OptUUID(m.ID), DunningNoticeID: m.NoticeID, CustomerID: m.CustomerID, CustomerNumber: m.CustomerNumber,
		Level: m.Level, Status: m.Status, Attempts: m.Attempts, NextAttemptAt: apitypes.OptDateTime(m.NextAttemptAt),
		LastError: apitypes.OptString(m.LastError), SentAt: apitypes.OptDateTime(m.SentAt)}
	if m.ID != nil {
		item.Recipient.SetTo(m.Recipient)
		item.Language.SetTo(m.Language)
	}
	return item
}

// SendDunningRun implements POST /v1/dunning-runs/{id}:send.
func (e *Endpoints) SendDunningRun(ctx context.Context, params gen.SendDunningRunParams) (gen.SendDunningRunRes, error) {
	s, err := e.SendRun(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return &gen.DunningRunSentHeaders{Response: gen.DunningRunSent{DunningRunID: params.ID, Queued: s.Queued, Requeued: s.Requeued,
		Pending: s.ByStatus[EmailPending], Sent: s.ByStatus[EmailSent], Failed: s.ByStatus[EmailFailed], Withdrawn: s.ByStatus[EmailWithdrawn],
		NoAddress: s.ByStatus[EmailNoAddress]}}, nil
}

// ListDunningEmails implements GET /v1/dunning-runs/{id}/emails.
func (e *Endpoints) ListDunningEmails(ctx context.Context, params gen.ListDunningEmailsParams) (gen.ListDunningEmailsRes, error) {
	f := EmailFilter{Status: apitypes.Ptr[string](params.Status), CustomerID: apitypes.Ptr[uuid.UUID](params.CustomerID), Level: apitypes.Ptr[int32](params.Level)}
	ks, err := e.Pages.Keyset(emailSort, fmt.Sprintf("listDunningEmails|%s|%t%s|%t%s|%t%d", params.ID, params.Status.Set, params.Status.Value,
		params.CustomerID.Set, params.CustomerID.Value, params.Level.Set, params.Level.Value),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("collections: page of dunning e-mails: %w", err)
	}
	emails, err := RunEmails(ctx, params.ID, f, ks)
	if err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, emails, func(m Email) (string, uuid.UUID) { return m.CustomerNumber, m.NoticeID }, emailToAPI)
	return &gen.DunningEmailPage{Items: items, NextPageToken: next}, nil
}

func recipientToAPI(r Recipient) gen.DunningRecipient {
	return gen.DunningRecipient{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), LegalEntityID: r.LegalEntityID, CustomerID: r.CustomerID, CustomerNumber: r.CustomerNumber, Email: r.Email}
}

// CreateDunningRecipient implements POST /v1/dunning-recipients.
func (e *Endpoints) CreateDunningRecipient(ctx context.Context, req *gen.DunningRecipientCreate,
	_ gen.CreateDunningRecipientParams) (gen.CreateDunningRecipientRes, error) {
	r, err := e.AddRecipient(ctx, RecipientInput{LegalEntityID: req.LegalEntityID, CustomerID: req.CustomerID, Email: req.Email})
	if err != nil {
		return nil, err
	}
	return &gen.DunningRecipientHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Location: gen.NewOptString("/v1/dunning-recipients/" + r.ID.String()),
		Response: recipientToAPI(r)}, nil
}

// UpdateDunningRecipient implements PATCH /v1/dunning-recipients/{id}.
func (e *Endpoints) UpdateDunningRecipient(ctx context.Context, req *gen.DunningRecipientUpdate,
	params gen.UpdateDunningRecipientParams) (gen.UpdateDunningRecipientRes, error) {
	r, err := e.ChangeRecipient(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Email)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateDunningRecipientOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: recipientToAPI(r)}, nil
}

var recipientSort = pagination.Sort{Default: "customer_number", Fields: []pagination.Field{
	{Name: "customer_number", Column: "r.customer_number", Type: "text"},
}}

// ListDunningRecipients implements GET /v1/dunning-recipients: the
// addresses of the companies the caller may act in, by customer number.
func (e *Endpoints) ListDunningRecipients(ctx context.Context, params gen.ListDunningRecipientsParams) (gen.ListDunningRecipientsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID)
	ks, err := e.Pages.Keyset(recipientSort, fmt.Sprintf("listDunningRecipients|%s|%s", le, customer),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("collections: page of dunning recipients: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("collections: company access for dunning recipients: %w", err)
	}
	q, args := ks.SQL(recipientSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR r.customer_id = $4)`, []any{access.All, access.IDs, le, customer})
	rows, _ := tx.Query(ctx, q, args...)
	recipients, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Recipient, error) { return scanRecipient(r) })
	if err != nil {
		return nil, fmt.Errorf("collections: list dunning recipients: %w", err)
	}
	items, next := apitypes.PageOf(ks, recipients, func(r Recipient) (string, uuid.UUID) { return r.CustomerNumber, r.ID }, recipientToAPI)
	return &gen.DunningRecipientPage{Items: items, NextPageToken: next}, nil
}
