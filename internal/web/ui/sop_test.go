package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// sopComponents are the lane sop's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func sopComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"SopPlans":          SopPlans(signedIn(), sopListOf()),
		"sop plans invalid": sopPlansPage(SopList{Invalid: true}),
		"sop plans refused": sopPlansPage(SopList{Refusal: &r}),
		"SopPlan":           SopPlan(signedIn(), sopPlanOf(true)),
		"sop plan plain":    sopPlanDocument(sopPlanOf(false)),
		"NewSopPlan":        NewSopPlan(signedIn(), sopFormOf(true)),
		"new sop plain":     sopFormPage(sopFormOf(false)),
		"new sop barred":    sopFormPage(SopForm{Barred: true}),
		"EditSopPlan":       EditSopPlan(signedIn(), sopEditOf(true)),
		"sop edit plain":    sopEditPage(sopEditOf(false)),
		"sop edit barred":   sopEditPage(SopEditForm{Barred: true, Back: SopPlanPath("1")}),
		"sop edit closed":   sopEditPage(SopEditForm{Closed: true, Back: SopPlanPath("1"), Status: Label{Key: i18n.SopStatusFixed}}),
	}
}

// sopListOf is the list: a draft, a fixed version and one in a status the
// workspace does not know, a next page, and the way to a new review.
func sopListOf() SopList {
	return SopList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: SopPlansPath, Current: true}, {Label: i18n.SopStatusDraft, Path: SopPlansPath + "?status=draft"}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: SopPlansPath + "?page=t2", New: NewSopPlanPath,
		Rows: []SopRow{
			{Path: SopPlanPath("1"), Company: "2000 Acme GmbH", Number: 3, AsOf: day, First: day, Last: day, Lines: 6, Status: Label{Key: i18n.SopStatusDraft}},
			{Path: SopPlanPath("2"), Company: "2000", Number: 2, AsOf: day, First: day, Last: day, Lines: 6, Status: Label{Key: i18n.SopStatusFixed}},
			{Path: SopPlanPath("3"), Number: 1, AsOf: day, First: day, Last: day, Lines: 1, Status: Label{Raw: "archived"}}}}
}

// sopPlanOf is a version: a draft with both decisions, what was just
// done, a refusal and two lines, one of them short; or one in a status
// the workspace does not know, with who fixed it, its approval request
// and no decision, whose reader is told why they have none.
func sopPlanOf(draft bool) SopPlanPage {
	lines := []SopLine{
		{Group: "FASTENERS", Unit: "EA", Month: "2026-11", Materials: 2, Forecast: "50", Orders: "50", Opening: "36", Purchases: "0", Transports: "0",
			Proposals: "40", Consensus: "50", Projected: "26"},
		{Group: "FASTENERS", Unit: "EA", Month: "2026-12", Materials: 2, Forecast: "60.5", Orders: "0", Opening: "26", Purchases: "0", Transports: "0",
			Proposals: "0", Consensus: "60.5", Projected: "-34.5"}}
	sp := SopPlanPage{Company: "2000 Acme GmbH", Number: 3, AsOf: day, First: day, Last: day, Months: 2, Lines: lines}
	if draft {
		r := refusal()
		action := func(verb string) *SopAction {
			return &SopAction{Action: SopPlanActionPath("1", verb), CSRF: "c", ETag: `"3"`, Key: "k-" + verb}
		}
		sp.Status, sp.Next, sp.Edit, sp.Submit, sp.Fix = Label{Key: i18n.SopStatusDraft}, i18n.SopNextDraft, SopPlanEditPath("1"), action(SopSubmit), action(SopFix)
		sp.Done, sp.Refusal, sp.Audit = i18n.SopDoneCreated, &r, "/audit?object=1"
		return sp
	}
	by := Name{Text: "Carla"}
	sp.Status, sp.FixedAt, sp.FixedBy, sp.Approval, sp.Why = Label{Raw: "archived"}, &day, &by, ApprovalsPath+"/7", i18n.SopNotYours
	return sp
}

