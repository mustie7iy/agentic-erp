package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Request is one approval request (ADR-0052 §7) on the document
// template: its summary, its object as it says itself, the person's
// decision in the approval panel, one request at a time (approve with an
// optional comment, reject with a reason, or the requester's withdrawal),
// and its decisions and steps as the document's history.
func Request(s Shell, rp RequestPage) templ.Component {
	return Screen(s, requestDocument(rp))
}

// requestDocument fills the document. The request's title is the API's,
// which an agent may have written: data, beside the page's own title.
func requestDocument(rp RequestPage) ds.DocumentPage {
	panel := decisionPanel(rp)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JobApprovals), Href: ApprovalsPath}, {Label: ds.M(i18n.RequestTitle)}},
			Title:      ds.M(i18n.RequestTitle),
			Status:     ds.Group(ds.Data(rp.Title), StatusTag(rp.Status)),
			Facts:      requestFacts(rp.Approval),
		},
		Notice:   requestNotices(rp),
		Body:     objectCard(rp),
		Approval: &panel,
		Timeline: requestTimeline(rp),
		History:  ds.M(i18n.RequestHistory),
	}
}

// requestNotices are what the page says first: that an agent wrote the
// request, what became of a text kept across a sign-in, and the API's
// refusal of a decision.
func requestNotices(rp RequestPage) templ.Component {
	var notices []templ.Component
	if rp.Requester.Agent {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "request-agent", Body: ds.M(i18n.AgentText)})
	}
	if rp.Kept {
		notices = append(notices, ds.Message{ID: "request-kept", Title: ds.M(i18n.KeptTitle), Body: ds.M(i18n.KeptBody)})
	}
	if rp.Unsent != "" {
		// The text as the person wrote it: data.
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "request-unsent", Title: ds.M(i18n.UnsentTitle),
			Body: ds.Group(ds.M(i18n.UnsentBody), ds.Value(" "), ds.Data(rp.Unsent))})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	return noticeGroup(notices)
}

// requestFacts are a request's key facts.
func requestFacts(a Approval) ds.Facts {
	f := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ApprovalKind), Value: Labelled(a.Kind)}}}
	if a.Amount != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ApprovalAmount), Value: money(*a.Amount)})
	}
	f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ApprovalRequester), Value: principal(a.Requester)},
		ds.Fact{Label: ds.M(i18n.ApprovalRequested), Value: ds.Date(a.Requested.UTC())},
		ds.Fact{Label: ds.M(i18n.ApprovalObject), Value: ds.Code(a.ObjectID)})
	return f
}

// objectCard is the request's object as it says itself: its summary from
// its own operation, with its page in the workspace where there is one;
// the API's refusal to read it; or why there is none. Its values are
// another party's, so htmx reads nothing in them.
func objectCard(rp RequestPage) ds.Card {
	card := ds.Card{Title: labelMsg(rp.Kind)}
	switch {
	case rp.Object != nil:
		card.Body = ds.Inert(facts(rp.Object.Rows))
		if rp.Object.Link != "" {
			card.Foot = ds.Link{Label: ds.M(rp.Object.LinkText), Href: rp.Object.Link, Standalone: true}
		}
	case rp.ObjectRefusal != nil:
		card.Body = RefusalMessage(*rp.ObjectRefusal)
	default:
		card.Body = ds.M(rp.ObjectNote)
	}
	return card
}

// decisionPanel is the person's decision on the request: where it stands
// (its step, and the approvals that step has), its amount, and the forms
// to approve and to reject it, or why the person has none; and for the
// requester the withdrawal of their own pending request.
func decisionPanel(rp RequestPage) ds.Approval {
	panel := ds.Approval{Title: ds.M(i18n.DecideTitle), Requester: ds.M(i18n.RequestStepOfAny, rp.Step, rp.StepCount)}
	if rp.Role != "" {
		panel.Requester = ds.M(i18n.RequestStepOfRole, rp.Step, rp.StepCount, rp.Role)
	}
	for _, st := range rp.Steps {
		if st.Current {
			panel.Subject = ds.M(i18n.RequestStepCount, st.Approvals, st.Required)
		}
	}
	if rp.Amount != nil {
		amount := ds.Money(rp.Amount.Amount, rp.Amount.Currency)
		panel.Amount = &amount
	}
	var forms []templ.Component
	if rp.Decide != nil {
		forms = append(forms, approveForm(*rp.Decide), rejectForm(*rp.Decide))
	} else {
		forms = append(forms, ds.Message{ID: "decide-why", Body: ds.M(rp.Why)})
	}
	if rp.Withdraw != nil {
		forms = append(forms, withdrawForm(*rp.Withdraw))
	}
	panel.Actions = ds.Group(forms...)
	return panel
}

// commentField is a decision's comment or reason: its label, helper text
// and error, and what the person typed.
func commentField(id string, labelKey, hint i18n.Key, value string, err i18n.Key) ds.Field {
	f := ds.Field{Kind: ds.TextAreaField, ID: id, Name: FieldComment, Label: ds.M(labelKey), Help: ds.M(hint), Value: value}
	if err != "" {
		f.Error = ds.M(err)
	}
	return f
}

