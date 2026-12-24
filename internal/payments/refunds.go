package payments

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Customer refunds (V011, ADR-0038 As built V011): a run pays each
// customer refund the receivables context holds requested, as a payment of
// its own (kind refund) to the customer's bank account, through the run's
// controls: the release by a person other than the proposer and the second
// approval above the company's limit, the bank file, the audit and the
// events. The refund's items stay reserved for the refund in the ledger,
// not for the run, so a run rejected or a payment dropped leaves the
// refund requested with its items held; the payment's posting settles
// them as the refund's (ledger.Settlement.ReservedFor) and records the
// refund paid, in the same transaction.

// CustomerBlocked leaves out a refund whose customer is not active, is not
// set up in the company or is blocked for posting there: a customer's
// supplier_blocked.
const CustomerBlocked = "customer_blocked"

// Refunds is what payments reads and records about customer refunds
// (receivables context, through the adapter in internal/app, so neither
// context imports the other): the requested refunds a run pays, one
// refund, their document numbers, and that a run's payment paid one.
type Refunds interface {
	Due(ctx context.Context, legalEntity uuid.UUID, currency string, by time.Time) ([]Refund, error)
	Refund(ctx context.Context, id uuid.UUID) (Refund, error)
	Numbers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) // what a payment or an exclusion shows beside its refund's id
	Paid(ctx context.Context, id uuid.UUID, paid RefundPaid) error
}

// Refund is a customer refund as a run pays it: Amount, its items'
// credits, in its currency; Method the payment method it names, or nil.
type Refund struct {
	ID, CustomerID uuid.UUID
	DocumentNumber string
	Currency       string
	Amount         money.Minor
	Method         *string
	RequestedOn    time.Time
	Items          []RefundItem
}

// RefundItem is a credit item a refund pays out: Amount positive, as a
// payment item pays it.
type RefundItem struct {
	ledger.ItemRef
	Amount      money.Minor
	PostingDate time.Time
}

// RefundPaid is the payment that paid a refund and its posting.
type RefundPaid struct {
	RunID, PaymentID uuid.UUID
	RunNumber        string
	EntryYear        int16
	EntryID          uuid.UUID
	PaidOn           time.Time
}

// dueRefunds are the company's requested refunds in the run's currency
// requested by the run date, leaving out those another live run pays and
// those with an item posted after the run date (a later run pays them: the
// ledger clears no item before it was posted). The caller holds the
// proposals lock (build), which a cancellation takes too. The refunds
// live runs hold are read first: one a release pays meanwhile is then no
// longer requested when Due reads it.
func (e *Endpoints) dueRefunds(ctx context.Context, tx pgx.Tx, r Run) ([]Refund, error) {
	held, err := heldRefunds(ctx, tx, r.LegalEntityID)
	if err != nil {
		return nil, err
	}
	due, err := e.Refunds.Due(ctx, r.LegalEntityID, r.Currency, r.RunDate)
	if err != nil {
		return nil, err
	}
	out := make([]Refund, 0, len(due))
	for _, f := range due {
		later := slices.ContainsFunc(f.Items, func(it RefundItem) bool { return it.PostingDate.After(r.RunDate) })
		if !later && !slices.Contains(held, f.ID) {
			out = append(out, f)
		}
	}
	return out, nil
}

// heldRefunds are the company's refunds a live run pays (liveRun).
func heldRefunds(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID) ([]uuid.UUID, error) {
	rows, _ := tx.Query(ctx, `SELECT p.customer_refund_id FROM payments.payment p
		JOIN payments.payment_run r ON r.tenant_id = p.tenant_id AND r.id = p.payment_run_id
		WHERE r.legal_entity_id = $1 AND p.kind = 'refund' AND `+liveRun+` AND NOT `+dropped, legalEntity)
	held, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("payments: read the refunds live runs of %s pay: %w", legalEntity, err)
	}
	return held, nil
}

// refundPlan is what a proposal needs to pay the due refunds: the
// customers as payees and the refunds' items no longer payable.
type refundPlan struct {
	refunds   []Refund
	payees    map[uuid.UUID]partner.Payee
	unpayable map[ledger.ItemRef]string
}

// planRefunds reads the due refunds' customers and which of their items
// can no longer be settled (reversed or no longer open), for payRefunds.
func (e *Endpoints) planRefunds(ctx context.Context, tx pgx.Tx, r Run) (refundPlan, error) {
	refunds, err := e.dueRefunds(ctx, tx, r)
	if err != nil || len(refunds) == 0 {
		return refundPlan{}, err
	}
	customers := make([]uuid.UUID, len(refunds))
	var items []ledger.ItemRef
	for i, f := range refunds {
		customers[i] = f.CustomerID
		for _, it := range f.Items {
			items = append(items, it.ItemRef)
		}
	}
	plan := refundPlan{refunds: refunds}
	if plan.payees, err = e.Payees.CustomerPayees(ctx, r.LegalEntityID, customers, r.RunDate); err != nil {
		return refundPlan{}, err
	}
	if plan.unpayable, err = e.OpenItems.Unpayable(ctx, items); err != nil {
		return refundPlan{}, err
	}
	return plan, nil
}

