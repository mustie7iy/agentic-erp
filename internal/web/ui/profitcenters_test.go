package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// profitCtrComponents are the lane profitcenters's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func profitCtrComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"ProfitCenters":               ProfitCenters(signedIn(), profitCtrListOf(true)),
		"profit centers plain":        profitCentersPage(profitCtrListOf(false)),
		"profit centers invalid":      profitCentersPage(ProfitCtrList{Invalid: true}),
		"profit centers refused":      profitCentersPage(ProfitCtrList{Refusal: &r}),
		"profit centers code":         profitCentersPage(ProfitCtrList{Code: "x!", CodeError: i18n.ProfitCtrCodeInvalid}),
		"ProfitCtrDocument":           ProfitCtrDocument(signedIn(), profitCtrPageOf(true)),
		"profit center plain":         profitCtrDocumentPage(profitCtrPageOf(false)),
		"profit center refused lists": profitCtrDocumentPage(ProfitCtrPage{PathsError: &r, ChangesError: &r}),
		"ProfitCtrFormPage":           ProfitCtrFormPage(signedIn(), profitCtrFormOf(true)),
		"profit center form plain":    profitCtrFormPage(profitCtrFormOf(false)),
		"profit center form barred":   profitCtrFormPage(ProfitCtrForm{Barred: true}),
		"ProfitCtrSegments":           ProfitCtrSegments(signedIn(), profitCtrSegmentListOf(true)),
		"segments plain":              profitCtrSegmentsPage(profitCtrSegmentListOf(false)),
		"segments refused":            profitCtrSegmentsPage(ProfitCtrSegmentList{Refusal: &r}),
		"segments code":               profitCtrSegmentsPage(ProfitCtrSegmentList{Code: "x!", CodeError: i18n.ProfitCtrCodeInvalid}),
		"ProfitCtrSegmentDocument":    ProfitCtrSegmentDocument(signedIn(), profitCtrSegmentPageOf(true)),
		"segment plain":               profitCtrSegmentDocument(profitCtrSegmentPageOf(false)),
		"segment refused":             profitCtrSegmentDocument(ProfitCtrSegmentPage{RowsError: &r}),
		"ProfitCtrSegmentFormPage":    ProfitCtrSegmentFormPage(signedIn(), profitCtrSegmentFormOf(false, true)),
		"segment form edit":           profitCtrSegmentFormPage(profitCtrSegmentFormOf(true, false)),
		"segment form barred":         profitCtrSegmentFormPage(ProfitCtrSegmentForm{Edit: true, Barred: true}),
		"ProfitCtrRequestPage":        ProfitCtrRequestPage(signedIn(), profitCtrRequestOf(ProfitCtrLock, true)),
		"request barred":              profitCtrRequestPage(ProfitCtrRequest{Verb: ProfitCtrMove, Barred: true}),
		"request assign none":         profitCtrRequestPage(ProfitCtrRequest{Verb: ProfitCtrAssign}),
	}
	for _, verb := range []string{ProfitCtrEdit, ProfitCtrRedate, ProfitCtrLock, ProfitCtrMove, ProfitCtrAssign} {
		out["request "+verb] = profitCtrRequestPage(profitCtrRequestOf(verb, false))
		out["request "+verb+" wrong"] = profitCtrRequestPage(profitCtrRequestOf(verb, true))
	}
	return out
}

// profitCtrRow is a profit center as a list shows it: active with a
// change waiting, or in a status the workspace does not know.
func profitCtrRow(odd bool) ProfitCtrRow {
	row := ProfitCtrRow{Path: "/profit-centers/1", Code: "PC10", Name: "Profit center ten", Segment: "SEG1", Companies: []string{"Acme GmbH", "Acme Inc"},
		From: &day, Status: Label{Key: i18n.ProfitCtrStatusActive}, Pending: true}
	if odd {
		row.Segment, row.Companies, row.From, row.To, row.Status, row.Pending = "", nil, nil, &day, Label{Raw: "frozen"}, false
	}
	return row
}

