package grc

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// riskNames reads the names of the people the risks and ratings name by
// id (owners, raters, closers), in one call.
func (e *Endpoints) riskNames(ctx context.Context, risks []Risk, ratings []Rating) (map[uuid.UUID]Person, error) {
	var ids []uuid.UUID
	for _, r := range risks {
		ids = append(ids, r.OwnerID, r.RatedBy)
		if r.Residual != nil {
			ids = append(ids, r.Residual.RatedBy)
		}
		if r.ClosedBy != nil {
			ids = append(ids, *r.ClosedBy)
		}
	}
	for _, r := range ratings {
		ids = append(ids, r.RatedBy)
	}
	people, err := e.People.Named(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("grc: names of %d people: %w", len(ids), err)
	}
	return people, nil
}

// riskToAPI is a risk as the API gives it, with its people's names, its
// residual rating once it has one, and its controls.
func riskToAPI(r Risk, people map[uuid.UUID]Person) gen.Risk {
	out := gen.Risk{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), Title: r.Title, Category: r.Category, OwnerID: r.OwnerID, OwnerName: people[r.OwnerID].Name,
		Likelihood: int32(r.Likelihood), Impact: int32(r.Impact), Score: int32(r.Score), RatedAt: r.RatedAt, RatedBy: r.RatedBy,
		RatedByName: people[r.RatedBy].Name, Status: r.Status, Controls: make([]gen.RiskControl, len(r.Controls))}
	for i, c := range r.Controls {
		out.Controls[i] = gen.RiskControl{ControlID: c.ControlID, Code: c.Code, Status: c.Status}
	}
	if x := r.Residual; x != nil {
		out.ResidualLikelihood.SetTo(int32(x.Likelihood))
		out.ResidualImpact.SetTo(int32(x.Impact))
		out.ResidualScore.SetTo(int32(x.Score))
		out.ResidualRatedAt.SetTo(x.RatedAt)
		out.ResidualRatedBy.SetTo(x.RatedBy)
		out.ResidualRatedByName.SetTo(people[x.RatedBy].Name)
	}
	if r.ClosedBy != nil {
		out.CloseReason.SetTo(*r.CloseReason)
		out.ClosedAt.SetTo(*r.ClosedAt)
		out.ClosedBy.SetTo(*r.ClosedBy)
		out.ClosedByName.SetTo(people[*r.ClosedBy].Name)
	}
	return out
}

// ratingToAPI is a rating as the API gives it, with its rater's name.
func ratingToAPI(r Rating, people map[uuid.UUID]Person) gen.RiskRating {
	return gen.RiskRating{ID: r.ID, RiskID: r.RiskID, Kind: r.Kind, Likelihood: int32(r.Likelihood), Impact: int32(r.Impact), Score: int32(r.Score()),
		RatedBy: r.RatedBy, RatedByName: people[r.RatedBy].Name, RatedAt: r.RatedAt}
}

// oneRisk is a single risk as the API gives it, with its ETag.
func (e *Endpoints) oneRisk(ctx context.Context, r Risk, err error) (gen.Risk, gen.OptString, error) {
	if err != nil {
		return gen.Risk{}, gen.OptString{}, err
	}
	people, err := e.riskNames(ctx, []Risk{r}, nil)
	if err != nil {
		return gen.Risk{}, gen.OptString{}, err
	}
	return riskToAPI(r, people), gen.NewOptString(etag.Format(r.Version)), nil
}

