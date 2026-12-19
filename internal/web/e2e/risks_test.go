package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// risks is the stack of a configured tenant whose approver may write
// risks, read the control library and read access, with control PAY-01
// in the library and risk "Duplicate payments" recorded with it, open.
type risks struct {
	stack
	control, risk string
}

func newRisks(t *testing.T) risks {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "grc.risk.read", "grc.risk.write", "grc.control.read", "grc.control.write", "identity.access.read")
	c, _ := f.Must(201, "POST", "/v1/controls", fmt.Sprintf(`{"code": "PAY-01", "objective": "A payment run is released by another person.",
		"process": "Payments", "owner_id": %q, "frequency": "continuous", "nature": "automated"}`, f.Tenant.Human.ID), "")
	r, _ := f.Must(201, "POST", "/v1/risks", fmt.Sprintf(`{"title": "Duplicate payments", "category": "Payments", "owner_id": %q,
		"likelihood": 3, "impact": 4, "control_ids": [%q]}`, f.Tenant.Human.ID, c["id"]), "")
	return risks{stack: stackFor(t, f.Tenant, f.Approver), control: fmt.Sprint(c["id"]), risk: fmt.Sprint(r["id"])}
}

// checkRiskPages checks the register, a risk's page, the new risk's and
// the change forms, in the languages at a desktop's and a phone's width,
// with every check of TestPagesInTheBrowser and axe at zero.
func checkRiskPages(t *testing.T, k risks, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, k.stack)
	risk := "/risks/" + k.risk
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/risks", risk, "/risks/new", risk + "/edit"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, k.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestRiskPagesInTheBrowser: the risk register's pages in English and
// French.
func TestRiskPagesInTheBrowser(t *testing.T) {
	checkRiskPages(t, newRisks(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestRiskPagesInPseudoLocalesInTheBrowser: the risk register's pages in
// both pseudo-locales.
func TestRiskPagesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRiskPages(t, newRisks(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRiskJobsInTheBrowser: the compliance officer's jobs as they do
// them, each state checked by axe. At a desktop's width they rate the
// risk after its controls in its fold and land on its page, which says
// so. At a phone's width, in French, they close it without a reason, are
// told one is needed, then close it with one and land on its page, which
// says it is closed.
func TestRiskJobsInTheBrowser(t *testing.T) {
	k := newRisks(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, k.stack)
	risk := k.url + "/risks/" + k.risk
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(risk),
		chromedp.WaitVisible(chromedp.CSS("details:has(#risk-rate-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#risk-rate-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#risk-rate-kind")),
		chromedp.SetValue(chromedp.CSS("#risk-rate-kind"), "residual"),
		chromedp.SetValue(chromedp.CSS("#risk-rate-likelihood"), "1"),
		chromedp.SetValue(chromedp.CSS("#risk-rate-impact"), "4"),
		chromedp.Click(chromedp.CSS("#risk-rate-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=rate", "The rating is recorded.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(risk),
		chromedp.WaitVisible(chromedp.CSS("details:has(#risk-close-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#risk-close-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#risk-close-button")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#risk-close-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#risk-close-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/risks/"+k.risk+"/close", "Saisissez la raison.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.WaitVisible(chromedp.CSS("#risk-close-text")),
		chromedp.SendKeys(chromedp.CSS("#risk-close-text"), "Les fournisseurs sont vérifiés à la création."),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#risk-close-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#risk-close-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=close", "Le risque est fermé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The closing refused for want of its reason is answered 422, the
		// browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, "/risks/"+k.risk+"/close") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}

// TestRoundTripsOfRisks: a new risk recorded with control PAY-01 (refused
// first without its category), its title changed (an edit at the
// version read, refused first without one), rated after its controls
// (refused first without its impact) and closed (refused first without
// its reason).
func TestRoundTripsOfRisks(t *testing.T) {
	endToEnd(t)
	k := newRisks(t)
	v := visiting(t, k.stack)
	byTitle := func(t *testing.T, title string) map[string]any {
		t.Helper()
		for _, r := range apiItems(t, k.stack, k.ten.Human, "/v1/risks?page_size=100") {
			if r["title"] == title {
				return r
			}
		}
		return nil
	}
	recorded := func(t *testing.T) string {
		t.Helper()
		r := byTitle(t, "Late supplier payments")
		if r == nil {
			return "none"
		}
		return fmt.Sprintf("%v %v %v", r["category"], r["score"], r["status"])
	}
	roundTrip(t, v, trip{route: "POST /risks/new", page: "/risks/new", form: "risk-new",
		wrong: map[string]string{"title": "Late supplier payments", "category": "", "likelihood": "2", "impact": "5", "control_" + k.control: "true"},
		field: "category", right: map[string]string{"category": "Payments"},
		read: recorded, want: "Payments 10 open", done: "The risk is recorded, open.",
		shown: []string{"Late supplier payments", "10 (2 × 5)", "PAY-01"}, list: "/risks", listed: []string{"Late supplier payments", "10 (2 × 5)"}})

	risk := "/risks/" + fmt.Sprint(byTitle(t, "Late supplier payments")["id"])
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, k.stack, k.ten.Human, "/v1"+risk, "title", "residual_score", "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /risks/{id}/edit", page: risk + "/edit", form: "risk-form",
		wrong: map[string]string{"title": ""}, field: "title", right: map[string]string{"title": "Late payments to suppliers"},
		read: held, want: "title=Late payments to suppliers residual_score=<nil> status=open version=2", done: "The risk is changed.",
		shown: []string{"Late payments to suppliers"}, list: "/risks", listed: []string{"Late payments to suppliers"}})
	roundTrip(t, v, trip{route: "POST /risks/{id}/rate", page: risk, form: "risk-rate",
		wrong: map[string]string{"kind": "residual", "likelihood": "1", "impact": ""}, field: "impact", right: map[string]string{"impact": "3"},
		read: held, want: "title=Late payments to suppliers residual_score=3 status=open version=3", done: "The rating is recorded.",
		shown: []string{"3 (1 × 3)"}, list: "/risks?order_by=residual_score", listed: []string{"Late payments to suppliers", "3 (1 × 3)"}})
	roundTrip(t, v, trip{route: "POST /risks/{id}/close", page: risk, form: "risk-close",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Paid through the payment runs alone since November."},
		read: held, want: "title=Late payments to suppliers residual_score=3 status=closed version=4", done: "The risk is closed.",
		shown: []string{"Paid through the payment runs alone"}, list: "/risks?status=closed", listed: []string{"Late payments to suppliers"}})
}
