package grc

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// signOffToAPI is a sign-off as the API gives it, with the names of who
// signed it and who withdrew it.
func signOffToAPI(s SignOff, people map[uuid.UUID]Person) gen.ControlSignOff {
	out := gen.ControlSignOff{ID: s.ID, ControlID: s.ControlID, ControlCode: s.ControlCode, Period: s.Period.String(), PeriodStart: s.Period.Start,
		PeriodEnd: s.Period.End(), Conclusion: s.Conclusion, Comment: s.Comment, Status: s.Status, SignedBy: s.SignedBy,
		SignedByName: people[s.SignedBy].Name, SignedAt: s.SignedAt, WithdrawalReason: apitypes.OptString(s.WithdrawalReason),
		WithdrawnBy: apitypes.OptUUID(s.WithdrawnBy), WithdrawnAt: apitypes.OptDateTime(s.WithdrawnAt), Version: s.Version}
	if s.WithdrawnBy != nil {
		out.WithdrawnByName = gen.NewOptString(people[*s.WithdrawnBy].Name)
	}
	return out
}

// oneSignOff is a single sign-off as the API gives it, with its ETag.
func (e *Endpoints) oneSignOff(ctx context.Context, s SignOff, err error) (*gen.ControlSignOffHeaders, error) {
	if err != nil {
		return nil, err
	}
	people, err := e.names(ctx, nil, nil, []SignOff{s})
	if err != nil {
		return nil, err
	}
	return &gen.ControlSignOffHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: signOffToAPI(s, people)}, nil
}

// CreateControlSignOff implements POST /v1/controls/{id}/sign-offs.
func (e *Endpoints) CreateControlSignOff(ctx context.Context, req *gen.ControlSignOffCreate,
	params gen.CreateControlSignOffParams) (gen.CreateControlSignOffRes, error) {
	s, err := RecordSignOff(ctx, params.ID, NewSignOff{Period: req.Period, Conclusion: req.Conclusion, Comment: req.Comment})
	return e.oneSignOff(ctx, s, err)
}

// WithdrawControlSignOff implements POST
// /v1/controls/{id}/sign-offs/{sign_off_id}:withdraw.
func (e *Endpoints) WithdrawControlSignOff(ctx context.Context, req *gen.ControlSignOffWithdrawal,
	params gen.WithdrawControlSignOffParams) (gen.WithdrawControlSignOffRes, error) {
	s, err := WithdrawSignOff(ctx, params.ID, params.SignOffID, etag.IfMatch(params.IfMatch), req.Reason)
	return e.oneSignOff(ctx, s, err)
}

var signOffSort = pagination.Sort{Default: "period_start", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "period_start", Column: "s.period_start", Type: "date"}}}

// ListControlSignOffs implements GET /v1/controls/{id}/sign-offs: one
// control's sign-offs, the latest period first and the one signed last
// first among those of one period start (a sign-off's id is a UUIDv7),
// withdrawn ones with them unless the status filter leaves them out.
func (e *Endpoints) ListControlSignOffs(ctx context.Context, params gen.ListControlSignOffsParams) (gen.ListControlSignOffsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, err := control(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(signOffSort, fmt.Sprintf("listControlSignOffs|%s|%s", c.ID, params.Status.Value),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("grc: page of the sign-offs of control %s: %w", c.ID, err)
	}
	q, args := ks.SQL(signOffSelect+` WHERE s.control_id = $1 AND ($2::text IS NULL OR s.status = $2)`,
		[]any{c.ID, apitypes.Ptr[string](params.Status)})
	rows, _ := tx.Query(ctx, q, args...)
	signOffs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SignOff, error) { return scanSignOff(r, c) })
	if err != nil {
		return nil, fmt.Errorf("grc: list the sign-offs of control %s: %w", c.ID, err)
	}
	items, next, err := apitypes.PageWith(ks, signOffs, func(s SignOff) (string, uuid.UUID) { return s.Period.Start.Format("2006-01-02"), s.ID },
		func(page []SignOff) (map[uuid.UUID]Person, error) { return e.names(ctx, nil, nil, page) }, signOffToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.ControlSignOffPage{Items: items, NextPageToken: next}, nil
}
