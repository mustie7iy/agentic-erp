package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestRiskResidualRules (T98f, migrations 000552 and 000553; ADR-0078
// §15): a risk's residual likelihood and impact are from 1 to 5, given
// together, and neither above the inherent one, whichever of the two is
// set; a rating is inherent or residual, inherent when it names none.
func TestRiskResidualRules(t *testing.T) {
	need(t)
	type scene struct{ tenant, risk uuid.UUID }
	record := func(s scene) stmt { return step(riskSQL, s.tenant, s.risk) } // inherent 2 by 4
	residual := func(s scene, likelihood, impact any) stmt {
		return step(`UPDATE grc.risk SET residual_likelihood = $2, residual_impact = $3, version = version + 1 WHERE id = $1`, s.risk, likelihood, impact)
	}
	inherent := func(s scene, likelihood, impact int) stmt {
		return step(`UPDATE grc.risk SET likelihood = $2, impact = $3, version = version + 1 WHERE id = $1`, s.risk, likelihood, impact)
	}
	rate := func(s scene, kind string) stmt {
		return step(`INSERT INTO grc.risk_rating (tenant_id, id, risk_id, kind, likelihood, impact, rated_by) VALUES ($1, $2, $3, $4, 1, 1, $1)`,
			s.tenant, id(), s.risk, kind)
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a residual rating", func(s scene) []stmt { return []stmt{record(s), residual(s, 1, 3)} }, ""},
		{"a residual rating equal to the inherent", func(s scene) []stmt { return []stmt{record(s), residual(s, 2, 4)} }, ""},
		{"a residual likelihood of 0", func(s scene) []stmt { return []stmt{record(s), residual(s, 0, 1)} }, "risk_residual_likelihood_check"},
		{"a residual impact of 0", func(s scene) []stmt { return []stmt{record(s), residual(s, 1, 0)} }, "risk_residual_impact_check"},
		{"a residual likelihood of 6", func(s scene) []stmt {
			return []stmt{step(`INSERT INTO grc.risk (tenant_id, id, title, category, owner_id, likelihood, impact, residual_likelihood,
				residual_impact, created_by, updated_by) VALUES ($1, $2, 'Fraud', 'Payments', $1, 5, 5, 6, 1, $1, $1)`, s.tenant, s.risk)}
		}, "risk_residual_likelihood_check"},
		{"a residual impact of 6", func(s scene) []stmt {
			return []stmt{step(`INSERT INTO grc.risk (tenant_id, id, title, category, owner_id, likelihood, impact, residual_likelihood,
				residual_impact, created_by, updated_by) VALUES ($1, $2, 'Fraud', 'Payments', $1, 5, 5, 1, 6, $1, $1)`, s.tenant, s.risk)}
		}, "risk_residual_impact_check"},
		{"a residual likelihood alone", func(s scene) []stmt { return []stmt{record(s), residual(s, 1, nil)} }, "risk_residual_rated_check"},
		{"a residual impact alone", func(s scene) []stmt { return []stmt{record(s), residual(s, nil, 1)} }, "risk_residual_rated_check"},
		{"a residual likelihood above the inherent", func(s scene) []stmt { return []stmt{record(s), residual(s, 3, 1)} }, "risk_residual_within_inherent"},
		{"a residual impact above the inherent", func(s scene) []stmt { return []stmt{record(s), residual(s, 1, 5)} }, "risk_residual_within_inherent"},
		{"an inherent likelihood below the residual", func(s scene) []stmt {
			return []stmt{record(s), residual(s, 2, 1), inherent(s, 1, 4)}
		}, "risk_residual_within_inherent"},
		{"an inherent impact below the residual", func(s scene) []stmt {
			return []stmt{record(s), residual(s, 1, 3), inherent(s, 2, 2)}
		}, "risk_residual_within_inherent"},
		{"an inherent rating down to the residual", func(s scene) []stmt { return []stmt{record(s), residual(s, 1, 3), inherent(s, 1, 3)} }, ""},
		{"a closed risk rated residually", func(s scene) []stmt {
			return []stmt{record(s), step(`UPDATE grc.risk SET status = 'closed', close_reason = 'Mitigated.', closed_at = now(), closed_by = $1,
				version = version + 1 WHERE id = $2`, s.tenant, s.risk), residual(s, 1, 1)}
		}, "risk_closed_fixed"},
		{"a residual rating's record", func(s scene) []stmt { return []stmt{record(s), rate(s, "residual")} }, ""},
		{"a rating of another kind", func(s scene) []stmt { return []stmt{record(s), rate(s, "target")} }, "risk_rating_kind_check"},
		{"a rating's kind changed", func(s scene) []stmt {
			return []stmt{record(s), rate(s, "inherent"), step(`UPDATE grc.risk_rating SET kind = 'residual' WHERE risk_id = $1`, s.risk)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), risk: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("a rating naming no kind is inherent", func(t *testing.T) {
		s := scene{tenant: id(), risk: id()}
		var kind string
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, record(s)); err != nil {
				return err
			}
			return tx.QueryRow(context.Background(), `INSERT INTO grc.risk_rating (tenant_id, id, risk_id, likelihood, impact, rated_by)
				VALUES ($1, $2, $3, 2, 4, $1) RETURNING kind`, s.tenant, id(), s.risk).Scan(&kind)
		})
		if err != nil || kind != "inherent" {
			t.Errorf("got %q and %v, want inherent", kind, err)
		}
	})
}

// TestRiskRatingsBecomeInherent (T98f, migrations 000552 and 000553):
// the risks and ratings recorded before residual ratings existed keep
// their likelihood and impact as the inherent rating, every rating is
// an inherent one, and no residual rating is invented.
func TestRiskRatingsBecomeInherent(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	up := migrateBefore(t, conn, "000552_risk_residual_rating")
	validate := migrationNamed(t, "000553_validate_risk_residual_rating")
	tenant, risk := id(), id()
	inTenant(t, conn, tenant, func(tx pgx.Tx) error {
		return all(tx, step(riskSQL, tenant, risk),
			step(`INSERT INTO grc.risk_rating (tenant_id, id, risk_id, likelihood, impact, rated_by) VALUES ($1, $2, $3, 3, 5, $1)`, tenant, id(), risk),
			step(`INSERT INTO grc.risk_rating (tenant_id, id, risk_id, likelihood, impact, rated_by) VALUES ($1, $2, $3, 2, 4, $1)`, tenant, id(), risk))
	})
	if _, err := migrate(ctx, conn, []Migration{up, validate}); err != nil {
		t.Fatal(err)
	}
	var (
		likelihood, impact int
		residual           *int
		kinds              []string
	)
	if err := conn.QueryRow(ctx, `SELECT likelihood, impact, residual_likelihood, (SELECT array_agg(kind ORDER BY id) FROM grc.risk_rating)
		FROM grc.risk WHERE id = $1`, risk).Scan(&likelihood, &impact, &residual, &kinds); err != nil {
		t.Fatal(err)
	}
	if likelihood != 2 || impact != 4 {
		t.Errorf("the inherent rating: got %d by %d, want 2 by 4, as it was", likelihood, impact)
	}
	if residual != nil {
		t.Errorf("the residual likelihood: got %d, want none", *residual)
	}
	if len(kinds) != 2 || kinds[0] != "inherent" || kinds[1] != "inherent" {
		t.Errorf("the ratings' kinds: got %v, want both inherent", kinds)
	}
}

// TestRiskResidualDownRefused (T98f, migration 000552): the down refuses,
// rather than drops, a residual rating (06 §6.4: a down migration loses
// no data), reading every tenant's rows: a migrating role held to
// row-level security fails it rather than finding none.
func TestRiskResidualDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000552_risk_residual_rating").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant, risk := id(), id()
	if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()), step(riskSQL, tenant, risk),
		step(`INSERT INTO grc.risk_rating (tenant_id, id, risk_id, kind, likelihood, impact, rated_by) VALUES ($1, $2, $3, 'residual', 1, 2, $1)`,
			tenant, id(), risk),
		step(`UPDATE grc.risk SET residual_likelihood = 1, residual_impact = 2, version = version + 1 WHERE id = $1`, risk),
		step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`)); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "residual ratings of risks exist")
}
