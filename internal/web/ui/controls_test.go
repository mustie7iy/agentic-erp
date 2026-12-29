package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// grcControlComponents are the lane controls's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func grcControlComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"GrcControls":                   GrcControls(signedIn(), grcControlListOf(true)),
		"grc controls plain":            grcControlsPage(grcControlListOf(false)),
		"grc controls invalid":          grcControlsPage(GrcControlList{Invalid: true}),
		"grc controls refused":          grcControlsPage(GrcControlList{Refusal: &r}),
		"GrcControl":                    GrcControl(signedIn(), grcControlPageOf(true)),
		"grc control plain":             grcControlDocument(grcControlPageOf(false)),
		"grc control refused lists":     grcControlDocument(GrcControlPage{TestsError: &r, SignOffsError: &r}),
		"GrcControlFormPage":            GrcControlFormPage(signedIn(), grcControlFormOf(false)),
		"grc control form edit":         grcControlFormPage(grcControlFormOf(true)),
		"grc control form barred":       grcControlFormPage(GrcControlForm{Barred: true, Edit: true}),
		"GrcControlTestPage":            GrcControlTestPage(signedIn(), grcControlTestOf()),
		"grc control test barred":       grcControlTestPage(GrcControlTestForm{Barred: true}),
		"GrcControlSignOffPage":         GrcControlSignOffPage(signedIn(), grcControlSignOffOf(true)),
		"grc control sign-off plain":    grcControlSignOffPage(grcControlSignOffOf(false)),
		"grc control sign-off barred":   grcControlSignOffPage(GrcControlSignOffForm{Barred: true}),
		"GrcControlLinkPage":            GrcControlLinkPage(signedIn(), grcControlLinkOf(true)),
		"grc control link picked":       grcControlLinkPage(laControlLinkPicked()),
		"grc control link typed rule":   grcControlLinkPage(grcControlLinkOf(false)),
		"grc control link barred":       grcControlLinkPage(GrcControlLinkForm{Barred: true}),
		"GrcControlMatrixPage":          GrcControlMatrixPage(signedIn(), grcControlMatrixOf()),
		"grc control matrix invalid":    grcControlMatrixPage(GrcControlMatrix{Invalid: true}),
		"grc control matrix refused":    grcControlMatrixPage(GrcControlMatrix{Refusal: &r}),
		"grc control matrix unlink off": grcControlMatrixPage(GrcControlMatrix{Refused: &r}),
	}
}

// grcControlListOf is the list: a tested, signed-off control and one in
// a status the workspace does not know, never tested, with a next page
// and the ways to a new one and the matrix; or one control alone.
func grcControlListOf(full bool) GrcControlList {
	row := GrcControlRow{Path: "/controls/1", Code: "PAY-01", Objective: "Release by another", Process: "Payments", Owner: Name{Text: "Carla"},
		Frequency: Label{Key: i18n.GrcControlFreqContinuous}, Period: "2026-11", SignedOff: true, Status: Label{Key: i18n.GrcControlActive},
		State: "active", Last: &GrcControlTestRow{On: day, Result: Label{Key: i18n.GrcControlPassed}, State: "passed"}}
	if !full {
		return GrcControlList{Rows: []GrcControlRow{row}}
	}
	odd := GrcControlRow{Path: "/controls/2", Code: "OLD", Frequency: Label{Raw: "hourly"}, Period: "2026", Status: Label{Raw: "archived"},
		State: "archived"}
	failed := row
	failed.Last = &GrcControlTestRow{On: day, Result: Label{Key: i18n.GrcControlFailedResult}, State: "failed"}
	other := row
	other.Last = &GrcControlTestRow{On: day, Result: Label{Raw: "skipped"}, State: "skipped"}
	return GrcControlList{Rows: []GrcControlRow{row, odd, failed, other}, More: "/controls?page=t", New: NewGrcControlPath,
		Matrix: GrcControlMatrixPath, Tabs: []StatusTab{{Label: i18n.GrcControlActive, Path: GrcControlsPath, Current: true}}}
}

