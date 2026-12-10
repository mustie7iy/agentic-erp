package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// progressPollSeconds is how often a running operation's state is asked
// for again.
const progressPollSeconds = 2

// ProgressLink is where the run's operation is shown: a link, which htmx
// replaces with the progress section itself once the page loaded.
func ProgressLink(path string) templ.Component {
	return ds.Live{Get: path, Body: ds.Link{Label: ds.M(i18n.ProgressShow), Href: path, Standalone: true}}
}

// ProgressSection is the run's operation in the run's page: its state in
// a status region htmx asks again every two seconds while it runs, its
// cancellation, and the resumption of a release that stopped.
func ProgressSection(v ProgressView) templ.Component {
	return ds.Card{Title: ds.M(i18n.ProgressTitle), Body: progressBody(v)}
}

// ProgressPage is a run's operation as a page of its own, for a browser
// without htmx: refreshed by a link.
func ProgressPage(s Shell, v ProgressView) templ.Component {
	title := ds.M(i18n.ProgressPageTitle)
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: runCrumbs(v.Run, title), Title: title, Actions: ds.Button{Label: ds.M(i18n.ProgressRefresh), Href: v.Self}},
		Body:   ds.Card{Body: progressBody(v)}})
}

// progressBody is the operation's state in its status region, polled
// while it runs, then the person's cancellation of it or resumption of
// the release.
func progressBody(v ProgressView) templ.Component {
	var body []templ.Component
	if v.Refusal != nil {
		body = append(body, RefusalMessage(*v.Refusal))
	}
	if v.Running {
		body = append(body, ds.Live{Get: pollPath(v.Self, v.Shown), Every: progressPollSeconds, Status: true, Body: ProgressStatus(v)}, ds.Note{Body: ds.M(i18n.ProgressAuto), Muted: true})
	} else {
		body = append(body, ds.Live{Status: true, Body: ProgressStatus(v)})
	}
	if v.Cancel != nil {
		body = append(body, cancelFormView(*v.Cancel))
	}
	if v.Resume != nil {
		body = append(body, ds.Note{Body: ds.M(i18n.ResumeHint)}, runFormView(*v.Resume))
	}
	return ds.Group(body...)
}

// ProgressPoll is the operation's state while it runs, asked for again
// every two seconds.
func ProgressPoll(v ProgressView) templ.Component {
	return ds.Live{Get: pollPath(v.Self, v.Shown), Every: progressPollSeconds, Body: ProgressStatus(v)}.Part()
}

// ProgressStatus is the operation's state: what it does, how far it is,
// and why it stopped.
func ProgressStatus(v ProgressView) templ.Component {
	status := []templ.Component{ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ProgressKind), Value: labelMsg(v.Kind)},
		{Label: ds.M(i18n.ProgressState), Value: labelTag(v.Status, operationTone(v.Status))}}}}
	if v.Total != nil {
		status = append(status, ds.Progress{Label: ds.M(i18n.ProgressCount, v.Done, *v.Total), Done: v.Done, Total: *v.Total})
	} else {
		status = append(status, ds.Note{Body: ds.M(i18n.ProgressCountOnly, v.Done)})
	}
	if v.Error != nil {
		status = append(status, RefusalMessage(*v.Error))
	}
	return ds.Group(status...)
}

// cancelFormView cancels the running operation: the operation by id, the
// CSRF token and a fresh idempotency key.
func cancelFormView(f CancelForm) ds.ActionForm {
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Help: ds.M(i18n.CancelHint),
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldOperation, Value: f.Operation}},
		Submit: ds.Button{Label: ds.M(i18n.CancelButton), Submit: true, Attrs: templ.Attributes{"id": "cancel-operation"}}}
}
