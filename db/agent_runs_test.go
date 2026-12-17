package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAgentRunRules (migration 000587; ADR-0086): a run names an agent of
// a command's form and parameters as a JSON object of at most 4,000
// characters; it is queued or cancelled, a cancelled run saying when and
// by whom and no other saying either; one run of an agent is queued at a
// time in a tenant, in each tenant; a cancelled run changes no more, by
// the owner either; what was asked, by whom, when and its Operation never
// change, and no run is deleted.
func TestAgentRunRules(t *testing.T) {
	need(t)
	const (
		queued = `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`
		run    = `INSERT INTO agents.run (tenant_id, id, agent, parameters, status, operation_id, requested_by, cancelled_by, cancelled_at, version, updated_by)
			VALUES ($1, $2, $3, $4, $5, $1, $1, $6, $7, $8, $1)`
		cancel = `UPDATE agents.run SET status = 'cancelled', cancelled_by = updated_by, cancelled_at = now(), version = version + 1 WHERE id = $1`
	)
	type scene struct{ tenant, run uuid.UUID }
	insert := func(s scene, agent, params, status string, by any, at any, version int) stmt {
		return step(run, s.tenant, s.run, agent, params, status, by, at, version)
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a queued run", func(s scene) []stmt { return []stmt{step(queued, s.tenant, s.run)} }, ""},
		{"with parameters", func(s scene) []stmt {
			return []stmt{insert(s, "credit-score", `{"company": "3000"}`, "queued", nil, nil, 1)}
		}, ""},
		{"an agent of capitals", func(s scene) []stmt { return []stmt{insert(s, "Risk", `{}`, "queued", nil, nil, 1)} }, "agent_run_agent_check"},
		{"an agent of 41 characters", func(s scene) []stmt {
			return []stmt{insert(s, "r"+strings.Repeat("a", 40), `{}`, "queued", nil, nil, 1)}
		}, "agent_run_agent_check"},
		{"parameters as a list", func(s scene) []stmt { return []stmt{insert(s, "risk", `["a"]`, "queued", nil, nil, 1)} }, "agent_run_parameters_check"},
		{"parameters of 4,000 characters", func(s scene) []stmt {
			return []stmt{insert(s, "risk", `{"p": "`+strings.Repeat("v", 3991)+`"}`, "queued", nil, nil, 1)}
		}, ""},
		{"parameters of 4,001 characters", func(s scene) []stmt {
			return []stmt{insert(s, "risk", `{"p": "`+strings.Repeat("v", 3992)+`"}`, "queued", nil, nil, 1)}
		}, "agent_run_parameters_check"},
		{"an unknown status", func(s scene) []stmt {
			// Claimed, so the claim's rule (000588) holds and the status's is the one broken.
			return []stmt{step(`INSERT INTO agents.run (tenant_id, id, agent, status, operation_id, requested_by, updated_by, claimed_by, claimed_at)
				VALUES ($1, $2, 'risk', 'paused', $1, $1, $1, $1, now())`, s.tenant, s.run)}
		}, "agent_run_status_check"},
		{"version 0", func(s scene) []stmt { return []stmt{insert(s, "risk", `{}`, "queued", nil, nil, 0)} }, "agent_run_version_check"},
		{"cancelled without by whom", func(s scene) []stmt {
			return []stmt{insert(s, "risk", `{}`, "cancelled", nil, "2026-12-17T10:00:00Z", 1)}
		}, "agent_run_cancelled_check"},
		{"queued with a cancellation", func(s scene) []stmt {
			return []stmt{insert(s, "risk", `{}`, "queued", s.tenant, "2026-12-17T10:00:00Z", 1)}
		}, "agent_run_cancelled_check"},
		{"cancelled", func(s scene) []stmt { return []stmt{step(queued, s.tenant, s.run), step(cancel, s.run)} }, ""},
		{"a second queued run of the agent", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(queued, s.tenant, id())}
		}, "agent_run_one_at_a_time"},
		{"a queued run beside a cancelled one", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(cancel, s.run), step(queued, s.tenant, id())}
		}, ""},
		{"another agent's queued run", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), insert(scene{s.tenant, id()}, "plan", `{}`, "queued", nil, nil, 1)}
		}, ""},
		{"a cancelled run changed, by the owner", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(cancel, s.run), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE agents.run SET status = 'queued', cancelled_by = NULL, cancelled_at = NULL WHERE id = $1`, s.run)}
		}, "agent_run_ended_fixed"},
		{"the agent changed", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET agent = 'plan' WHERE id = $1`, s.run)}
		}, "permission denied"},
		{"the parameters changed", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET parameters = '{"x": "y"}' WHERE id = $1`, s.run)}
		}, "permission denied"},
		{"who asked changed", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET requested_by = gen_random_uuid() WHERE id = $1`, s.run)}
		}, "permission denied"},
		{"when it was asked changed", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET requested_at = now() - interval '1 day' WHERE id = $1`, s.run)}
		}, "permission denied"},
		{"its operation changed", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET operation_id = gen_random_uuid() WHERE id = $1`, s.run)}
		}, "permission denied"},
		{"a run deleted", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`DELETE FROM agents.run`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), run: id()}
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
}

