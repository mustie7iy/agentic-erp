package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Incoming payments: the list, the unapplied receipts, a payment with its
// applications, the form that applies one to open items, and its reset
// (batch 119, lane receipts; ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with ArReceipt: Receipt and Receipts
// are the goods receipts' on a supplier's invoice, GoodsReceipt… and GR
// Purchasing's, so the lane's file and names say whose receipts they are.

// ArReceiptsPath is the incoming payments' list, UnappliedArReceiptsPath
// the receipts not yet applied, NewArReceiptPath the form of a new
// payment.
const (
	ArReceiptsPath          = "/receipts"
	UnappliedArReceiptsPath = ArReceiptsPath + "/unapplied"
	NewArReceiptPath        = ArReceiptsPath + "/new"
)

// ArReceiptPath is an incoming payment's page: a customer invoice it
// cleared and a statement's line link to it.
func ArReceiptPath(id string) string { return ArReceiptsPath + "/" + id }

// ArReceiptReset is the segment of a payment's reset under its page,
// ArReceiptApply that of the form applying what it left on account.
const (
	ArReceiptReset = "reset"
	ArReceiptApply = "apply"
)

// The new payment's fields: the receipt (its journal entry's id) and the
// day it was posted, by which the form finds it among the receipts not yet
// applied; the customer by number; whether what the items do not take is
// left on the customer's account.
const (
	FieldArReceipt          = "receipt"
	FieldArReceiptDay       = "receipt_date"
	FieldArReceiptCustomer  = "customer"
	FieldArReceiptOnAccount = "on_account"
)

// ArReceiptsFor is the incoming payments' list with the query.
func ArReceiptsFor(q url.Values) string { return listPath(ArReceiptsPath, q) }

// UnappliedArReceiptsFor is the receipts not yet applied with the query.
func UnappliedArReceiptsFor(q url.Values) string { return listPath(UnappliedArReceiptsPath, q) }

// NewArReceiptFor is the form applying a receipt with the query.
func NewArReceiptFor(q url.Values) string { return listPath(NewArReceiptPath, q) }

// ArReceiptRow is an incoming payment in the list: its document, its
// posting date, its company and customer by code or number and name, the
// receipt's amount, and whether it was reset since.
type ArReceiptRow struct {
	Path     string
	Number   string
	Date     time.Time
	Company  string
	Customer PartyName
	Amount   Money
	Reset    bool
}

// ArReceiptList is the incoming payments' list (listIncomingPayments):
// the companies to filter by, a page of payments, the next page's path,
// the way to the receipts not yet applied, and the API's refusal.
type ArReceiptList struct {
	Companies []Option
	Rows      []ArReceiptRow
	More      string
	Unapplied string
	Refunds   string // the customer refunds' list (batch 142's screens)
	Refusal   *Refusal
	Invalid   bool
}

// ArUnappliedRow is a receipt not yet applied: its journal entry (number
// and page), posting date and text, the incoming payments clearing
// account and house bank it waits on, its amount, the bank statement and
// line that posted it (Statement "" when the API names none), and the
// form applying it ("" for a person who may not).
type ArUnappliedRow struct {
	Entry        string
	Number       string
	Date         time.Time
	Text         string
	Account      string
	Bank         string
	Amount       Money
	Statement    string
	StatementRef string
	Line         int32
	Apply        string
	Proposal     string // its open proposal's page (receipt_proposals.go), "" without one
}

// ArUnappliedList is the receipts not yet applied of a company
// (listUnappliedReceipts): the companies to choose from, a page of
// receipts, the next page's path and the API's refusal.
type ArUnappliedList struct {
	Companies []Option
	Rows      []ArUnappliedRow
	More      string
	Refusal   *Refusal
	Invalid   bool
	Proposals string                  // the company's receipt proposals (receipt_proposals.go)
	Run       *ReceiptProposalRunForm // the run that proposes matches, for a person who may
}

// ArReceiptCredit is what an incoming payment left on the customer's
// account, which the on-account form applies: the payment (number and
// page), its customer, and the credit left and still open.
type ArReceiptCredit struct {
	Payment  string
	Path     string
	Customer string
	Amount   Money
	Open     Money
}

