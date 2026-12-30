package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The variance comments of a close (ADR-0058 §10; lane scrclose, PO
// 2026-12-22): the close's comments as a tab of its own beside its tasks
// and variances (listVarianceComments), one comment's page with the
// decision on an agent's proposal (getVarianceComment,
// acceptVarianceComment, rejectVarianceComment), and a person's comment
// on a row of the variance report (createVarianceComment).

// The comments' paths and forms.
const (
	CommentsSuffix       = "/comments"
	VarianceCommentsPath = "/variance-comments"
	// FieldExplain is the variance report's row chosen to explain: its
	// account's id.
	FieldExplain = "explain"
	// CommentFormID is the comment form's id, which a row's link opens.
	CommentFormID = "variance-comment"
)

// VarCommentForm is a person's comment on a row of the variance report: the
// row's basis and account, the report's rows filter kept, the form's own
// idempotency key (a comment has no version yet) and what was typed.
type VarCommentForm struct {
	Action, CSRF, Key string
	Basis, AccountID  string
	Account           string // the row's account number and name
	Rows              string
	Page              string // the report's page the row is on, kept when the form is refused
	Text              string
	TextError         i18n.Key
}

// VarCommentRow is a comment of the close's list.
type VarCommentRow struct {
	Path     string
	Account  string
	Basis    Label
	Status   Label
	Stale    bool
	Text     string // the start of the comment's text
	Author   Name
	Variance Money
	Created  time.Time
}

// VarCommentList is a close's variance comments, oldest first as the API
// orders them, filtered by status, basis and account.
type VarCommentList struct {
	Header        CloseHeader
	Action, Back  string
	Status, Basis string
	Account       string // the account filtered on; "" for every account
	Rows          []VarCommentRow
	More          string
	Refusal       *Refusal
	Invalid       bool
	ReportOfAll   string // the list without its account filter
}

// Citation is a journal entry a comment cites.
type Citation struct {
	Number  string
	Year    int32
	Posting time.Time
	Path    string
}

// VarCommentPage is one variance comment: the row it explains and the
// figures it was written against, its text, author and citations, the
// decision on it, and for a proposal the person's acceptance and
// rejection.
type VarCommentPage struct {
	Close                        string // the close's page
	Comments                     string // the close's comments
	Company                      string
	Year, Period                 int32
	Account                      string
	Basis                        Label
	Status                       Label
	Stale, Edited                bool
	Text, ProposedText           string
	Author                       Name
	Actual, Comparison, Variance Money
	Created                      time.Time
	Citations                    []Citation
	DecidedBy                    string
	DecidedAt                    *time.Time
	Reason                       string
	Accept, Reject               *RejectForm // nil: not offered
	Why                          i18n.Key
	Done                         i18n.Key
	Refusal                      *Refusal
	Audit                        string
	Session                      string // the agent's session, for a person who may read it
}

// commentStatuses are the comment statuses the API names, in its order.
var commentStatuses = []struct {
	value string
	label i18n.Key
}{{"proposed", i18n.ClosingCommentStatusProposed}, {"accepted", i18n.ClosingCommentStatusAccepted}, {"rejected", i18n.ClosingCommentStatusRejected},
	{"superseded", i18n.ClosingCommentStatusSuperseded}}

// varCommentTone is a comment status' tone: accepted is settled, proposed
// waits for a person, rejected and superseded are no longer the row's.
func varCommentTone(l Label) string {
	switch l.Key {
	case i18n.ClosingCommentStatusAccepted:
		return ds.Success
	case i18n.ClosingCommentStatusProposed:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// commentState is a comment's status in words, and whether its figures
// changed since it was written.
func commentStatus(status Label, stale bool) templ.Component {
	tag := labelTag(status, varCommentTone(status))
	if !stale {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingRowStale), Tone: ds.Warning})
}

// VarianceComments is a close's comments on the list template.
func VarianceComments(s Shell, l VarCommentList) templ.Component {
	return Screen(s, varCommentsPage(l))
}

// varCommentsPage fills the list: the close's header with the comments'
// tab current, the filters, and the comments oldest first.
func varCommentsPage(l VarCommentList) ds.ListPage {
	h := closeHeader(l.Header)
	h.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath},
		{Label: ds.M(i18n.PeriodHeading, l.Header.Period, yearText(l.Header.Year)), Href: l.Back}, {Label: ds.M(i18n.ClosingCommentsTitle)}}
	h.Sub = ds.M(i18n.ClosingCommentsOrder)
	p := ds.ListPage{Header: h, Filters: commentFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingCommentsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = commentsTable(l)
	}
	return p
}

