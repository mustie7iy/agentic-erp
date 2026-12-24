package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The collector's records (lane scrcoll, ADR-0065 As built, ADR-0085):
// who works which customer (collector assignments), the contacts with
// customers, the promises to pay and the dunning blocks. Each is a list
// by company, the latest first as the API orders it, a record's page and
// the form that records a new one; an assignment is removed and a block
// released from its page. The worklist links to the four lists. Every
// amount is the API's: a promise's paid amount as it judged it; the views
// add and compare nothing.

// The kinds of record, each a list, a page and a form.
const (
	CollCollectors = "collectors"
	CollContacts   = "contacts"
	CollPromises   = "promises"
	CollBlocks     = "blocks"
	// CollDisputes is the form that opens a dispute case: its list and its
	// pages are the dispute cases' own (collections_disputes.go).
	CollDisputes = "disputes"
	// CollDownPayments and CollRefunds are the forms that request a
	// customer down payment and a refund: their lists and pages are the
	// receivables documents' (ardocs.go).
	CollDownPayments = "down-payments"
	CollRefunds      = "refunds"
	// CollRequestRefund refunds a credit memo request's credit memo, the
	// request named by its number (refundCreditMemoRequest).
	CollRequestRefund = "request-refund"
)

// The lists' addresses, each record's page under it and the new record's
// form at its "new".
const (
	CollectorsPath = "/collector-assignments"
	ContactsPath   = "/customer-contacts"
	PromisesPath   = "/promises-to-pay"
	BlocksPath     = "/dunning-blocks"
	// CollRemove removes an assignment, CollRelease releases a block: the
	// verbs of their routes under the record's page.
	CollRemove  = "remove"
	CollRelease = "release"
)

// The fields of the records' forms besides the shared ones.
const (
	FieldCollCustomer     = "customer"    // a customer typed by number or name
	FieldCollCustomerID   = "customer_id" // the customer the form's address resolved
	FieldCollCollector    = "collector_id"
	FieldCollContactName  = "contact_name"
	FieldCollContactDate  = "contact_date"
	FieldCollContactTime  = "contact_time"
	FieldCollNote         = "note"
	FieldCollResubmission = "resubmission_date"
	FieldCollAmount       = "amount"
	FieldCollReason       = "reason"
	FieldCollItemChoice   = "block_item" // a block's item, or none: the whole customer
	FieldCollAssignee     = "assignee_id"
	// FieldCollDisputed is the start of a case's item's amount's field,
	// the item's value (a clearing choice's) its end.
	FieldCollDisputed = "disputed_"
	// FieldCollCurrencyOf is the start of the hidden field holding that
	// item's currency, which its amount is in.
	FieldCollCurrencyOf = "currency_of_"
	// The fields of a down payment's and a refund's requests.
	FieldCollTaxCode       = "tax_code"
	FieldCollJurisdiction  = "tax_jurisdiction"
	FieldCollDueDate       = "due_date"
	FieldCollReference     = "reference"
	FieldCollPaymentMethod = "payment_method"
	FieldCollRequest       = "request"
)

// collPaths are the kinds' lists.
var collPaths = map[string]string{CollCollectors: CollectorsPath, CollContacts: ContactsPath, CollPromises: PromisesPath, CollBlocks: BlocksPath,
	CollDisputes:     DisputesPath,
	CollDownPayments: CustomerDownPaymentsPath, CollRefunds: CustomerRefundsPath, CollRequestRefund: MemoRequestRefundsPath}

// MemoRequestRefundsPath is where a credit memo request's refund is asked
// for, at its "new"; it has no list of its own (the refunds' is its).
const MemoRequestRefundsPath = "/credit-memo-refunds"

// collBackPath is the list a kind's form goes back to.
func collBackPath(kind string) string {
	if kind == CollRequestRefund {
		return CustomerRefundsPath
	}
	return collPaths[kind]
}

// CollListPath is the list of the kind with the query.
func CollListPath(kind string, q url.Values) string { return listPath(collPaths[kind], q) }

// CollRecordPath is a record's page.
func CollRecordPath(kind, id string) string { return collPaths[kind] + "/" + id }

// CollNewPath is the kind's new record's form, with what its address
// names (a company, a customer).
func CollNewPath(kind string, q url.Values) string { return listPath(collPaths[kind]+"/new", q) }

// collTexts are what a kind's screens say: the list's title, lead,
// refusal, empty state and icon, the new record's button and form, the
// record's title and the form's button.
type collTexts struct {
	title, lead, refused, empty, emptyBody, newLabel, formLead, record, submit, barred i18n.Key
	icon                                                                               string
}

