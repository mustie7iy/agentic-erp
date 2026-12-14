package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// changeReqComponents are the lane changereqs's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func changeReqComponents() map[string]templ.Component {
	r := refusal()
	act := &ChangeReqAction{Action: "/change-requests/1/submit", CSRF: "c", ETag: `"1"`, Key: "k"}
	findings := []ChangeReqFinding{{Path: "proposed.companies[0].trn", Code: "trn_format", Message: "15 digits"}}
	return map[string]templ.Component{
		"ChangeRequests":          ChangeRequests(signedIn(), changeReqListFixture()),
		"change requests invalid": changeReqListPage(ChangeReqList{Invalid: true}),
		"change requests refused": changeReqListPage(ChangeReqList{Refusal: &r}),
		"ChangeRequest":           ChangeRequest(signedIn(), changeReqPageFixture(act)),
		"change request bare":     changeReqDocument(ChangeReqPage{ID: "1", Number: "CR1", Title: "T", State: "unknown", Status: Label{Raw: "unknown"}}),
		"change request refused": changeReqDocument(ChangeReqPage{ID: "1", Refusal: &r, Findings: findings, Withdraw: act, Reason: "x",
			ReasonError: true}),
		"change request done": changeReqDocument(ChangeReqPage{ID: "1", Done: "activated", Activated: 5}),
		"ChangeReqFormPage": ChangeReqFormPage(signedIn(), ChangeReqForm{CSRF: "c", Key: "k", Values: map[string]string{FieldChangeReqBase: "4",
			FieldChangeReqProposed: "{}"}}),
		"change request form edit": changeReqFormPage(ChangeReqForm{ID: "1", Number: "CR1", ETag: `"2"`, CSRF: "c", Key: "k",
			Values: map[string]string{FieldChangeReqTitle: "T"}, Errors: map[string]FormSaid{FieldChangeReqProposed: {Key: i18n.ChangeReqProposedInvalid}},
			Refusal: &r, Findings: findings, VersionError: &r}),
		"change request form barred": changeReqFormPage(ChangeReqForm{Barred: true}),
		"ChangeReqSimulationPage": ChangeReqSimulationPage(signedIn(), ChangeReqSimulation{ID: "1", Number: "CR1", Operation: "o",
			Status: Label{Key: i18n.ChangeReqOpRunning}, State: "running", Running: true}),
		"change request simulation preview": changeReqSimulationDocument(ChangeReqSimulation{ID: "1", Number: "CR1", Operation: "o",
			Status: Label{Key: i18n.ChangeReqOpSucceeded}, State: "succeeded", Preview: true, Passed: true, Summary: "12 replayed"}),
		"change request simulation recorded": changeReqSimulationDocument(ChangeReqSimulation{ID: "1", Operation: "o", State: "succeeded",
			Status: Label{Raw: "succeeded"}}),
		"change request simulation failed": changeReqSimulationDocument(ChangeReqSimulation{ID: "1", Operation: "o", State: "failed",
			Status: Label{Raw: "failed"}, Error: &r}),
		"change request simulation odd": changeReqSimulationDocument(ChangeReqSimulation{ID: "1", Operation: "o", State: "paused",
			Status: Label{Raw: "paused"}}),
		"change request simulation refused": changeReqSimulationDocument(ChangeReqSimulation{ID: "1", Operation: "o", Refusal: &r}),
		"RegressionSuites": RegressionSuites(signedIn(), ChangeReqSuiteList{New: NewRegressionSuitePath, More: "/regression-suites?page=2",
			Rows: []ChangeReqSuiteRow{changeReqSuiteRowFixture()}}),
		"regression suites invalid": changeReqSuitesPage(ChangeReqSuiteList{Version: "x", Invalid: true}),
		"regression suites refused": changeReqSuitesPage(ChangeReqSuiteList{Refusal: &r}),
		"RegressionSuite": RegressionSuite(signedIn(), ChangeReqSuitePage{Row: changeReqSuiteRowFixture(), By: Name{Text: "Ada"}, Strata: []string{"decision"},
			Done: true, Cases: []ChangeReqCase{{No: 1, Invoice: "SI1", Path: "/invoices/1", Company: "2000", Why: "near the limit",
				Decision: Label{Key: i18n.ChangeReqDecisionAuto}, Issues: []string{"price"}}, {No: 2, Invoice: "SI2", Company: "1000",
				Decision: Label{Raw: "new"}}}}),
		"regression suite bare": changeReqSuiteDocument(ChangeReqSuitePage{Row: ChangeReqSuiteRow{Number: "RS1"}}),
		"NewRegressionSuite":    NewRegressionSuite(signedIn(), ChangeReqSuiteForm{CSRF: "c", Key: "k", Values: map[string]string{FieldChangeReqEmpty: "true"}}),
		"regression suite form wrong": changeReqSuiteFormPage(ChangeReqSuiteForm{CSRF: "c", Key: "k", Values: map[string]string{FieldChangeReqName: ""},
			Errors: map[string]FormSaid{FieldChangeReqName: {Key: i18n.ChangeReqSuiteNameNeeded}}, Refusal: &r}),
		"regression suite form barred": changeReqSuiteFormPage(ChangeReqSuiteForm{Barred: true}),
	}
}

// changeReqListFixture is a list of a draft and a request of a status
// the workspace does not know, with the way to a new one and the next
// page.
func changeReqListFixture() ChangeReqList {
	return ChangeReqList{Tabs: []StatusTab{{Label: i18n.ChangeReqStatusDraft, Path: ChangeRequestsPath, Current: true}}, New: NewChangeRequestPath,
		More: "/change-requests?page=2", Rows: []ChangeReqRow{
			{Path: "/change-requests/1", Number: "CR1", Title: "Raise the limit", Author: Name{Text: "Ada"}, Base: 4, Status: Label{Key: i18n.ChangeReqStatusDraft},
				State: "draft", Created: day},
			{Path: "/change-requests/2", Number: "CR2", Title: "Tax", Author: Name{Text: "Ben"}, Base: 3, Tier: 2, Status: Label{Raw: "odd"}, State: "odd", Created: day}}}
}

// changeReqPageFixture is an approved request with every part and every
// action.
func changeReqPageFixture(act *ChangeReqAction) ChangeReqPage {
	return ChangeReqPage{ID: "1", Number: "CR1", Title: "Raise the limit", Rationale: "Growth", Status: Label{Key: i18n.ChangeReqStatusApproved},
		State: "approved", Author: Name{Text: "Ada"}, Base: 4, Tier: 2, Created: day, Updated: day, Document: `{"a": 1}`, Approval: "/approvals/9",
		Items: []ChangeReqItem{{No: 1, Path: "approval.limit", Old: "1000", New: "2000", Tier: 2}, {No: 2, Path: "new.key", New: "true", Tier: 1}},
		Evidence: []ChangeReqEvidence{{Kind: Label{Key: i18n.ChangeReqKindSimulation}, Passed: true, Summary: "ok", Recorded: day, By: Name{Text: "Ada"}},
			{Kind: Label{Raw: "manual"}, Summary: "no", Recorded: day}},
		Notes: []ChangeReqNote{{Path: "tax", Message: "check the rate"}}, Edit: "/change-requests/1/edit",
		Simulate: act, Submit: act, Withdraw: act, Activate: act}
}

// changeReqSuiteRowFixture is a suite of the list.
func changeReqSuiteRowFixture() ChangeReqSuiteRow {
	return ChangeReqSuiteRow{Path: "/regression-suites/1", Number: "RS1", Name: "Before the tax change", Version: 4, Window: 90, Cases: 2, Captured: day}
}
