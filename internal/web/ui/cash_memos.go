package ui

import (
	"net/url"
	"slices"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The memo records of the liquidity forecast (ADR-0051 §7; lane scrcash,
// PO 2026-12-22): flows a person expects that no document holds yet,
// their list, one entered or changed, a batch uploaded from a file, and
// one record with its cancellation, its realisation and, while the
// forecast agent's proposal waits, its acceptance and rejection.

// The memo records' addresses.
const (
	CashMemosPath      = CashPath + "/memo-records"
	NewCashMemoPath    = CashMemosPath + "/new"
	CashMemoUploadPath = CashMemosPath + "/upload"
)

// CashMemoPath is a memo record's page, CashMemoEditPath its change.
func CashMemoPath(id string) string     { return CashMemosPath + "/" + id }
func CashMemoEditPath(id string) string { return CashMemoPath(id) + "/edit" }

// CashMemosFor is the memo records' list with the query.
func CashMemosFor(q url.Values) string { return listPath(CashMemosPath, q) }

// The memo records' verbs.
const (
	MemoCancel  = "cancel"
	MemoRealise = "realise"
	MemoAccept  = "accept"
	MemoReject  = "reject"
)

// The memo records' fields.
const (
	FieldMemoAmount     = "amount"
	FieldMemoValueDate  = "value_date"
	FieldMemoExpires    = "expires_on"
	FieldMemoCertainty  = "certainty"
	FieldMemoDesc       = "description"
	FieldMemoReference  = "reference"
	FieldMemoFrequency  = "frequency"
	FieldMemoUntil      = "until"
	FieldMemoCount      = "count"
	FieldMemoBatch      = "batch_key"
	FieldMemoOccurrence = "occurrence_date"
	FieldMemoStatement  = "statement_id"
	FieldMemoLine       = "line_no"
	FieldValueFrom      = "value_from"
	FieldValueTo        = "value_to"
)

// The memo records' words.
var (
	CashMemoStatuses = map[string]i18n.Key{"proposed": i18n.CashMemoProposed, "active": i18n.CashMemoActive, "expired": i18n.CashMemoExpired,
		"realised": i18n.CashMemoRealised, "cancelled": i18n.CashMemoCancelled, "rejected": i18n.CashMemoRejected}
	CashMemoOrigins     = map[string]i18n.Key{"manual": i18n.CashMemoManual, "upload": i18n.CashMemoUpload, "agent": i18n.CashMemoAgent}
	CashMemoFrequencies = map[string]i18n.Key{"weekly": i18n.CashMemoWeekly, "monthly": i18n.CashMemoMonthly, "quarterly": i18n.CashMemoQuarterly}
	memoFrequencies     = []string{"weekly", "monthly", "quarterly"}
	memoCertainties     = []string{"confirmed", "expected", "planned"}
)

// memoTone is the tone of a memo record's status.
func memoTone(l Label) string {
	switch l.Key {
	case i18n.CashMemoActive, i18n.CashMemoRealised:
		return ds.Success
	case i18n.CashMemoProposed:
		return ds.Warning
	case i18n.CashMemoRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// MemoList is the memo records' page: the statuses as tabs, the filters
// and a page of records; New and Upload are the forms of a person who
// may write them.
type MemoList struct {
	Tabs               []StatusTab
	Companies          []Option
	Status             string
	From, To           string
	FromError, ToError i18n.Key
	New, Upload        string
	CashState
	Rows []MemoRow
	More string
}

// MemoRow is a memo record as the list shows it.
type MemoRow struct {
	Path                   string
	ValueDate, Expires     time.Time
	Bank, Item             string
	Description, Reference string
	Series                 bool
	Certainty, Origin      Label
	Status                 Label
	Amount                 Money
}

// CashMemos are the memo records.
func CashMemos(s Shell, l MemoList) templ.Component { return Screen(s, memosPage(l)) }

// memosPage fills the list.
func memosPage(l MemoList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.CashMemosTitle), Sub: ds.M(i18n.CashMemosLead), Tabs: statusTabs(i18n.CashMemosTabs, l.Tabs)},
		Filters: companyFilter(CashMemosPath, "memos-company", l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	p.Filters.Fields = append(p.Filters.Fields, reportDate("memos-from", FieldValueFrom, i18n.CashMemoValueFrom, "", l.From, l.FromError),
		reportDate("memos-to", FieldValueTo, i18n.CashMemoValueTo, "", l.To, l.ToError))
	var actions []templ.Component
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CashMemoNew), Kind: ds.Primary, Icon: "add", Href: l.New, Attrs: templ.Attributes{"id": "memo-new"}},
			ds.Button{Label: ds.M(i18n.CashMemoUploadTitle), Icon: "arrow-upload", Href: l.Upload, Attrs: templ.Attributes{"id": "memo-upload"}})
		p.Header.Actions = ds.Group(actions...)
	}
	if m := l.message(); m != nil {
		p.Notice = m
		return p
	}
	t := reportTable(i18n.CashMemosTitle, i18n.CashMemosEmpty, l.More, reportCol(i18n.CashMemoValueDate), reportCol(i18n.CashBank),
		reportCol(i18n.CashItem), reportCol(i18n.CashMemoDescription), reportCol(i18n.CashMemoReference), reportCol(i18n.CashCertainty),
		reportCol(i18n.CashMemoOrigin), reportCol(i18n.CashState), reportNum(i18n.CashAmount))
	t.Empty = ds.Empty{Icon: "notebook", Title: ds.M(i18n.CashMemosEmpty), Body: ds.M(i18n.CashMemosEmptyBody)}
	for _, r := range l.Rows {
		desc := templ.Component(ds.Data(r.Description))
		if r.Series {
			desc = ds.Group(desc, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CashMemoSeries), Tone: ds.Info})
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.ValueDate), code(r.Bank), code(r.Item), desc, code(r.Reference),
			labelMsg(r.Certainty), labelMsg(r.Origin), labelTag(r.Status, memoTone(r.Status)), money(r.Amount)}})
	}
	p.Table = t
	return p
}