// CreateRisk implements POST /v1/risks.
func (e *Endpoints) CreateRisk(ctx context.Context, req *gen.RiskCreate, _ gen.CreateRiskParams) (gen.CreateRiskRes, error) {
	r, err := e.RecordRisk(ctx, NewRisk{Title: req.Title, Category: req.Category, OwnerID: req.OwnerID, Likelihood: int16(req.Likelihood),
		Impact: int16(req.Impact), ControlIDs: req.ControlIds})
	out, tag, err := e.oneRisk(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.RiskHeaders{ETag: tag, Location: gen.NewOptString("/v1/risks/" + r.ID.String()), Response: out}, nil
}

// GetRisk implements GET /v1/risks/{id}.
func (e *Endpoints) GetRisk(ctx context.Context, params gen.GetRiskParams) (gen.GetRiskRes, error) {
	r, err := GetRisk(ctx, params.ID)
	out, tag, err := e.oneRisk(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.GetRiskOKHeaders{ETag: tag, Response: out}, nil
}

// UpdateRisk implements PATCH /v1/risks/{id}.
func (e *Endpoints) UpdateRisk(ctx context.Context, req *gen.RiskUpdate, params gen.UpdateRiskParams) (gen.UpdateRiskRes, error) {
	ch := RiskChange{Title: apitypes.Ptr[string](req.Title), Category: apitypes.Ptr[string](req.Category), OwnerID: apitypes.Ptr[uuid.UUID](req.OwnerID)}
	if req.ControlIds != nil { // absent from the patch: nil; given, even empty: a list
		ch.ControlIDs = &req.ControlIds
	}
	r, err := e.ChangeRisk(ctx, params.ID, etag.IfMatch(params.IfMatch), ch)
	out, tag, err := e.oneRisk(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateRiskOKHeaders{ETag: tag, Response: out}, nil
}

// CloseRisk implements POST /v1/risks/{id}:close.
func (e *Endpoints) CloseRisk(ctx context.Context, req *gen.RiskClose, params gen.CloseRiskParams) (gen.CloseRiskRes, error) {
	r, err := CloseRisk(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	out, tag, err := e.oneRisk(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateRiskOKHeaders{ETag: tag, Response: out}, nil
}

// CreateRiskRating implements POST /v1/risks/{id}/ratings.
func (e *Endpoints) CreateRiskRating(ctx context.Context, req *gen.RiskRatingCreate, params gen.CreateRiskRatingParams) (gen.CreateRiskRatingRes, error) {
	r, err := Rate(ctx, params.ID, req.Kind.Or(Inherent), int16(req.Likelihood), int16(req.Impact))
	if err != nil {
		return nil, err
	}
	people, err := e.riskNames(ctx, nil, []Rating{r})
	if err != nil {
		return nil, err
	}
	return &gen.RiskRatingHeaders{Response: ratingToAPI(r, people)}, nil
}

// registerCursor is where a page of the register ended: its last risk's
// key in the register's order, its title and its id.
type registerCursor struct {
	Key   int16     `json:"s"`
	Title string    `json:"t"`
	ID    uuid.UUID `json:"i"`
}

// The residual key of a risk, in SQL, highest first and lowest first: a
// risk not rated residually is keyed below every score (1 to 25) highest
// first and above every score lowest first, so it comes last either way
// (risk_by_residual_score indexes the first). unrated is the same in Go.
const (
	residualHighFirst = "coalesce(r.residual_likelihood * r.residual_impact, 0)"
	residualLowFirst  = "coalesce(r.residual_likelihood * r.residual_impact, 26)"
)

// unrated is the residual key of a risk not rated residually, as the
// order's SQL keys it.
func unrated(desc bool) int16 {
	if desc {
		return 0
	}
	return 26
}

// registerSort is what order_by orders the register by (ADR-0078 §12,
// §15): the inherent score, by default the highest first, or the
// residual score.
var registerSort = pagination.Sort{Default: "score", DefaultDesc: true, Fields: []pagination.Field{{Name: "score"}, {Name: "residual_score"}}}

// registerOrder is one order of the register: by the inherent or the
// residual score, highest or lowest first. Risks of one key are by
// title, then by id, whatever the direction.
type registerOrder struct {
	residual, desc bool
}

// key is the risk's key in the order.
func (o registerOrder) key(r Risk) int16 {
	switch {
	case !o.residual:
		return r.Score
	case r.Residual == nil:
		return unrated(o.desc)
	}
	return r.Residual.Score
}

// sql completes the register's query with the cursor's condition on
// $7-$9, the order and the limit, $10. Every part is a constant of the
// code: neither the field nor the direction is spelt from the request.
func (o registerOrder) sql(where string) string {
	key, cmp, dir := "r.score", " > ", " ASC"
	switch {
	case o.residual && o.desc:
		key = residualHighFirst
	case o.residual:
		key = residualLowFirst
	}
	if o.desc {
		cmp, dir = " < ", " DESC"
	}
	return riskSelect + where + ` AND ($7::smallint IS NULL OR ` + key + cmp + `$7 OR (` + key + ` = $7 AND (r.title, r.id) > ($8::text, $9::uuid)))
		ORDER BY ` + key + dir + `, r.title, r.id LIMIT $10`
}

// registerFilters are the filters of a register read, each nil for none.
type registerFilters struct {
	status, category           *string
	owner, control             *uuid.UUID
	scoreMin, residualScoreMin *int16
}

// ListRisks implements GET /v1/risks: the tenant's register, by default
// the highest inherent score first, by the residual score as order_by
// asks, then by title and id, filtered by status, category, owner, a
// control that mitigates the risk now and a least inherent or residual
// score. A page continues after the last risk's key, title and id.
func (e *Endpoints) ListRisks(ctx context.Context, params gen.ListRisksParams) (gen.ListRisksRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	size, err := pagination.Size(params.PageSize.Value, params.PageSize.Set)
	if err != nil {
		return nil, err
	}
	field, desc, err := registerSort.Parse(params.OrderBy.Value)
	if err != nil {
		return nil, err
	}
	order := registerOrder{residual: field.Name == "residual_score", desc: desc}
	f := registerFilters{status: apitypes.Ptr[string](params.Status), category: apitypes.Ptr[string](params.Category),
		owner: apitypes.Ptr[uuid.UUID](params.OwnerID), control: apitypes.Ptr[uuid.UUID](params.ControlID),
		scoreMin: least(params.ScoreMin), residualScoreMin: least(params.ResidualScoreMin)}
	scope := fmt.Sprintf("listRisks|%s|%q|%s|%s|%d|%d|%s %t", params.Status.Value, params.Category.Value, f.owner, f.control,
		params.ScoreMin.Value, params.ResidualScoreMin.Value, field.Name, desc)
	var after *registerCursor
	if params.PageToken.Set {
		after = &registerCursor{}
		if err := e.Pages.Decode(scope, params.PageToken.Value, after); err != nil {
			return nil, err
		}
	}
	risks, err := register(ctx, tx, order, f, after, size)
	if err != nil {
		return nil, err
	}
	out := &gen.RiskPage{Items: []gen.Risk{}}
	if len(risks) > size {
		risks = risks[:size]
		last := risks[size-1]
		next, _ := e.Pages.Encode(scope, registerCursor{Key: order.key(last), Title: last.Title, ID: last.ID}) // a number, a text and a uuid always encode
		out.NextPageToken.SetTo(next)
	}
	people, err := e.riskNames(ctx, risks, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range risks {
		out.Items = append(out.Items, riskToAPI(r, people))
	}
	return out, nil
}

// least is a least score of a filter, nil for none; the contract holds
// it to 1 to 25.
func least(o gen.OptInt32) *int16 {
	if !o.Set {
		return nil
	}
	v := int16(o.Value)
	return &v
}

// register reads one page of the register in the order and one risk
// more, after the cursor when there is one, with their controls.
func register(ctx context.Context, tx pgx.Tx, order registerOrder, f registerFilters, after *registerCursor, size int) ([]Risk, error) {
	var key *int16
	var title *string
	var id *uuid.UUID
	if after != nil {
		key, title, id = &after.Key, &after.Title, &after.ID
	}
	q := order.sql(` WHERE ($1::text IS NULL OR r.status = $1) AND ($2::text IS NULL OR r.category = $2)
		AND ($3::uuid IS NULL OR r.owner_id = $3)
		AND ($4::uuid IS NULL OR EXISTS (SELECT FROM grc.risk_control rc WHERE rc.tenant_id = r.tenant_id AND rc.risk_id = r.id
			AND rc.control_id = $4 AND rc.status = 'active'))
		AND ($5::smallint IS NULL OR r.score >= $5)
		AND ($6::smallint IS NULL OR r.residual_likelihood * r.residual_impact >= $6)`)
	rows, _ := tx.Query(ctx, q, pagination.PlanPerCall, f.status, f.category, f.owner, f.control, f.scoreMin, f.residualScoreMin,
		key, title, id, size+1)
	risks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Risk, error) { return scanRisk(r) })
	if err != nil {
		return nil, fmt.Errorf("grc: list risks: %w", err)
	}
	if err := mitigatedBy(ctx, tx, risks); err != nil {
		return nil, err
	}
	return risks, nil
}

var ratingSort = pagination.Sort{Default: "id", DefaultDesc: true, Fields: []pagination.Field{{Name: "id", Column: "id", Type: "uuid"}}}

// ListRiskRatings implements GET /v1/risks/{id}/ratings: one risk's
// ratings, the latest first (a rating's id is a UUIDv7), so the first is
// the risk's.
func (e *Endpoints) ListRiskRatings(ctx context.Context, params gen.ListRiskRatingsParams) (gen.ListRiskRatingsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := risk(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(ratingSort, "listRiskRatings|"+r.ID.String(), apitypes.Page(gen.OptString{}, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("grc: page of the ratings of risk %s: %w", r.ID, err)
	}
	q, args := ks.SQL(`SELECT id, kind, likelihood, impact, rated_by, created_at FROM grc.risk_rating WHERE risk_id = $1`, []any{r.ID})
	rows, _ := tx.Query(ctx, q, args...)
	ratings, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rating, error) {
		x := Rating{RiskID: r.ID}
		return x, errs.Wrapf(row.Scan(&x.ID, &x.Kind, &x.Likelihood, &x.Impact, &x.RatedBy, &x.RatedAt), "scan risk rating")
	})
	if err != nil {
		return nil, fmt.Errorf("grc: list the ratings of risk %s: %w", r.ID, err)
	}
	items, next, err := apitypes.PageWith(ks, ratings, func(x Rating) (string, uuid.UUID) { return x.ID.String(), x.ID },
		func(page []Rating) (map[uuid.UUID]Person, error) { return e.riskNames(ctx, nil, page) }, ratingToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.RiskRatingPage{Items: items, NextPageToken: next}, nil
}
