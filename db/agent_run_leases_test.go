package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAgentRunLeaseRules (migration 000589; ADR-0086 S3): a run claimed or
// running holds its runner's lease (lease_until); a queued, cancelled or
// ended run holds none, so a run cannot end with its lease kept nor be
// claimed without one.
func TestAgentRunLeaseRules(t *testing.T) {
	need(t)
	const (
		queued = `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`
		claim  = `UPDATE agents.run SET status = 'claimed', claimed_by = updated_by, claimed_at = now(), lease_until = $2, version = version + 1 WHERE id = $1`
		fail   = `UPDATE agents.run SET status = 'failed', ended_at = now(), reason_code = 'agents.runner_lost', reason = 'Lost.', lease_until = $2,
			version = version + 1 WHERE id = $1`
	)
	held := "2026-12-17T10:05:00Z"
	cases := []struct {
		name string
		run  func(tenant, run uuid.UUID) []stmt
		want string // empty: allowed
	}{
		{"claimed with a lease", func(tenant, run uuid.UUID) []stmt { return []stmt{step(queued, tenant, run), step(claim, run, held)} }, ""},
		{"claimed without a lease", func(tenant, run uuid.UUID) []stmt { return []stmt{step(queued, tenant, run), step(claim, run, nil)} },
			"agent_run_lease_check"},
		{"queued with a lease", func(tenant, run uuid.UUID) []stmt {
			return []stmt{step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by, lease_until)
				VALUES ($1, $2, 'risk', $1, $1, $1, now())`, tenant, run)}
		}, "agent_run_lease_check"},
		{"failed, its lease let go", func(tenant, run uuid.UUID) []stmt {
			return []stmt{step(queued, tenant, run), step(claim, run, held), step(fail, run, nil)}
		}, ""},
		{"failed, its lease kept", func(tenant, run uuid.UUID) []stmt {
			return []stmt{step(queued, tenant, run), step(claim, run, held), step(fail, run, held)}
		}, "agent_run_lease_check"},
		{"a lease renewed", func(tenant, run uuid.UUID) []stmt {
			return []stmt{step(queued, tenant, run), step(claim, run, held),
				step(`UPDATE agents.run SET lease_until = lease_until + interval '5 minutes', version = version + 1 WHERE id = $1`, run)}
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant, run := id(), id()
			err := asApp(t, tenant, func(tx pgx.Tx) error { return all(tx, c.run(tenant, run)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestAgentRunLeasesDownRefused (migration 000589): the down refuses,
// rather than drops, a lease a run holds (06 §6.4).
func TestAgentRunLeasesDownRefused(t *testing.T) {
	need(t)
	tenant, run := id(), id()
	downRefused(t, migrationNamed(t, "000589_agent_run_leases").Down, tenant, []stmt{
		step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`, tenant, run),
		step(`UPDATE agents.run SET status = 'claimed', claimed_by = updated_by, claimed_at = now(), lease_until = now(), version = version + 1 WHERE id = $1`, run)},
		"agent_run_leases_kept")
}

// TestAgentRunLeaseBackfilled (migration 000589): a run claimed or running
// before the lease existed is given one that has already passed, so its
// agent's runner may fail it as lost; a queued run is given none.
func TestAgentRunLeaseBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000589_agent_run_leases")
	tenant, claimed, queued := id(), id(), id()
	inTenant(t, conn, tenant, func(tx pgx.Tx) error {
		return all(tx,
			step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`, tenant, claimed),
			step(`UPDATE agents.run SET status = 'claimed', claimed_by = updated_by, claimed_at = now(), version = version + 1 WHERE id = $1`, claimed),
			step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'plan', $1, $1, $1)`, tenant, queued))
	})
	ctx := context.Background()
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		run  uuid.UUID
		want bool
	}{"the claimed run": {claimed, true}, "the queued run": {queued, false}} {
		t.Run(name, func(t *testing.T) {
			var passed bool
			if err := conn.QueryRow(ctx, `SELECT coalesce(lease_until <= now(), false) FROM agents.run WHERE id = $1`, c.run).Scan(&passed); err != nil {
				t.Fatal(err)
			}
			if passed != c.want {
				t.Errorf("a lease already passed: got %t, want %t", passed, c.want)
			}
		})
	}
}
