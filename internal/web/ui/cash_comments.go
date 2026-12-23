package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The comments on the forecast variance (ADR-0051 §11; lane scrcash, PO
// 2026-12-22): their list, newest first as the API orders it, a person's
// comment on a row of the variance, and one comment with, while the
// forecast agent's proposal waits, its acceptance and its rejection.

// The comments' addresses.
const (
	CashCommentsPath   = CashVariancePath + "/comments"
	NewCashCommentPath = CashCommentsPath + "/new"
)

// CashCommentPath is a comment's page.
func CashCommentPath(id string) string { return CashCommentsPath + "/" + id }

// CashCommentsFor is the comments' list with the query.
func CashCommentsFor(q url.Values) string { return listPath(CashCommentsPath, q) }

// The comments' verbs.
const (
	CommentAccept = "accept"
	CommentReject = "reject"
)

// CashCommentStatuses name where a comment stands.
var CashCommentStatuses = map[string]i18n.Key{"proposed": i18n.CashCommentProposed, "accepted": i18n.CashCommentAccepted,
	"rejected": i18n.CashCommentRejected}

// commentTone is the tone of a comment's status.
func commentTone(l Label) string {
	switch l.Key {
	case i18n.CashCommentAccepted:
		return ds.Success
	case i18n.CashCommentRejected:
		return ds.Danger
	case i18n.CashCommentProposed:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// CommentList is the comments' page: the statuses as tabs, the company
// filter and a page of comments.
type CommentList struct {
	Tabs      []StatusTab
	Companies []Option
	Status    string
	Variance  string
	CashState
	Rows []CommentRow
	More string
}

// CommentRow is a comment as the list shows it.
type CommentRow struct {
	Path       string
	Created    time.Time
	Company    string
	From, To   time.Time
	Lag        int32
	Item, Text string
	Status     Label
}

// CashComments are the comments on the forecast variance.
func CashComments(s Shell, l CommentList) templ.Component { return Screen(s, commentsPage(l)) }

// commentsPage fills the list.
func commentsPage(l CommentList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashVarianceTitle), Href: l.Variance},
		{Label: ds.M(i18n.CashCommentsTitle)}}, Title: ds.M(i18n.CashCommentsTitle), Sub: ds.M(i18n.CashCommentsLead),
		Tabs: statusTabs(i18n.CashCommentsTabs, l.Tabs)},
		Filters: companyFilter(CashCommentsPath, "comments-company", l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	if m := l.message(); m != nil {
		p.Notice = m
		return p
	}
	t := reportTable(i18n.CashCommentsTitle, i18n.CashCommentsEmpty, l.More, reportCol(i18n.CashCommentWritten), reportCol(i18n.CashCompany),
		reportCol(i18n.CashPeriod), reportNum(i18n.CashVarianceLag), reportCol(i18n.CashItem), reportCol(i18n.CashCommentText), reportCol(i18n.CashState))
	t.Empty = ds.Empty{Icon: "comment", Title: ds.M(i18n.CashCommentsEmpty), Body: ds.M(i18n.CashCommentsEmptyBody)}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Created), ds.Code(r.Company), commentPeriod(r.From, r.To),
			number(r.Lag), commentItem(r.Item), ds.Data(r.Text), labelTag(r.Status, commentTone(r.Status))}})
	}
	p.Table = t
	return p
}

// commentPeriod is a comment's period.
func commentPeriod(from, to time.Time) templ.Component {
	return ds.M(i18n.CashDayRange, from.Format(time.DateOnly), to.Format(time.DateOnly))
}

// commentItem is the row a comment explains: its item, or what no rule
// classifies.
func commentItem(item string) templ.Component {
	if item == "" {
		return ds.M(i18n.CashUnclassified)
	}
	return ds.Code(item)
}