// grcControlPageOf is a control with its decisions, forms, tests and
// sign-offs (one of each conclusion and status, one withdrawn), what was
// just done and a refusal; or bare.
func grcControlPageOf(full bool) GrcControlPage {
	cp := GrcControlPage{ID: "c1", Code: "PAY-01", Objective: "Release by another", Process: "Payments", Owner: Name{Text: "Carla"},
		Frequency: Label{Key: i18n.GrcControlFreqMonthly}, Nature: Label{Key: i18n.GrcControlManual}, Status: Label{Raw: "retired"},
		State: "retired", Period: "2026-11"}
	if !full {
		return cp
	}
	r := refusal()
	cp.Status, cp.State, cp.References, cp.SignedOff = Label{Key: i18n.GrcControlActive}, "active", []string{"ICFR 4.2"}, true
	cp.Done, cp.Refusal, cp.Audit, cp.Matrix = i18n.GrcControlDoneSigned, &r, "/audit", GrcControlMatrixPath+"?process=Payments"
	cp.Edit, cp.Test, cp.SignOff, cp.Link = GrcControlEditPath("c1"), GrcControlTestPath("c1"), GrcControlSignOffPath("c1"), GrcControlLinkPath("c1")
	cp.Retire = &GrcControlAction{Action: GrcControlRetirePath("c1"), CSRF: "c", ETag: `"3"`, Key: "k"}
	cp.Withdraw = &GrcControlWithdraw{GrcControlAction: GrcControlAction{Action: GrcControlWithdrawPath("c1", "s1"), CSRF: "c", ETag: `"1"`, Key: "k"},
		Period: "2026-11", Reason: "x", Error: i18n.SupplierFieldNeeded}
	cp.Tests = []GrcControlTestRow{{On: day, Result: Label{Key: i18n.GrcControlPassed}, State: "passed", Note: "Seen", By: Name{Text: "Carla"}}}
	cp.SignOffs = []GrcControlSignOffRow{
		{Period: "2026-11", Conclusion: Label{Key: i18n.GrcControlEffective}, Concluded: "effective", Status: Label{Key: i18n.GrcControlSigned},
			State: "signed", By: Name{Text: "Carla"}, At: day},
		{Period: "2026-10", Conclusion: Label{Key: i18n.GrcControlWithExceptions}, Concluded: "effective_with_exceptions",
			Status: Label{Key: i18n.GrcControlWithdrawnStatus}, State: "withdrawn", At: day, Reason: "Found later", WithdrawnBy: Name{Text: "Carla"},
			WithdrawnAt: day},
		{Period: "2026-09", Conclusion: Label{Key: i18n.GrcControlNotEffective}, Concluded: "not_effective", Status: Label{Raw: "odd"}, State: "odd",
			At: day},
		{Period: "2026-08", Conclusion: Label{Raw: "unsure"}, Concluded: "unsure", At: day},
	}
	cp.TestsMore, cp.SignOffsMore = GrcControlPath("c1")+"?tests_page=t", GrcControlPath("c1")+"?sign_offs_page=t"
	return cp
}

// grcControlFormOf is a new control's form, or (edit) an existing one's,
// each with an error, people to choose from and a refusal.
func grcControlFormOf(edit bool) GrcControlForm {
	r := refusal()
	return GrcControlForm{Edit: edit, ID: "c1", Code: "PAY-01", CSRF: "c", ETag: `"1"`, Key: "k", Refusal: &r,
		Owners: []Option{{Value: "p1", Text: "Carla"}, {Value: "p2", Text: "Tom"}},
		Values: map[string]string{FieldGrcControlCode: "PAY 01", FieldGrcControlOwner: "p2", FieldGrcControlFrequency: "monthly"},
		Errors: map[string]i18n.Key{FieldGrcControlCode: i18n.SupplierFieldInvalid, FieldGrcControlNature: i18n.SupplierFieldNeeded}}
}

// grcControlTestOf is a test's form with an error and a refusal.
func grcControlTestOf() GrcControlTestForm {
	r := refusal()
	return GrcControlTestForm{ID: "c1", Code: "PAY-01", Objective: "Release by another", CSRF: "c", Key: "k", Refusal: &r,
		Values: map[string]string{FieldGrcControlTestedOn: "2026-11-25", FieldGrcControlResult: "passed"},
		Errors: map[string]i18n.Key{FieldGrcControlNote: i18n.SupplierFieldNeeded}}
}

// grcControlSignOffOf is a sign-off's form with an error and a refusal,
// or without either.
func grcControlSignOffOf(refused bool) GrcControlSignOffForm {
	f := GrcControlSignOffForm{ID: "c1", Code: "PAY-01", Objective: "Release by another", Period: "2026-11", Owner: Name{Text: "Carla"}, CSRF: "c",
		Key: "k", Values: map[string]string{FieldGrcControlPeriod: "2026-11", FieldGrcControlConclude: "effective"}}
	if refused {
		r := refusal()
		f.Refusal, f.Errors = &r, map[string]i18n.Key{FieldGrcControlComment: i18n.SupplierFieldNeeded}
	}
	return f
}

// grcControlLinkOf is a link's form with suggestions, an error and a
// refusal, the rules to choose from or (typed) none.
func grcControlLinkOf(rules bool) GrcControlLinkForm {
	r := refusal()
	f := GrcControlLinkForm{ID: "c1", Code: "PAY-01", Objective: "Release by another", CSRF: "c", Key: "k", Refusal: &r,
		Suggested: []string{"payments.run.release"}, Values: map[string]string{FieldGrcControlKind: "sod_rule", FieldGrcControlRule: "r1"},
		Errors: map[string]i18n.Key{FieldGrcControlRule: i18n.SupplierFieldRefused}}
	if rules {
		f.Rules = []Option{{Value: "r1", Text: "a.b / c.d (2026-11-01)"}}
	}
	return f
}