// collTextsOf are the kinds' texts.
var collTextsOf = map[string]collTexts{
	CollCollectors: {i18n.CollRecCollectorsTitle, i18n.CollRecCollectorsLead, i18n.CollRecCollectorsRefused, i18n.CollRecCollectorsEmpty,
		i18n.CollRecCollectorsEmptyBody, i18n.CollRecCollectorsNew, i18n.CollRecCollectorsFormLead, i18n.CollRecCollectorTitle,
		i18n.CollRecCollectorsSubmit, i18n.CollRecCollectorsBarred, "person"},
	CollContacts: {i18n.CollRecContactsTitle, i18n.CollRecContactsLead, i18n.CollRecContactsRefused, i18n.CollRecContactsEmpty,
		i18n.CollRecContactsEmptyBody, i18n.CollRecContactsNew, i18n.CollRecContactsFormLead, i18n.CollRecContactTitle,
		i18n.CollRecContactsSubmit, i18n.CollRecContactsBarred, "phone"},
	CollPromises: {i18n.CollRecPromisesTitle, i18n.CollRecPromisesLead, i18n.CollRecPromisesRefused, i18n.CollRecPromisesEmpty,
		i18n.CollRecPromisesEmptyBody, i18n.CollRecPromisesNew, i18n.CollRecPromisesFormLead, i18n.CollRecPromiseTitle,
		i18n.CollRecPromisesSubmit, i18n.CollRecPromisesBarred, "calendar"},
	CollBlocks: {i18n.CollRecBlocksTitle, i18n.CollRecBlocksLead, i18n.CollRecBlocksRefused, i18n.CollRecBlocksEmpty,
		i18n.CollRecBlocksEmptyBody, i18n.CollRecBlocksNew, i18n.CollRecBlocksFormLead, i18n.CollRecBlockTitle,
		i18n.CollRecBlocksSubmit, i18n.CollRecBlocksBarred, "lock-closed"},
	CollDisputes: {title: i18n.CollectionDisputesTitle, newLabel: i18n.CollRecDisputesNew, formLead: i18n.CollRecDisputesFormLead,
		record: i18n.CollectionCaseTitle, submit: i18n.CollRecDisputesSubmit, barred: i18n.CollRecDisputesBarred, icon: "scales"},
	CollDownPayments: {title: i18n.ArDocDownPaymentsTitle, newLabel: i18n.ArDocDownPaymentsNew, formLead: i18n.ArDocDownPaymentsFormLead,
		record: i18n.ArDocDownPaymentTitle, submit: i18n.ArDocDownPaymentsSubmit, barred: i18n.ArDocDownPaymentsBarred, icon: "money-hand"},
	CollRefunds: {title: i18n.ArDocRefundsTitle, newLabel: i18n.ArDocRefundsNew, formLead: i18n.ArDocRefundsFormLead,
		record: i18n.ArDocRefundTitle, submit: i18n.ArDocRefundsSubmit, barred: i18n.ArDocRefundsBarred, icon: "receipt-money"},
	CollRequestRefund: {title: i18n.ArDocRefundsTitle, newLabel: i18n.ArDocRequestRefundLink, formLead: i18n.ArDocRequestRefundLead,
		record: i18n.ArDocRequestRefundTitle, submit: i18n.ArDocRequestRefundSubmit, barred: i18n.ArDocRefundsBarred, icon: "receipt-money"},
}

// CollRow is one record of a list, the fields its kind shows: the
// customer always; an assignment's collector; a contact's time, person
// reached and outcome; a promise's amount, date and paid amount; a
// block's document, reason and end date; and the record's status.
type CollRow struct {
	Path            string
	Company         string
	Customer        PartyName
	Collector       string
	CollectorActive bool
	At              time.Time // when it was assigned, contacted or recorded
	Contact         string
	Outcome         string // the outcome's name, data
	Resubmission    *time.Time
	Amount          *Money
	Paid            *Money
	Date            *time.Time // a promise's date, a block's end
	Document        string     // a block's item's document, "" for the whole customer
	Reason          string
	By              string
	Status          Label
}

// CollList is a list of one kind: its status tabs where it has
// statuses, the company filter, a page of records with the next page's
// path, the way to a new record for a person who may record one, and why
// there are none.
type CollList struct {
	Kind      string
	Tabs      []StatusTab
	Status    string
	Companies []Option // nil: the companies could not be listed
	Invalid   bool
	Refusal   *Refusal
	New       string
	Rows      []CollRow
	More      string
}

// CollRecords is a list of collector assignments, contacts, promises or
// blocks on the list template (ADR-0085).
func CollRecords(s Shell, l CollList) templ.Component {
	return Screen(s, collListPage(l))
}