// sopFormOf is a new review's form: refused, with what is wrong with each
// field; or fresh.
func sopFormOf(full bool) SopForm {
	f := SopForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Months: "3"}
	if full {
		r := refusal()
		f.Months, f.Refusal = "13", &r
		f.Errors = map[string]i18n.Key{FieldCompany: i18n.SopCompanyNeeded, FieldSopMonths: i18n.SopMonthsInvalid}
	}
	return f
}

// sopEditOf is a draft's consensus form: refused, with a line that is no
// quantity and nothing changed besides; or fresh.
func sopEditOf(full bool) SopEditForm {
	f := SopEditForm{Back: SopPlanPath("1"), Company: "2000", Number: 3, Status: Label{Key: i18n.SopStatusDraft}, CSRF: "c", ETag: `"3"`, Key: "k",
		Lines: []SopEditLine{{Key: "FASTENERS/EA/2026-11", Group: "FASTENERS", Unit: "EA", Month: "2026-11", Forecast: "50", Value: "50"},
			{Key: "FASTENERS/EA/2026-12", Group: "FASTENERS", Unit: "EA", Month: "2026-12", Forecast: "60.5", Value: "60.5"}}}
	if full {
		r := refusal()
		f.Lines[1].Value, f.Lines[1].Error, f.Error, f.Refusal = "6O", i18n.SopQuantityInvalid, i18n.SopNothingChanged, &r
	}
	return f
}

// TestSopForms: each of the lane's forms posts where its route takes it,
// with the CSRF token, its own idempotency key and, where it changes a
// version, the version read as If-Match; the consensus form names each
// line's input by the line's key.
func TestSopForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	d := sopPlanOf(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":    {sopFormPage(sopFormOf(false)), NewSopPlanPath, "csrf_token idempotency_key legal_entity_id months"},
		"edit":   {sopEditPage(sopEditOf(false)), SopPlanEditPath("1"), decide + " consensus:FASTENERS/EA/2026-11 consensus:FASTENERS/EA/2026-12"},
		"submit": {sopDecisions(d).Forms[0], SopPlanActionPath("1", SopSubmit), decide},
		"fix":    {sopDecisions(d).Forms[1], SopPlanActionPath("1", SopFix), decide},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] == "" {
				t.Errorf("hidden fields: got %v, want the token and a key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestSopPlanDocument: a draft offers the consensus form, submission and
// fixing, and says what was done; a version without decisions offers
// none, says why, and names who fixed it and its approval request.
func TestSopPlanDocument(t *testing.T) {
	draft, fixed := markup(t, sopPlanDocument(sopPlanOf(true))), markup(t, sopPlanDocument(sopPlanOf(false)))
	for _, want := range []string{`href="/planning/sop/1/edit"`, `action="/planning/sop/1/submit"`, `action="/planning/sop/1/fix"`, "FASTENERS", "2026-12",
		"60.5", "34.5", "The review was started"} {
		if !strings.Contains(draft, want) {
			t.Errorf("a draft: got it without %q", want)
		}
	}
	for _, want := range []string{`href="/approvals/7"`, "Carla", "archived", "not change, submit or fix them"} {
		if !strings.Contains(fixed, want) {
			t.Errorf("a version without decisions: got it without %q", want)
		}
	}
	for _, not := range []string{"/edit", "<form"} {
		if strings.Contains(fixed, not) {
			t.Errorf("a version without decisions: got %q on it", not)
		}
	}
}

// TestSopFormStates: a person who may not change plans gets no form, nor
// does a version that is no draft; each page says why.
func TestSopFormStates(t *testing.T) {
	for name, tc := range map[string]struct {
		page templ.Component
		says string
	}{
		"new barred":  {sopFormPage(SopForm{Barred: true}), "You cannot start S&amp;OP reviews"},
		"edit barred": {sopEditPage(SopEditForm{Barred: true}), "You cannot change S&amp;OP plans"},
		"closed":      {sopEditPage(SopEditForm{Closed: true, Status: Label{Key: i18n.SopStatusSubmitted}}), "This version changes no more"},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			if !strings.Contains(got, tc.says) {
				t.Errorf("got %q, want it to say %q", got, tc.says)
			}
			if strings.Contains(got, "<form") {
				t.Error("got a form, want none")
			}
		})
	}
}