// grcControlMatrixOf is the matrix: a control whose links all hold, one
// with a broken link, one without links and one in a state the workspace
// does not know, with what was just done and a next page.
func grcControlMatrixOf() GrcControlMatrix {
	remove := &GrcControlAction{Action: GrcControlUnlinkPath("c1", "l1"), CSRF: "c", ETag: `"1"`, Key: "k"}
	return GrcControlMatrix{Tabs: []StatusTab{{Label: i18n.GrcControlTabAll, Path: GrcControlMatrixPath, Current: true}}, Process: "Payments",
		AsOf: day, Totals: GrcControlTotals{Controls: 4, Holding: 1, Broken: 1, Unlinked: 1, Links: 3, LinksHolding: 2, LinksBroken: 1},
		Done: i18n.GrcControlDoneUnlinked, More: GrcControlMatrixPath + "?page=t",
		Rows: []GrcControlMatrixRow{
			{Path: "/controls/c1", Code: "PAY-01", Process: "Payments", State: Label{Key: i18n.GrcControlStateHolding}, Stated: "holding",
				Links: []GrcControlLinkRow{{Kind: Label{Key: i18n.GrcControlKindPermission}, Target: "payments.run.release", Detail: "Release runs",
					Holds: true, Remove: remove}, {Kind: Label{Key: i18n.GrcControlKindPath}, Target: "companies[3000].approvals", Holds: true}}},
			{Path: "/controls/c2", Code: "SOD-01", Process: "Payments", State: Label{Key: i18n.GrcControlStateBroken}, Stated: "broken",
				Links: []GrcControlLinkRow{{Kind: Label{Key: i18n.GrcControlKindSodRule}, Target: "a.b / c.d", Broken: Label{Key: i18n.GrcControlBrokenEnded}}}},
			{Path: "/controls/c3", Code: "NEW-01", Process: "Close", State: Label{Key: i18n.GrcControlStateNone}, Stated: "none"},
			{Path: "/controls/c4", Code: "ODD-01", Process: "Close", State: Label{Raw: "partial"}, Stated: "partial"},
		}}
}

// TestGrcControlForms: each form posts its token, key and (to change) the
// ETag; the owner's and a rule's selects keep what was chosen; the
// retirement and the withdrawal are the dangerous kind; the link's
// permission field offers the suggestions and a rule is typed when the
// rules could not be read; a barred form draws no form; the list
// addresses keep their query.
func TestGrcControlForms(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"new":      {grcControlFormPage(grcControlFormOf(false)), []string{`action="/controls/new"`, `value="k"`, `name="code"`, `<option selected value="p2">`, "Back to the controls"}},
		"edit":     {grcControlFormPage(grcControlFormOf(true)), []string{`action="/controls/c1/edit"`, `value="&#34;1&#34;"`, `<option selected value="monthly">`}},
		"test":     {grcControlTestPage(grcControlTestOf()), []string{`action="/controls/c1/tests/new"`, `<option selected value="passed">`, `value="2026-11-25"`}},
		"sign-off": {grcControlSignOffPage(grcControlSignOffOf(true)), []string{`action="/controls/c1/sign-offs/new"`, "Only the control"}},
		"link":     {grcControlLinkPage(grcControlLinkOf(true)), []string{`list="grccontrol-permissions"`, `<option selected value="r1">`, `value="payments.run.release"`}},
		"typed":    {grcControlLinkPage(grcControlLinkOf(false)), []string{`id="grccontrol-rule"`, `name="sod_rule_id"`, `value="r1"`}},
		"page":     {grcControlDocument(grcControlPageOf(true)), []string{`action="/controls/c1/retire"`, `action="/controls/c1/sign-offs/s1/withdraw"`, "danger"}},
		"matrix":   {grcControlMatrixPage(grcControlMatrixOf()), []string{`action="/controls/c1/links/l1/remove"`, `href="/controls/c3"`, "No link"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			html := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(html, want) {
					t.Errorf("got no %q in %s", want, html)
				}
			}
		})
	}
	for name, c := range map[string]templ.Component{"form": grcControlFormPage(GrcControlForm{Barred: true}),
		"test": grcControlTestPage(GrcControlTestForm{Barred: true}), "link": grcControlLinkPage(GrcControlLinkForm{Barred: true})} {
		if html := markup(t, c); strings.Contains(html, "<form") {
			t.Errorf("%s barred: got a form, want none", name)
		}
	}
	if got, want := GrcControlsFor(url.Values{"status": {"all"}, "page": {""}}), "/controls?status=all"; got != want {
		t.Errorf("GrcControlsFor: got %q, want %q", got, want)
	}
	if got, want := GrcControlMatrixFor(url.Values{"process": {"Payments"}, "page": {""}}), "/control-matrix?process=Payments"; got != want {
		t.Errorf("GrcControlMatrixFor: got %q, want %q", got, want)
	}
}
