package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// approvalComponents are the approvals' screens (T73d, T73d2) and their
// parts, with the variants their branches need.
func approvalComponents() map[string]templ.Component {
	object := &ObjectSummary{Rows: []Row{{Key: i18n.SummaryNumber, Value: ds.Code("1")}}, Link: "/invoices/1", LinkText: i18n.ObjectOpenInvoice}
	filters := ApprovalFilters{View: ViewAll, Clear: "/approvals?view=all",
		Statuses: []LabelOption{{Value: "pending", Label: Label{Key: i18n.StatusPending}, Selected: true}},
		Kinds:    []LabelOption{{Value: "new_kind", Label: Label{Raw: "new_kind"}}}}
	withdraw := DecideForms{Action: "/approvals/1", CSRF: "c", ETag: `"1"`, WithdrawKey: "k3", Withdrawal: "x", WithdrawError: i18n.WithdrawReasonNeeded}
	return map[string]templ.Component{
		"Inbox":           Inbox(signedIn(), inboxFull()),
		"inbox empty":     inboxPage(InboxPage{}),
		"inbox refused":   inboxPage(InboxPage{Refusal: &Refusal{Title: i18n.InboxRefusedTitle, Message: i18n.ProblemPermission, Code: "identity.permission_missing"}}),
		"inbox last page": inboxPage(InboxPage{Approvals: []Approval{approval(false)}}),
		"inbox mine":      inboxPage(InboxPage{View: ViewMine, Approvals: []Approval{approval(false)}}),
		"inbox all":       inboxPage(InboxPage{View: ViewAll, Filters: filters}),
		"inbox table":     inboxTable(InboxPage{Approvals: []Approval{{Path: "/approvals/2", Title: "t", Kind: Label{Raw: "new_kind"}}}}),
		"inbox tabs":      statusTabs(i18n.ApprovalsViewsNav, []StatusTab{{Label: i18n.TabDecide, Path: "/approvals", Current: true}, {Label: i18n.TabMine, Path: "/approvals?view=mine"}}),
		"inbox filters":   approvalFilters(filters),
		"filters plain":   approvalFilters(ApprovalFilters{Clear: "/approvals", Kinds: []LabelOption{{Value: "requisition", Label: Label{Key: i18n.ObjectRequisition}}}}),
		"StatusTag":       StatusTag(Label{Key: i18n.StatusApproved}),
		"status raw":      StatusTag(Label{Raw: "on_hold"}),
		"Request":         Request(signedIn(), requestPage(true)),
		"request own":     requestDocument(ownRequest()),
		"request unsent":  requestDocument(RequestPage{Approval: approval(false), Why: i18n.DecideClosed, Unsent: "x"}),
		"request closed":  requestDocument(requestPage(false)),
		"object":          objectCard(RequestPage{Approval: approval(false), Object: object}),
		"object no link":  objectCard(RequestPage{Approval: approval(false), Object: &ObjectSummary{}}),
		"object refused":  objectCard(RequestPage{Approval: approval(false), ObjectRefusal: new(refusal())}),
		"object note":     objectCard(RequestPage{Approval: approval(false), ObjectNote: i18n.ObjectHidden}),
		"approve form":    approveForm(forms()),
		"reject form":     rejectForm(forms()),
		"withdraw form":   withdrawForm(withdraw),
		"decision panel":  decisionPanel(RequestPage{Approval: Approval{Step: 2, StepCount: 2}, Why: i18n.DecideNotYours, Withdraw: &withdraw}),
		"panel by role":   decisionPanel(RequestPage{Approval: Approval{Step: 1, StepCount: 1, Role: "Treasurer"}, Why: i18n.DecideOwn}),
		"inbox by role":   inboxTable(InboxPage{Approvals: []Approval{{Path: "/approvals/3", Title: "t", Status: Label{Raw: "pending"}, Role: "Treasurer"}}}),
		"steps by role": requestTimeline(RequestPage{Steps: []Step{{No: 1, Required: 1, Approvals: 1, Role: "Approver"},
			{No: 2, Required: 2, Current: true, Role: "Treasurer", Holders: &Holders{Names: []Name{{Text: "Ann"}, {Text: "Bo"}}, More: true}},
			{No: 3, Required: 1, Inactive: true, Role: "Old"}, {No: 4, Required: 1, Holders: &Holders{}}}}),
		"request history": requestTimeline(RequestPage{Steps: []Step{{No: 1, Required: 1, Approvals: 1}, {No: 2, Required: 2, Approvals: 1, Current: true}, {No: 3, Required: 1}},
			Decisions: []Decision{{Label: Label{Key: i18n.StatusRejected}, By: Name{Text: "B"}, At: day, Comment: "No"}, {Label: Label{Key: i18n.StatusApproved}, At: day},
				{Label: Label{Key: i18n.StatusCancelled}, By: Name{Text: "Matcher", Agent: true}, At: day}}}),
	}
}

