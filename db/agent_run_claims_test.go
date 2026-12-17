package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAgentRunClaimRules (migration 000588; ADR-0086 S2): a run is
// claimed, running, completed, failed or refused besides queued and
// cancelled. A claimed run says by whom and when, a queued or cancelled
// one neither; a running or completed run names its session, a run not
// yet started none; a completed, failed or refused run says when it
// ended, a failed or refused one also why (a problem's code, a detail of
// at most 1,000 characters), no other; one run of an agent is queued,
// claimed or running at a time; a session is started for one run; a run
// that ended changes no more, by the owner either; the session is one of
// the tenant's.
func TestAgentRunClaimRules(t *testing.T) {
	need(t)
	const (
		queued  = `INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`
		claim   = `UPDATE agents.run SET status = 'claimed', claimed_by = updated_by, claimed_at = now(), lease_until = now(), version = version + 1 WHERE id = $1`
		session = `INSERT INTO agents.session (tenant_id, id, agent_id, purpose, model, status, cost_currency) VALUES ($1, $2, $1, 'p', 'm', 'running', 'USD')`
		start   = `UPDATE agents.run SET status = 'running', session_id = $2, version = version + 1 WHERE id = $1`
		end     = `UPDATE agents.run SET status = $2, ended_at = now(), reason_code = $3, reason = $4, lease_until = NULL, version = version + 1 WHERE id = $1`
	)
	type scene struct{ tenant, run, session uuid.UUID }
	claimed := func(s scene) []stmt { return []stmt{step(queued, s.tenant, s.run), step(claim, s.run)} }
	running := func(s scene) []stmt {
		return append(claimed(s), step(session, s.tenant, s.session), step(start, s.run, s.session))
	}
	with := func(base []stmt, more ...stmt) []stmt { return append(base, more...) }
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"claimed", claimed, ""},
		{"running", running, ""},
		{"completed", func(s scene) []stmt { return with(running(s), step(end, s.run, "completed", nil, nil)) }, ""},
		{"failed while running", func(s scene) []stmt {
			return with(running(s), step(end, s.run, "failed", "agents.session_failed", "The agent's session failed."))
		}, ""},
		{"failed when claimed", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "failed", "agents.runner_failed", "The model did not answer."))
		}, ""},
		{"refused at its claim", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "agents.ai_disabled", "AI is off."))
		}, ""},
		{"claimed without by whom", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET status = 'claimed', claimed_at = now(), lease_until = now(), version = version + 1 WHERE id = $1`, s.run)}
		}, "agent_run_claimed_check"},
		{"claimed without when", func(s scene) []stmt {
			return []stmt{step(queued, s.tenant, s.run), step(`UPDATE agents.run SET status = 'claimed', claimed_by = updated_by, lease_until = now(), version = version + 1 WHERE id = $1`, s.run)}
		}, "agent_run_claimed_check"},
		{"queued with a claim", func(s scene) []stmt {
			return []stmt{step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by, claimed_by, claimed_at)
				VALUES ($1, $2, 'risk', $1, $1, $1, $1, now())`, s.tenant, s.run)}
		}, "agent_run_claimed_check"},
		{"running without a session", func(s scene) []stmt {
			return with(claimed(s), step(`UPDATE agents.run SET status = 'running', version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_session_check"},
		{"claimed naming a session", func(s scene) []stmt {
			return with(claimed(s), step(session, s.tenant, s.session), step(`UPDATE agents.run SET session_id = $2, version = version + 1 WHERE id = $1`, s.run, s.session))
		}, "agent_run_session_check"},
		{"completed without a session", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "completed", nil, nil))
		}, "agent_run_session_check"},
		{"a session of another tenant", func(s scene) []stmt {
			return with(claimed(s), step(start, s.run, uuid.Must(uuid.NewV7())))
		}, "agent_run_session_fk"},
		{"completed without when", func(s scene) []stmt {
			return with(running(s), step(`UPDATE agents.run SET status = 'completed', version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_ended_check"},
		{"claimed with an end", func(s scene) []stmt {
			return with(claimed(s), step(`UPDATE agents.run SET ended_at = now(), version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_ended_check"},
		{"failed without why", func(s scene) []stmt { return with(running(s), step(end, s.run, "failed", nil, nil)) }, "agent_run_reason_given_check"},
		{"refused without a code", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", nil, "AI is off."))
		}, "agent_run_reason_given_check"},
		{"completed with why", func(s scene) []stmt {
			return with(running(s), step(end, s.run, "completed", "agents.x", "Done."))
		}, "agent_run_reason_given_check"},
		{"a code not of a problem's form", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "AI off", "AI is off."))
		}, "agent_run_reason_code_check"},
		{"a code of 101 characters", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "agents."+strings.Repeat("x", 94), "AI is off."))
		}, "agent_run_reason_code_check"},
		{"a reason of 1,000 characters", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "agents.x", strings.Repeat("r", 1000)))
		}, ""},
		{"a reason of 1,001 characters", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "agents.x", strings.Repeat("r", 1001)))
		}, "agent_run_reason_check"},
		{"an empty reason", func(s scene) []stmt { return with(claimed(s), step(end, s.run, "refused", "agents.x", "")) }, "agent_run_reason_check"},
		{"a run queued beside a claimed one", func(s scene) []stmt { return with(claimed(s), step(queued, s.tenant, id())) }, "agent_run_one_at_a_time"},
		{"a run queued beside a running one", func(s scene) []stmt { return with(running(s), step(queued, s.tenant, id())) }, "agent_run_one_at_a_time"},
		{"a run queued beside an ended one", func(s scene) []stmt {
			return with(running(s), step(end, s.run, "completed", nil, nil), step(queued, s.tenant, id()))
		}, ""},
		{"a session started for two runs", func(s scene) []stmt {
			other := id()
			return with(running(s), step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'plan', $1, $1, $1)`,
				s.tenant, other), step(claim, other), step(start, other, s.session))
		}, "agent_run_of_session"},
		{"a completed run changed, by the owner", func(s scene) []stmt {
			return with(running(s), step(end, s.run, "completed", nil, nil), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE agents.run SET status = 'running', ended_at = NULL, lease_until = now(), version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_ended_fixed"},
		{"a refused run changed", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "refused", "agents.x", "AI is off."), step(`UPDATE agents.run SET version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_ended_fixed"},
		{"a failed run changed", func(s scene) []stmt {
			return with(claimed(s), step(end, s.run, "failed", "agents.x", "No model."), step(`UPDATE agents.run SET version = version + 1 WHERE id = $1`, s.run))
		}, "agent_run_ended_fixed"},
		{"a running run changed", func(s scene) []stmt {
			return with(running(s), step(`UPDATE agents.run SET version = version + 1 WHERE id = $1`, s.run))
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), run: id(), session: id()}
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

// TestAgentRunClaimsDownRefused (migration 000588): the down refuses,
// rather than drops, a run its runner claimed, whatever became of it
// (06 §6.4); runs queued or cancelled alone it keeps.
func TestAgentRunClaimsDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000588_agent_run_claims").Down
	for name, set := range map[string]string{
		"a claimed run": "status = 'claimed', claimed_by = updated_by, claimed_at = now(), lease_until = now()",
		"a refused run": "status = 'refused', claimed_by = updated_by, claimed_at = now(), ended_at = now(), reason_code = 'agents.x', reason = 'r'",
	} {
		t.Run(name, func(t *testing.T) {
			tenant, run := id(), id()
			downRefused(t, down, tenant, []stmt{
				step(`INSERT INTO agents.run (tenant_id, id, agent, operation_id, requested_by, updated_by) VALUES ($1, $2, 'risk', $1, $1, $1)`, tenant, run),
				step(`UPDATE agents.run SET `+set+`, version = version + 1 WHERE id = $1`, run)}, "agent_run_claims_kept")
		})
	}
}