// MemoForm is a memo record entered or changed: its company and house
// banks to choose from (the bank typed by its id when they could not be
// read), what was typed, what is wrong with it and the API's refusal;
// ETag is the record's version when changed.
type MemoForm struct {
	CashLists
	Barred       bool
	Edit         bool
	Action, Back string
	CSRF, Key    string
	ETag         string
	Companies    []Option
	Banks        []Option
	Values       map[string]string
	Errors       map[string]FormSaid
	Refusal      *Refusal
}

// CashMemoForm is the form of a memo record entered or changed.
func CashMemoForm(s Shell, f MemoForm) templ.Component { return Screen(s, memoFormPage(f)) }

// memoFormPage fills the form page.
func memoFormPage(f MemoForm) templ.Component {
	title, lead := i18n.CashMemoNew, i18n.CashMemoNewLead
	if f.Edit {
		title, lead = i18n.CashMemoEditTitle, i18n.CashMemoEditLead
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashMemosTitle), Href: CashMemosPath}, {Label: ds.M(title)}}}
	if f.Barred {
		return barredPage(header, i18n.CashMemoBarredTitle, i18n.CashMemoBarred)
	}
	what, wrongWhat := saidWrong(f.Values, f.Errors, memoWhatFields(f))
	when, wrongWhen := saidWrong(f.Values, f.Errors, memoWhenFields(f))
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = sentHidden(f.ETag, f.Key)
	}
	form := ds.Form{ID: "memo-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.CashMemoWhat), Fields: what}, {Title: ds.M(i18n.CashMemoWhen), Help: ds.M(i18n.CashMemoWhenHelp), Fields: when}},
		Actions:  formActions(i18n.CashMemoSave, "memo-save", i18n.CashBack, f.Back)}
	if wrong := slices.Concat(wrongWhat, wrongWhen); len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "memo-errors", Title: ds.M(i18n.CashFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// memoChoice is a select of the options, the one chosen marked, first the
// choice of none.
func memoChoice(field ds.Field, options []Option, chosen string, first i18n.Key) ds.Field {
	field.Kind, field.Options = ds.SelectField, []ds.Option{{Label: ds.M(first)}}
	for _, o := range options {
		field.Options = append(field.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == chosen})
	}
	return field
}