// TestAgentRunOnePerTenant (migration 000587): one run of an agent queued
// in a tenant leaves another tenant free to queue its own.
func TestAgentRunOnePerTenant(t *testing.T) {
	need(t)
	for _, tenant := range []uuid.UUID{id(), id()} {
		mustApp(t, tenant, func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by)
				VALUES (platform.current_tenant(), gen_random_uuid(), 'risk', gen_random_uuid(), gen_random_uuid(), gen_random_uuid())`)
		})
	}
}

// TestAgentRunTouched (migration 000587): cancelling a run moves its
// updated_at, which the application cannot set itself.
func TestAgentRunTouched(t *testing.T) {
	need(t)
	tenant, run := id(), id()
	var moved bool
	err := asApp(t, tenant, func(tx pgx.Tx) error {
		ctx := context.Background()
		if _, err := tx.Exec(ctx, `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by, requested_at, updated_at)
			VALUES ($1, $2, 'risk', $1, $1, $1, '2026-01-01', '2026-01-01')`, tenant, run); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE agents.run SET status = 'cancelled', cancelled_by = updated_by, cancelled_at = now(), version = version + 1
			WHERE id = $1 RETURNING updated_at > '2026-01-01' AND requested_at = '2026-01-01'`, run).Scan(&moved)
	})
	if err != nil || !moved {
		t.Errorf("got %v and moved %v, want the cancellation to move updated_at alone", err, moved)
	}
}

// TestAgentRunPermission (migration 000587): asking for a run is a
// permission of the catalog, no approval permission.
func TestAgentRunPermission(t *testing.T) {
	need(t)
	var approval bool
	if err := testDB.QueryRow(context.Background(), `SELECT is_approval FROM ref.permission WHERE code = 'agents.run.request'`).Scan(&approval); err != nil || approval {
		t.Errorf("agents.run.request: got approval %v (%v), want a permission that is no approval", approval, err)
	}
}

// TestAgentRunDownRefused (migration 000587): the down refuses, rather
// than drops, a run, queued or cancelled (06 §6.4).
func TestAgentRunDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000587_agent_runs").Down
	for name, cancelled := range map[string]bool{"a queued run": false, "a cancelled run": true} {
		t.Run(name, func(t *testing.T) {
			tenant, run := id(), id()
			steps := []stmt{step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`, tenant, run)}
			if cancelled {
				steps = append(steps, step(`UPDATE agents.run SET status = 'cancelled', cancelled_by = updated_by, cancelled_at = now(), version = 2 WHERE id = $1`, run))
			}
			downRefused(t, down, tenant, steps, "agent_runs_kept")
		})
	}
}