// collListPage fills the list.
func collListPage(l CollList) ds.ListPage {
	x := collTextsOf[l.Kind]
	list := statusList{Title: x.title, Lead: x.lead, TabsLabel: i18n.CollectionStatusNav, NewLabel: x.newLabel, RefusedTitle: x.refused,
		Path: collPaths[l.Kind], FilterID: "coll-" + l.Kind + "-company", New: l.New, Status: l.Status, Tabs: l.Tabs, Companies: l.Companies,
		Invalid: l.Invalid, Refusal: l.Refusal}
	p := list.page(func() ds.Table { return collTable(l, x) })
	p.Header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.CollectionNav), Href: CollectionsPath}, {Label: ds.M(x.title)}}
	return p
}

// collColumns are each kind's columns, the numeric ones last named.
var collColumns = map[string][]i18n.Key{
	CollCollectors: {i18n.CollectionCustomer, i18n.CollRecCollector, i18n.CollectionCompany, i18n.CollRecAssigned, i18n.CollectionStatus},
	CollContacts: {i18n.CollRecContactedAt, i18n.CollectionCustomer, i18n.CollRecContactName, i18n.CollRecOutcome, i18n.CollRecResubmission,
		i18n.CollRecBy},
	CollPromises: {i18n.CollectionCustomer, i18n.CollRecPromisedAmount, i18n.CollRecPromisedDate, i18n.CollRecPaidAmount, i18n.CollectionStatus,
		i18n.CollRecBy},
	CollBlocks: {i18n.CollectionCustomer, i18n.CollectionDocument, i18n.CollectionReason, i18n.CollRecValidTo, i18n.CollectionStatus,
		i18n.CollRecRecorded},
}

// collTable is a page of records, each linked to its page.
func collTable(l CollList, x collTexts) ds.Table {
	t := ds.Table{Caption: ds.M(x.title), Columns: columns(collColumns[l.Kind], i18n.CollRecPromisedAmount, i18n.CollRecPaidAmount),
		Empty: ds.Empty{Icon: x.icon, Title: ds.M(x.empty), Body: ds.M(x.emptyBody)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: collCells(l.Kind, r)})
	}
	return t
}

// collCells are a record's cells in its kind's columns.
func collCells(kind string, r CollRow) []templ.Component {
	customer := partyCell(r.Customer)
	switch kind {
	case CollCollectors:
		return []templ.Component{customer, collectorName(r.Collector, r.CollectorActive), code(r.Company), ds.Date(r.At.UTC()),
			labelTag(r.Status, collTone(r.Status))}
	case CollContacts:
		return []templ.Component{ds.DateTime(r.At), customer, party(r.Contact), ds.Data(r.Outcome), optionalDate(r.Resubmission), party(r.By)}
	case CollPromises:
		return []templ.Component{customer, optionalMoney(r.Amount), optionalDate(r.Date), optionalMoney(r.Paid), labelTag(r.Status, collTone(r.Status)),
			party(r.By)}
	default:
		return []templ.Component{customer, collDocument(r.Document), ds.Excerpt(r.Reason), optionalDate(r.Date), labelTag(r.Status, collTone(r.Status)),
			ds.Date(r.At.UTC())}
	}
}

// collectorName is a collector's name, marked when they may no longer
// work the company's worklist.
func collectorName(name string, active bool) templ.Component {
	if active {
		return party(name)
	}
	return ds.Group(party(name), ds.Value(" "), ds.Tag{Label: ds.M(i18n.CollectionCollectorInactive), Tone: ds.Warning})
}

// collDocument is a block's item's document, or the words for the whole
// customer.
func collDocument(number string) templ.Component {
	if number == "" {
		return ds.M(i18n.CollRecWholeCustomer)
	}
	return ds.Code(number)
}

// collTone is the tone of a record's status; the word says it.
func collTone(l Label) string {
	switch l.Key {
	case i18n.CollRecActive, i18n.CollRecOpen:
		return ds.Info
	case i18n.CollRecKept:
		return ds.Success
	case i18n.CollRecBroken:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// collRecordLinks are the worklist's links to the collector's records:
// the assignments, the contacts and the promises, read with the
// worklist's own permission, and the dunning blocks for a person who may
// read dunning.
func collRecordLinks(blocks bool) templ.Component {
	links := []templ.Component{}
	for _, kind := range []string{CollCollectors, CollContacts, CollPromises, CollBlocks} {
		if kind != CollBlocks || blocks {
			links = append(links, ds.Link{Label: ds.M(collTextsOf[kind].title), Href: collPaths[kind], Standalone: true})
		}
	}
	return ds.Group(links...)
}