// memoWhatFields are what is expected: the company (fixed once entered),
// the house bank, the amount and its currency, the liquidity item, its
// certainty and its description and reference.
func memoWhatFields(f MemoForm) []ds.Field {
	var fields []ds.Field
	if !f.Edit {
		fields = append(fields, cashFormCompany("memo-company", f.Companies, f.Values[FieldCompany]))
	}
	bank := ds.Field{ID: "memo-bank", Name: FieldHouseBank, Label: ds.M(i18n.CashBank), Help: ds.M(i18n.CashMemoBankHelp), Optional: true}
	if f.Banks != nil {
		bank = memoChoice(bank, f.Banks, f.Values[FieldHouseBank], i18n.CashMemoNoBank)
	} else {
		bank.Code = true
	}
	amount := ds.Field{ID: "memo-amount", Name: FieldMemoAmount, Label: ds.M(i18n.CashAmount), Help: ds.M(i18n.CashMemoAmountHelp), Required: true,
		Attrs: templ.Attributes{"inputmode": "decimal"}}
	currency := cashCurrency(ds.Field{ID: "memo-currency", Name: FieldCurrency, Label: ds.M(i18n.CashCurrency), Help: ds.M(i18n.CashCurrencyHint),
		Required: true}, f.Currencies, f.Values[FieldCurrency], "")
	item := ds.Field{ID: "memo-item", Name: FieldItem, Label: ds.M(i18n.CashItem), Help: ds.M(i18n.CashMemoItemHelp), Required: true, Code: true,
		Pick: cashChoice(f.Items, f.Values[FieldItem], "")}
	certainty := memoWords(ds.Field{ID: "memo-certainty", Name: FieldMemoCertainty, Label: ds.M(i18n.CashCertainty), Optional: true},
		memoCertainties, CashCertainties, f.Values[FieldMemoCertainty], i18n.CashMemoCertaintyDefault)
	return append(fields, bank, amount, currency, item, certainty,
		ds.Field{Kind: ds.TextAreaField, ID: "memo-description", Name: FieldMemoDesc, Label: ds.M(i18n.CashMemoDescription), Optional: true, Wide: true},
		ds.Field{ID: "memo-reference", Name: FieldMemoReference, Label: ds.M(i18n.CashMemoReference), Help: ds.M(i18n.CashMemoReferenceHelp),
			Optional: true, Code: true})
}

// memoWords is a select of the values in the catalog's words, the one
// chosen marked, first the choice of none.
func memoWords(field ds.Field, values []string, words map[string]i18n.Key, chosen string, first i18n.Key) ds.Field {
	field.Kind, field.Options = ds.SelectField, []ds.Option{{Label: ds.M(first)}}
	for _, v := range values {
		field.Options = append(field.Options, ds.Option{Value: v, Label: ds.M(words[v]), Selected: v == chosen})
	}
	return field
}

// memoWhenFields are when it is expected: the value date, the last day it
// counts and how it repeats.
func memoWhenFields(f MemoForm) []ds.Field {
	return []ds.Field{
		{Kind: ds.DateField, ID: "memo-value-date", Name: FieldMemoValueDate, Label: ds.M(i18n.CashMemoValueDate), Required: true},
		{Kind: ds.DateField, ID: "memo-expires", Name: FieldMemoExpires, Label: ds.M(i18n.CashMemoExpires), Help: ds.M(i18n.CashMemoExpiresHelp), Optional: true},
		memoWords(ds.Field{ID: "memo-frequency", Name: FieldMemoFrequency, Label: ds.M(i18n.CashMemoFrequency), Optional: true},
			memoFrequencies, CashMemoFrequencies, f.Values[FieldMemoFrequency], i18n.CashMemoOnce),
		{Kind: ds.DateField, ID: "memo-until", Name: FieldMemoUntil, Label: ds.M(i18n.CashMemoUntil), Optional: true},
		{ID: "memo-count", Name: FieldMemoCount, Label: ds.M(i18n.CashMemoCount), Help: ds.M(i18n.CashMemoCountHelp), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
	}
}

// MemoUploadForm is a batch of memo records uploaded from a file.
type MemoUploadForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
	Result    *MemoUploadResult
}

