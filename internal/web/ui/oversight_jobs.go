package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// oversightPollSeconds is how often a waiting job's or export's page asks
// for its status.
const oversightPollSeconds = 2

// oversightTones are the tones of the jobs' and the exports' statuses the
// workspace knows; any other status the API adds is shown by its word,
// neutral.
var oversightTones = map[string]string{"queued": ds.Info, "running": ds.Info, "succeeded": ds.Success, "completed": ds.Success,
	"failed": ds.Danger, "cancelled": ds.Neutral}

// oversightStatus is a job's or an export's status in its words.
func oversightStatus(l Label) ds.Tag {
	tone, ok := oversightTones[l.Raw]
	if !ok {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// oversightKind is a job's kind: its words over the API's code, or the
// code alone where the workspace has no words for it.
func oversightKind(l Label) templ.Component {
	if l.Key == "" {
		return ds.Code(l.Raw)
	}
	return ds.Group(labelMsg(l), ds.Note{Body: ds.Code(l.Raw), Muted: true})
}

// oversightProgress is a job's progress: the units done, of the total
// once the job knows it.
func oversightProgress(done int64, total *int64) templ.Component {
	if total == nil {
		return number(done)
	}
	return ds.M(i18n.OversightProgressOf, done, *total)
}

// OversightJobs is the jobs' list on the list template: newest first, by
// status and kind, each linked to its page.
func OversightJobs(s Shell, l OversightJobList) templ.Component {
	return Screen(s, oversightJobsPage(l))
}

// oversightJobsPage fills the list.
func oversightJobsPage(l OversightJobList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.OversightJobsTitle), Sub: ds.M(i18n.OversightJobsLead), Tabs: statusTabs(i18n.OversightJobTabs, l.Tabs)}
	bar := ds.FilterBar{Action: OversightJobsPath, Clear: OversightJobsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
		Fields: []ds.Field{{Kind: ds.TextField, ID: "oversight-filter-kind", Name: FieldOversightKind, Label: ds.M(i18n.OversightJobKind),
			Value: l.Kind, Code: true, Placeholder: ds.Raw("payments.propose")}}}
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.OversightJobsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = oversightJobsTable(l)
	}
	return p
}

// oversightJobsTable is a page of jobs; empty, it says what starts one.
func oversightJobsTable(l OversightJobList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.OversightJobsTitle),
		Columns: columns([]i18n.Key{i18n.OversightJobStarted, i18n.OversightJobKind, i18n.OversightJobStatus, i18n.OversightJobProgress,
			i18n.OversightJobStartedBy}, i18n.OversightJobProgress),
		Empty:      ds.Empty{Icon: "hourglass", Title: ds.M(i18n.OversightJobsEmpty), Body: ds.M(i18n.OversightJobsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Started), oversightKind(r.Kind),
			oversightStatus(r.Status), oversightProgress(r.Done, r.Total), principal(r.By)}})
	}
	return t
}

// OversightJob is a job's page on the document template: its
// cancellation first while it runs, then where it stands, what it left
// and its record.
func OversightJob(s Shell, d OversightJobPage) templ.Component {
	return Screen(s, oversightJobDocument(d))
}

// oversightJobDocument fills the document.
func oversightJobDocument(d OversightJobPage) ds.DocumentPage {
	title := ds.M(i18n.OversightJobTitle)
	notices := oversightNotices(d.Notice, d.Refusal, d.Error)
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OversightJobsTitle), Href: OversightJobsPath}, {Label: title}},
			Title:      title, Sub: labelMsg(d.Kind), Status: oversightStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OversightJobKind), Value: ds.Code(d.Kind.Raw)},
				{Label: ds.M(i18n.OversightJobStartedBy), Value: principal(d.By)}, {Label: ds.M(i18n.OversightJobStarted), Value: ds.DateTime(d.Started)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(oversightJobCards(d)...),
	}
	if d.Exports != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.OversightToEvidence), Href: d.Exports, Icon: "shield-checkmark"}
	}
	return p
}