// commentFilters are the comments' status and basis, a plain GET form
// keeping the account filtered on, which a link clears.
func commentFilters(l VarCommentList) ds.FilterBar {
	bases := []ds.Option{{Value: "", Label: ds.M(i18n.ClosingCommentsEveryBasis), Selected: l.Basis == ""}}
	known := l.Basis == ""
	for _, b := range varianceBases {
		known = known || b.value == l.Basis
		bases = append(bases, ds.Option{Value: b.value, Label: ds.M(b.label), Selected: b.value == l.Basis})
	}
	if !known {
		bases = append(bases, ds.Option{Value: l.Basis, Label: ds.Raw(l.Basis), Selected: true})
	}
	statuses := []ds.Option{{Value: "", Label: ds.M(i18n.InvoicesStatusAll), Selected: l.Status == ""}}
	known = l.Status == ""
	for _, st := range commentStatuses {
		known = known || st.value == l.Status
		statuses = append(statuses, ds.Option{Value: st.value, Label: ds.M(st.label), Selected: st.value == l.Status})
	}
	if !known {
		statuses = append(statuses, ds.Option{Value: l.Status, Label: ds.Raw(l.Status), Selected: true})
	}
	bar := ds.FilterBar{Action: l.Action, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "comments-status", Name: FieldStatus, Label: ds.M(i18n.PeriodStatus), Options: statuses},
		{Kind: ds.SelectField, ID: "comments-basis", Name: FieldBasis, Label: ds.M(i18n.ClosingBasis), Options: bases}}}
	if l.Account != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldAccount, Value: l.Account}}
		bar.Chips = []ds.Chip{{Label: ds.M(i18n.ClosingCommentsOneAccount), Remove: l.ReportOfAll}}
	}
	return bar
}

// commentsTable are the comments, each linked to its page; a comment's
// text is the person's or the agent's (data), its start alone.
func commentsTable(l VarCommentList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingCommentsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingAccount)}, {Label: ds.M(i18n.ClosingBasis)}, {Label: ds.M(i18n.PeriodStatus)},
			{Label: ds.M(i18n.ClosingComment)}, {Label: ds.M(i18n.ClosingCommentAuthor)}, {Label: ds.M(i18n.ClosingVariance), Numeric: true},
			{Label: ds.M(i18n.ClosingCommentWritten)}},
		Empty:      ds.Empty{Title: ds.M(i18n.ClosingCommentsEmpty), Body: ds.M(i18n.ClosingCommentsEmptyBody)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Account), labelMsg(r.Basis), commentStatus(r.Status, r.Stale),
			ds.Data(r.Text), principal(r.Author), money(r.Variance), ds.Date(r.Created.UTC())}})
	}
	return t
}

// VarianceComment is one comment on the document template.
func VarianceComment(s Shell, cp VarCommentPage) templ.Component {
	return Screen(s, varCommentDocument(cp))
}

// varCommentDocument fills the document: the comment's row and figures in
// the header, its text, citations and decision as cards, the person's
// decision on a proposal last.
func varCommentDocument(cp VarCommentPage) ds.DocumentPage {
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath},
				{Label: ds.M(i18n.PeriodHeading, cp.Period, yearText(cp.Year)), Href: cp.Close},
				{Label: ds.M(i18n.ClosingCommentsTitle), Href: cp.Comments}, {Label: ds.M(i18n.ClosingCommentTitle)}},
			Title:  ds.M(i18n.ClosingCommentTitle),
			Status: commentStatus(cp.Status, cp.Stale),
			Sub:    ds.Raw(cp.Account),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.InvoiceCompany), Value: party(cp.Company)},
				{Label: ds.M(i18n.ClosingBasis), Value: labelMsg(cp.Basis)},
				{Label: ds.M(i18n.ClosingActual), Value: money(cp.Actual)},
				{Label: ds.M(i18n.ClosingComparison), Value: money(cp.Comparison)},
				{Label: ds.M(i18n.ClosingVariance), Value: money(cp.Variance)},
			}},
		},
		Notice: doneOrRefused("comment-done", cp.Done, cp.Refusal),
		Body:   ds.Group(commentCards(cp)...),
	}
}

// commentDecision is who decided the comment, accepted or rejected as its
// status says, and when, with the reason a rejection carries.
func commentDecision(cp VarCommentPage) templ.Component {
	facts := []ds.Fact{
		{Label: ds.M(i18n.ClosingCommentDecidedBy), Value: party(cp.DecidedBy)},
		{Label: ds.M(i18n.ClosingCommentDecidedAt), Value: ds.Date(cp.DecidedAt.UTC())},
	}
	if cp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingAccrualDecisionReason), Value: ds.Data(cp.Reason)})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// commentCards are the comment's sections.