// CommentForm is a person's comment on one row of the variance: the row
// as the variance's page named it (sent back as it came), the text, what
// is wrong with it and the API's refusal.
type CommentForm struct {
	Barred       bool
	CSRF, Key    string
	Company      string // the company's id
	CompanyName  string
	From, To     string
	Lag          string
	Item         string
	Unclassified bool
	Variance     string
	Text         string
	TextError    i18n.Key
	Refusal      *Refusal
}

// NewCashComment is the form of a person's comment.
func NewCashComment(s Shell, f CommentForm) templ.Component { return Screen(s, commentFormPage(f)) }

// commentFormPage fills the form page.
func commentFormPage(f CommentForm) templ.Component {
	back := f.Variance
	if back == "" {
		back = CashVariancePath
	}
	header := ds.PageHeader{Title: ds.M(i18n.CashCommentNewTitle), Sub: ds.M(i18n.CashCommentNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashVarianceTitle), Href: back}, {Label: ds.M(i18n.CashCommentNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.CashCommentBarredTitle, i18n.CashCommentBarred)
	}
	item := commentItem(f.Item)
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashCompany), Value: ds.Data(f.CompanyName)},
		{Label: ds.M(i18n.CashPeriod), Value: ds.M(i18n.CashDayRange, f.From, f.To)}, {Label: ds.M(i18n.CashVarianceLag), Value: ds.Code(f.Lag)},
		{Label: ds.M(i18n.CashItem), Value: item}}}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}, {Name: FieldFrom, Value: f.From},
		{Name: FieldTo, Value: f.To}, {Name: FieldLag, Value: f.Lag}, {Name: FieldItem, Value: f.Item},
		{Name: FieldUnclassified, Value: strconv.FormatBool(f.Unclassified)}}
	text := msgError(ds.Field{Kind: ds.TextAreaField, ID: "comment-text", Name: FieldComment, Label: ds.M(i18n.CashCommentText),
		Help: ds.M(i18n.CashCommentTextHelp), Value: f.Text, Required: true, Wide: true}, f.TextError)
	form := ds.Form{ID: "comment-form", Action: NewCashCommentPath, CSRF: f.CSRF, Hidden: hidden, Sections: []ds.Section{{Fields: []ds.Field{text}}},
		Actions: formActions(i18n.CashCommentSave, "comment-save", i18n.CashBack, back)}
	if f.TextError != "" {
		form.Errors = &ds.Message{ID: "comment-errors", Title: ds.M(i18n.CashFormErrors), Items: []ds.Link{{Label: ds.M(i18n.CashCommentText), Href: "#comment-text"}}}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// CommentPage is one comment: the row it explains, its text, the
// documents the agent's proposal cites, who decided it and why, and,
// while proposed, its acceptance and rejection for a person who may.
type CommentPage struct {
	Status             Label
	Company            string
	From, To           time.Time
	Lag                int32
	Item, ItemName     string
	Snapshot           string
	SnapshotDate       time.Time
	Text, ProposedText string
	Agent              bool
	CreatedAt          time.Time
	CreatedBy          string
	DecidedBy          string
	DecidedAt          *time.Time
	Reason             string
	Citations          []VarianceDocRef
	Variance           string
	Accept             *AcceptCommentForm
	Reject             *RejectForm
	Done               i18n.Key
	Refusal            *Refusal
}

// AcceptCommentForm accepts the agent's proposal as it stands or with the
// person's own text.
type AcceptCommentForm struct {
	Action, CSRF, ETag, Key string
	Text                    string
	TextError               i18n.Key
}

// CashComment is a comment's page.
func CashComment(s Shell, cp CommentPage) templ.Component { return Screen(s, commentDocument(cp)) }

// commentDocument fills the document.
func commentDocument(cp CommentPage) ds.DocumentPage {
	author := templ.Component(party(cp.CreatedBy))
	if cp.Agent {
		author = ds.M(i18n.CashCommentByAgent)
	}
	p := ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashCommentsTitle), Href: CashCommentsPath}, {Label: ds.M(i18n.CashCommentTitle)}},
		Title:      ds.M(i18n.CashCommentTitle), Status: labelTag(cp.Status, commentTone(cp.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashCompany), Value: ds.Code(cp.Company)},
			{Label: ds.M(i18n.CashPeriod), Value: commentPeriod(cp.From, cp.To)}, {Label: ds.M(i18n.CashVarianceLag), Value: number(cp.Lag)},
			{Label: ds.M(i18n.CashItem), Value: ds.Group(commentItem(cp.Item), ds.Value(" "), ds.Data(cp.ItemName))}}}},
		Notice: doneOrRefused("comment-done", cp.Done, cp.Refusal)}
	if cp.Variance != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CashVarianceTitle), Href: cp.Variance, Attrs: templ.Attributes{"id": "comment-variance"}}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.CashCommentText), Value: ds.Data(cp.Text)}}
	if cp.ProposedText != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CashCommentProposedText), Value: ds.Data(cp.ProposedText)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.CashCommentAuthor), Value: author}, ds.Fact{Label: ds.M(i18n.CashCommentWritten), Value: ds.DateTime(cp.CreatedAt)},
		ds.Fact{Label: ds.M(i18n.CashSnapshotDate), Value: codeLink(cp.SnapshotDate.Format(time.DateOnly), cp.Snapshot)})
	if cp.DecidedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CashCommentDecidedBy), Value: party(cp.DecidedBy)},
			ds.Fact{Label: ds.M(i18n.CashCommentDecidedAt), Value: ds.DateTime(*cp.DecidedAt)})
	}
	if cp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CashCommentReason), Value: ds.Data(cp.Reason)})
	}
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.CashCommentTitle), Body: ds.Facts{Rows: true, Items: facts}}}
	if cp.Agent {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CashCommentCitations), Body: commentCitations(cp.Citations)})
	}
	if cp.Accept != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CashCommentAcceptTitle), Body: acceptCommentForm(*cp.Accept)})
	}
	if cp.Reject != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CashCommentRejectTitle), Body: rejectCommentForm(*cp.Reject)})
	}
	p.Body = ds.Group(cards...)
	return p
}

