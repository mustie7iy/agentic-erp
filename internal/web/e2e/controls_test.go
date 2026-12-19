package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// grcControlData is the stack of a configured tenant whose approver keeps
// the control library (batch 135), all of it made through the API: a
// control the approver owns, signed off for its current period and
// linked to a permission, and a second one to retire.
type grcControlData struct {
	stack
	control, signOff, link, period, other string
}

func newGrcControls(t *testing.T) grcControlData {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "grc.control.read", "grc.control.write", "grc.control.test", "grc.control.sign_off",
		"identity.access.read", "config.version.read")
	admin := f.Client
	admin.As = f.Approver
	body := `{"code": %q, "objective": "Payment runs are released by another person", "process": "Payments", "owner_id": %q,
		"frequency": "monthly", "nature": "manual", "framework_references": ["ICFR 4.2"]}`
	c, _ := admin.Must(201, "POST", "/v1/controls", fmt.Sprintf(body, "Z-PAY-01", f.Approver.ID), "")
	o, _ := admin.Must(201, "POST", "/v1/controls", fmt.Sprintf(body, "Z-PAY-09", f.Approver.ID), "")
	d := grcControlData{control: c["id"].(string), period: c["current_period"].(string), other: o["id"].(string)}
	so, _ := admin.Must(201, "POST", "/v1/controls/"+d.control+"/sign-offs",
		fmt.Sprintf(`{"period": %q, "conclusion": "effective", "comment": "Every run seen"}`, d.period), "")
	l, _ := admin.Must(201, "POST", "/v1/controls/"+d.control+"/links", `{"kind": "permission", "permission_code": "payments.run.release"}`, "")
	d.signOff, d.link = so["id"].(string), l["id"].(string)
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// checkGrcControls checks the library's list, a control's page and its
// forms, and the matrix, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkGrcControls(t *testing.T, s grcControlData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	c := "/controls/" + s.control
	paths := []string{"/controls", "/controls?status=all", "/controls/new", c, c + "/edit", c + "/tests/new", c + "/sign-offs/new",
		c + "/links/new", "/control-matrix", "/control-matrix?link_state=holding&process=Payments"}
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