// MemoUploadResult is what an upload did, as the API counts it.
type MemoUploadResult struct {
	Batch, List                                                string
	Rows, Created, Changed, Unchanged, Cancelled, KeptRealised int32
}

// CashMemoUpload is the upload's page.
func CashMemoUpload(s Shell, f MemoUploadForm) templ.Component { return Screen(s, memoUploadPage(f)) }

// memoUploadPage fills the form page, with what the last upload did.
func memoUploadPage(f MemoUploadForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CashMemoUploadTitle), Sub: ds.M(i18n.CashMemoUploadLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashMemosTitle), Href: CashMemosPath}, {Label: ds.M(i18n.CashMemoUploadTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.CashMemoBarredTitle, i18n.CashMemoBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{cashFormCompany("memo-upload-company", f.Companies, f.Values[FieldCompany]),
		{ID: "memo-batch", Name: FieldMemoBatch, Label: ds.M(i18n.CashMemoBatch), Help: ds.M(i18n.CashMemoBatchHelp), Required: true, Code: true},
		ds.File(ds.Field{ID: "memo-file", Name: FieldFile, Label: ds.M(i18n.CashMemoFile), Help: ds.M(i18n.CashMemoFileHelp), Required: true}, ".csv,text/csv")})
	form := ds.Form{ID: "memo-upload-form", Action: CashMemoUploadPath, CSRF: f.CSRF, Multipart: true, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Fields: fields}}, Actions: formActions(i18n.CashMemoUploadSend, "memo-upload-send", i18n.CashBack, CashMemosPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "memo-upload-errors", Title: ds.M(i18n.CashFormErrors), Items: wrong}
	}
	var notes []templ.Component
	if r := f.Result; r != nil {
		notes = append(notes, ds.Message{Tone: ds.Success, ID: "memo-upload-done", Title: ds.M(i18n.CashMemoUploaded, r.Batch),
			Body: ds.M(i18n.CashMemoUploadCounts, r.Rows, r.Created, r.Changed, r.Unchanged, r.Cancelled, r.KeptRealised)},
			ds.Link{Label: ds.M(i18n.CashMemoUploadList), Href: r.List, Standalone: true})
	}
	if f.Refusal != nil {
		notes = append(notes, RefusalMessage(*f.Refusal))
	}
	return ds.FormPage{Header: header, Notice: ds.Group(notes...), Form: form}
}

// MemoPage is one memo record: what is expected, where it stands, what
// realised it, the agent's reasons and evidence, and what the person may
// do with it.
type MemoPage struct {
	Status, Certainty, Origin Label
	Company, Bank, Item       string
	Amount                    Money
	Direction                 string
	ValueDate, Expires        time.Time
	ReadDate                  time.Time
	Description, Reference    string
	Recurrence                Label
	Until                     *time.Time
	Count                     int32
	Series                    string // the series this record overrides an occurrence of
	Occurrence                *time.Time
	Batch                     string
	Reason, Comment           string
	Evidence                  []MemoLine
	RealisedBy                *MemoLine
	DecidedBy                 string
	DecidedAt                 *time.Time
	Edit                      string
	Forms                     *MemoForms
	Done                      i18n.Key
	Refusal                   *Refusal
}

// MemoLine is a statement line a memo record points to.
type MemoLine struct {
	Statement, Path string
	Line            int32
}

// MemoForms are a record's decisions for a person who may write it, each
// nil where its status takes none: sent at the record's ETag with each
// form's own key; a series' occurrence is named by its date.
type MemoForms struct {
	Action, CSRF, ETag string
	Series             bool
	Cancel, Realise    *MemoDecision
	Accept, Reject     *MemoDecision
}

// MemoDecision is one decision's key and what was typed in it, and what
// is wrong with it.
type MemoDecision struct {
	Key                        string
	Text, Occurrence           string
	Statement, Line            string
	TextError, OccurrenceError i18n.Key
	StatementError, LineError  i18n.Key
}