// approveForm approves the request, with an optional comment: the page's
// primary action.
func approveForm(f DecideForms) ds.ActionForm {
	return ds.ActionForm{Action: f.Action + "/" + VerbApprove, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.ApproveKey),
		Fields: []ds.Field{commentField("approve-comment", i18n.DecideComment, i18n.DecideCommentHint, f.Comment, f.CommentError)},
		Submit: ds.Button{Label: ds.M(i18n.DecideApprove), Kind: ds.Primary}}
}

// rejectForm rejects the request, with the reason it needs.
func rejectForm(f DecideForms) ds.ActionForm {
	return ds.ActionForm{Action: f.Action + "/" + VerbReject, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.RejectKey),
		Fields: []ds.Field{commentField("reject-reason", i18n.DecideReason, i18n.DecideReasonHint, f.Reason, f.ReasonError)},
		Submit: ds.Button{Label: ds.M(i18n.DecideReject)}}
}

// withdrawForm is the requester's withdrawal of their own pending
// request (cancelApprovalRequest), with the reason it needs.
func withdrawForm(f DecideForms) ds.ActionForm {
	return ds.ActionForm{Action: f.Action + "/" + VerbWithdraw, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.WithdrawKey),
		Title:  ds.M(i18n.WithdrawTitle),
		Fields: []ds.Field{commentField("withdraw-reason", i18n.WithdrawReason, i18n.WithdrawReasonHint, f.Withdrawal, f.WithdrawError)},
		Submit: ds.Button{Label: ds.M(i18n.WithdrawSubmit)}}
}

// requestTimeline is the request's history: the decisions recorded, each
// by whom and on which day with its comment as it was written, then its
// steps with the approvals each has of those it needs, the current one
// marked.
func requestTimeline(rp RequestPage) ds.Timeline {
	var t ds.Timeline
	for _, d := range rp.Decisions {
		t = append(t, decisionEvent(d))
	}
	if len(rp.Decisions) == 0 {
		t = append(t, ds.Event{What: ds.M(i18n.RequestNoDecision)})
	}
	for _, st := range rp.Steps {
		t = append(t, stepEvent(st))
	}
	return t
}

// decisionEvent is one decision. Its day alone, in UTC, as the lists show
// it: no screen states a time's zone yet.
func decisionEvent(d Decision) ds.Event {
	e := ds.Event{Tone: statusTone(d.Label), Who: ds.Raw(d.By.Text), Agent: d.By.Agent, Quote: ds.Raw(d.Comment),
		What: ds.Group(ds.Tag{Label: labelMsg(d.Label), Tone: statusTone(d.Label), Small: true}, ds.Value(" "), ds.Date(d.At.UTC()))}
	if d.By.Text == "" {
		e.Who = ds.M(i18n.NameUnknown)
	}
	switch d.Label.Key {
	case i18n.StatusApproved:
		e.Icon = "checkmark"
	case i18n.StatusRejected:
		e.Icon = "dismiss"
	default: // an escalation, a withdrawal: the tag says it, without a mark
	}
	return e
}

// stepEvent is one step, by the role that decides it: done, the current
// one with its role's holders when they were read, or still to come.
func stepEvent(st Step) ds.Event {
	what := []templ.Component{ds.M(i18n.RequestStepNo, st.No), ds.M(i18n.RequestSep), ds.M(i18n.RequestStepBy), ds.Value(" "), roleOf(st.Role),
		ds.M(i18n.RequestSep), ds.M(i18n.RequestStepCount, st.Approvals, st.Required)}
	if st.Inactive {
		what = append(what, ds.M(i18n.RequestSep), ds.M(i18n.RequestRoleInactive))
	}
	if st.Holders != nil {
		what = append(what, ds.M(i18n.RequestSep), holders(*st.Holders))
	}
	e := ds.Event{Tone: "pending", What: ds.Group(what...)}
	switch {
	case st.Current:
		e.Tone, e.Note = ds.Info, ds.M(i18n.RequestCurrent)
	case st.Approvals >= st.Required:
		e.Tone, e.Icon = ds.Success, "checkmark"
	}
	return e
}

// holders are the people who hold the current step's role today, by
// name, or that no one else does.
func holders(h Holders) templ.Component {
	if len(h.Names) == 0 && !h.More {
		return ds.M(i18n.RequestHeldByNone)
	}
	parts := []templ.Component{ds.M(i18n.RequestHeldBy), ds.Value(" ")}
	for i, n := range h.Names {
		if i > 0 {
			parts = append(parts, ds.M(i18n.RequestComma))
		}
		parts = append(parts, principal(n))
	}
	if h.More {
		parts = append(parts, ds.Value(" "), ds.M(i18n.RequestHeldMore))
	}
	return ds.Group(parts...)
}
