package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ChangeRequests is the change requests' list (listChangeRequests): one
// status at a time as tabs, drafts first; each request with its title,
// author, base version, tier and when it was made, the latest first.
func ChangeRequests(s Shell, l ChangeReqList) templ.Component { return Screen(s, changeReqListPage(l)) }

// changeReqListPage fills the list: a new request is its primary action;
// a status that is not valid or the API's refusal takes the table's
// place.
func changeReqListPage(l ChangeReqList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ChangeReqTitle), Sub: ds.M(i18n.ChangeReqLead), Tabs: statusTabs(i18n.ChangeReqTabs, l.Tabs)}}
	p.Header.Actions = changeReqNewButton(l.New, i18n.ChangeReqNew)
	if p.Notice = changeReqListNotice(l.Invalid, l.Refusal, i18n.ChangeReqListRefused); p.Notice == nil {
		p.Table = changeReqTable(l)
	}
	return p
}

// changeReqNewButton is a list's primary action, the way to a new one,
// for a person who may make one (path not "").
func changeReqNewButton(path string, label i18n.Key) templ.Component {
	if path == "" {
		return nil
	}
	return ds.Button{Label: ds.M(label), Kind: ds.Primary, Icon: "add", Href: path}
}

// changeReqListNotice is what takes a list's table's place: a filter of
// no valid form, or the API's refusal; nil when the table is shown.
func changeReqListNotice(invalid bool, refusal *Refusal, title i18n.Key) templ.Component {
	switch {
	case invalid:
		return ds.Message{Tone: ds.Danger, Title: ds.M(title), Body: ds.M(i18n.FilterInvalid)}
	case refusal != nil:
		return RefusalMessage(*refusal)
	}
	return nil
}

// changeReqTable is a page of change requests, each leading to its page.
func changeReqTable(l ChangeReqList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqCaption),
		Columns: columns([]i18n.Key{i18n.ChangeReqNumber, i18n.ChangeReqTitleCol, i18n.ChangeReqAuthor, i18n.ChangeReqBase, i18n.ChangeReqTier,
			i18n.ChangeReqStatus, i18n.ChangeReqCreated}, i18n.ChangeReqBase, i18n.ChangeReqTier),
		Empty:      ds.Empty{Icon: "wrench", Title: ds.M(i18n.ChangeReqEmpty), Body: ds.M(i18n.ChangeReqEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Excerpt(r.Title), principal(r.Author), number(r.Base),
			changeReqTier(r.Tier), changeReqStatusTag(r.Status, r.State), ds.Date(r.Created)}})
	}
	return t
}

// changeReqTones are the tones of a change request's status.
var changeReqTones = map[string]string{"draft": ds.Neutral, "validating": ds.Info, "invalid": ds.Danger, "awaiting_evidence": ds.Warning,
	"pending_approval": ds.Warning, "approved": ds.Info, "active": ds.Success, "rejected": ds.Danger, "withdrawn": ds.Neutral}