// profitCtrListOf is the list: two rows with a next page, the filters'
// choices and the way to a new one, or one row alone.
func profitCtrListOf(full bool) ProfitCtrList {
	if !full {
		return ProfitCtrList{Rows: []ProfitCtrRow{profitCtrRow(false)}}
	}
	return ProfitCtrList{Tabs: []StatusTab{{Label: i18n.ProfitCtrStatusActive, Path: "/profit-centers", Current: true}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Segments: []Option{{Value: "s1", Text: "SEG1 Segment one", Selected: true}},
		Code: "PC10", Status: "", Rows: []ProfitCtrRow{profitCtrRow(false), profitCtrRow(true)}, More: "/profit-centers?page=t", New: NewProfitCenterPath}
}

// profitCtrPageOf is a profit center: with a change waiting, a page of
// each list, the requests and every link, or bare.
func profitCtrPageOf(full bool) ProfitCtrPage {
	pp := ProfitCtrPage{Code: "PC10", Name: "Profit center ten", Responsible: "Jane Doe", Status: Label{Key: i18n.ProfitCtrStatusPending}}
	if !full {
		return pp
	}
	pp.Description, pp.Segment, pp.SegmentPath, pp.Companies, pp.From, pp.To = "Sales in the north", "SEG1 Segment one", "/segments/s1",
		[]string{"Acme GmbH"}, &day, &day
	pp.Pending, pp.Approvals, pp.Edit, pp.Audit, pp.Done = "/center-changes/c1", ApprovalsPath, "/profit-centers/1/edit", "/audit?object=1",
		i18n.ProfitCtrDoneRequested
	pp.Periods = []ProfitCtrPeriod{{From: day, To: &day, Locked: true}, {From: day}}
	pp.Paths = []ProfitCtrPathRow{{Hierarchy: "STANDARD", Path: "/hierarchies/h1", Standard: true, Nodes: []string{"ROOT Root", "LEAF Leaf"}},
		{Hierarchy: "ALT", Nodes: []string{"ROOT Root"}}}
	pp.PathsMore, pp.ChangesMore = "/profit-centers/1?paths_page=t", "/profit-centers/1?changes_page=t"
	pp.Changes = []ProfitCtrChange{{Path: "/center-changes/c1", Kind: Label{Key: i18n.ProfitCtrKindRedate}, Status: Label{Key: i18n.ProfitCtrChangeStatusPending},
		Reason: "Region closes", Created: day}, {Path: "/center-changes/c0", Kind: Label{Raw: "split"}, Status: Label{Raw: "odd"}, Reason: "r", Created: day,
		Applied: &day}}
	pp.Requests = []ProfitCtrLink{{Label: i18n.ProfitCtrRedateTitle, Path: "/profit-centers/1/redate"}, {Label: i18n.ProfitCtrLockTitle,
		Path: "/profit-centers/1/lock"}}
	return pp
}

// profitCtrFormOf is the new profit center's form: holding errors and a
// refusal, with no segment read and no company to choose, or fresh.
func profitCtrFormOf(wrong bool) ProfitCtrForm {
	f := ProfitCtrForm{CSRF: "c", Key: "k", Values: map[string]string{FieldProfitCtrSegment: "s1"},
		Segments: []Option{{Value: "s1", Text: "SEG1 Segment one"}}, Companies: []ProfitCtrChoice{{Value: "c1", Text: "Acme GmbH", Chosen: true},
			{Value: "c2", Text: "Acme Inc"}}}
	if !wrong {
		return f
	}
	r := refusal()
	f.Refusal, f.Segments, f.Companies = &r, nil, nil
	f.Values = map[string]string{FieldProfitCtrCode: "x!"}
	f.Errors = map[string]FormSaid{FieldProfitCtrCode: {Key: i18n.ProfitCtrCodeInvalid}, FieldProfitCtrCompanies: {Code: "ledger.legal_entity_not_active"}}
	return f
}

// profitCtrRequestOf is a profit center's form verb: fresh, or holding
// errors and a refusal.
func profitCtrRequestOf(verb string, wrong bool) ProfitCtrRequest {
	f := ProfitCtrRequest{Verb: verb, Action: "/profit-centers/1/" + verb, CSRF: "c", ETag: `"3"`, Key: "k", Code: "PC10", Name: "Profit center ten",
		Back: "/profit-centers/1", Values: map[string]string{FieldProfitCtrLocked: ProfitCtrLockOff}, Segments: []Option{{Value: "s1", Text: "SEG1"}},
		Companies: []ProfitCtrChoice{{Value: "c2", Text: "Acme Inc"}}, Assigned: []string{"Acme GmbH"}}
	if !wrong {
		return f
	}
	r := refusal()
	f.Refusal = &r
	f.Errors = map[string]FormSaid{FieldProfitCtrReason: {Key: i18n.ActionReasonNeeded}, FieldProfitCtrCompanies: {Key: i18n.ProfitCtrCompaniesNeeded},
		FieldProfitCtrName: {Key: i18n.ProfitCtrFieldNeeded}}
	return f
}

// profitCtrSegmentListOf is the segments' list: two rows with a next
// page and the way to a new one, or one row alone.
func profitCtrSegmentListOf(full bool) ProfitCtrSegmentList {
	row := ProfitCtrSegmentRow{Path: "/segments/s1", Code: "SEG1", Name: "Segment one", Description: "Retail"}
	if !full {
		return ProfitCtrSegmentList{Rows: []ProfitCtrSegmentRow{row}}
	}
	return ProfitCtrSegmentList{Code: "SEG1", Rows: []ProfitCtrSegmentRow{row, {Path: "/segments/s2", Code: "SEG2", Name: "Two"}},
		More: "/segments?page=t", New: NewSegmentPath}
}

// profitCtrSegmentPageOf is a segment: with its centers, a next page and
// its links, or bare.
func profitCtrSegmentPageOf(full bool) ProfitCtrSegmentPage {
	sp := ProfitCtrSegmentPage{Code: "SEG1", Name: "Segment one", Centers: "/profit-centers?segment_id=s1"}
	if !full {
		return sp
	}
	sp.Description, sp.Edit, sp.Audit, sp.Done, sp.More = "Retail", "/segments/s1/edit", "/audit?object=s1", i18n.ProfitCtrSegmentDoneCreated, "/segments/s1?page=t"
	sp.Rows = []ProfitCtrRow{profitCtrRow(false)}
	return sp
}

// profitCtrSegmentFormOf is a segment's form, new or of its texts,
// holding errors and a refusal or fresh.
func profitCtrSegmentFormOf(edit, wrong bool) ProfitCtrSegmentForm {
	f := ProfitCtrSegmentForm{Edit: edit, Action: NewSegmentPath, CSRF: "c", Key: "k", Back: SegmentsPath, Values: map[string]string{}}
	if edit {
		f.Action, f.ETag, f.Code, f.Back = "/segments/s1/edit", `"2"`, "SEG1", "/segments/s1"
	}
	if wrong {
		r := refusal()
		f.Refusal, f.Errors = &r, map[string]FormSaid{FieldProfitCtrName: {Key: i18n.ProfitCtrFieldNeeded}}
	}
	return f
}

// TestProfitCtrForms: each form posts what its operation needs: the CSRF
// token first, a change's If-Match and the form's own idempotency key,
// and the fields the person fills; the lock's button is the dangerous
// kind.
func TestProfitCtrForms(t *testing.T) {
	const change = "csrf_token if_match idempotency_key "
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"new": {profitCtrFormPage(profitCtrFormOf(false)), "csrf_token idempotency_key code name description responsible segment_id valid_from valid_to " +
			"reason legal_entity_ids legal_entity_ids", "profitctr-save"},
		"edit":         {profitCtrRequestPage(profitCtrRequestOf(ProfitCtrEdit, false)), change + "name description responsible", "profitctr-submit"},
		"redate":       {profitCtrRequestPage(profitCtrRequestOf(ProfitCtrRedate, false)), change + "valid_from valid_to reason", "profitctr-submit"},
		"lock":         {profitCtrRequestPage(profitCtrRequestOf(ProfitCtrLock, false)), change + "locked valid_from valid_to reason", "profitctr-submit"},
		"move":         {profitCtrRequestPage(profitCtrRequestOf(ProfitCtrMove, false)), change + "segment_id reason", "profitctr-submit"},
		"assign":       {profitCtrRequestPage(profitCtrRequestOf(ProfitCtrAssign, false)), change + "reason legal_entity_ids", "profitctr-submit"},
		"segment":      {profitCtrSegmentFormPage(profitCtrSegmentFormOf(false, false)), "csrf_token idempotency_key code name description", "segment-save"},
		"segment edit": {profitCtrSegmentFormPage(profitCtrSegmentFormOf(true, false)), change + "name description", "segment-save"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
	if got := markup(t, profitCtrRequestPage(profitCtrRequestOf(ProfitCtrLock, false))); !strings.Contains(got, "erp-btn--danger") {
		t.Errorf("the lock: got no dangerous button in %s", got)
	}
}

// TestProfitCtrDocumentShows: a profit center's page says its change
// waits with the way to it and to the approvals, offers its requests,
// leads to its segment, its hierarchies and its changes, and shows a
// status or kind the workspace does not know as the API wrote it; a bare
// page offers nothing.
func TestProfitCtrDocumentShows(t *testing.T) {
	got := markup(t, profitCtrDocumentPage(profitCtrPageOf(true)))
	for _, want := range []string{`id="profitctr-pending"`, `href="/center-changes/c1"`, `href="/approvals"`, `href="/profit-centers/1/redate"`,
		`href="/profit-centers/1/lock"`, `href="/segments/s1"`, `href="/hierarchies/h1"`, `href="/profit-centers/1/edit"`, "ROOT Root › LEAF Leaf",
		"split", "odd", `href="/profit-centers/1?paths_page=t"`, `href="/profit-centers/1?changes_page=t"`, "Your request waits for approval"} {
		if !strings.Contains(got, want) {
			t.Errorf("the profit center's page: got no %q in %s", want, got)
		}
	}
	plain := markup(t, profitCtrDocumentPage(profitCtrPageOf(false)))
	for _, barred := range []string{`href="/profit-centers/1/`, "profitctr-pending", `href="/segments/`} {
		if strings.Contains(plain, barred) {
			t.Errorf("a bare page: got %q, want nothing", barred)
		}
	}
}

// TestProfitCtrPaths: a form's, a segment's and the lists' addresses,
// empty filters left out.
func TestProfitCtrPaths(t *testing.T) {
	for got, want := range map[string]string{
		ProfitCenterFormPath("1", ProfitCtrLock):                                "/profit-centers/1/lock",
		SegmentEditPath("s1"):                                                   "/segments/s1/edit",
		ProfitCentersFor(url.Values{FieldStatus: {"all"}, FieldCompany: {""}}):  "/profit-centers?status=all",
		SegmentsFor(url.Values{FieldProfitCtrCode: {"SEG1"}, FieldPage: {"t"}}): "/segments?code=SEG1&page=t",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := ProfitCtrTitleOf(ProfitCtrMove); got != i18n.ProfitCtrMoveTitle {
		t.Errorf("a form's title: got %q, want the move's", got)
	}
}
