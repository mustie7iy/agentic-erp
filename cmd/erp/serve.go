package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/platform/backoff"
)

// erp agent serve is the agents' runner (ADR-0086 S3; product owner,
// 2026-12-17): a process the operators run with an agent's own token,
// outside erp-web and the cell, that takes the runs people ask for of
// the agents its token is for, one at a time, and runs each exactly as
// erp agent <name> runs it, its session started for the run so that the
// session's end settles the run. The server never acts as the agent.

// errTokenEnded stops the runner: the API no longer accepts its token
// (expired, revoked), and nothing in the command line renews one.
var errTokenEnded = errors.New("the API no longer accepts ERP_AGENT_TOKEN (expired or revoked); start erp agent serve again with a new token " +
	"of the agent: runs it held are failed as lost once their lease has passed")

// errAIOff is the tenant's AI switched off or suspended: every request of
// an agent is refused, and runs wait queued (ADR-0086 S2).
var errAIOff = errors.New("the tenant's AI is off")

// errNotAgent stops the runner: its token is not an agent's own.
var errNotAgent = errors.New("not an agent's token")

// Waits of the runner when nothing is set.
const (
	defaultEvery = 5 * time.Second
	maxBackoff   = time.Minute
	// claimTimeout bounds a claim a signal cannot cut short: an API that
	// stopped answering must not keep the runner from stopping.
	claimTimeout = time.Minute
)

// serveWait and beatWait wait between polls and between renewals of a
// run's lease; tests replace them so that nothing sleeps.
var (
	serveWait = backoff.Wait
	beatWait  = backoff.Wait
)

// queuedRun is a run as the runner reads it.
type queuedRun struct {
	ID          string            `json:"id"`
	Version     int               `json:"version"`
	Agent       string            `json:"agent"`
	Parameters  map[string]string `json:"parameters"`
	Status      string            `json:"status"`
	ClaimedBy   string            `json:"claimed_by"`
	LeaseUntil  *time.Time        `json:"lease_until"`
	LeasePassed bool              `json:"lease_passed"`
	UpdatedAt   time.Time         `json:"updated_at"`
	ReasonCode  string            `json:"reason_code"`
	Reason      string            `json:"reason"`
}

// runner is erp agent serve's state: the agent's client and principal,
// the agents found not to be its own, and whether the AI was last seen
// off, so that each change is logged once.
type runner struct {
	c       *apitools.Client
	me      string
	every   time.Duration
	notOurs map[string]bool
	aiOff   bool
}

// agentServe runs the agents' runner until a signal stops it, after the
// run in hand is settled, or the API refuses its token.
func agentServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("agent serve", flag.ContinueOnError)
	every := fs.Duration("every", defaultEvery, "how often to look for a queued run when none is")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *every <= 0 {
		return errors.New("agent serve: -every must be positive")
	}
	c, err := client("ERP_AGENT_TOKEN")
	if err != nil {
		return err
	}
	// An operator's process manager stops it with SIGTERM, a terminal with
	// SIGINT (main's context).
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stop()
	return (&runner{c: c, every: *every, notOurs: map[string]bool{}}).serve(ctx)
}

// logf logs a line of the runner's.
func (r *runner) logf(format string, args ...any) {
	fmt.Fprintf(errOut, "erp agent serve: "+format+"\n", args...)
}

// call is the API's answer as an error the runner acts on: the token
// refused, the AI off, or the problem.
func (r *runner) call(ctx context.Context, method, path string, query url.Values, body any, ifMatch string, into any) error {
	resp, err := r.c.Do(ctx, method, path, query, body, ifMatch)
	if err != nil {
		return err
	}
	var apiErr *apitools.Error
	err = resp.Decode(into)
	switch {
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized:
		return fmt.Errorf("%w (%s)", errTokenEnded, apiErr.Detail)
	case errors.As(err, &apiErr) && apiErr.Code == "agents.ai_disabled":
		return fmt.Errorf("%w: %s", errAIOff, apiErr.Detail)
	}
	return err
}

// whoAmI reads the token's principal, once: it must be an agent's. While
// the AI is off or the API fails it is read again, as a round is.
func (r *runner) whoAmI(ctx context.Context) error {
	if r.me != "" {
		return nil
	}
	var me struct{ ID, Kind string }
	if err := r.call(ctx, http.MethodGet, "/v1/me", nil, nil, "", &me); err != nil {
		return fmt.Errorf("who the token is: %w", err)
	}
	if me.Kind != "agent" {
		return fmt.Errorf("%w: ERP_AGENT_TOKEN is a %s's; the runner runs with an agent's own token", errNotAgent, me.Kind)
	}
	r.me = me.ID
	r.logf("serving the runs of agent %s's agents every %s", r.me, r.every)
	return nil
}

