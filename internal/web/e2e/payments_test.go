package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// runs is the stack of a configured tenant whose approver releases the
// payment runs of company 2000: one released with its bank file, one
// proposed, paying a supplier and leaving another out, and one being
// proposed; a person proposes them. With limit, company 2000 releases a
// run above it only after a second person's approval (ADR-0038, T72m),
// and no run is proposed yet.
type runs struct {
	stack
	f                          fixture.Env
	proposer                   pgtest.Actor
	released, proposed, queued uuid.UUID
	objects                    blobstore.Store // where the released run's bank file is kept
}

func newRuns(t *testing.T, limit string) runs {
	t.Helper()
	extend := func(*config.Config) {}
	if limit != "" {
		extend = func(c *config.Config) { c.Company("2000").ReleaseDualLimit = limit }
	}
	f := fixture.NewWith(t, nil, extend, append([]string{"tenancy.org.read", "payments.statement.read"}, fixture.PaymentPermissions...)...)
	objects := blobstore.Dir{Root: t.TempDir()}
	configure := func(cfg *app.Config) { cfg.Objects, cfg.Connector = objects, fixture.Accepting{} }
	// The workers take every tenant's work in the package database: none
	// of this test's is left for a later test's.
	t.Cleanup(func() {
		fixture.RunProposals(t)
		fixture.RunReleases(t, objects)
	})
	f.BankAccount(t, f.Supplier, "DE89370400440532013000", "Supplier GmbH")
	f.Payable(t, f.Supplier, "INV-1", "100.00", "19.00", "119.00")
	f.Payable(t, f.Vendor, "INV-2", "50.00", "9.50", "59.50")
	s := runs{f: f, proposer: f.Person(t, "proposer"), objects: objects}
	if limit != "" {
		// The proposer proposes in the browser: nothing is proposed before.
		s.stack = stackWith(t, f.Tenant, f.Approver, configure)
		return s
	}
	{
		s.released = proposeRun(t, f, s.proposer)
		run := f.As(f.Approver)
		_, tag := run.Must(200, "GET", "/v1/payment-runs/"+s.released.String(), "", "")
		run.Must(202, "POST", "/v1/payment-runs/"+s.released.String()+":release", "", tag)
		fixture.RunReleases(t, objects)
		f.Payable(t, f.Supplier, "INV-3", "200.00", "38.00", "238.00")
	}
	s.proposed = proposeRun(t, f, s.proposer)
	s.queued = uuid.MustParse(strings.TrimPrefix(propose(t, f, s.proposer)["resource"].(string), "/v1/payment-runs/"))
	s.stack = stackWith(t, f.Tenant, f.Approver, configure)
	return s
}

// propose asks, as a, for a run of company 2000 through house bank MAIN
// on 15 April, and returns its operation.
func propose(t *testing.T, f fixture.Env, a pgtest.Actor) map[string]any {
	t.Helper()
	op, _ := f.As(a).Must(202, "POST", "/v1/payment-runs:propose", fmt.Sprintf(`{"legal_entity_id": %q, "house_bank_id": %q,
		"run_date": "2026-04-15", "due_by": "2026-04-15"}`, f.DE, f.HouseBank(t)), "")
	return op
}

// proposeRun proposes a run as a and has the worker build it.
func proposeRun(t *testing.T, f fixture.Env, a pgtest.Actor) uuid.UUID {
	t.Helper()
	op := propose(t, f, a)
	fixture.RunProposals(t)
	return uuid.MustParse(strings.TrimPrefix(op["resource"].(string), "/v1/payment-runs/"))
}

func runPage(id uuid.UUID) string { return "/payments/" + id.String() }

// checkRunPages checks the runs' list, a released run and its bank
// files' page, a proposed run and one being proposed (its progress
// polled), and a run's progress page, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkRunPages(t *testing.T, s runs, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/payments", runPage(s.released), runPage(s.released) + "/files", runPage(s.proposed), runPage(s.queued),
				runPage(s.queued) + "/progress"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestPaymentsInTheBrowser: the payment run pages in English and French.
