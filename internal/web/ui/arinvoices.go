package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Customer invoices: the list, an invoice, credit memo or debit memo with
// its e-invoices, its form, its posting and reversal, and its e-invoice's
// rendering and sending (batch 119, lane arinvoices; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with ArInvoice.
// InvoicesPath (/invoices) is the suppliers' invoices in payables.

// ArInvoicesPath is the customer invoices' list, NewArInvoicePath the form
// of a new one.
const (
	ArInvoicesPath   = "/customer-invoices"
	NewArInvoicePath = ArInvoicesPath + "/new"
)

// ArInvoicePath is a customer invoice's page: a billing document, an
// incoming payment, a statement's line, a dunning notice and a dispute
// link an invoice to it.
func ArInvoicePath(id string) string { return ArInvoicesPath + "/" + id }

// The segments after an invoice's page: its posting, its reversal, its
// e-invoice's rendering (a POST) and sending, and its e-invoice's XML.
const (
	ArInvoicePost            = "post"
	ArInvoiceReverse         = "reverse"
	ArInvoiceCancel          = "cancel"
	ArInvoiceEInvoice        = "e-invoice"
	ArInvoiceEInvoiceSend    = "e-invoice/send"
	ArInvoiceEInvoiceContent = "e-invoice/content"
)

// ArInvoiceActionPath is the address of one of an invoice's actions.
func ArInvoiceActionPath(id, segment string) string { return ArInvoicePath(id) + "/" + segment }

// The names of the lane's query parameters and form fields: the list's
// filters as the API names them, the form's customer and the invoice a
// credit memo names by their numbers, an e-invoice's credit note reason,
// connector and business type, and the form's added line.
const (
	FieldArInvoiceKind            = "kind"
	FieldArInvoiceCustomer        = CustomerFilter
	FieldArInvoiceReference       = "reference_invoice_id"
	FieldArInvoiceCustomerNumber  = "customer"
	FieldArInvoiceReferenceNumber = "reference_number"
	FieldArInvoiceTerm            = "payment_term_code"
	FieldArInvoiceReasonCode      = "reason_code"
	FieldArInvoiceReasonText      = "reason_text"
	FieldArInvoiceConnector       = "connector_id"
	FieldArInvoiceBusinessType    = "business_type"
	FieldArInvoiceEInvoice        = "e_invoice_id"
)

// ArInvoicesFor is the list with the filters q holds.
func ArInvoicesFor(q url.Values) string { return listPath(ArInvoicesPath, q) }

// NewArInvoiceFor is the form filled with what q holds: a credit memo of
// an invoice, its company, customer and currency.
func NewArInvoiceFor(q url.Values) string { return listPath(NewArInvoicePath, q) }

// ArInvoiceList is the list: the status tabs, the filters, a page of
// documents with the next page's path ("" on the last), the form of a new
// one for a person who may enter one, and the API's refusal to list them
// or a filter in the address that is not valid.
type ArInvoiceList struct {
	Tabs    []StatusTab
	Filters ArInvoiceFilters
	Kinds   []EnumValue
	Rows    []ArInvoiceRow
	More    string
	New     string
	Invalid bool
	Refusal *Refusal
}

// ArInvoiceFilters are the list's filters as chosen: the status (a tab),
// the kind, a document number, and the customer and the invoice a link
// filtered it by (kept hidden).
type ArInvoiceFilters struct {
	Status, Kind, Number, Customer, Reference string
	Companies                                 []Option // nil: the companies could not be listed
}

// ArInvoiceRow is a document of the list.
type ArInvoiceRow struct {
	Path, Number string
	Kind, Status Label
	Company      string
	Customer     PartyName
	Date         time.Time
	Due          *time.Time
	Gross        Money
}

// ArInvoicePage is a customer invoice, credit memo or debit memo: what the
// API says of it, the documents it links to, what was just done to it,
// the API's refusal of what was asked, its actions and its e-invoice.
type ArInvoicePage struct {
	Number                   string
	Kind, Status             Label
	Company, Customer        string
	SoldTo                   string // the party the source document sold to, when the customer pays for another (V251); "" otherwise
	CustomerPath, Statement  string // the customer's page and statement; "" for a person who may not read them
	Date                     time.Time
	Posting, Due             *time.Time
	Term                     string
	Net, Tax, Gross          Money
	Reference, ReferencePath string // the invoice a credit memo names
	Source                   string // the number of the document it was entered from
	Entry, EntryPath         string
	Reversal, ReversalPath   string
	ReversalDate             *time.Time
	ReversalReason           string
	CancellationReason       string
	Items                    []ArInvoiceItem
	Memos, NewMemo           string // the credit memos naming the invoice; the form of one
	Audit                    string
	Done                     i18n.Key
	Refusal                  *Refusal
	Post                     *ArInvoicePostForm
	Reverse                  *ArInvoiceReverseForm
	Cancel                   *ArInvoiceCancelForm
	Refund                   *RefundOffer     // a posted credit memo's refund (V015)
	EInvoice                 *ArEInvoicePanel // nil: not shown
	// Lane scrcoll: a posted memo's refund and a written-off invoice's bad
	// debt relief, the draft's change and the invoice's reliefs.
	More          []ArAction
	Edit, Reliefs string
}