// oversightJobCards are the page's sections: the cancellation and the
// status while the job runs, what it left once it has ended, and its
// record.
func oversightJobCards(d OversightJobPage) []templ.Component {
	var cards []templ.Component
	if d.Cancel != nil {
		cards = append(cards, ds.ActionForm{ID: "oversight-cancel", Action: d.Cancel.Action, CSRF: d.Cancel.CSRF,
			Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: d.Cancel.Key}}, Title: ds.M(i18n.OversightCancelTitle),
			Help: ds.M(i18n.OversightCancelHelp), Submit: ds.Button{Label: ds.M(i18n.OversightCancelButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "oversight-cancel-button"}}})
	}
	if d.Running {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightJobWaitingTitle), Body: ds.Group(
			ds.Live{Get: OversightJobStatusPath(d.ID), Every: oversightPollSeconds, Status: true, Body: OversightJobStatus(d)},
			ds.Note{Body: ds.M(i18n.OversightAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.OversightRefresh), Href: OversightJobPath(d.ID), Standalone: true}})
	}
	if d.Chain != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightChainTitle), Body: oversightChainFacts(*d.Chain)})
	}
	if len(d.Result) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightResultTitle), Body: oversightResult(d.Result)})
	}
	return append(cards, ds.Card{Title: ds.M(i18n.OversightRecordTitle), Body: oversightJobRecord(d)})
}

// OversightJobStatus is a running job's status and progress, as its page
// asks for it.
func OversightJobStatus(d OversightJobPage) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OversightJobStatus), Value: oversightStatus(d.Status)},
		{Label: ds.M(i18n.OversightJobProgress), Value: oversightProgress(d.Done, d.Total)}}}
}

// oversightJobRecord is the job's record: its progress, the resource it
// works on as the API names it, and its last change.
func oversightJobRecord(d OversightJobPage) ds.Facts {
	resource := templ.Component(none)
	if d.Resource != "" {
		resource = ds.Code(d.Resource)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OversightJobProgress), Value: oversightProgress(d.Done, d.Total)},
		{Label: ds.M(i18n.OversightJobResource), Value: resource}, {Label: ds.M(i18n.OversightJobID), Value: ds.Code(d.ID)},
		{Label: ds.M(i18n.OversightJobUpdated), Value: ds.DateTime(d.Updated)}, {Label: ds.M(i18n.OversightJobUpdatedBy), Value: principal(d.UpdatedBy)}}}
}

// oversightNotices are a page's notices: what was just done, the API's
// refusal of what was asked, and why the job or the export failed.
func oversightNotices(done i18n.Key, refused, failed *Refusal) []templ.Component {
	var out []templ.Component
	if done != "" {
		out = append(out, ds.Message{Tone: ds.Success, ID: "oversight-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(done)})
	}
	for _, r := range []*Refusal{refused, failed} {
		if r != nil {
			out = append(out, RefusalMessage(*r))
		}
	}
	return out
}

// oversightChainFacts are a check of the audit chain: whether it
// verified, how far, how much it checked, and where it broke.
func oversightChainFacts(c OversightChain) ds.Facts {
	verdict := ds.Tag{Label: ds.M(i18n.OversightChainVerified), Tone: ds.Success}
	if !c.Verified {
		verdict = ds.Tag{Label: ds.M(i18n.OversightChainBroken), Tone: ds.Danger}
	}
	broken := templ.Component(none)
	if c.FirstBroken != nil {
		broken = number(*c.FirstBroken)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OversightChainResult), Value: verdict},
		{Label: ds.M(i18n.OversightChainLastSeq), Value: number(c.LastSeq)}, {Label: ds.M(i18n.OversightChainChecked), Value: number(c.Checked)},
		{Label: ds.M(i18n.OversightChainAnchors), Value: number(c.Anchors)}, {Label: ds.M(i18n.OversightChainFirstBroken), Value: broken}}}
}

// oversightResult is a job's result as the API wrote it, member by
// member, the values as data.
func oversightResult(rows []OversightResult) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.OversightResultTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.OversightResultName, i18n.OversightResultValue})}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Name), ds.Excerpt(r.Value)}})
	}
	return t
}
