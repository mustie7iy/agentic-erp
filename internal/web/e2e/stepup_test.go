package e2e

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// steppedUp is the stack of a configured tenant whose approver manages
// access and the AI policy, under production's step-up rule (ADR-0031 As
// built: step-up): a role grant and an AI policy change need a sign-in
// within five minutes that shows a second factor, which the tenant's
// provider proves by the amr value "mfa". The provider signs the approver
// in as the try-out's stand-in does: a plain sign-in shows no second
// factor and, here, is ten minutes old; a step-up shows its own page,
// where the second factor is confirmed, and then a sign-in now with amr
// "pwd" and "mfa".
type steppedUp struct {
	stack
	person string // a person of the tenant, granted a role
}

func newSteppedUp(t *testing.T) steppedUp {
	t.Helper()
	return steppedUpWith(t)
}

// steppedUpWith is newSteppedUp whose approver holds the permissions
// extra as well.
func steppedUpWith(t *testing.T, extra ...string) steppedUp {
	t.Helper()
	return steppedUpAfter(t, nil, extra...)
}

// steppedUpAfter is steppedUpWith whose tenant setup (nil: none) makes
// what its tests need through the fixture's API, before the stack's own
// provider signs its people in.
func steppedUpAfter(t *testing.T, setup func(f fixture.Env), extra ...string) steppedUp {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"identity.access.read", "identity.access.manage", "tenancy.org.read", "agents.ai_policy.read",
		"agents.ai_policy.manage"}, extra...)...)
	if setup != nil {
		setup(f)
	}
	// The platform's default routes name claude-opus-5-5, which a policy
	// may keep only while it has a price (as newAgentAdmin records it).
	pgtest.Exec(t, `INSERT INTO ref.model_price (model, effective_from, currency, input, output, cache_write, cache_read, recorded_by)
		VALUES ('claude-opus-5-5', '2026-01-01', 'USD', 400000000, 2000000000, 500000000, 20000000, 'test') ON CONFLICT DO NOTHING`)
	person, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "human", "display_name": "Sam Stepup", "external_subject": "sam-stepup"}`, "")
	s := stackRegistered(t, f.Tenant, f.Approver, authn.Registration{AMRValues: []string{"mfa"}},
		func(cfg *app.Config) { cfg.StepUp = authn.StepUp{MaxAge: 5 * time.Minute} })
	s.is.AskSecondFactor()
	s.is.SignIn(authntest.User{Tenant: f.Tenant.ID, Subject: f.Approver.Subject, StepUp: map[string]any{"amr": []string{"pwd", "mfa"}}})
	aged := func(claims map[string]any) {
		if claims["amr"] == nil {
			claims["auth_time"] = time.Now().Add(-10 * time.Minute).Unix()
		}
	}
	s.is.SetHooks(authntest.Hooks{IDToken: aged, AccessToken: aged})
	return steppedUp{stack: s, person: person["id"].(string)}
}

// TestStepUpInTheBrowser: a person whose sign-in is stale sends a role
// grant, and, in a browser of their own, an AI policy change, in a third
// a segregation-of-duties rule (stepUpRuleInTheBrowser) and in a fourth a
// person's block (stepUpBlockInTheBrowser). Each time
// the workspace sends them to sign in again; the sign-in service asks
// them to confirm the second factor; they come back to the form's own
// page, filled in as they typed it, saying the sign-in was confirmed, and
// nothing was sent; they submit it, and it is done. Each returned form is
// checked by axe.
func TestStepUpInTheBrowser(t *testing.T) {
	s := newSteppedUp(t)
	src := axe(t)

	desk, dc := stepUpTab(t, s, 1280)
	form := "/users/" + s.person + "/roles/new"
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+form),
		chromedp.WaitVisible(chromedp.CSS("#user-grant-form")),
		chromedp.Evaluate[chromedp.Void](`(() => { document.querySelector('#user-grant-what').selectedIndex = 1; })()`),
	); err != nil {
		t.Fatal(err)
	}
	role, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#user-grant-what').value`))
	if err != nil || role == "" {
		t.Fatalf("the role chosen: got %q, %v, want one", role, err)
	}
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#user-grant-save"))); err != nil {
		t.Fatal(err)
	}
	confirmSecondFactor(t, desk, form)
	if got, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#user-grant-what').value`)); err != nil || got != role {
		t.Errorf("the role kept: got %q, %v, want %q", got, err, role)
	}
	if n := s.grants(t); n != 0 {
		t.Errorf("role grants before the person submits again: got %d, want 0 (never sent by itself)", n)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#user-grant-save"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=role", "The role was granted.")
	if n := s.grants(t); n != 1 {
		t.Errorf("role grants once submitted: got %d, want 1", n)
	}

	phone, pc := stepUpTab(t, s, 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/ai-policy/edit"),
		chromedp.WaitVisible(chromedp.CSS("#agentadmin-form")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-documents').click()`),
		chromedp.SendKeys(chromedp.CSS("#agentadmin-cap"), "500.00"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#agentadmin-save")),
	); err != nil {
		t.Fatal(err)
	}
	confirmSecondFactor(t, phone, "/ai-policy/edit")
	kept, err := chromedp.Run(phone, chromedp.Evaluate[string](
		`document.querySelector('#agentadmin-cap').value + " " + document.querySelector('#agentadmin-documents').checked`))
	if err != nil || kept != "500.00 false" {
		t.Errorf("the policy kept (cap, documents): got %q, %v, want \"500.00 false\"", kept, err)
	}
	if n := s.policies(t); n != 0 {
		t.Errorf("AI policy changes before the person submits again: got %d, want 0 (never sent by itself)", n)
	}
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#agentadmin-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=changed", "The AI policy was changed.")
	if n := s.policies(t); n != 1 {
		t.Errorf("AI policy changes once submitted: got %d, want 1", n)
	}
	rc := stepUpRuleInTheBrowser(t, s, src)
	bc := stepUpBlockInTheBrowser(t, s, src)
	for _, e := range slices.Concat(dc.errors(), pc.errors(), rc.errors(), bc.errors()) {
		t.Errorf("browser: %s", e)
	}
}

// stepUpRuleInTheBrowser: a new segregation-of-duties rule, which asks for
// a step-up since the product owner's 2026-12-17, sent on a stale sign-in
// comes back filled in on its own form after the second factor is
// confirmed, not made until the person submits it again. Its console is
// returned for the caller to read.
func stepUpRuleInTheBrowser(t *testing.T, s steppedUp, src string) *console {
	t.Helper()
	ctx, rc := stepUpTab(t, s, 1280)
	typed := `document.querySelector('#sodrule-a').value + " " + document.querySelector('#sodrule-b').value + " " + document.querySelector('#sodrule-why').value`
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+"/sod-rules/new"),
		chromedp.WaitVisible(chromedp.CSS("#sodrule-form")),
		chromedp.SendKeys(chromedp.CSS("#sodrule-a"), "payables.invoice.post"),
		chromedp.SendKeys(chromedp.CSS("#sodrule-b"), "payments.run.release"),
		chromedp.SendKeys(chromedp.CSS("#sodrule-why"), "Who posts does not pay"),
		chromedp.Click(chromedp.CSS("#sodrule-save")),
	); err != nil {
		t.Fatal(err)
	}
	confirmSecondFactor(t, ctx, "/sod-rules/new")
	if got, err := chromedp.Run(ctx, chromedp.Evaluate[string](typed)); err != nil || got != "payables.invoice.post payments.run.release Who posts does not pay" {
		t.Errorf("the rule kept: got %q, %v, want what was typed", got, err)
	}
	if n := s.rules(t); n != 0 {
		t.Errorf("rules before the person submits again: got %d, want 0 (never sent by itself)", n)
	}
	audit(t, ctx, src, "en", "ltr", 1280)
	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#sodrule-save"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "done=created", "The rule was made.")
	if n := s.rules(t); n != 1 {
		t.Errorf("rules once submitted: got %d, want 1", n)
	}
	return rc
}