func commentCards(cp VarCommentPage) []templ.Component {
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.ClosingComment), Body: commentFacts(cp)}}
	if len(cp.Citations) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingCommentCitations), Body: citationTable(cp.Citations)})
	}
	if cp.DecidedAt != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingCommentDecision), Body: commentDecision(cp)})
	}
	switch {
	case cp.Accept != nil:
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingCommentAcceptTitle), Body: acceptVarCommentForm(*cp.Accept)})
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingCommentRejectTitle), Body: dangerFieldForm("comment-reject", cp.Reject.Action, cp.Reject.CSRF,
			sentHidden(cp.Reject.ETag, cp.Reject.Key), i18n.ClosingCommentRejectHelp, i18n.ClosingCommentRejectButton,
			msgError(ds.Field{Kind: ds.TextAreaField, ID: "comment-reject-text", Name: FieldComment, Label: ds.M(i18n.ClosingAccrualRejectReason),
				Help: ds.M(i18n.ActionReasonHint), Value: cp.Reject.Text, Required: true}, cp.Reject.TextError))})
	case cp.Why != "":
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingCommentAcceptTitle), Body: ds.Note{Body: ds.M(cp.Why)}})
	}
	return append(cards, journalLinks(journalLink{cp.Comments, i18n.ClosingCommentsTitle}, journalLink{cp.Close, i18n.ClosingAccrualClose},
		journalLink{cp.Session, i18n.ClosingAgentSessionLink}, journalLink{cp.Audit, i18n.AuditLink})...)
}

// commentFacts are the comment's text (data), the agent's proposal it
// replaced when a person edited it, its author and when it was written.
func commentFacts(cp VarCommentPage) ds.Facts {
	items := []ds.Fact{{Label: ds.M(i18n.ClosingComment), Value: ds.Data(cp.Text)}}
	if cp.Edited {
		items = append(items, ds.Fact{Label: ds.M(i18n.ClosingCommentProposedText), Value: ds.Data(cp.ProposedText)})
	}
	return ds.Facts{Rows: true, Items: append(items, ds.Fact{Label: ds.M(i18n.ClosingCommentAuthor), Value: principal(cp.Author)},
		ds.Fact{Label: ds.M(i18n.ClosingCommentWritten), Value: ds.Date(cp.Created.UTC())})}
}

// citationTable are the journal entries the comment cites, each linked.
func citationTable(cited []Citation) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ClosingCommentCitations), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingEvidenceDocument)}, {Label: ds.M(i18n.ClosingCommentFiscalYear)}, {Label: ds.M(i18n.ClosingAccrualPosting)}}}
	for _, c := range cited {
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{ds.Code(c.Number), ds.Value(yearText(c.Year)), ds.Date(c.Posting)}})
	}
	return t
}

// acceptVarCommentForm accepts the agent's proposal as it is or with the
// text typed in its place: the page's primary action.
func acceptVarCommentForm(f RejectForm) ds.ActionForm {
	return ds.ActionForm{ID: "comment-accept", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.ClosingCommentAcceptHelp),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "comment-accept-text", Name: FieldComment, Label: ds.M(i18n.ClosingCommentReplace),
			Value: f.Text, Optional: true}, f.TextError)},
		Submit: ds.Button{Label: ds.M(i18n.ClosingCommentAcceptButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "comment-accept-button"}}}
}

// commentForm is a person's comment on the row chosen, which the API
// accepts at once in place of the row's comment.
func commentForm(f VarCommentForm) ds.Card {
	return ds.Card{Title: ds.M(i18n.ClosingCommentWriteTitle), Body: ds.ActionForm{ID: CommentFormID, Action: f.Action, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldBasis, Value: f.Basis}, {Name: FieldAccount, Value: f.AccountID},
			{Name: FieldRows, Value: f.Rows}, {Name: FieldPage, Value: f.Page}},
		Help: ds.M(i18n.ClosingCommentWriteHelp, f.Account),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: CommentFormID + "-text", Name: FieldComment, Label: ds.M(i18n.ClosingComment),
			Help: ds.M(i18n.ActionReasonHint), Value: f.Text, Required: true}, f.TextError)},
		Submit: ds.Button{Label: ds.M(i18n.ClosingCommentWriteButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": CommentFormID + "-button"}}}}
}
