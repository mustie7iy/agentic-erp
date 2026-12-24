package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// cockpit is the stack of a configured tenant (fixture.CloseCockpit)
// whose closer closes
// company 2000's March 2026 in the close cockpit: its close started, its
// manual task done and its parked-entries check run, which fails on the
// accrual the close agent proposed, citing a posted supplier invoice.
type cockpit struct {
	stack
	f       fixture.Env
	march   uuid.UUID // the close of March
	accrual uuid.UUID // the agent's proposal
}

func newCockpit(t *testing.T) cockpit {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.CloseCockpit, "tenancy.org.read", "closing.close.read", "closing.close.manage", "closing.close.sign_off", "closing.accrual.decide",
		"closing.accrual.propose", "ledger.entry.read", "ledger.entry.park", "ledger.entry.post", "ledger.period.read", "ledger.period.manage",
		"ledger.period.lock", "ledger.account.read", "agents.session.record", "closing.variance.propose", "closing.variance.comment",
		"payables.invoice.read", "payables.invoice.capture", "payables.invoice.post",
		"partner.supplier.read")
	s := cockpit{f: f}
	var tag string
	s.march, tag = f.PeriodClose(t, f.DE, 2026, 3)
	s.accrual = f.AccrualProposal(t, s.march).ID
	tasks := "/v1/period-closes/" + s.march.String() + "/tasks/"
	_, tag = f.Must(200, "POST", tasks+"AP_CUTOFF:complete", `{"note": "All of March's invoices are in."}`, tag)
	f.Must(200, "POST", tasks+"NO_PARKED:check", "", tag)
	s.stack = stackWith(t, f.Tenant, f.Person(t, "closer"), nil)
	return s
}

func (s cockpit) closePage() string   { return "/closing/" + s.march.String() }
func (s cockpit) accrualPage() string { return "/accruals/" + s.accrual.String() }

// checkCockpitPages checks the closes, the worklist, March's close with
// its failed check, its variances and their comments, the accrual
// proposals, the proposal and the calendar, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkCockpitPages(t *testing.T, s cockpit, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/closing?legal_entity_id=" + s.f.DE.String(), "/closing/tasks?assignee=all", s.closePage(), s.closePage() + "?task=AP_CUTOFF",
		s.closePage() + "/variances", s.closePage() + "/comments", "/accruals?close_id=" + s.march.String(), s.accrualPage(),
		"/closing/calendar?legal_entity_id=" + s.f.DE.String() + "&fiscal_year=2026"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestClosingInTheBrowser: the close cockpit's pages in English and
// French.
func TestClosingInTheBrowser(t *testing.T) {
	checkCockpitPages(t, newCockpit(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestClosingInPseudoLocalesInTheBrowser: the close cockpit's pages in
// both pseudo-locales.
func TestClosingInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCockpitPages(t, newCockpit(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestClosingJobsInTheBrowser: the closer's jobs as they do them, each
// state checked by axe. At a desktop's width they start February's close
// from the list, mark its manual task done with a note and run its
// check, which passes. At a phone's, they reject March's accrual
// proposal with a reason, run March's check again, which now passes, and,
// its periods closed, sign the close off, which locks them.
func TestClosingJobsInTheBrowser(t *testing.T) {
	s := newCockpit(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/closing?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#close-start-button")),
		chromedp.SetValue(chromedp.CSS("#start-year"), "2026"),
		chromedp.SendKeys(chromedp.CSS("#start-period"), "2"),
		chromedp.Click(chromedp.CSS("#close-start-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "The close is started. Its tasks are below.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SendKeys(chromedp.CSS("#task-complete-text"), "All of February's invoices are in."),
		chromedp.Click(chromedp.CSS("#task-complete-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=completed", "The task is done.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS(`a[href$="task=NO_PARKED#task"]`)), chromedp.WaitVisible(chromedp.CSS("#task-check-button")),
		chromedp.Click(chromedp.CSS("#task-check-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=passed", "The check passed: its task is done.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+s.accrualPage()),
		chromedp.WaitVisible(chromedp.CSS("#accrual-reject-text")),
		chromedp.SendKeys(chromedp.CSS("#accrual-reject-text"), "The invoice arrived on 2 April."),
		chromedp.Click(chromedp.CSS("#accrual-reject-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=rejected", "The proposal is rejected: its parked entry is cancelled.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+s.closePage()),
		chromedp.WaitVisible(chromedp.CSS("#task-check-button")),
		chromedp.Click(chromedp.CSS("#task-check-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=passed", "The check passed: its task is done.")
	audit(t, phone, src, "en", "ltr", 390)
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND legal_entity_id = $2 AND fiscal_year = 2026
		AND period = 3`, s.f.Tenant.ID, s.f.DE)
	if err := chromedp.Do(phone,
		chromedp.SendKeys(chromedp.CSS("#close-sign-off-text"), "March closed"),
		chromedp.Click(chromedp.CSS("#close-sign-off-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=signed", "The close is signed off.")
	audit(t, phone, src, "en", "ltr", 390)
	var locked int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.period_status WHERE tenant_id = $1 AND legal_entity_id = $2 AND fiscal_year = 2026 AND period = 3 AND status = 'locked'`,
		[]any{s.f.Tenant.ID, s.f.DE}, &locked)
	if locked != 2 {
		t.Errorf("March's periods locked after the sign-off: got %d, want 2", locked)
	}
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
