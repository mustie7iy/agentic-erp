package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A collector's record on its own page (lane scrcoll): what the API holds
// of it, and for an active assignment or block the one decision it takes
// (removing, releasing) for a person who may.

// CollRecordView is a record as its page shows it: the row's fields and
// what a page adds of them (a contact's note; a promise's items; who
// removed or released it when).
type CollRecordView struct {
	CollRow
	CompanyName  string
	CustomerPath string
	Note         string
	StatusDate   *time.Time // the day a promise's status was judged on
	EndedBy      string     // who removed the assignment or released the block
	EndedAt      *time.Time
	Items        []CollPromiseItem
}

// CollPromiseItem is one item a promise names, as the API gives it: its
// document, due date, amounts and whether it is still open.
type CollPromiseItem struct {
	Document  string
	Reference string
	Due       time.Time
	Amount    Money
	Local     Money
	Open      bool
}

// CollAction is a record's one decision: where it is posted, the record's
// ETag and a fresh idempotency key.
type CollAction struct {
	Action string
	CSRF   string
	ETag   string
	Key    string
}

// CollRecordPage is a record's page: the record, what was just done or
// refused, and its decision for a person who may take it.
type CollRecordPage struct {
	Kind    string
	Record  CollRecordView
	Done    i18n.Key
	Refusal *Refusal
	Act     *CollAction
}

// CollRecord is a record's page on the document template (ADR-0085).
func CollRecord(s Shell, rp CollRecordPage) templ.Component {
	return Screen(s, collRecordDocument(rp))
}

// collRecordDocument fills the document: the customer and status in the
// header, the decision first in the body, the record's facts and a
// promise's items as its lines.
func collRecordDocument(rp CollRecordPage) ds.DocumentPage {
	x, r := collTextsOf[rp.Kind], rp.Record
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNav), Href: CollectionsPath},
		{Label: ds.M(x.title), Href: collPaths[rp.Kind]}, {Label: ds.M(x.record)}},
		Title: ds.M(x.record), Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CollectionCompany), Value: named(r.Company, r.CompanyName)},
			{Label: ds.M(i18n.CollectionCustomer), Value: ds.Party{Name: r.Customer.Name, Number: r.Customer.Number, Href: r.CustomerPath}}}}}
	if r.Status.Raw != "" {
		header.Status = labelTag(r.Status, collTone(r.Status))
	}
	var body []templ.Component
	if rp.Act != nil {
		body = append(body, collDecision(rp.Kind, *rp.Act))
	}
	body = append(body, ds.Card{Title: ds.M(x.record), Body: ds.Facts{Rows: true, Items: collFacts(rp.Kind, r)}})
	p := ds.DocumentPage{Header: header, Notice: doneOrRefused("", rp.Done, rp.Refusal), Body: ds.Group(body...)}
	if rp.Kind == CollPromises {
		p.Lines = collPromiseLines(r.Items)
	}
	return p
}

// collFacts are what the page tells of the record by its kind.
func collFacts(kind string, r CollRecordView) []ds.Fact {
	fact := func(k i18n.Key, v templ.Component) ds.Fact { return ds.Fact{Label: ds.M(k), Value: v} }
	var facts []ds.Fact
	switch kind {
	case CollCollectors:
		facts = []ds.Fact{fact(i18n.CollRecCollector, collectorName(r.Collector, r.CollectorActive)), fact(i18n.CollRecAssigned, ds.DateTime(r.At))}
	case CollContacts:
		facts = []ds.Fact{fact(i18n.CollRecContactedAt, ds.DateTime(r.At)), fact(i18n.CollRecContactName, party(r.Contact)),
			fact(i18n.CollRecOutcome, ds.Data(r.Outcome)), fact(i18n.CollectionNote, collText(r.Note)),
			fact(i18n.CollRecResubmission, optionalDate(r.Resubmission)), fact(i18n.CollRecBy, party(r.By))}
	case CollPromises:
		facts = []ds.Fact{fact(i18n.CollRecPromisedAmount, optionalMoney(r.Amount)), fact(i18n.CollRecPromisedDate, optionalDate(r.Date)),
			fact(i18n.CollRecPaidAmount, optionalMoney(r.Paid)), fact(i18n.CollRecStatusDate, optionalDate(r.StatusDate)),
			fact(i18n.CollRecBy, party(r.By)), fact(i18n.CollRecRecorded, ds.DateTime(r.At))}
	default:
		facts = []ds.Fact{fact(i18n.CollectionDocument, collDocument(r.Document)), fact(i18n.CollectionReason, ds.Data(r.Reason)),
			fact(i18n.CollRecValidTo, optionalDate(r.Date)), fact(i18n.CollRecRecorded, ds.DateTime(r.At))}
	}
	if r.EndedAt != nil {
		facts = append(facts, fact(i18n.CollRecEndedBy, party(r.EndedBy)), fact(i18n.CollRecEndedAt, ds.DateTime(*r.EndedAt)))
	}
	return facts
}

// collText is a text another person wrote, or the dash for none.
func collText(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}

// collDecision is the record's decision: removing an assignment or
// releasing a block, a danger whose help says what follows; nothing is
// typed.
func collDecision(kind string, a CollAction) ds.Decisions {
	id, title, help, submit := "coll-remove", i18n.CollRecRemoveTitle, i18n.CollRecRemoveHint, i18n.CollRecRemoveButton
	if kind == CollBlocks {
		id, title, help, submit = "coll-release", i18n.CollRecReleaseTitle, i18n.CollRecReleaseHint, i18n.CollRecReleaseButton
	}
	return ds.Decisions{Label: ds.M(i18n.CollectionActionsTitle), Forms: []ds.ActionForm{{ID: id, Action: a.Action, CSRF: a.CSRF,
		Title: ds.M(title), Help: ds.M(help), Hidden: sentHidden(a.ETag, a.Key),
		Submit: ds.Button{Label: ds.M(submit), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}}}
}

// collPromiseLines are the items a promise names, each with whether it
// is still open.
func collPromiseLines(items []CollPromiseItem) *ds.LineItems {
	t := ds.Table{Caption: ds.M(i18n.CollRecPromiseItems), Density: "compact",
		Columns: columns([]i18n.Key{i18n.CollectionDocument, i18n.CollRecDue, i18n.CollRecItemAmount, i18n.CollectionLocalAmount, i18n.CollRecItemOpen},
			i18n.CollRecItemAmount, i18n.CollectionLocalAmount)}
	for _, it := range items {
		open := ds.Tag{Label: ds.M(i18n.CollRecItemCleared), Tone: ds.Success}
		if it.Open {
			open = ds.Tag{Label: ds.M(i18n.CollRecItemStillOpen), Tone: ds.Warning}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{dunningDocument(DunningItemRow{Document: it.Document, Reference: it.Reference}),
			ds.Date(it.Due), money(it.Amount), money(it.Local), open}})
	}
	return &ds.LineItems{Table: t}
}