// ArInvoiceItem is an item of the document, its tax as the API calculated
// it.
type ArInvoiceItem struct {
	No                                    int32
	Description, Account, TaxCode, Region string
	CostCenter, ProfitCenter              string
	Net, Tax, Gross                       Money
}

// ArInvoicePostForm posts a draft, on a posting date or its own.
type ArInvoicePostForm struct {
	Action, CSRF, ETag, Key, Date string
	DateError                     i18n.Key
}

// ArInvoiceReverseForm reverses a posted memo with a reason, on a posting
// date or the memo's own.
type ArInvoiceReverseForm struct {
	Action, CSRF, ETag, Key, Reason, Date string
	ReasonError, DateError                i18n.Key
}

// ArInvoiceCancelForm cancels a draft a person entered, with a reason.
type ArInvoiceCancelForm struct {
	Action, CSRF, ETag, Key, Reason string
	ReasonError                     i18n.Key
}

// ArEInvoicePanel is the document's e-invoice: the one rendered (nil:
// none yet) or its read's refusal, its forms, why the person may not use
// them, and the link to its XML.
type ArEInvoicePanel struct {
	Refusal  *Refusal
	Doc      *ArEInvoice
	Render   *ArEInvoiceRenderForm
	Send     *ArEInvoiceSendForm
	Why      i18n.Key
	Download string
}

// ArEInvoice is an e-invoice as the API gives it.
type ArEInvoice struct {
	Status, Kind           Label
	TypeCode, Spec         string
	Issue, Rendered        time.Time
	Net, Tax, Gross        Money
	Reference              string
	ReasonCode, ReasonText string
	Problems               []ArEInvoiceProblem
	Transmission           *ArEInvoiceTransmission
}

// ArEInvoiceProblem is what a render found missing or wrong: the API's
// rule, the business term and its message, shown as data.
type ArEInvoiceProblem struct{ Rule, Term, Message string }

// ArEInvoiceTransmission is an e-invoice's submission to the provider as
// the API reports it.
type ArEInvoiceTransmission struct {
	Status                        Label
	Outcome                       *Label
	Connector, BusinessType       string
	ProviderStatus, Tracking      string
	ProblemCode, ProblemDetail    string
	DeliveryStatus, TaxDataStatus string
	Attempts                      int32
	Submitted, Completed          *time.Time
}

// ArEInvoiceRenderForm renders the document as its e-invoice: a credit
// memo's with the reason its credit note gives.
type ArEInvoiceRenderForm struct {
	Action, CSRF, Key    string
	CreditNote, Again    bool
	Code, Text           string
	CodeError, TextError i18n.Key
	Reasons              Lookup // the reasons a credit note may give, searched (lookups.go)
}

// ArEInvoiceSendForm sends a valid e-invoice through a provider's
// connector as a business type; Again after a failed submission.
type ArEInvoiceSendForm struct {
	Action, CSRF, ETag, Key, EInvoice string
	Connectors                        []Option
	BusinessTypes                     []EnumValue
	BusinessType                      string
	ConnectorError, TypeError         i18n.Key
	Again                             bool
}

// ArInvoiceForm is the form of a new invoice, credit memo or debit memo:
// its header as typed with each field's error by its name, its lines, the
// pick lists of its fields (lookups.go: the customers and a line's
// accounts searched, the currencies, the payment terms and the company's
// output tax codes and tax regions listed), the accounts suggested to a
// person who may not read that list, and the API's refusal; Barred, for
// a person who may not enter one, draws a notice in its place.
type ArInvoiceForm struct {
	Barred     bool
	Action     string
	CSRF, Key  string
	Companies  []Option
	Kinds      []EnumValue
	Kind       string
	Customer   string
	Reference  string
	Date       string
	Posting    string
	Currency   string
	Term       string
	Errors     map[string]i18n.Key
	Lines      []ArInvoiceLine
	LinesError i18n.Key
	Accounts   []Option
	Picks      ArInvoicePicks
	CanAdd     bool
	Refusal    *Refusal
	// Edit is the draft the form changes (lane scrcoll,
	// updateCustomerInvoice); nil: the form enters a new document.
	Edit *ArInvoiceDraft
}

// ArInvoicePicks are the pick lists of the form's fields.
type ArInvoicePicks struct {
	Customers, Currencies, Terms, Accounts, TaxCodes, Regions Lookup
}

// ArInvoiceDraft is the draft a form changes: its number, its ETag, and
// its company, kind and customer, which do not change, shown and sent.
type ArInvoiceDraft struct {
	Number, ETag, Company, CompanyName string // Company: its id
	Kind                               Label
}

// ArInvoiceLine is a line as typed, each field's error by its name, and
// what the API said of it (its own words: data).
type ArInvoiceLine struct {
	No                                                  int
	Description, Account, Amount, TaxCode, Jurisdiction string
	Errors                                              map[string]i18n.Key
	Refused                                             []string
}