// serve polls until ctx ends or the token is refused: at once again after
// a run, after -every when nothing was queued or the AI is off, and after
// a growing wait, at most a minute, while the API fails.
func (r *runner) serve(ctx context.Context) error {
	failures := 0
	for {
		ran, err := r.round(ctx)
		r.sawAI(err)
		switch {
		case errors.Is(err, errTokenEnded), errors.Is(err, errNotAgent):
			return fmt.Errorf("agent serve: %w", err)
		case err != nil && !errors.Is(err, errAIOff) && ctx.Err() == nil:
			failures++
			r.logf("%v", err)
		default:
			failures = 0
		}
		if ran && err == nil && !ended(ctx) {
			continue
		}
		wait := r.every
		if failures > 0 {
			wait = min(backoff.Linear(r.every)(failures), maxBackoff)
		}
		if ended(ctx) || !waited(ctx, wait) {
			r.logf("stopped")
			return nil // a signal: the run in hand, if any, was settled
		}
	}
}

// ended says ctx has ended: a signal stops the runner between runs.
func ended(ctx context.Context) bool { return ctx.Err() != nil }

// waited waits d between polls, false when ctx ended meanwhile.
func waited(ctx context.Context, d time.Duration) bool { return serveWait(ctx, d) == nil }

// sawAI logs the AI going off and coming on again, once each.
func (r *runner) sawAI(err error) {
	switch off := errors.Is(err, errAIOff); {
	case off && !r.aiOff:
		r.logf("%v: runs wait queued until it is on again", err)
	case !off && r.aiOff && !errors.Is(err, errTokenEnded):
		r.logf("the tenant's AI is on again")
	}
	r.aiOff = errors.Is(err, errAIOff)
}

// round fails the lost runs of its agents (every agent of its token's
// type), then takes the
// oldest queued run of its agents and runs it; ran says it ran one.
func (r *runner) round(ctx context.Context) (bool, error) {
	if err := r.whoAmI(ctx); err != nil {
		return false, err
	}
	if err := r.recover(ctx); err != nil {
		return false, err
	}
	var page struct{ Items []queuedRun }
	if err := r.call(ctx, http.MethodGet, "/v1/agent-runs", url.Values{"status": {"queued"}, "order_by": {"requested_at asc"}}, nil, "", &page); err != nil {
		return false, fmt.Errorf("queued runs: %w", err)
	}
	for _, q := range page.Items {
		if r.notOurs[q.Agent] || !runnable(q.Agent) {
			continue
		}
		if ended(ctx) {
			return false, nil
		}
		run, err := r.claim(ctx, q)
		if err != nil {
			return false, err
		}
		if run != nil {
			return true, r.runOne(ctx, *run)
		}
	}
	return false, nil
}

// runnable says the command line runs the agent of that name.
func runnable(name string) bool {
	_, known := agents[name]
	return known
}

// recover fails, as lost, the runs of its agents whose lease had passed
// when read, by the database's clock (lease_passed), the one the failure
// is judged by, never this machine's: a runner of them stopped or cut off,
// or its agent's principal replaced. Failed at the version read, a run
// renewed or started meanwhile is refused (412) and left; a run of
// another type's agent is refused too.
func (r *runner) recover(ctx context.Context) error {
	for _, status := range []string{"claimed", "running"} {
		var page struct{ Items []queuedRun }
		if err := r.call(ctx, http.MethodGet, "/v1/agent-runs", url.Values{"status": {status}}, nil, "", &page); err != nil {
			return fmt.Errorf("%s runs: %w", status, err)
		}
		for _, q := range page.Items {
			if r.notOurs[q.Agent] || !runnable(q.Agent) || !q.LeasePassed {
				continue
			}
			var failed queuedRun
			err := r.call(ctx, http.MethodPost, "/v1/agent-runs/"+q.ID+":fail", nil, map[string]string{"reason": lostReason(q)}, fmt.Sprintf(`"%d"`, q.Version), &failed)
			var apiErr *apitools.Error
			switch {
			case errors.As(err, &apiErr) && (apiErr.Status == http.StatusConflict || apiErr.Status == http.StatusPreconditionFailed):
				continue // renewed or ended meanwhile: not lost
			case errors.As(err, &apiErr) && apiErr.Code == "agents.not_the_agent":
				r.notOurs[q.Agent] = true
				continue
			case errors.As(err, &apiErr) && apiErr.Code == "agents.not_your_run":
				continue // another's, its lease held by the server's clock
			case err != nil:
				return fmt.Errorf("fail the lost run %s: %w", q.ID, err)
			}
			r.logf("run %s of agent %s failed: %s %s", q.ID, q.Agent, failed.ReasonCode, failed.Reason)
		}
	}
	return nil
}

// lostReason is why a run whose lease passed is failed: when the lease
// ended, as the API gave it. A run the API reports lease_passed without
// its lease_until (a newer server's answer, or a bug) is failed all the
// same, without the time, rather than stopping the runner on a nil time.
func lostReason(q queuedRun) string {
	if q.LeaseUntil == nil {
		return "Its runner was lost: the lease it held ended without being renewed."
	}
	return fmt.Sprintf("Its runner was lost: the lease it held ended at %s without being renewed.", q.LeaseUntil.UTC().Format(time.RFC3339))
}