// CashMemo is a memo record's page.
func CashMemo(s Shell, mp MemoPage) templ.Component { return Screen(s, memoDocument(mp)) }

// memoDocument fills the document.
func memoDocument(mp MemoPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashMemosTitle), Href: CashMemosPath}, {Label: ds.M(i18n.CashMemoTitle)}},
		Title:      ds.M(i18n.CashMemoTitle), Code: mp.Reference, Status: labelTag(mp.Status, memoTone(mp.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashCompany), Value: ds.Code(mp.Company)}, {Label: ds.M(i18n.CashAmount), Value: money(mp.Amount)},
			{Label: ds.M(i18n.CashMemoValueDate), Value: ds.Date(mp.ValueDate)}, {Label: ds.M(i18n.CashMemoOrigin), Value: labelMsg(mp.Origin)}}}},
		Notice: doneOrRefused("memo-done", mp.Done, mp.Refusal)}
	if mp.Edit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CashMemoEditTitle), Icon: "edit", Href: mp.Edit, Attrs: templ.Attributes{"id": "memo-edit"}}
	}
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.CashMemoWhat), Body: memoFacts(mp)}}
	if mp.Reason != "" || len(mp.Evidence) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CashMemoAgentTitle), Body: ds.Group(ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.CashMemoReason), Value: ds.Data(mp.Reason)}}}, memoEvidence(mp.Evidence))})
	}
	if f := mp.Forms; f != nil {
		cards = append(cards, memoDecisions(*f)...)
	}
	p.Body = ds.Group(cards...)
	return p
}

// memoFacts are what the record expects and where it stands.
func memoFacts(mp MemoPage) ds.Facts {
	optionalDate := func(t *time.Time) templ.Component {
		if t == nil {
			return none
		}
		return ds.Date(*t)
	}
	items := []ds.Fact{{Label: ds.M(i18n.CashBank), Value: code(mp.Bank)}, {Label: ds.M(i18n.CashItem), Value: code(mp.Item)},
		{Label: ds.M(i18n.CashCertainty), Value: labelMsg(mp.Certainty)}, {Label: ds.M(i18n.CashMemoExpires), Value: ds.Date(mp.Expires)},
		{Label: ds.M(i18n.CashMemoDescription), Value: ds.Data(mp.Description)}, {Label: ds.M(i18n.CashMemoFrequency), Value: labelMsg(mp.Recurrence)}}
	if mp.Recurrence != (Label{}) {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashMemoUntil), Value: optionalDate(mp.Until)},
			ds.Fact{Label: ds.M(i18n.CashMemoCount), Value: number(mp.Count)})
	}
	if mp.Series != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashMemoOverrides), Value: ds.Link{Label: ds.M(i18n.CashMemoSeries), Href: mp.Series}},
			ds.Fact{Label: ds.M(i18n.CashMemoOccurrence), Value: optionalDate(mp.Occurrence)})
	}
	if mp.Batch != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashMemoBatch), Value: ds.Code(mp.Batch)})
	}
	if l := mp.RealisedBy; l != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashMemoRealisedBy), Value: memoLine(*l)})
	}
	if mp.DecidedAt != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashCommentDecidedBy), Value: party(mp.DecidedBy)},
			ds.Fact{Label: ds.M(i18n.CashCommentDecidedAt), Value: ds.DateTime(*mp.DecidedAt)})
	}
	if mp.Comment != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.CashMemoComment), Value: ds.Data(mp.Comment)})
	}
	return ds.Facts{Rows: true, Items: items}
}

// memoLine is a statement line, linked to its statement where the person
// may read it.
func memoLine(l MemoLine) templ.Component {
	return ds.Group(codeLink(l.Statement, l.Path), ds.Value(" "), ds.M(i18n.CashMemoLineNo, l.Line))
}

// memoEvidence are the statement lines the agent's proposal rests on.
func memoEvidence(lines []MemoLine) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashMemoEvidence), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashMemoNoEvidence)},
		Columns: []ds.Column{reportCol(i18n.CashStatement), reportNum(i18n.CashLine)}}
	for _, l := range lines {
		t.Rows = append(t.Rows, ds.Row{Href: l.Path, Cells: []templ.Component{ds.Code(l.Statement), number(l.Line)}})
	}
	return t
}

