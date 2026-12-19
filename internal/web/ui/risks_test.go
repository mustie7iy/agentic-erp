package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// riskComponents are the lane risks's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func riskComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Risks":              Risks(signedIn(), riskListOf(true)),
		"risks plain":        risksPage(riskListOf(false)),
		"risks invalid":      risksPage(RiskList{Invalid: true}),
		"risks refused":      risksPage(RiskList{Refusal: &r}),
		"Risk":               Risk(signedIn(), riskPageOf(true)),
		"risk plain":         riskDocument(riskPageOf(false)),
		"NewRisk":            NewRisk(signedIn(), riskFormOf(true)),
		"risk new plain":     newRiskPage(riskFormOf(false)),
		"risk new barred":    newRiskPage(RiskForm{Barred: true}),
		"ChangeRisk":         ChangeRisk(signedIn(), riskChangeFormOf(true)),
		"risk change plain":  changeRiskPage(riskChangeFormOf(false)),
		"risk change barred": changeRiskPage(RiskForm{Risk: "/risks/1", Barred: true}),
	}
}

// riskListOf is the register: an open risk rated residually and a risk
// of a status the workspace does not know, filtered, with a next page
// and the way to a new one; or one risk alone, never rated residually.
func riskListOf(full bool) RiskList {
	row := RiskRow{Path: "/risks/1", Title: "Duplicate payments", Category: "Payments", Owner: "Carla Controller",
		Inherent: RiskScore{Likelihood: 3, Impact: 4, Score: 12}, Controls: 1, Status: Label{Key: i18n.RiskStatusOpen}}
	if !full {
		return RiskList{Rows: []RiskRow{row}}
	}
	row.Residual = &RiskScore{Likelihood: 1, Impact: 4, Score: 4}
	odd := RiskRow{Path: "/risks/2", Title: "Stock loss", Category: "Stock", Inherent: RiskScore{Likelihood: 1, Impact: 1, Score: 1},
		Status: Label{Raw: "archived"}}
	return RiskList{Filters: RiskFilters{Status: "open", Category: "Payments", ScoreMin: "8", Order: "residual_score"}, New: NewRiskPath,
		Rows: []RiskRow{row, odd}, More: "/risks?page=t"}
}

// riskPageOf is a risk: open, rated both ways, with a control of each
// status, ratings with a next page, its change form, both decisions
// holding errors and a refusal; or closed, never rated residually, its
// ratings unread.
func riskPageOf(full bool) RiskPage {
	rp := RiskPage{Title: "Duplicate payments", Category: "Payments", Owner: "Carla Controller", Status: Label{Key: i18n.RiskStatusClosed},
		Inherent: RiskScore{Likelihood: 3, Impact: 4, Score: 12, By: "Carla Controller", At: day}, CloseReason: "Checked at entry",
		ClosedBy: "Carla Controller", ClosedAt: day, UpdatedAt: day, RatingsUnread: true}
	if !full {
		return rp
	}
	r := refusal()
	rp.Status, rp.CloseReason, rp.ClosedBy, rp.RatingsUnread = Label{Key: i18n.RiskStatusOpen}, "", "", false
	rp.Residual = &RiskScore{Likelihood: 1, Impact: 4, Score: 4, By: "Ben", At: day}
	rp.Controls = []RiskControlRow{{Code: "PAY-01", Status: Label{Key: i18n.MasterStatusActive}}, {Code: "PAY-02",
		Status: Label{Key: i18n.RiskControlRetiredStatus}}}
	rp.Ratings = []RiskRatingRow{{Kind: Label{Key: i18n.RiskKindResidual}, RiskScore: *rp.Residual}, {Kind: Label{Raw: "target"},
		RiskScore: rp.Inherent}}
	rp.RatingsMore, rp.Edit, rp.Done, rp.Refusal = "/risks/1?ratings=t", "/risks/1/edit", i18n.RiskDoneRated, &r
	rp.Rate = &RiskRateForm{Action: "/risks/1/rate", CSRF: "c", Key: "k", Kind: "residual", Likelihood: "2", LikelihoodError: i18n.RiskLikelihoodNeeded,
		ImpactError: i18n.RiskImpactNeeded}
	rp.Close = &RiskCloseForm{Action: "/risks/1/close", CSRF: "c", ETag: `"3"`, Key: "k", Text: "x", TextError: i18n.ActionReasonNeeded}
	return rp
}

