package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Inbox is one of the person's lists of approval requests (ADR-0052 §2,
// T73d, T73d2) on the list template: those they may decide now, those
// they asked for, or all they may see, as tabs; the API's own filters as
// a plain GET form, so a filtered list is an address to keep or share;
// and each request with its object's kind, status, amount, requester and
// step, linked to its page, where it is decided.
func Inbox(s Shell, in InboxPage) templ.Component {
	return Screen(s, inboxPage(in))
}

// inboxPage fills the list.
func inboxPage(in InboxPage) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(ViewTitle(in.View)), Sub: ds.M(leadText(in.View)), Tabs: approvalTabs(in.Tabs)},
		Notice:  inboxNotices(in),
		Filters: approvalFilters(in.Filters),
	}
	if in.Refusal == nil {
		p.Table = inboxTable(in)
	}
	return p
}

// inboxNotices are what the list says first: a decision just recorded,
// the permissions a segregation-of-duties rule bars, and the API's
// refusal to list the requests.
func inboxNotices(in InboxPage) templ.Component {
	var notices []templ.Component
	if in.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "inbox-done", Title: ds.M(i18n.InboxDoneTitle), Body: ds.M(in.Done)})
	}
	if len(in.Barred) > 0 {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "inbox-barred", Title: ds.M(i18n.InboxBarredTitle),
			Body: barred(i18n.InboxBarredBody, in.Barred)})
	}
	if in.Refusal != nil {
		notices = append(notices, RefusalMessage(*in.Refusal))
	}
	return noticeGroup(notices)
}

// noticeGroup is a page's messages in its notice's place; none is nothing.
func noticeGroup(notices []templ.Component) templ.Component {
	if len(notices) == 0 {
		return nil
	}
	return ds.Group(notices...)
}

// barred is the message that a segregation-of-duties rule bars
// permissions, and those permissions as codes.
func barred(message i18n.Key, permissions []string) templ.Component {
	out := []templ.Component{ds.M(message)}
	for _, p := range permissions {
		out = append(out, ds.Value(" "), ds.Code(p))
	}
	return ds.Group(out...)
}

// approvalTabs are the approvals' lists, the current one marked.
func approvalTabs(tabs []StatusTab) ds.Tabs {
	out := ds.Tabs{Label: ds.M(i18n.ApprovalsViewsNav)}
	for _, t := range tabs {
		out.Items = append(out.Items, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// approvalFilters are a list's filters: the status, on every list but the
// inbox, and the kind of object; the list itself travels as it is, and
// the filters chosen can be cleared.
func approvalFilters(f ApprovalFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ApprovalsPath}
	if f.View != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldView, Value: f.View}}
	}
	if f.Statuses != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-status", Name: FieldStatus, Label: ds.M(i18n.ApprovalsFilterStatus),
			Options: labelOptions(i18n.ApprovalsFilterAnyStatus, f.Statuses)})
	}
	bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-kind", Name: FieldObjectKind, Label: ds.M(i18n.ApprovalsFilterKind),
		Options: labelOptions(i18n.ApprovalsFilterAnyKind, f.Kinds)})
	if chosen(f.Statuses) || chosen(f.Kinds) {
		bar.Clear = f.Clear
	}
	return bar
}

// labelOptions are a select's choices of catalog texts, the first one
// none (any).
func labelOptions(none i18n.Key, in []LabelOption) []ds.Option {
	out := []ds.Option{{Label: ds.M(none)}}
	for _, o := range in {
		out = append(out, ds.Option{Value: o.Value, Label: labelMsg(o.Label), Selected: o.Selected})
	}
	return out
}

// chosen reports whether one of the options is chosen.
func chosen(options []LabelOption) bool {
	for _, o := range options {
		if o.Selected {
			return true
		}
	}
	return false
}

// inboxTable is a list's requests, a page at a time. A request's title
// is the API's, which an agent may have written: data, its link the
// workspace's own (ADR-0052 §7).
func inboxTable(in InboxPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(listText(in.View)),
		Columns: []ds.Column{{Label: ds.M(i18n.RequestTitle)}, {Label: ds.M(i18n.ApprovalKind)}, {Label: ds.M(i18n.ApprovalStatus)},
			{Label: ds.M(i18n.ApprovalAmount), Numeric: true}, {Label: ds.M(i18n.ApprovalRequester)}, {Label: ds.M(i18n.ApprovalRequested)},
			{Label: ds.M(i18n.RequestSteps)}},
		Empty:      ds.Empty{Icon: "clipboard-task", Title: ds.M(emptyText(in.View))},
		Pagination: ds.Pagination{Next: in.More},
	}
	for _, a := range in.Approvals {
		t.Rows = append(t.Rows, ds.Row{Href: a.Path, Cells: []templ.Component{
			ds.Data(a.Title), Labelled(a.Kind), StatusTag(a.Status), amountOrDash(a.Amount), principal(a.Requester), ds.Date(a.Requested.UTC()),
			ds.M(i18n.ApprovalStepOf, a.Step, a.StepCount),
		}})
	}
	return t
}

// StatusTag is a request's or a decision's status in words, as a tag.
func StatusTag(l Label) templ.Component {
	return ds.Tag{Label: labelMsg(l), Tone: statusTone(l)}
}

// statusTone is the tone of a request's or a decision's status; the word
// says it.
func statusTone(l Label) string {
	switch l.Key {
	case i18n.StatusApproved:
		return ds.Success
	case i18n.StatusRejected:
		return ds.Danger
	case i18n.StatusPending:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// Labelled is an open enumeration's value as a summary's value: the
// catalog's name for it, or the value as a code.
func Labelled(l Label) templ.Component {
	if l.Key == "" {
		return ds.Code(l.Raw)
	}
	return ds.M(l.Key)
}

// moneyValue is an amount as the API gives it, written as the design
// system writes amounts.
func moneyValue(m Money) templ.Component { return ds.Money(m.Amount, m.Currency) }

// amountOrDash is the amount, or the dash where there is none.
func amountOrDash(m *Money) templ.Component {
	if m == nil {
		return ds.Data("")
	}
	return moneyValue(*m)
}

// principal is who someone is, by name; an agent carries the bot.
func principal(n Name) templ.Component { return ds.Principal{Name: n.Text, Agent: n.Agent} }

// facts are a summary's rows as a list of labelled values.
func facts(rows []Row) ds.Facts {
	out := ds.Facts{Rows: true}
	for _, r := range rows {
		out.Items = append(out.Items, ds.Fact{Label: ds.M(r.Key), Value: r.Value})
	}
	return out
}