// memoDecisions are the record's decisions as cards: a proposal's
// acceptance and rejection, a record's realisation and cancellation.
func memoDecisions(f MemoForms) []templ.Component {
	var out []templ.Component
	occurrence := func(id string, d MemoDecision) []ds.Field {
		if !f.Series {
			return nil
		}
		return []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: id, Name: FieldMemoOccurrence, Label: ds.M(i18n.CashMemoOccurrence),
			Help: ds.M(i18n.CashMemoOccurrenceHelp), Value: d.Occurrence, Required: id == "memo-realise-occurrence", Optional: id != "memo-realise-occurrence"},
			d.OccurrenceError)}
	}
	comment := func(id string, d MemoDecision, required bool) ds.Field {
		return msgError(ds.Field{Kind: ds.TextAreaField, ID: id, Name: FieldComment, Label: ds.M(i18n.CashMemoComment), Help: ds.M(i18n.ActionReasonHint),
			Value: d.Text, Required: required, Optional: !required}, d.TextError)
	}
	if d := f.Accept; d != nil {
		out = append(out, ds.Card{Title: ds.M(i18n.CashMemoAcceptTitle), Body: ds.ActionForm{ID: "memo-accept", Action: f.Action + "/" + MemoAccept,
			CSRF: f.CSRF, Hidden: sentHidden(f.ETag, d.Key), Help: ds.M(i18n.CashMemoAcceptHelp), Fields: []ds.Field{comment("memo-accept-comment", *d, false)},
			Submit: ds.Button{Label: ds.M(i18n.CashMemoAccept), Kind: ds.Primary, Attrs: templ.Attributes{"id": "memo-accept-button"}}}})
	}
	if d := f.Reject; d != nil {
		out = append(out, ds.Card{Title: ds.M(i18n.CashMemoRejectTitle), Body: dangerFieldForm("memo-reject", f.Action+"/"+MemoReject, f.CSRF,
			sentHidden(f.ETag, d.Key), i18n.CashMemoRejectHelp, i18n.CashMemoReject, comment("memo-reject-reason", *d, true))})
	}
	if d := f.Realise; d != nil {
		statement := msgError(ds.Field{ID: "memo-realise-statement", Name: FieldMemoStatement, Label: ds.M(i18n.CashMemoStatementID),
			Help: ds.M(i18n.CashMemoStatementHelp), Value: d.Statement, Optional: true, Code: true}, d.StatementError)
		line := msgError(ds.Field{ID: "memo-realise-line", Name: FieldMemoLine, Label: ds.M(i18n.CashLine), Value: d.Line, Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, d.LineError)
		fields := append(append(occurrence("memo-realise-occurrence", *d), statement, line), comment("memo-realise-comment", *d, false))
		out = append(out, ds.Card{Title: ds.M(i18n.CashMemoRealiseTitle), Body: ds.ActionForm{ID: "memo-realise", Action: f.Action + "/" + MemoRealise,
			CSRF: f.CSRF, Hidden: sentHidden(f.ETag, d.Key), Help: ds.M(i18n.CashMemoRealiseHelp), Fields: fields,
			Submit: ds.Button{Label: ds.M(i18n.CashMemoRealise), Attrs: templ.Attributes{"id": "memo-realise-button"}}}})
	}
	if d := f.Cancel; d != nil {
		fields := append(occurrence("memo-cancel-occurrence", *d), comment("memo-cancel-comment", *d, false))
		out = append(out, ds.Card{Title: ds.M(i18n.CashMemoCancelTitle), Body: ds.ActionForm{ID: "memo-cancel", Action: f.Action + "/" + MemoCancel,
			CSRF: f.CSRF, Hidden: sentHidden(f.ETag, d.Key), Help: ds.M(i18n.CashMemoCancelHelp), Fields: fields,
			Submit: ds.Button{Label: ds.M(i18n.CashMemoCancel), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "memo-cancel-button"}}}})
	}
	return out
}