// changeReqStatusTag is a status in its words, with its tone.
func changeReqStatusTag(l Label, state string) ds.Tag {
	tone := changeReqTones[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// changeReqTier is a risk tier, the dash before submission computes it.
func changeReqTier(tier int32) templ.Component {
	if tier < 1 {
		return none
	}
	return number(tier)
}

// ChangeRequest is a change request's page (getChangeRequest): what was
// just done or the API's refusal first, with the fields the API named;
// the actions the person may take; its facts, the differences its
// submission computed, the evidence recorded, the notes for reviewers
// and the proposed document, read only.
func ChangeRequest(s Shell, cp ChangeReqPage) templ.Component {
	return Screen(s, changeReqDocument(cp))
}

// changeReqDocument fills the document.
func changeReqDocument(cp ChangeReqPage) ds.DocumentPage {
	body := []templ.Component{changeReqDecisions(cp),
		ds.Card{Title: ds.M(i18n.ChangeReqFactsTitle), Body: ds.Facts{Rows: true, Items: changeReqFacts(cp)}},
		ds.Card{Title: ds.M(i18n.ChangeReqItemsTitle), Body: changeReqItems(cp.Items)},
		ds.Card{Title: ds.M(i18n.ChangeReqEvidenceTitle), Body: changeReqEvidence(cp.Evidence)}}
	if len(cp.Notes) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.ChangeReqNotesTitle), Body: changeReqNotes(cp.Notes)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.ChangeReqDocumentTitle), Body: ds.Accordion{{Summary: ds.M(i18n.ChangeReqDocumentShow),
		Body: ds.Field{Kind: ds.TextAreaField, ID: "changereq-document", Label: ds.M(i18n.ChangeReqProposed), Value: cp.Document, ReadOnly: true,
			Code: true, Wide: true, Attrs: templ.Attributes{"rows": "16", "translate": "no", "spellcheck": "false"}}}}})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ChangeReqTitle), Href: ChangeRequestsPath}, {Label: ds.Raw(cp.Number)}},
			Title:      ds.M(i18n.ChangeReqOne), Code: cp.Number, Status: changeReqStatusTag(cp.Status, cp.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ChangeReqTitleCol), Value: ds.Data(cp.Title)}}},
		},
		Notice: changeReqNotice(cp),
		Body:   ds.Group(body...),
	}
}

// changeReqDone are the notices of what was just done.
var changeReqDone = map[string]i18n.Key{"created": i18n.ChangeReqDoneCreated, "updated": i18n.ChangeReqDoneUpdated,
	"submitted": i18n.ChangeReqDoneSubmitted, "withdrawn": i18n.ChangeReqDoneWithdrawn, "activated": i18n.ChangeReqDoneActivated,
	"simulating": i18n.ChangeReqDoneSimulating}

// changeReqNotice is what was just done, or the API's refusal with the
// fields of the proposal it named.
func changeReqNotice(cp ChangeReqPage) templ.Component {
	parts := []templ.Component{}
	if n := journalNotice("changereq-done", changeReqDone[cp.Done], cp.Refusal); n != nil {
		parts = append(parts, n)
	}
	if len(cp.Findings) > 0 {
		parts = append(parts, changeReqFindings(cp.Findings))
	}
	if len(parts) == 0 {
		return nil
	}
	return ds.Group(parts...)
}

// changeReqFindings are the fields of the proposal the API refused, each
// by its path, its code and the API's words.
func changeReqFindings(findings []ChangeReqFinding) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqFindingsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ChangeReqPath, i18n.ChangeReqCode, i18n.ChangeReqMessage})}
	for _, f := range findings {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(f.Path), ds.Code(f.Code), ds.Excerpt(f.Message)}})
	}
	return t
}