// commentCitations are the documents the agent's proposal cites.
func commentCitations(refs []VarianceDocRef) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashCommentCitations), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashCommentNoCitation)},
		Columns: []ds.Column{reportCol(i18n.CashDocuments), reportCol(i18n.CashCommentDocument)}}
	for _, d := range refs {
		t.Rows = append(t.Rows, ds.Row{Href: d.Path, Cells: []templ.Component{labelMsg(d.Kind), ds.Code(d.Number)}})
	}
	return t
}

// acceptCommentForm accepts the proposal: a real form posting the CSRF
// token, the comment's ETag as If-Match and the form's own key; the text
// is the person's own in place of the agent's, left empty to accept it
// as it stands.
func acceptCommentForm(f AcceptCommentForm) ds.ActionForm {
	text := msgError(ds.Field{Kind: ds.TextAreaField, ID: "comment-accept-text", Name: FieldComment, Label: ds.M(i18n.CashCommentOwnText),
		Help: ds.M(i18n.CashCommentOwnTextHelp), Value: f.Text, Optional: true}, f.TextError)
	accept := ds.Button{Label: ds.M(i18n.CashCommentAccept), Kind: ds.Primary, Attrs: templ.Attributes{"id": "comment-accept-button"}}
	return ds.ActionForm{ID: "comment-accept", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.CashCommentAcceptHelp),
		Fields: []ds.Field{text}, Submit: accept}
}

// rejectCommentForm rejects the proposal with the reason it needs.
func rejectCommentForm(f RejectForm) ds.ActionForm {
	return dangerFieldForm("comment-reject", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.CashCommentRejectHelp, i18n.CashCommentReject,
		msgError(ds.Field{Kind: ds.TextAreaField, ID: "comment-reject-text", Name: FieldComment, Label: ds.M(i18n.CashCommentReason),
			Help: ds.M(i18n.ActionReasonHint), Value: f.Text, Required: true}, f.TextError))
}
