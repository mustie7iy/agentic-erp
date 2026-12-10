package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// yearEnd is the stack of a configured tenant whose close template has
// year tasks and whose accountant works on company 2000's year close.
// With started, the year close of 2026 exists (made through the API, no
// fixture holds one), its first task done with a note and its check run.
// No carry-forward run exists: the fixture has one fiscal year, and a run
// needs the next one set up, so the run's own page is not drawn here.
type yearEnd struct {
	stack
	f          fixture.Env
	accountant pgtest.Actor
	close      uuid.UUID // with started
}

func newYearEnd(t *testing.T, started bool) yearEnd {
	t.Helper()
	perms := append([]string{"tenancy.org.read", "closing.close.read", "closing.close.manage", "closing.close.sign_off", "ledger.carry_forward.run"},
		fixture.ClosePermissions...)
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		doc.Close.YearTasks = []config.CloseTask{
			{Code: "AUDIT", Name: "Auditors' adjustments entered", Kind: config.CloseManual, DueDay: 20},
			{Code: "EQUITY", Name: "Retained earnings reviewed", Kind: config.CloseManual, DueDay: 25, DependsOn: []string{"AUDIT"}},
			{Code: "PARKED", Name: "No entry of the year left parked", Kind: config.CloseCheck, Check: "no_parked_entries", DueDay: 20},
		}
	}, perms...)
	s := yearEnd{f: f, accountant: f.Person(t, "accountant")}
	if started {
		made, tag := f.Must(201, "POST", "/v1/year-closes", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026}`, f.DE), "")
		s.close = uuid.MustParse(made["id"].(string))
		tasks := "/v1/year-closes/" + s.close.String() + "/tasks/"
		f.Must(200, "POST", tasks+"AUDIT:complete", `{"note": "Entered in period 13"}`, tag)
		_, tag = f.Must(200, "GET", "/v1/year-closes/"+s.close.String(), "", "")
		f.Must(200, "POST", tasks+"PARKED:check", "", tag)
	}
	s.stack = stackWith(t, f.Tenant, s.accountant, nil)
	return s
}

// checkYearEndPages checks the year closes' list, a year close with a
// task done, one waiting and a check run, and the carry-forward runs'
// list, in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkYearEndPages(t *testing.T, s yearEnd, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/year-end", "/year-end/" + s.close.String(), "/carry-forwards?legal_entity_id=" + s.f.DE.String()}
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

// TestYearEndInTheBrowser: the year-end pages in English and French.
func TestYearEndInTheBrowser(t *testing.T) {
	checkYearEndPages(t, newYearEnd(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestYearEndInPseudoLocalesInTheBrowser: the year-end pages in both
// pseudo-locales.
func TestYearEndInPseudoLocalesInTheBrowser(t *testing.T) {
	checkYearEndPages(t, newYearEnd(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestYearEndJobsInTheBrowser: the accountant's job at the year's end as
// they do it, each state checked by axe. At a phone's width they start
// company 2000's year close of 2026 from the list, open the first task
// and mark it done with a note, run the check, and reopen the task with
// a reason; the sign-off is refused on the page while a task is open. At
// a desktop's width they go on to the carry-forwards from the close and
// run 2026, which the API refuses on the list (no next year is set up).
func TestYearEndJobsInTheBrowser(t *testing.T) {
	s := newYearEnd(t, false)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "", 390)
	fold := func(code, verb string) chromedp.CSS {
		return chromedp.CSS(fmt.Sprintf("details:has(#task-%s-%s-button) > summary", code, verb))
	}
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/year-end"),
		chromedp.WaitVisible(chromedp.CSS("#year-end-start-button")),
		chromedp.SetValue(chromedp.CSS("#year-end-start-company"), s.f.DE.String()),
		chromedp.SetValue(chromedp.CSS("#year-end-start-year"), "2026"),
		chromedp.Click(chromedp.CSS("#year-end-start-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "The year close is open.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Click(fold("AUDIT", "complete")),
		chromedp.WaitVisible(chromedp.CSS("#task-AUDIT-complete-text")),
		chromedp.SendKeys(chromedp.CSS("#task-AUDIT-complete-text"), "Entered in period 13"),
		chromedp.Click(chromedp.CSS("#task-AUDIT-complete-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=completed", "The task is done.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Click(fold("PARKED", "check")),
		chromedp.WaitVisible(chromedp.CSS("#task-PARKED-check-button")),
		chromedp.Click(chromedp.CSS("#task-PARKED-check-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=checked", "The check ran. Its result is on the task.")
	if err := chromedp.Do(phone,
		chromedp.Click(fold("AUDIT", "reopen")),
		chromedp.WaitVisible(chromedp.CSS("#task-AUDIT-reopen-text")),
		chromedp.SendKeys(chromedp.CSS("#task-AUDIT-reopen-text"), "An adjustment is missing"),
		chromedp.Click(chromedp.CSS("#task-AUDIT-reopen-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=reopened", "The task is open again.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Click(chromedp.CSS("#year-end-sign-off-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/sign-off", "A manual task is still open.")
	audit(t, phone, src, "en", "ltr", 390)

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/year-end"),
		chromedp.WaitVisible(chromedp.CSS(`a.erp-btn[href^="/carry-forwards"]`)),
		chromedp.Click(chromedp.CSS(`a.erp-btn[href^="/carry-forwards"]`)),
		chromedp.WaitVisible(chromedp.CSS("#carry-run-button")),
		chromedp.SetValue(chromedp.CSS("#carry-run-company"), s.f.DE.String()),
		chromedp.SetValue(chromedp.CSS("#carry-run-year"), "2026"),
		chromedp.Click(chromedp.CSS("#carry-run-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/carry-forwards/run", "The year was not carried forward")
	audit(t, desk, src, "en", "ltr", 1280)
	var status string
	pgtest.Scan(t, `SELECT status FROM closing.year_close WHERE tenant_id = $1 AND legal_entity_id = $2 AND fiscal_year = 2026`,
		[]any{s.f.Tenant.ID, s.f.DE}, &status)
	if status != "open" {
		t.Errorf("the year close after the refused sign-off: got %s, want open", status)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 409") { // the refused sign-off and run are the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