// riskFormOf is the new risk's form: holding errors, owners, an active
// and a retired control (ticked) and a refusal, or fresh.
func riskFormOf(full bool) RiskForm {
	f := RiskForm{CSRF: "c", Key: "k", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Owners = &r, []Option{{Value: "p1", Text: "Carla Controller", Selected: true}}
	f.Controls = []RiskControlChoice{{ID: "c1", Code: "PAY-01", Objective: "Release by another"}, {ID: "c2", Code: "PAY-02", Retired: true}}
	f.Values = map[string]string{FieldRiskTitle: "Duplicate payments", FieldRiskOwner: "p1", FieldRiskLikelihood: "3", FieldRiskControl + "c2": "true"}
	f.Errors = map[string]FormSaid{FieldRiskCategory: {Key: i18n.RiskCategoryNeeded}}
	return f
}

// riskChangeFormOf is a risk's change form: holding an error, a refusal
// and the library unread, or fresh.
func riskChangeFormOf(full bool) RiskForm {
	f := RiskForm{Risk: "/risks/1", Name: "Duplicate payments", Action: "/risks/1/edit", CSRF: "c", ETag: `"3"`, Key: "k",
		Values: map[string]string{FieldRiskTitle: "Duplicate payments"}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.ControlsUnread, f.Errors = &r, true, map[string]FormSaid{FieldRiskTitle: {Key: i18n.RiskNothingChanged}}
	return f
}

// TestRiskForms: each form posts the CSRF token first, then its If-Match
// where it changes the risk at a version, its own key and its fields;
// closing is the dangerous kind, asking for its reason; a rating takes
// no If-Match.
func TestRiskForms(t *testing.T) {
	page := riskDocument(riskPageOf(true))
	for name, tc := range map[string]struct {
		form           templ.Component
		id             string
		fields, button string
		danger         bool
	}{
		"new risk":    {newRiskPage(riskFormOf(true)), "risk-new", "csrf_token idempotency_key title category owner_id likelihood impact control_c1 control_c2", "risk-create", false},
		"risk change": {changeRiskPage(riskChangeFormOf(false)), "risk-form", "csrf_token if_match idempotency_key title category owner_id", "risk-save", false},
		"rate":        {page, "risk-rate", "csrf_token idempotency_key kind likelihood impact", "risk-rate-button", false},
		"close":       {page, "risk-close", "csrf_token if_match idempotency_key comment", "risk-close-button", true},
	} {
		t.Run(name, func(t *testing.T) {
			form := riskByID(parse(t, locale(t), tc.form), tc.id)
			if form == nil {
				t.Fatalf("got no form %s", tc.id)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := riskByID(form, tc.button)
			if button == nil {
				t.Fatalf("got no button %s", tc.button)
			}
			if got, _ := attr(button, "class"); strings.Contains(got, "erp-btn--danger") != tc.danger {
				t.Errorf("button: got class %q, want the dangerous kind %v", got, tc.danger)
			}
		})
	}
}

// TestRiskPagesShow: the register keeps its filters, shows both scores
// (the dash where a risk was never rated residually) and offers a new
// risk; a risk's page shows its facts, controls and ratings, its change
// form and decisions with what was wrong; a closed one's says why it was
// closed, offers none and says its ratings could not be read; the forms
// keep what was typed and tick the controls sent.
func TestRiskPagesShow(t *testing.T) {
	for name, tc := range map[string]struct {
		page        templ.Component
		wants, nots []string
	}{
		"list": {risksPage(riskListOf(true)), []string{`href="/risks/new"`, "archived", "12 (3 × 4)", "4 (1 × 4)", `<option selected value="open">`,
			`<option selected value="8">`, `<option selected value="residual_score">`, `value="Payments"`, `href="/risks?page=t"`, `href="/risks/1"`}, nil},
		"list plain": {risksPage(riskListOf(false)), []string{"12 (3 × 4)"}, []string{`href="/risks/new"`}},
		"risk": {riskDocument(riskPageOf(true)), []string{"PAY-01", "PAY-02", "Retired", "target", `href="/risks/1?ratings=t"`, `href="/risks/1/edit"`,
			`action="/risks/1/rate"`, `action="/risks/1/close"`, "The rating is recorded.", "Choose the likelihood", "Choose the impact",
			`<option selected value="residual">`, `<option selected value="2">`, "Enter the reason."}, nil},
		"risk closed": {riskDocument(riskPageOf(false)), []string{"Checked at entry", `id="risk-ratings-unread"`, "Not rated yet",
			"No control mitigates this risk."}, []string{"/risks/1/", "<form"}},
		"new": {newRiskPage(riskFormOf(true)), []string{`value="Duplicate payments"`, `<option selected value="p1">`, `<option selected value="3">`,
			"PAY-01 — Release by another", "PAY-02 (retired", `id="risk-errors"`, "Enter a category."}, nil},
		"change": {changeRiskPage(riskChangeFormOf(true)), []string{`href="/risks/1"`, "could not be read", "Nothing differs"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q in %s", want, got)
				}
			}
			for _, not := range tc.nots {
				if strings.Contains(got, not) {
					t.Errorf("got %q, want none, in %s", not, got)
				}
			}
		})
	}
}

// TestRiskPaths: a risk's pages under it, and the register filtered, are
// their addresses, empty filters left out.
func TestRiskPaths(t *testing.T) {
	for got, want := range map[string]string{
		RiskPart("1", RiskClose): "/risks/1/close",
		RisksFor(url.Values{FieldStatus: {"open"}, FieldRiskCategory: {""}}): "/risks?status=open",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// riskByID is the element of n with the id, nil for none.
func riskByID(n *html.Node, id string) *html.Node {
	if got, _ := attr(n, "id"); got == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := riskByID(c, id); found != nil {
			return found
		}
	}
	return nil
}