// changeReqDecisions are the actions the person may take: simulate and
// submit a draft, withdraw a request not yet decided (a danger, with its
// reason), activate an approved one (a danger: the configuration changes
// for every company); the edit form's link besides.
func changeReqDecisions(cp ChangeReqPage) templ.Component {
	d := ds.Decisions{Label: ds.M(i18n.ChangeReqActions)}
	if a := cp.Submit; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "changereq-submit", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.ChangeReqSubmitHint), Submit: ds.Button{Label: ds.M(i18n.ChangeReqSubmitButton), Kind: ds.Primary,
				Attrs: templ.Attributes{"id": "changereq-submit-button"}}})
	}
	if a := cp.Simulate; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "changereq-simulate", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.ChangeReqSimulateHint), Submit: ds.Button{Label: ds.M(i18n.ChangeReqSimulateButton),
				Attrs: templ.Attributes{"id": "changereq-simulate-button"}}})
	}
	if a := cp.Activate; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "changereq-activate", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.ChangeReqActivateTitle), Help: ds.M(i18n.ChangeReqActivateHint), Submit: ds.Button{Label: ds.M(i18n.ChangeReqActivateButton),
				Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "changereq-activate-button"}}})
	}
	if a := cp.Withdraw; a != nil {
		reason := ds.Field{Kind: ds.TextAreaField, ID: "changereq-reason", Name: FieldChangeReqReason, Label: ds.M(i18n.ChangeReqReason),
			Help: ds.M(i18n.ActionReasonHint), Value: cp.Reason, Required: true, Attrs: templ.Attributes{"maxlength": "2000"}}
		if cp.ReasonError {
			reason.Error = ds.M(i18n.ChangeReqReasonNeeded)
		}
		d.Forms = append(d.Forms, ds.ActionForm{ID: "changereq-withdraw", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.ChangeReqWithdrawHint), Fields: []ds.Field{reason}, Submit: ds.Button{Label: ds.M(i18n.ChangeReqWithdrawButton),
				Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "changereq-withdraw-button"}}})
	}
	links := ds.Group(journalLinks(journalLink{cp.Edit, i18n.ChangeReqEditLink}, journalLink{cp.Approval, i18n.ChangeReqApprovalLink})...)
	return ds.Group(d, links)
}

// changeReqFacts are the request's facts: its rationale, author, base
// version, tier, the version its activation made, and when it was made
// and last changed.
func changeReqFacts(cp ChangeReqPage) []ds.Fact {
	activated := templ.Component(none)
	if cp.Activated > 0 {
		activated = number(cp.Activated)
	}
	return []ds.Fact{{Label: ds.M(i18n.ChangeReqRationale), Value: ds.Data(cp.Rationale)}, {Label: ds.M(i18n.ChangeReqAuthor), Value: principal(cp.Author)},
		{Label: ds.M(i18n.ChangeReqBase), Value: number(cp.Base)}, {Label: ds.M(i18n.ChangeReqTier), Value: changeReqTier(cp.Tier)},
		{Label: ds.M(i18n.ChangeReqActivated), Value: activated}, {Label: ds.M(i18n.ChangeReqCreated), Value: ds.DateTime(cp.Created)},
		{Label: ds.M(i18n.ChangeReqUpdated), Value: ds.DateTime(cp.Updated)}}
}

// changeReqItems are the differences the submission computed, each
// setting's path with its old and new values as JSON text, as the API
// wrote them.
func changeReqItems(items []ChangeReqItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ChangeReqItemNo, i18n.ChangeReqPath, i18n.ChangeReqOld, i18n.ChangeReqNewValue, i18n.ChangeReqTier},
			i18n.ChangeReqItemNo, i18n.ChangeReqTier),
		Empty: ds.Empty{Icon: "wrench", Title: ds.M(i18n.ChangeReqItemsNone), Body: ds.M(i18n.ChangeReqItemsNoneHint)}}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Code(it.Path), changeReqValue(it.Old), changeReqValue(it.New),
			number(it.Tier)}})
	}
	return t
}

// changeReqValue is a setting's value as JSON text, cut to two lines with
// the whole as its title; the dash where there is none.
func changeReqValue(v string) templ.Component {
	if v == "" {
		return none
	}
	return ds.Excerpt(v)
}

// changeReqEvidence is the evidence recorded: its kind, whether it
// passed, its summary, when and by whom.
func changeReqEvidence(evidence []ChangeReqEvidence) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqEvidenceTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ChangeReqEvidenceKind, i18n.ChangeReqEvidenceResult, i18n.ChangeReqSummary, i18n.ChangeReqRecorded,
			i18n.ChangeReqRecordedBy}),
		Empty: ds.Empty{Icon: "beaker", Title: ds.M(i18n.ChangeReqEvidenceNone), Body: ds.M(i18n.ChangeReqEvidenceNoneHint)}}
	for _, e := range evidence {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(e.Kind), changeReqCheck(e.Passed), ds.Excerpt(e.Summary),
			ds.DateTime(e.Recorded), principal(e.By)}})
	}
	return t
}