// claim claims the queued run at the version read: the claimed run, or
// nil when another runner took it, the claim refused it, or its agent is
// not this token's.
func (r *runner) claim(ctx context.Context, q queuedRun) (*queuedRun, error) {
	var run queuedRun
	// Once sent, a claim is the run in hand: a signal meanwhile must not
	// lose the answer and leave the run claimed until its lease passes.
	held, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	err := r.call(held, http.MethodPost, "/v1/agent-runs/"+q.ID+":claim", nil, nil, fmt.Sprintf(`"%d"`, q.Version), &run)
	var apiErr *apitools.Error
	switch {
	case errors.As(err, &apiErr) && apiErr.Code == "agents.not_the_agent":
		r.notOurs[q.Agent] = true
		r.logf("runs of agent %s are not this token's agent's: %s", q.Agent, apiErr.Detail)
		return nil, nil
	case errors.As(err, &apiErr) && (apiErr.Status == http.StatusConflict || apiErr.Status == http.StatusPreconditionFailed):
		return nil, nil // another runner took it, or its person cancelled it
	case err != nil:
		return nil, fmt.Errorf("claim run %s: %w", q.ID, err)
	case run.Status != "claimed":
		r.logf("run %s of agent %s %s at the claim: %s %s", run.ID, run.Agent, run.Status, run.ReasonCode, run.Reason)
		return nil, nil
	}
	return &run, nil
}

// runOne runs the claimed run's agent as erp agent <name> runs it, with
// the run's parameters as its flags, its lease renewed meanwhile, the
// session it starts the run's. The run in hand outlives a signal: it is
// settled before the runner stops. The session's end settles the run;
// a run whose agent started no session is failed with why.
func (r *runner) runOne(ctx context.Context, run queuedRun) error {
	r.logf("run %s of agent %s claimed", run.ID, run.Agent)
	held := context.WithoutCancel(ctx)
	beat, stop := context.WithCancel(held)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.heartbeat(beat, run)
	}()
	bound, binding := apitools.ForRun(held, run.ID)
	said, runErr := r.exec(bound, run)
	stop()
	<-done
	if binding.Session() != "" {
		if runErr != nil {
			// The session may not have ended (its end refused): the run then
			// waits for its lease to pass.
			r.logf("run %s: the agent stopped with an error: %v; the run is settled by its session %s's end, or as lost once its lease passes", run.ID, runErr, binding.Session())
			return nil
		}
		r.logf("run %s settled by its session %s", run.ID, binding.Session())
		return nil
	}
	reason := "The agent started no session: " + said
	if runErr != nil {
		reason = "The agent could not start: " + runErr.Error()
	}
	var failed queuedRun
	if err := r.call(held, http.MethodPost, "/v1/agent-runs/"+run.ID+":fail", nil, map[string]string{"reason": clip(reason)}, "*", &failed); err != nil {
		return fmt.Errorf("fail run %s (%s): %w", run.ID, reason, err)
	}
	r.logf("run %s failed: %s", run.ID, failed.Reason)
	return nil
}

// exec runs the agent's command with the run's parameters, its output
// shown as erp agent shows it and kept: the last of it says why an agent
// that started no session did not.
func (r *runner) exec(ctx context.Context, run queuedRun) (string, error) {
	var kept bytes.Buffer
	shown := out
	out = io.MultiWriter(shown, &kept)
	defer func() { out = shown }()
	args := []string{run.Agent}
	names := make([]string, 0, len(run.Parameters))
	for name := range run.Parameters {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		args = append(args, "-"+strings.ReplaceAll(name, "_", "-"), run.Parameters[name])
	}
	err := agentCmd(ctx, args)
	return strings.TrimSpace(kept.String()), err
}

// clip keeps a reason within the 1,000 characters a run holds.
func clip(s string) string {
	if r := []rune(s); len(r) > 1000 {
		return string(r[:999]) + "…"
	}
	return s
}

// heartbeat renews the run's lease a third of its length after each
// renewal, until ctx ends or the run no longer holds one.
func (r *runner) heartbeat(ctx context.Context, run queuedRun) {
	every := time.Second
	if run.LeaseUntil != nil {
		every = max(run.LeaseUntil.Sub(run.UpdatedAt)/3, time.Second)
	}
	for beatWait(ctx, every) == nil {
		var renewed queuedRun
		err := r.call(ctx, http.MethodPost, "/v1/agent-runs/"+run.ID+":renew", nil, nil, "*", &renewed)
		var apiErr *apitools.Error
		switch {
		case ctx.Err() != nil:
			return
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict:
			return // the run ended: no lease to renew
		case err != nil:
			r.logf("run %s: its lease was not renewed: %v", run.ID, err)
		}
	}
}