// refundRoute is how a refund is paid, or the reason it is left out: by
// the method it names alone, as an item fixing one is (router.fixed), but
// never marked fixed (a payment's fixed method is its items' own); else
// in a run for one house bank through it, and in one without, by the
// first method of the company's run order that a ranked bank pays with,
// a customer naming no methods of its own (NoHouseBank when none).
func (rt router) refundRoute(method *string) (via, string) {
	if method != nil {
		v, reason := rt.fixed(*method)
		v.fixed = false
		return v, reason
	}
	if !rt.byMethod {
		return via{}, ""
	}
	if len(rt.methods) == 0 {
		return via{}, NoHouseBank
	}
	m := rt.methods[0]
	bank := rt.banks[m]
	return via{bank: &bank, method: &m}, ""
}

// refundReason is a supplier's exclusion reason as a refund's customer
// gives it: customer_blocked for supplier_blocked; a customer has no
// payment block (partner.Payees.CustomerPayees).
func refundReason(reason string) string {
	if reason == SupplierBlocked {
		return CustomerBlocked
	}
	return reason
}

// payRefunds adds a payment per due refund, whole and never netted with
// anything else, to its customer's bank account; a refund its customer
// cannot be paid for (customer_blocked, no bank account, a bank change),
// with an item no longer payable, or that no ranked house bank pays, is
// left out with the reason in an exclusion of its own.
func (pr *proposal) payRefunds(plan refundPlan, r Run, entityCode string, holdDays int) error {
	for _, f := range plan.refunds {
		payee, found := plan.payees[f.CustomerID]
		reason := refundReason(exclusion(payee, found, r.RunDate, holdDays))
		if reason == "" {
			reason = itemReasonOf(f, plan.unpayable)
		}
		v, unrouted := pr.route.refundRoute(f.Method)
		if reason == "" {
			reason = unrouted
		}
		if reason != "" {
			pr.rxRefunds, pr.rxCustomers = append(pr.rxRefunds, f.ID), append(pr.rxCustomers, f.CustomerID)
			pr.rxReasons, pr.rxAmounts = append(pr.rxReasons, reason), append(pr.rxAmounts, f.Amount)
			continue
		}
		total, err := money.Sum(pr.total, f.Amount)
		if err != nil {
			return errTooLarge("the run")
		}
		pr.total = total
		id := pr.payment(f.CustomerID, *payee.BankAccountID, v, [3]money.Minor{f.Amount, 0, 0}, KindRefund, nil, r, entityCode)
		refund := f.ID
		pr.refunds[len(pr.refunds)-1] = &refund
		for _, it := range f.Items {
			pr.itemPays, pr.itemYears, pr.itemEntries, pr.itemLines = append(pr.itemPays, id), append(pr.itemYears, it.FiscalYear), append(pr.itemEntries, it.EntryID), append(pr.itemLines, it.LineNo)
			pr.itemAmounts, pr.itemDiscounts, pr.itemDue = append(pr.itemAmounts, it.Amount), append(pr.itemDiscounts, 0), append(pr.itemDue, f.RequestedOn)
			pr.itemWHT, pr.itemRefund = append(pr.itemWHT, 0), append(pr.itemRefund, true)
		}
	}
	return nil
}

// itemReasonOf is why a refund cannot be paid for its items (itemReason),
// or "" when every one is still payable.
func itemReasonOf(f Refund, unpayable map[ledger.ItemRef]string) string {
	held := map[ledger.ItemRef]string{}
	for _, it := range f.Items {
		if why, ok := unpayable[it.ItemRef]; ok {
			held[it.ItemRef] = why
		}
	}
	if len(held) == 0 {
		return ""
	}
	return itemReason(held)
}

// postRefund posts a released run's payment of a refund: the entry that
// settles the refund's credit items against the house bank, as the
// refund's reservation (ReservedFor), and records the refund paid, in the
// request's transaction, so a retry finds the payment posted and posts
// nothing twice. A refund whose items can no longer be paid is dropped,
// as a supplier's items are.
func (e *Endpoints) postRefund(ctx context.Context, tx pgx.Tx, actor reqctx.Principal, r Run, p Payment) (bool, error) {
	items := itemRefs(p)
	unpayable, err := e.OpenItems.Unpayable(ctx, items)
	if err != nil {
		return false, err
	}
	if len(unpayable) > 0 {
		return false, e.dropPayment(ctx, tx, actor, r, p, itemReason(unpayable), taxCheck{})
	}
	f, err := e.Refunds.Refund(ctx, *p.RefundID)
	if err != nil {
		return false, err
	}
	hb, err := payingBank(ctx, tx, r, p)
	if err != nil {
		return false, err
	}
	text := "Refund " + f.DocumentNumber + ", payment run " + r.DocumentNumber
	entry, err := e.Postings.Settle(ctx, ledger.Settlement{LegalEntityID: r.LegalEntityID, DocumentType: DocumentType, PostingDate: r.RunDate,
		Currency: r.Currency, BankAccountID: hb.GLAccountID, Reference: &p.EndToEndID, HeaderText: &text, SourceContext: "payments",
		SourceDocumentID: p.ID, Items: items, ReservedFor: f.ID})
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET journal_entry_year = $2, journal_entry_id = $3 WHERE id = $1`, p.ID, entry.FiscalYear, entry.ID); err != nil {
		return false, fmt.Errorf("payments: record the posting of payment %s: %w", p.ID, err)
	}
	if err := e.Refunds.Paid(ctx, f.ID, RefundPaid{RunID: r.ID, RunNumber: r.DocumentNumber, PaymentID: p.ID, EntryYear: entry.FiscalYear, EntryID: entry.ID, PaidOn: r.RunDate}); err != nil {
		return false, err
	}
	return true, report(ctx, tx, r)
}