// markup is the component's markup.
func markup(t *testing.T, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestStatusTone: a status's tone; its word says it too.
func TestStatusTone(t *testing.T) {
	for k, want := range map[i18n.Key]string{i18n.StatusApproved: ds.Success, i18n.StatusRejected: ds.Danger, i18n.StatusCancelled: ds.Neutral,
		i18n.StatusPending: ds.Info, "": ds.Neutral} {
		if got := statusTone(Label{Key: k}); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
}

// formFields are a form's fields by name in their order, each with its
// value.
func formFields(form *html.Node) (names []string, values map[string]string) {
	values = map[string]string{}
	walkAll(form, func(n *html.Node) {
		if name, ok := attr(n, "name"); ok && (n.Data == "input" || n.Data == "textarea" || n.Data == "select") {
			names = append(names, name)
			values[name], _ = attr(n, "value")
		}
	})
	return names, values
}

// TestDecisionForms: each of a request's forms posts to its own verb the
// CSRF token, the request's ETag as If-Match and its own idempotency key,
// in that order, then the comment; a comment in error names its helper
// text and error and is marked invalid.
func TestDecisionForms(t *testing.T) {
	f := forms()
	f.WithdrawKey = "k3"
	for verb, tc := range map[string]struct {
		form ds.ActionForm
		key  string
	}{VerbApprove: {approveForm(f), "k1"}, VerbReject: {rejectForm(f), "k2"}, VerbWithdraw: {withdrawForm(f), "k3"}} {
		t.Run(verb, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != "/approvals/1/"+verb {
				t.Errorf("action: got %q, want the request's %s", got, verb)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got, want := strings.Join(names, " "), "csrf_token if_match idempotency_key comment"; got != want {
				t.Errorf("fields: got %q, want %q", got, want)
			}
			for name, want := range map[string]string{CSRFField: "c", FieldIfMatch: `"1"`, FieldIdempotency: tc.key} {
				if got := values[name]; got != want {
					t.Errorf("%s: got %q, want %q", name, got, want)
				}
			}
		})
	}
	ta := find(parse(t, locale(t), rejectForm(f)), "textarea")
	for key, want := range map[string]string{"id": "reject-reason", "name": "comment", "aria-describedby": "reject-reason-help reject-reason-error", "aria-invalid": "true"} {
		if got, _ := attr(ta, key); got != want {
			t.Errorf("textarea %s: got %q, want %q", key, got, want)
		}
	}
}

// TestRequestData: what another party wrote on a request (its title, a
// decision's comment, the name of who decided) is escaped text in which
// htmx reads no attribute and that is never translated; one primary
// button is on the page.
func TestRequestData(t *testing.T) {
	rp := requestPage(true)
	rp.Title = `<a hx-get="/x">Pay now</a>`
	rp.Decisions = []Decision{{Label: Label{Key: i18n.StatusRejected}, By: Name{Text: "<b>B</b>"}, At: day, Comment: "<i>No</i>"}}
	got := markup(t, requestDocument(rp))
	for _, want := range []string{`<bdi class="erp-data" translate="no" hx-disable>&lt;a hx-get=&#34;/x&#34;&gt;Pay now&lt;/a&gt;</bdi>`,
		`<b translate="no" hx-disable>&lt;b&gt;B&lt;/b&gt;</b>`, `<blockquote translate="no" hx-disable>&lt;i&gt;No&lt;/i&gt;</blockquote>`} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want one", n)
	}
	inbox := markup(t, inboxPage(InboxPage{Approvals: []Approval{{Path: "/approvals/1", Title: `<a hx-get="/x">Pay now</a>`}}}))
	if !strings.Contains(inbox, `hx-disable>&lt;a hx-get`) || strings.Contains(inbox, `<a hx-get`) {
		t.Errorf("inbox: got %q, want the title escaped inside hx-disable", inbox)
	}
}