func TestPaymentsInTheBrowser(t *testing.T) {
	checkRunPages(t, newRuns(t, ""), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestPaymentsInPseudoLocalesInTheBrowser: the payment run pages in both
// pseudo-locales.
func TestPaymentsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRunPages(t, newRuns(t, ""), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// waitForText waits until the tab's address holds part and it shows text,
// and the page has loaded, as waitFor does.
func waitForText(t *testing.T, ctx context.Context, part, text string) {
	t.Helper()
	var last string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		got, err := seen(ctx)
		last = got
		return err == nil && strings.Contains(strings.SplitN(got, " ", 2)[0], part) && strings.Contains(got, text)
	}, "the browser did not reach %s with %q: %s", part, text, lastSeen{&last})
}

// seen is what the tab shows (shown), read in the execution context
// chromedp holds for the tab's page, the one its queries and polls (such
// as loaded) run in, rather than in the page's own, where an evaluation
// runs. After a navigation the two differ until chromedp has handled the
// browser's events for the new document, longer under -race and load: a
// wait that read the new page by evaluation could end first, and the poll
// after it failed with "Cannot find context with specified id"
// (TestStepUpInTheBrowser, main's full run 2026-12-16). Here the read
// fails instead and the wait tries again; once it succeeds, the context
// chromedp holds is the page the wait accepts. shown is never empty, so
// the poll answers on its first evaluation; the timeout bounds a call to
// a context that does not answer.
func seen(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return chromedp.Run(ctx, chromedp.Poll[string](shown, chromedp.WithPollingInterval(50*time.Millisecond),
		chromedp.WithPollingTimeout(time.Second)))
}

// TestPaymentJobsInTheBrowser: the proposer's and the releaser's jobs as
// they do them, each state checked by axe. At a phone's width the
// proposer proposes a run and watches its progress, which htmx asks for
// again until the proposal is built and the page shows the run, with no
// decision for its proposer. At a desktop's the releaser releases it,
// above its company's limit: the release is refused, said by its code,
// and the second approval asked for, which then waits in the inbox.
func TestPaymentJobsInTheBrowser(t *testing.T) {
	s := newRuns(t, "100.00")
	src := axe(t)
	browserCtx := browse(t)
	s.signInAs(s.proposer)
	signIn(t, browserCtx, s.stack)
	ctx, c := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+"/payments"),
		chromedp.WaitVisible(chromedp.CSS("#propose-company")),
		chromedp.SetValue(chromedp.CSS("#propose-company"), s.f.DE.String()),
		chromedp.SetValue(chromedp.CSS("#propose-bank"), s.f.HouseBank(t).String()),
		chromedp.SetValue(chromedp.CSS("#propose-rundate"), "2026-04-16"),
		chromedp.SetValue(chromedp.CSS("#propose-dueby"), "2026-04-16"),
		chromedp.Click(chromedp.CSS(`form[action="/payments/propose"] button`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "?done=proposing", "Waiting to start")
	audit(t, ctx, src, "en", "ltr", 390)
	fixture.RunProposals(t)
	waitForText(t, ctx, "/payments/", "You proposed this run, so another person releases or rejects it.")
	audit(t, ctx, src, "en", "ltr", 390)
	run, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	releaser := browse(t)
	s.signInAs(s.f.Approver)
	signIn(t, releaser, s.stack)
	desk, dc := tab(t, releaser, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+run),
		chromedp.Click(chromedp.CSS("details:has(#run-release-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#run-release-button")),
		chromedp.Click(chromedp.CSS("#run-release-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, run+"/release", "Ask for the second approval below.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#run-submit-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=submitted", "Waiting for approval")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "payments-approval-1280")
	for _, e := range append(c.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 409") { // the refused release is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}

// TestPaymentScreenshots saves the runs' list, a released run and a run
// being proposed at both widths for the product owner, when
// ERP_E2E_SCREENSHOTS names a directory.
func TestPaymentScreenshots(t *testing.T) {
	browserCtx := browse(t)
	s := newRuns(t, "")
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{1280, 390} {
		for name, path := range map[string]string{"runs": "/payments", "released": runPage(s.released), "proposing": runPage(s.queued)} {
			shoot(t, browserCtx, s.stack, path, fmt.Sprintf("payments-%s-%d", name, width), width)
		}
	}
}

// TestRunSectionsInTheBrowser: a released run's page loads its bank
// files' section, checked by axe once it is there. While a run's
// proposal waits, its progress' status is polled every two seconds and
// answered 204, so the status region is never changed and a screen
// reader does not read the same status out again; once the session has
// ended, the next poll's answer sends the browser to sign in
// (HX-Redirect), back to the run's page, never the sign-in put in the
// status' place (T73f2).
func TestRunSectionsInTheBrowser(t *testing.T) {
	s := newRuns(t, "")
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	ctx, c := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+runPage(s.released)),
		chromedp.WaitVisible(chromedp.CSS(`form[action$="/transmit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, runPage(s.released), "Written, not sent")
	audit(t, ctx, src, "en", "ltr", 390)
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+runPage(s.queued)),
		chromedp.WaitVisible(chromedp.CSS(`[role="status"] [hx-get]`)),
		chromedp.Evaluate[chromedp.Void](watchStatus),
	); err != nil {
		t.Fatal(err)
	}
	var polls []int
	pgtest.Eventually(t, 20*time.Second, func() bool {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[[]int](`window.erpPolls`))
		polls = got
		return err == nil && len(got) >= 2
	}, "the status was not polled twice: %v", pollsSeen{&polls})
	changed, err := chromedp.Run(ctx, chromedp.Evaluate[int](`window.erpChanges`))
	if err != nil {
		t.Fatal(err)
	}
	if changed != 0 {
		t.Errorf("the status region while nothing changed: changed %d times, want none (polls answered %v)", changed, polls)
	}
	for i, st := range polls {
		if st != 204 {
			t.Errorf("poll %d: answered %d, want 204", i, st)
		}
	}
	if _, err := chromedp.Call(ctx, network.DeleteCookies, network.DeleteCookiesParams{Name: "__Host-Http-erp-session", URL: s.url + "/"}); err != nil {
		t.Fatal(err)
	}
	pgtest.Eventually(t, 20*time.Second, func() bool {
		left, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.erpPolls === undefined && document.readyState === "complete"`))
		return err == nil && left
	}, "the browser stayed on the page whose session ended")
	waitForText(t, ctx, runPage(s.queued), "Progress")
	if n, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll("main").length + document.querySelectorAll('[role="status"] h1').length`)); err != nil || n != 1 {
		t.Errorf("after sign-in again: %d main elements and headings in the status, want the run's page alone (%v)", n, err)
	}
	for _, e := range c.errors() {
		t.Errorf("browser: %s", e)
	}
}

// pollsSeen prints the polls' answers as they were last read, when a
// wait for them ends.
type pollsSeen struct{ polls *[]int }

func (p pollsSeen) String() string { return fmt.Sprint(*p.polls) }

// watchStatus counts the changes to the progress' status region's
// content, which a screen reader reads out (htmx's own classes on the
// poller while it asks are no content), and the statuses of the answers
// to its polls.
const watchStatus = `(() => {
	window.erpChanges = 0;
	window.erpPolls = [];
	new MutationObserver(records => { window.erpChanges += records.length }).observe(document.querySelector('[role="status"]'),
		{subtree: true, childList: true, characterData: true});
	document.body.addEventListener("htmx:afterRequest", e => {
		if (e.detail.requestConfig.path.includes("part=status")) window.erpPolls.push(e.detail.xhr.status);
	});
})()`