// ArReceiptForm applies a receipt to a customer's open items
// (createIncomingPayment), or, with Credit, what a payment left on account
// (applyIncomingPaymentOnAccount): the receipt (nil when it no longer
// waits: Gone), the customer by number, a page of its open items to
// choose from, the posting date, whether the rest is left on account, the
// form's idempotency key, what is wrong with what was sent, and the API's
// refusals. The form adds nothing up: whether the items and the receipt
// agree is the API's to say.
type ArReceiptForm struct {
	Action        string
	Barred        bool // the person may not apply receipts: no form
	Invalid       bool
	Gone          bool
	Receipt       *ArUnappliedRow
	Credit        *ArReceiptCredit
	Company       string
	ReceiptID     string
	ReceiptDay    string
	Customer      string
	CustomerName  string
	CustomerError i18n.Key
	Customers     Lookup // the customers' pick list the filter searches (lookups.go)
	CSRF          string
	Key           string
	Page          string
	Date          string
	DateError     i18n.Key
	ChooseError   i18n.Key
	OnAccount     bool
	Items         []ClearingChoice
	ItemsRefusal  *Refusal
	More          string
	Refusal       *Refusal
}

// ArReceiptItem is an item a payment paid: its entry (number and page),
// its customer, its reference, what was paid of it and what it stood at
// (a credit negative), and the application of the credit on account that
// paid it (0: the receipt itself).
type ArReceiptItem struct {
	Number      string
	Entry       string
	Customer    PartyName
	Reference   string
	Amount      Money
	ItemAmount  Money
	Application int32
}

// ArReceiptApplication is an application of the payment's credit on
// account: its number, posting date, what it applied and left on account,
// its clearing entry, and whether it was undone.
type ArReceiptApplication struct {
	No                 int32
	Date               time.Time
	Amount, OnAccount  Money
	Entry, EntryNumber string
	Reset              bool
}

// ArReceiptApplicationReset is the segment of an application's undoing
// under the payment's page: /receipts/{id}/applications/{no}/reset.
const ArReceiptApplicationReset = "reset"

// ArReceiptApplicationPath is an application's undoing.
func ArReceiptApplicationPath(id string, no int32) string {
	return ArReceiptPath(id) + "/applications/" + strconv.Itoa(int(no)) + "/" + ArReceiptApplicationReset
}

// ArReceiptResetForm undoes the payment: its ETag as If-Match, the form's
// own idempotency key, and the reason as typed with what is wrong with it.
type ArReceiptResetForm struct {
	Action, CSRF, ETag, Key string
	Reason                  string
	ReasonError             i18n.Key
}

// ArReceiptDispute is the segment of a dispute case opened on what a
// payment paid short (V078).
const ArReceiptDispute = "dispute"

// ArReceiptDisputeForm opens a dispute case on what the payment paid
// short: the form's own idempotency key, and the reason as typed with
// what is wrong with it.
type ArReceiptDisputeForm struct {
	Action, CSRF, Key string
	Reason            string
	ReasonError       i18n.Key
}

// ArReceiptPage is one incoming payment (getIncomingPayment): its
// document, status, company, customer and posting date; the receipt's
// amount, the payment difference and cash discount, what it left on
// account and what of that is still open (nil: nothing); the receipt's
// entry, its clearing account and the statement line that posted it; the
// clearing entry; the items paid; its reset (ResetAt nil while it holds);
// the person's actions (nil when not offered); what was just done and
// the API's refusal.
type ArReceiptPage struct {
	Number         string
	Status         Label
	Company        string
	Customer       string
	Date           time.Time
	Amount         Money
	Difference     Money
	CashDiscount   Money
	OnAccount      *Money
	OnAccountOpen  *Money
	Receipt        string
	ReceiptNumber  string
	ReceiptAccount string
	Statement      string
	StatementRef   string
	StatementLine  int32
	Clearing       string
	ClearingNumber string
	Items          []ArReceiptItem
	ResetAt        *time.Time
	ResetReason    string
	ResetEntry     string
	Reset          *ArReceiptResetForm
	Apply          string
	Applications   []ArReceiptApplication // its credit's, in their order (lane scrcoll)
	Undo           *ArAction              // the latest application's undoing; nil: not offered
	Refund         *RefundOffer           // a refund of its credit on account (V011)
	Dispute        *ArReceiptDisputeForm  // a dispute case on what it paid short (V078)
	Done           i18n.Key
	Refusal        *Refusal
}