// TestGrcControlsInTheBrowser: the control library's pages in English
// and French.
func TestGrcControlsInTheBrowser(t *testing.T) {
	checkGrcControls(t, newGrcControls(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestGrcControlsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestGrcControlsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkGrcControls(t, newGrcControls(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestGrcControlJobsInTheBrowser: the control owner's job as they do it,
// each state checked by axe. At a desktop's width they open their control
// from the library and record a test of it, and are told on its page that
// it was recorded; at a phone's width, in French, they record a new
// control and are told on its page that it was recorded.
func TestGrcControlJobsInTheBrowser(t *testing.T) {
	s := newGrcControls(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	control := `main table a[href="/controls/` + s.control + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/controls"), chromedp.WaitReady(chromedp.CSS(control)), chromedp.Click(chromedp.CSS(control)),
		chromedp.WaitVisible(chromedp.CSS("#grccontrol-test")), chromedp.Click(chromedp.CSS("#grccontrol-test")),
		chromedp.WaitVisible(chromedp.CSS("#grccontrol-note")),
		chromedp.SetValue(chromedp.CSS("#grccontrol-result"), "passed"),
		chromedp.SendKeys(chromedp.CSS("#grccontrol-note"), "Every release of the month had a second approver"),
		chromedp.Click(chromedp.CSS("#grccontrol-test-form-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=tested", "The test was recorded.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "grc-control-tested-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/controls/new"),
		chromedp.WaitVisible(chromedp.CSS("#grccontrol-code")),
		chromedp.SendKeys(chromedp.CSS("#grccontrol-code"), "Z-CLOSE-01"),
		chromedp.SendKeys(chromedp.CSS("#grccontrol-objective"), "Les écritures de clôture sont revues"),
		chromedp.SendKeys(chromedp.CSS("#grccontrol-process"), "Clôture"),
		chromedp.SetValue(chromedp.CSS("#grccontrol-frequency"), "monthly"),
		chromedp.SetValue(chromedp.CSS("#grccontrol-nature"), "manual"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#grccontrol-form-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#grccontrol-form-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Le contrôle a été enregistré.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "grc-control-created-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}

// TestRoundTripsOfControls: a new control (refused first for a code of a
// shape the contract refuses), its process changed (refused first without
// an objective), a test of it (refused first without a note), its owner's
// sign-off for a period (refused first without a comment) and the
// withdrawal of one that stands (refused first without a reason), a link
// to a permission (refused first without the permission's code) and one
// removed, and a control retired. The removal and the retirement are
// buttons with nothing typed.
func TestRoundTripsOfControls(t *testing.T) {
	endToEnd(t)
	s := newGrcControls(t)
	v := visiting(t, s.stack)
	codes := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/controls?page_size=100") {
			if c["code"] == "Z-REC-01" {
				out = append(out, fmt.Sprintf("%v %v", c["objective"], c["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /controls/new", page: "/controls/new", form: "grccontrol-form",
		wrong: map[string]string{"code": "Z REC 01", "objective": "Bank accounts are reconciled", "process": "Treasury", "frequency": "monthly",
			"nature": "manual"}, field: "code",
		right: map[string]string{"code": "Z-REC-01"},
		read:  codes, want: "Bank accounts are reconciled active", done: "The control was recorded.",
		shown: []string{"Z-REC-01", "Bank accounts are reconciled", "Treasury"}, list: "/controls", listed: []string{"Z-REC-01"}})

	c := "/controls/" + s.other
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1"+c, "objective", "process")
	}
	roundTrip(t, v, trip{route: "POST /controls/{id}/edit", page: c + "/edit", form: "grccontrol-form",
		wrong: map[string]string{"objective": "", "process": "Treasury"}, field: "objective",
		right: map[string]string{"objective": "Runs are released by another person"},
		read:  texts, want: "objective=Runs are released by another person process=Treasury", done: "The control was changed.",
		shown: []string{"Runs are released by another person", "Treasury"}, list: "/controls", listed: []string{"Z-PAY-09"}})

	tests := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, s.stack, s.ten.Human, "/v1"+c+"/tests") {
			out = append(out, fmt.Sprintf("%v %v", it["result"], it["note"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /controls/{id}/tests/new", page: c + "/tests/new", form: "grccontrol-test-form",
		wrong: map[string]string{"result": "failed", "note": ""}, field: "note",
		right: map[string]string{"note": "One run released by its preparer"},
		read:  tests, want: "failed One run released by its preparer", done: "The test was recorded.",
		shown: []string{"One run released by its preparer", "Failed"}, list: "/controls", listed: []string{"Z-PAY-09", "Failed"}})

	signOffs := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, it := range apiItems(t, s.stack, s.ten.Human, "/v1/controls/"+id+"/sign-offs") {
				out = append(out, fmt.Sprintf("%v %v %v", it["period"], it["conclusion"], it["status"]))
			}
			return strings.Join(out, ",")
		}
	}
	roundTrip(t, v, trip{route: "POST /controls/{id}/sign-offs/new", page: c + "/sign-offs/new", form: "grccontrol-sign-off-form",
		wrong: map[string]string{"conclusion": "not_effective", "comment": ""}, field: "comment",
		right: map[string]string{"comment": "A run was released by its preparer"},
		read:  signOffs(s.other), want: s.period + " not_effective signed", done: "The control was signed off.",
		shown: []string{"A run was released by its preparer", "Not effective"}, list: "/controls", listed: []string{"Z-PAY-09", "Signed off"}})

	own := "/controls/" + s.control
	roundTrip(t, v, trip{route: "POST /controls/{id}/sign-offs/{signoff}/withdraw", page: own, form: "grccontrol-withdraw",
		wrong: map[string]string{"reason": ""}, field: "reason",
		right: map[string]string{"reason": "A release was found later"},
		read:  signOffs(s.control), want: s.period + " effective withdrawn", done: "The sign-off was withdrawn.",
		shown: []string{"A release was found later"}, list: "/controls", listed: []string{"Z-PAY-01"}})

	links := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, row := range apiItems(t, s.stack, s.ten.Human, "/v1/control-matrix?page_size=100") {
				ctl, _ := row["control"].(map[string]any) // a row always has its control
				ls, _ := row["links"].([]any)             // a row without links has none
				if ctl["id"] != id {
					continue
				}
				for _, l := range ls {
					if m, ok := l.(map[string]any); ok {
						out = append(out, fmt.Sprintf("%v %v", m["permission_code"], m["holds"]))
					}
				}
			}
			return strings.Join(out, ",")
		}
	}
	roundTrip(t, v, trip{route: "POST /controls/{id}/links/new", page: c + "/links/new", form: "grccontrol-link-form",
		wrong: map[string]string{"kind": "permission", "permission_code": ""}, field: "permission_code",
		right: map[string]string{"permission_code": "payments.run.release"},
		read:  links(s.other), want: "payments.run.release true", done: "The link was made.",
		shown: []string{"Z-PAY-09", "payments.run.release"}, list: "/control-matrix"})

	unlink := own + "/links/" + s.link + "/remove"
	roundTrip(t, v, trip{route: "POST /controls/{id}/links/{link}/remove", page: "/control-matrix", form: unlink,
		read: links(s.control), want: "", done: "The link was removed.",
		shown: []string{"Z-PAY-01"}, list: "/control-matrix"})

	status := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1"+own, "status")
	}
	roundTrip(t, v, trip{route: "POST /controls/{id}/retire", page: own, form: "grccontrol-retire",
		read: status, want: "status=retired", done: "The control was retired.",
		shown: []string{"Z-PAY-01", "Retired"}, list: "/controls?status=retired", listed: []string{"Z-PAY-01"}})
}