// changeReqCheck is whether a check passed, in words with its tone.
func changeReqCheck(passed bool) ds.Tag {
	if passed {
		return ds.Tag{Label: ds.M(i18n.ChangeReqWentOK), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.ChangeReqFailed), Tone: ds.Danger}
}

// changeReqNotes are what reviewers should look at in a generated
// proposal.
func changeReqNotes(notes []ChangeReqNote) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqNotesTitle), Density: "compact", Columns: columns([]i18n.Key{i18n.ChangeReqPath, i18n.ChangeReqMessage})}
	for _, n := range notes {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(n.Path), ds.Excerpt(n.Message)}})
	}
	return t
}

// ChangeReqSimulationPage is a simulation's progress: its status, asked
// for again every two seconds while it runs (a live region), then its
// outcome: a draft's preview passed or failed with its summary, or the
// evidence recorded on the request; the problem that failed it.
func ChangeReqSimulationPage(s Shell, v ChangeReqSimulation) templ.Component {
	return Screen(s, changeReqSimulationDocument(v))
}

// changeReqPollSeconds is how often a running simulation's page asks for
// its status.
const changeReqPollSeconds = 2

// changeReqSimulationDocument fills the document.
func changeReqSimulationDocument(v ChangeReqSimulation) ds.DocumentPage {
	back := ChangeRequestPath(v.ID)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ChangeReqTitle), Href: ChangeRequestsPath}, {Label: ds.Raw(v.Number), Href: back},
		{Label: ds.M(i18n.ChangeReqSimulationTitle)}}, Title: ds.M(i18n.ChangeReqSimulationTitle), Code: v.Number}
	if v.Refusal != nil {
		return ds.DocumentPage{Header: header, Notice: RefusalMessage(*v.Refusal)}
	}
	var notice templ.Component
	if v.Error != nil {
		notice = RefusalMessage(*v.Error)
	}
	foot := ds.Link{Label: ds.M(i18n.ChangeReqBack), Href: back, Standalone: true}
	if v.Running {
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Card{Title: ds.M(i18n.ChangeReqSimulationWaiting), Body: ds.Group(
			ds.Live{Get: ChangeReqSimulationStatusPath(v.ID, v.Operation), Every: changeReqPollSeconds, Status: true, Body: ChangeReqSimulationStatus(v)},
			ds.Note{Body: ds.M(i18n.ChangeReqSimulationAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.ChangeReqSimulationRefresh), Href: ChangeReqSimulationPath(v.ID, v.Operation), Standalone: true}}}
	}
	body := []templ.Component{ChangeReqSimulationStatus(v)}
	if outcome := changeReqOutcome(v); outcome != nil {
		body = append(body, outcome)
	}
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Card{Title: ds.M(i18n.ChangeReqSimulationOutcome), Body: ds.Group(body...), Foot: foot}}
}

// ChangeReqSimulationStatus is a simulation's status, as its page asks
// for it.
func ChangeReqSimulationStatus(v ChangeReqSimulation) templ.Component {
	tone := map[string]string{"succeeded": ds.Success, "failed": ds.Danger, "cancelled": ds.Neutral}[v.State]
	if tone == "" {
		tone = ds.Info
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ChangeReqStatus), Value: labelTag(v.Status, tone)}}}
}

// changeReqOutcome is what a finished simulation found: a draft's
// preview, passed or not, with its summary; for a submitted request, that
// its evidence is on the request's page.
func changeReqOutcome(v ChangeReqSimulation) templ.Component {
	switch {
	case v.State != "succeeded":
		return nil
	case !v.Preview:
		return ds.Note{Body: ds.M(i18n.ChangeReqSimulationRecorded)}
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ChangeReqSimulationPreview), Value: changeReqCheck(v.Passed)},
		{Label: ds.M(i18n.ChangeReqSummary), Value: ds.Data(v.Summary)}}}
}
