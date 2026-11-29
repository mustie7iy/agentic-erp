package materials

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Why a create change lists a possible duplicate (ADR-0082 As built
// S1b2): its default description is the new one's, white space and case
// aside, or one of its descriptions in the new one's language is similar.
const (
	SameDescription    = "same_description"
	SimilarDescription = "similar_description"
)

// What a change waits for of its duplicates, as MaterialChangeChanged names
// it: nothing, a person's confirmation, or none since it was given.
const (
	ConfirmationNone      = "none"
	ConfirmationRequired  = "required"
	ConfirmationConfirmed = "confirmed"
)

// approvePermission is the approval permission of material changes: its
// holders, the approvers, may confirm a change's material is no duplicate
// as its requester may.
const approvePermission = "materials.change.approve"

func (d Duplicate) similar() bool { return d.Reason == SimilarDescription }

// listed is the duplicate as the API gives it: a change requested before
// S1b2 listed only materials of the same description, by their default
// one.
func (d Duplicate) listed() Duplicate {
	if d.Reason == "" {
		d.Reason, d.Score, d.Matched = SameDescription, 100, d.Description
	}
	return d
}

// confirmation is what the change waits for of its duplicates.
func (c MaterialChange) confirmation() string {
	switch {
	case !c.ConfirmationRequired:
		return ConfirmationNone
	case c.ConfirmedAt == nil:
		return ConfirmationRequired
	}
	return ConfirmationConfirmed
}

// possibleDuplicates are the materials a new one may duplicate: those of
// its description, refused unless its creator confirms them (duplicates,
// confirmed), then, while the configuration's check is on, the similar
// ones (similarDuplicates), at most MaxPossibleDuplicates in all. With the
// check off nothing more is read than before S1b2.
func possibleDuplicates(ctx context.Context, tx pgx.Tx, in Input, check config.DuplicateCheck) ([]Duplicate, error) {
	same, err := duplicates(ctx, tx, in.Description)
	if err != nil {
		return nil, err
	}
	if err := confirmed(same, in.ConfirmDuplicate); err != nil {
		return nil, err
	}
	if !check.On() || len(same) >= MaxPossibleDuplicates {
		return same, nil
	}
	similar, err := similarDuplicates(ctx, tx, in, check.SimilarityThreshold, same)
	if err != nil {
		return nil, err
	}
	return append(same, similar...), nil
}

// similarDuplicates are the materials, other than same, with a description
// in the new material's language, their default one or a further one not
// removed, at least threshold percent similar to its default description
// (pg_trgm's similarity of their trigrams: case, punctuation and white
// space aside, ADR-0082 As built S1b2), each by its most similar
// description, the most similar first, then by number, filling the list to
// MaxPossibleDuplicates. A material whose create change was rejected or
// withdrawn is left out, as duplicates leaves it out.
//
// The trigram indexes (000513, 000514) find the candidates; pg_trgm's
// threshold is set for the transaction one percent below the configured
// one, so the index never drops a description the rounded-down score
// keeps. The tenant's similarity lock is taken first, so of two similar
// materials requested at once the second waits and then finds the first
// (ADR-0008), after the description's lock duplicates took: every request
// takes the two in that order.
func similarDuplicates(ctx context.Context, tx pgx.Tx, in Input, threshold int, same []Duplicate) ([]Duplicate, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('materials.similar:' || platform.require_tenant(), 0)),
		set_config('pg_trgm.similarity_threshold', (($1::int - 1) / 100.0)::text, true)`, threshold); err != nil {
		return nil, fmt.Errorf("materials: lock the tenant's similar descriptions: %w", err)
	}
	ids := make([]uuid.UUID, len(same))
	for i, d := range same {
		ids[i] = d.MaterialID
	}
	rows, _ := tx.Query(ctx, `WITH hit AS (
			SELECT m.id, public.similarity(m.description, $1) AS sim, m.description AS matched FROM materials.material m
			WHERE m.description OPERATOR(public.%) $1 AND m.description_language = $2
			UNION ALL
			SELECT d.material_id, public.similarity(d.description, $1), d.description FROM materials.material_description d
			WHERE d.description OPERATOR(public.%) $1 AND d.language = $2 AND d.removed_at IS NULL
		), best AS (
			SELECT DISTINCT ON (id) id, floor(sim::numeric * 100)::int AS score, matched FROM hit ORDER BY id, sim DESC, matched
		)
		SELECT m.id, m.number, m.description, $5::text, b.score, b.matched FROM best b JOIN materials.material m ON m.id = b.id
		WHERE b.score >= $3 AND m.id <> ALL($4::uuid[])
			AND (m.status <> 'pending' OR EXISTS (SELECT FROM materials.material_change c
				WHERE c.tenant_id = m.tenant_id AND c.material_id = m.id AND c.kind = 'create' AND c.status = 'pending'))
		ORDER BY b.score DESC, m.number, m.id LIMIT $6`,
		in.Description, in.DescriptionLanguage, threshold, ids, SimilarDescription, MaxPossibleDuplicates-len(same))
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Duplicate])
	if err != nil {
		return nil, fmt.Errorf("materials: materials similar to %q: %w", in.Description, err)
	}
	return out, nil
}

// unconfirmed refuses to approve a change whose material waits for a
// person's confirmation that it is no duplicate of the similar materials
// it lists (409 materials.duplicate_unconfirmed). Apply reads the change
// again under its locks; a confirmation is never taken back, so what this
// read finds confirmed stays so.
func unconfirmed(ctx context.Context, id uuid.UUID) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	c, err := getChange(ctx, tx, id, false)
	if err != nil || c.confirmation() != ConfirmationRequired {
		return err
	}
	return problem.Conflict("materials.duplicate_unconfirmed", "Material change "+c.Number+" lists materials similar to its material; "+
		"its requester or an approver confirms it is none of them (confirmMaterialChangeNotDuplicate) before it is approved.")
}

// ConfirmNotDuplicate records that a pending create change's material is
// no duplicate of the similar materials it lists (ADR-0082 As built S1b2),
// at the caller's version of the change (ifMatch), once (409
// materials.nothing_to_confirm when there is nothing to confirm or it was
// confirmed). Its requester confirms it, or an approver (a holder of
// materials.change.approve; 403 materials.confirmation_not_allowed for
// anyone else). Locks as a decision does (decided); audited and published
// as MaterialChangeChanged.
func (e *Endpoints) ConfirmNotDuplicate(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (MaterialChange, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return MaterialChange{}, err
	}
	c, m, err := decided(ctx, tx, id, "confirming it no duplicate")
	if err != nil {
		return MaterialChange{}, err
	}
	if err := ifMatch(c.Version); err != nil {
		return MaterialChange{}, err
	}
	if c.confirmation() != ConfirmationRequired {
		return MaterialChange{}, problem.Conflict("materials.nothing_to_confirm", "Material change "+c.Number+" has no similar material to confirm "+
			m.Number+" is no duplicate of, or it was confirmed.")
	}
	as, err := confirmer(ctx, p, c)
	if err != nil {
		return MaterialChange{}, err
	}
	done, err := scanChange(tx.QueryRow(ctx, `UPDATE materials.material_change SET duplicates_confirmed_by = $2, duplicates_confirmed_at = now(),
			version = version + 1, updated_by = $2 WHERE id = $1 RETURNING `+changeColumns, c.ID, p.ID))
	if err != nil {
		return MaterialChange{}, fmt.Errorf("materials: confirm material change %s no duplicate: %w", c.Number, err)
	}
	before := ChangePending
	return done, recordChange(ctx, done, m, "materials.change.confirm_not_duplicate", &before, map[string]any{"number": c.Number, "kind": c.Kind,
		"material_id": m.ID, "material_number": m.Number, "confirmed_as": as, "possible_duplicates": len(c.PossibleDuplicates)})
}

// confirmer is who the caller confirms a change as: its requester, else an
// approver, one who may use materials.change.approve (403
// materials.confirmation_not_allowed otherwise).
func confirmer(ctx context.Context, p reqctx.Principal, c MaterialChange) (string, error) {
	if p.ID == c.RequestedBy {
		return "requester", nil
	}
	ok, err := authz.MayUse(ctx, approvePermission)
	if err != nil {
		return "", fmt.Errorf("materials: may %s confirm material change %s: %w", p.ID, c.Number, err)
	}
	if !ok {
		return "", problem.Forbidden("materials.confirmation_not_allowed", "Only the requester of material change "+c.Number+
			" or an approver of material changes ("+approvePermission+") confirms its material is no duplicate.")
	}
	return "approver", nil
}