// stepUpBlockInTheBrowser: a person blocked from their page, which asks
// for a step-up (ADR-0031 As built: step-up), sent on a stale sign-in
// comes back on the person's page with the reason kept after the second
// factor is confirmed, not blocked until it is submitted again. Its
// console is returned for the caller to read.
func stepUpBlockInTheBrowser(t *testing.T, s steppedUp, src string) *console {
	t.Helper()
	ctx, bc := stepUpTab(t, s, 1280)
	page := "/users/" + s.person
	open := chromedp.Evaluate[chromedp.Void](`(() => {
		const d = document.querySelector('#user-block').closest('details');
		if (d) { d.open = true; }
		document.querySelector('#user-block-button').scrollIntoView({block: "center"});
	})()`)
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+page),
		chromedp.WaitReady(chromedp.CSS("#user-block")),
		open,
		chromedp.SendKeys(chromedp.CSS("#user-reason"), "Left the company"),
		chromedp.Click(chromedp.CSS("#user-block-button")),
	); err != nil {
		t.Fatal(err)
	}
	confirmSecondFactor(t, ctx, page)
	if got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#user-reason').value`)); err != nil || got != "Left the company" {
		t.Errorf("the reason kept: got %q, %v, want what was typed", got, err)
	}
	if got := s.status(t); got != "active" {
		t.Errorf("the person before they submit again: got %s, want active (never sent by itself)", got)
	}
	audit(t, ctx, src, "en", "ltr", 1280)
	if err := chromedp.Do(ctx, open, chromedp.Click(chromedp.CSS("#user-block-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "done=blocked", "The user was blocked.")
	if got := s.status(t); got != "blocked" {
		t.Errorf("the person once submitted: got %s, want blocked", got)
	}
	return bc
}

// stepUpTab is a tab at width of a browser of its own, signed in as the
// stack's person with a plain sign-in: stale for a step-up.
func stepUpTab(t *testing.T, s steppedUp, width int64) (context.Context, *console) {
	t.Helper()
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	return tab(t, browserCtx, "", width)
}

// confirmSecondFactor waits for the sign-in service's second-factor page
// the step-up leads to, confirms it, and waits until the browser is back
// on the form's page with the form kept.
func confirmSecondFactor(t *testing.T, ctx context.Context, form string) {
	t.Helper()
	waitForText(t, ctx, authntest.AuthorizePath+"?", "Confirm second factor")
	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#second-factor-confirm"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, form, "Sign-in confirmed. Check and submit again.")
	if err := chromedp.Do(ctx, loaded); err != nil {
		t.Fatal(err)
	}
}

// grants is how many roles the person was granted. The stack's
// principals sign in at its own provider, so the fixture's API, at its
// issuer, no longer knows them: the database is read.
func (s steppedUp) grants(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM identity.principal_role WHERE tenant_id = $1 AND principal_id = $2`, []any{s.ten.ID, s.person}, &n)
	return n
}

// rules is how many of the tenant's segregation-of-duties rules say why
// as stepUpRuleInTheBrowser's does.
func (s steppedUp) rules(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM identity.sod_rule WHERE tenant_id = $1 AND description = 'Who posts does not pay'`, []any{s.ten.ID}, &n)
	return n
}

// status is the person's status, read from the database as grants is.
func (s steppedUp) status(t *testing.T) string {
	t.Helper()
	var st string
	pgtest.Scan(t, `SELECT status FROM identity.principal WHERE tenant_id = $1 AND id = $2`, []any{s.ten.ID, s.person}, &st)
	return st
}

// policies is how often the tenant's AI policy was changed (its version
// past the first, none when it was never written).
func (s steppedUp) policies(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT coalesce(max(version), 1) - 1 FROM agents.ai_policy WHERE tenant_id = $1`, []any{s.ten.ID}, &n)
	return n
}
