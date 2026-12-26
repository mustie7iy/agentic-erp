package receivables

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Receipt proposals (approved list V008, slice A; ADR-0063 As built
// V008): for the receipts waiting on a company's incoming payments
// clearing accounts, the rules (receipt_rules.go) propose the customer
// and the open items each pays. A proposal posts nothing. A person who
// may apply incoming payments accepts it, which applies the receipt
// through ApplyPayment, the one way a receipt is applied (§6), or rejects
// it with a reason; what was rejected is not proposed again.

// A receipt proposal's statuses.
const (
	ProposalOpen       = "open"
	ProposalAccepted   = "accepted"
	ProposalRejected   = "rejected"
	ProposalSuperseded = "superseded"
)

// ReceiptProposal is what the rules, or the receipt matching agent
// (rule RuleAssistant, in SessionID), propose for one receipt.
type ReceiptProposal struct {
	ID             uuid.UUID
	LegalEntityID  uuid.UUID
	ReceiptYear    int16
	ReceiptEntryID uuid.UUID
	CustomerID     uuid.UUID
	Currency       string
	Exponent       int
	Amount         money.Minor
	Rule           string
	Confidence     string
	Reason         string
	// SessionID is the agent session an assistant's proposal came from
	// (agents context); nil for a rule's. Its agent is CreatedBy.
	SessionID *uuid.UUID
	Status    string
	// PaymentID and PaymentNumber are the incoming payment an accepted
	// proposal applied; DecisionReason why a rejected one was rejected.
	PaymentID      *uuid.UUID
	PaymentNumber  *string
	DecisionReason *string
	DecidedAt      *time.Time
	DecidedBy      *uuid.UUID
	Items          []ProposalItem
	Version        int32
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
	UpdatedAt      time.Time
	UpdatedBy      uuid.UUID
}

// ProposalItem is an open item a proposal names, with what was open of it
// when it was proposed.
type ProposalItem struct {
	ItemNo     int32       `json:"item_no"`
	FiscalYear int16       `json:"fiscal_year"`
	EntryID    uuid.UUID   `json:"journal_entry_id"`
	LineNo     int32       `json:"line_no"`
	Amount     money.Minor `json:"amount"`
}

func (i ProposalItem) ref() ledger.ItemRef {
	return ledger.ItemRef{FiscalYear: i.FiscalYear, EntryID: i.EntryID, LineNo: i.LineNo}
}

// refs are the proposal's items as the ledger names them, in their order.
func (r ReceiptProposal) refs() []ledger.ItemRef {
	out := make([]ledger.ItemRef, len(r.Items))
	for i, it := range r.Items {
		out[i] = it.ref()
	}
	return out
}

// proposalSelect reads receipt proposals with their items by item number.
const proposalSelect = `SELECT d.id, d.legal_entity_id, d.receipt_entry_year, d.receipt_entry_id, d.customer_id, d.currency, c.exponent, d.amount, d.rule,
		d.confidence, d.reason, d.session_id, d.status, d.incoming_payment_id,
		(SELECT p.document_number FROM receivables.incoming_payment p WHERE p.tenant_id = d.tenant_id AND p.id = d.incoming_payment_id),
		d.decision_reason, d.decided_at, d.decided_by,
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'fiscal_year', i.fiscal_year, 'journal_entry_id', i.journal_entry_id, 'line_no', i.line_no,
			'amount', i.amount) ORDER BY i.item_no)
		 FROM receivables.receipt_proposal_item i WHERE i.tenant_id = d.tenant_id AND i.proposal_id = d.id),
		d.version, d.created_at, d.created_by, d.updated_at, d.updated_by
	FROM receivables.receipt_proposal d JOIN ref.currency c ON c.code = d.currency`

func scanProposal(row pgx.Row) (ReceiptProposal, error) {
	var r ReceiptProposal
	columns := []any{&r.ID, &r.LegalEntityID, &r.ReceiptYear, &r.ReceiptEntryID, &r.CustomerID, &r.Currency, &r.Exponent, &r.Amount, &r.Rule,
		&r.Confidence, &r.Reason, &r.SessionID, &r.Status, &r.PaymentID, &r.PaymentNumber, &r.DecisionReason, &r.DecidedAt, &r.DecidedBy, &r.Items}
	columns = append(columns, &r.Version, &r.CreatedAt, &r.CreatedBy, &r.UpdatedAt, &r.UpdatedBy)
	return r, errs.Wrapf(row.Scan(columns...), "scan receipt proposal")
}

// loadProposal reads a proposal of a company the caller may act in,
// lock under its row lock (ADR-0008); another company's is not found, so
// ids cannot be probed (04 §4.9).
func loadProposal(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (ReceiptProposal, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: company access: %w", err)
	}
	q := proposalSelect + ` WHERE d.id = $1`
	if lock {
		q += ` FOR UPDATE OF d`
	}
	r, err := scanProposal(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !access.Allows(r.LegalEntityID)) {
		return ReceiptProposal{}, problem.NotFoundOf("receipt proposal")
	}
	if err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: read receipt proposal %s: %w", id, err)
	}
	return r, nil
}

// GetProposal returns a receipt proposal.
func GetProposal(ctx context.Context, id uuid.UUID) (ReceiptProposal, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return ReceiptProposal{}, err
	}
	return loadProposal(ctx, tx, id, false)
}

// ProposalRun is what a run of the rules did: how many receipts were
// waiting, the proposals it made, and how many open proposals it
// superseded because their receipt or an item of theirs was no longer as
// proposed.
type ProposalRun struct {
	Receipts   int
	Superseded int
	Proposals  []ReceiptProposal
}

// proposing is a run's working state: the company, its waiting receipts
// by entry, its open customer items, those of them an open proposal
// names, and what the receipts' earlier proposals leave to do.
type proposing struct {
	le       tenancy.Entity
	receipts []ledger.Receipt
	open     []ledger.ReceivableItem
	held     map[ledger.ItemRef]bool // the open items open proposals name
	decided  map[uuid.UUID]earlier   // by receipt entry
}

// earlier is what a receipt's earlier proposals say: whether one is open,
// and the signatures of those a person rejected.
type earlier struct {
	open     bool
	rejected []string
}

// ProposeReceipts runs the rules over the receipts waiting on the
// company's incoming payments clearing accounts, or over the one named:
// open proposals that are no longer as proposed are superseded first (the
// receipt applied or reversed, an item cleared, paid in part or
// reversed), then each receipt without an open proposal gets the
// proposal the first rule makes for it, unless a person rejected the
// same proposal for it before. An item an open proposal names is not
// proposed for a second receipt. Runs of one company wait for each other.
// Each proposal made or superseded writes an audit record.
func (e *Endpoints) ProposeReceipts(ctx context.Context, legalEntity uuid.UUID, receipt *uuid.UUID) (ProposalRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ProposalRun{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return ProposalRun{}, fmt.Errorf("receivables: company access: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, legalEntity, "legal_entity_id")
	if err != nil {
		return ProposalRun{}, fmt.Errorf("receivables: legal entity of receipt proposals: %w", err)
	}
	if err := lockProposing(ctx, tx, le); err != nil {
		return ProposalRun{}, err
	}
	run, w, err := e.waiting(ctx, tx, p, le, receipt)
	if err != nil {
		return ProposalRun{}, err
	}
	remittances, err := e.Remittances.Remittances(ctx, receiptRefs(w.receipts))
	if err != nil {
		return ProposalRun{}, fmt.Errorf("receivables: remittances of the receipts of company %s: %w", le.Code, err)
	}
	for _, r := range w.receipts {
		if w.decided[r.Item.EntryID].open {
			continue
		}
		made, ok, err := e.proposeOne(ctx, tx, p, &w, r, remittances[r.Item.EntryID])
		if err != nil {
			return ProposalRun{}, err
		}
		if ok {
			run.Proposals = append(run.Proposals, made)
		}
	}
	return run, nil
}

// lockProposing makes whoever proposes for the company's receipts wait
// for each other until their transactions end: the rules' runs and the
// assistant's proposals (an advisory lock).
func lockProposing(ctx context.Context, tx pgx.Tx, le tenancy.Entity) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "receivables.receipt_proposals."+le.ID.String()); err != nil {
		return fmt.Errorf("receivables: lock the receipt proposals of company %s: %w", le.Code, err)
	}
	return nil
}

func receiptRefs(receipts []ledger.Receipt) []ledger.ItemRef {
	refs := make([]ledger.ItemRef, len(receipts))
	for i, r := range receipts {
		refs[i] = r.Item
	}
	return refs
}

// waiting reads what a run works on, superseding the company's open
// proposals that are no longer as proposed on the way: the receipts
// waiting (the one named must be among them: openReceipt's refusals), the
// open customer items, those an open proposal names, and the receipts'
// earlier proposals.
func (e *Endpoints) waiting(ctx context.Context, tx pgx.Tx, p reqctx.Principal, le tenancy.Entity, receipt *uuid.UUID) (ProposalRun, proposing, error) {
	w := proposing{le: le, held: map[ledger.ItemRef]bool{}, decided: map[uuid.UUID]earlier{}}
	accounts, err := e.incomingAccounts(ctx, le)
	if err != nil {
		return ProposalRun{}, proposing{}, err
	}
	if w.receipts, err = e.Receipts.Receipts(ctx, nil, le.ID, accountIDs(accounts, ""), ledger.ReceiptFilter{}); err != nil {
		return ProposalRun{}, proposing{}, fmt.Errorf("receivables: receipts waiting in company %s: %w", le.Code, err)
	}
	if w.open, err = e.OpenItems.Receivable(ctx, le.ID, nil); err != nil {
		return ProposalRun{}, proposing{}, fmt.Errorf("receivables: open customer items of company %s: %w", le.Code, err)
	}
	run := ProposalRun{Receipts: len(w.receipts)}
	if run.Superseded, err = supersedeOutdated(ctx, tx, p, &w); err != nil {
		return ProposalRun{}, proposing{}, err
	}
	if receipt == nil {
		return run, w, nil
	}
	one, err := e.openReceipt(ctx, tx, le, *receipt)
	if err != nil {
		return ProposalRun{}, proposing{}, err
	}
	w.receipts, run.Receipts = []ledger.Receipt{one}, 1
	return run, w, nil
}

// supersedeOutdated reads the company's open and rejected proposals into
// w and supersedes each open one that is no longer as proposed: its
// receipt no longer waits, or an item it names is no longer open at the
// amount proposed. The items of those that stay are held (w.held), so no
// second receipt is proposed for them. Of the rejected ones only the
// waiting receipts' are read: no other is looked at again. It returns
// how many it superseded.
func supersedeOutdated(ctx context.Context, tx pgx.Tx, p reqctx.Principal, w *proposing) (int, error) {
	earlierOnes, err := earlierProposals(ctx, tx, w, ` FOR UPDATE OF d`)
	if err != nil {
		return 0, err
	}
	superseded := 0
	for _, r := range earlierOnes {
		d := w.decided[r.ReceiptEntryID]
		switch {
		case r.Status == ProposalRejected:
			d.rejected = append(d.rejected, signatureOf(r))
		case w.asProposed(r):
			d.open = true
			w.take(r.refs())
		default:
			if err := decideProposal(ctx, tx, p, r, ProposalSuperseded, nil, nil); err != nil {
				return 0, err
			}
			superseded++
		}
		w.decided[r.ReceiptEntryID] = d
	}
	return superseded, nil
}

// earlierProposals reads the company's open proposals and the rejected
// ones of its waiting receipts, in the order they were made: under their
// row locks for a run, which decides the outdated ones (lock ` FOR UPDATE
// OF d`), without for a read (lock "").
func earlierProposals(ctx context.Context, tx pgx.Tx, w *proposing, lock string) ([]ReceiptProposal, error) {
	waiting := make([]uuid.UUID, len(w.receipts))
	for i, r := range w.receipts {
		waiting[i] = r.Item.EntryID
	}
	rows, _ := tx.Query(ctx, proposalSelect+` WHERE d.legal_entity_id = $1 AND (d.status = $2 OR (d.status = $3 AND d.receipt_entry_id = ANY($4)))
		ORDER BY d.created_at, d.id`+lock, w.le.ID, ProposalOpen, ProposalRejected, waiting)
	earlierOnes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReceiptProposal, error) { return scanProposal(r) })
	if err != nil {
		return nil, fmt.Errorf("receivables: earlier receipt proposals of company %s: %w", w.le.Code, err)
	}
	return earlierOnes, nil
}

// signatureOf is a stored proposal's signature, as proposedItems gives
// it: of its customer and items.
func signatureOf(r ReceiptProposal) string {
	p := proposedItems{Customer: r.CustomerID, Items: make([]ledger.ReceivableItem, len(r.Items))}
	for i, it := range r.Items {
		p.Items[i].ItemRef = it.ref()
	}
	return p.signature()
}

// asProposed reports whether an open proposal still holds: its receipt
// waits and each item it names is open at the amount proposed.
func (w *proposing) asProposed(r ReceiptProposal) bool {
	waits := false
	for _, rc := range w.receipts {
		waits = waits || rc.Item.EntryID == r.ReceiptEntryID
	}
	if !waits {
		return false
	}
	for _, it := range r.Items {
		open := false
		for _, o := range w.open {
			open = open || (o.ItemRef == it.ref() && o.Amount == it.Amount)
		}
		if !open {
			return false
		}
	}
	return true
}

// take marks the items as an open proposal's: no second receipt is
// proposed for them (receiptFacts.Held).
func (w *proposing) take(refs []ledger.ItemRef) {
	for _, r := range refs {
		w.held[r] = true
	}
}

// proposeOne makes the rules' proposal for one receipt, if they have one
// that was not rejected for it before, and holds its items.
func (e *Endpoints) proposeOne(ctx context.Context, tx pgx.Tx, p reqctx.Principal, w *proposing, receipt ledger.Receipt, said Remittance) (ReceiptProposal, bool, error) {
	payers, err := e.Payers.Customers(ctx, receipt.PostingDate, said.Accounts, said.Names)
	if err != nil {
		return ReceiptProposal{}, false, fmt.Errorf("receivables: the payer of receipt %s: %w", receipt.Number, err)
	}
	found, ok := proposeFor(receiptFacts{Amount: receipt.Amount, Currency: receipt.Currency, Texts: said.Texts, Payers: payers, Held: w.held}, w.open)
	if !ok {
		return ReceiptProposal{}, false, nil
	}
	signature := found.signature()
	for _, rejected := range w.decided[receipt.Item.EntryID].rejected {
		if rejected == signature {
			return ReceiptProposal{}, false, nil
		}
	}
	made, err := insertProposal(ctx, tx, p, w, receipt, found, nil)
	return made, err == nil, err
}

// insertProposal writes an open proposal of what was found for the
// receipt, a rule's or, with a session, the assistant's, with its items
// in their order, holds the items and audits it.
func insertProposal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, w *proposing, receipt ledger.Receipt, found proposedItems, session *uuid.UUID) (ReceiptProposal, error) {
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id, customer_id, currency,
			amount, rule, confidence, reason, signature, status, created_by, updated_by, session_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14, $15)`, p.TenantID, id, w.le.ID, receipt.Item.FiscalYear, receipt.Item.EntryID,
		found.Customer, receipt.Currency, receipt.Amount, found.Rule, found.Confidence, found.Reason, found.signature(), ProposalOpen, p.ID, session); err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: insert the proposal for receipt %s: %w", receipt.Number, err)
	}
	years, entries, lines, amounts := make([]int16, len(found.Items)), make([]uuid.UUID, len(found.Items)), make([]int32, len(found.Items)), make([]int64, len(found.Items))
	refs := make([]ledger.ItemRef, len(found.Items))
	for i, it := range found.Items {
		years[i], entries[i], lines[i], amounts[i], refs[i] = it.FiscalYear, it.EntryID, it.LineNo, int64(it.Amount), it.ItemRef
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.receipt_proposal_item (tenant_id, proposal_id, item_no, fiscal_year, journal_entry_id, line_no, amount)
		SELECT $1, $2, x.n, x.y, x.je, x.l, x.a FROM unnest($3::smallint[], $4::uuid[], $5::int[], $6::bigint[]) WITH ORDINALITY AS x(y, je, l, a, n)`,
		p.TenantID, id, years, entries, lines, amounts); err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: insert the items of the proposal for receipt %s: %w", receipt.Number, err)
	}
	w.take(refs)
	return recordProposal(ctx, tx, id, "propose", nil)
}

// recordProposal reads the proposal back and audits the change.
func recordProposal(ctx context.Context, tx pgx.Tx, id uuid.UUID, change string, previous *string) (ReceiptProposal, error) {
	r, err := scanProposal(tx.QueryRow(ctx, proposalSelect+` WHERE d.id = $1`, id))
	if err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: read receipt proposal %s: %w", id, err)
	}
	detail := map[string]any{"legal_entity_id": r.LegalEntityID, "receipt_journal_entry_id": r.ReceiptEntryID, "customer_id": r.CustomerID,
		"amount": r.Amount.Plain(r.Exponent), "currency": r.Currency, "rule": r.Rule, "confidence": r.Confidence, "items": len(r.Items),
		"session_id":      r.SessionID,
		"previous_status": previous, "status": r.Status, "incoming_payment_id": r.PaymentID, "decision_reason": r.DecisionReason}
	return r, audit.Record(ctx, "receivables.receipt_proposal."+change, "receivables.receipt_proposal", r.ID, detail)
}

// decideProposal decides an open proposal read under its lock: accepted
// with the payment that applied it, rejected with the reason, or
// superseded with neither; the audit record names the change.
func decideProposal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r ReceiptProposal, status string, payment *uuid.UUID, reason *string) error {
	if _, err := tx.Exec(ctx, `UPDATE receivables.receipt_proposal SET status = $2, incoming_payment_id = $3, decision_reason = $4, decided_at = now(),
		decided_by = $5, version = version + 1, updated_by = $5 WHERE id = $1 AND status = $6`, r.ID, status, payment, reason, p.ID, ProposalOpen); err != nil {
		return fmt.Errorf("receivables: decide receipt proposal %s: %w", r.ID, err)
	}
	change := map[string]string{ProposalAccepted: "accept", ProposalRejected: "reject", ProposalSuperseded: "supersede"}[status]
	_, err := recordProposal(ctx, tx, r.ID, change, &r.Status)
	return err
}

// openProposal reads the proposal under its lock for a decision: one of
// a company the caller may act in, at the version the caller read, and
// still open (409 receivables.invalid_status).
func openProposal(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error, action string) (ReceiptProposal, error) {
	r, err := loadProposal(ctx, tx, id, true)
	if err != nil {
		return ReceiptProposal{}, err
	}
	if err := ifMatch(r.Version); err != nil {
		return ReceiptProposal{}, err
	}
	if r.Status != ProposalOpen {
		return ReceiptProposal{}, problem.Conflict("receivables.invalid_status", "The receipt proposal is "+r.Status+"; "+action+" requires status [\"open\"].")
	}
	return r, nil
}

// AcceptProposal applies the proposal's receipt to its items through
// ApplyPayment, on the posting date or, without one, the company's date
// now, and records the proposal as accepted with the incoming payment.
// What ApplyPayment refuses is refused here in its own words, led by
// what was accepted: a receipt or an item that is no longer as proposed
// leaves the proposal open for the next run of the rules to supersede.
func (e *Endpoints) AcceptProposal(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, postingDate *time.Time) (ReceiptProposal, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return ReceiptProposal{}, err
	}
	r, err := openProposal(ctx, tx, id, ifMatch, "accept")
	if err != nil {
		return ReceiptProposal{}, err
	}
	if _, err := e.applyPayment(ctx, PaymentInput{LegalEntityID: r.LegalEntityID, CustomerID: r.CustomerID, ReceiptEntryID: r.ReceiptEntryID,
		PostingDate: postingDate, Items: r.refs()}, r.ID); err != nil {
		return ReceiptProposal{}, problem.Led(err, "The receipt proposal was not applied. ", "posting_date")
	}
	return scanProposalByID(ctx, tx, r.ID)
}

func scanProposalByID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ReceiptProposal, error) {
	r, err := scanProposal(tx.QueryRow(ctx, proposalSelect+` WHERE d.id = $1`, id))
	if err != nil {
		return ReceiptProposal{}, fmt.Errorf("receivables: read receipt proposal %s: %w", id, err)
	}
	return r, nil
}

// RejectProposal rejects an open proposal with the reason: the same
// customer and items are not proposed for the receipt again.
func (e *Endpoints) RejectProposal(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (ReceiptProposal, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ReceiptProposal{}, err
	}
	if strings.TrimSpace(reason) == "" {
		return ReceiptProposal{}, problem.Invalid("receivables.proposal_reason_required", "reason", "A rejection states its reason; it is not blank.")
	}
	r, err := openProposal(ctx, tx, id, ifMatch, "reject")
	if err != nil {
		return ReceiptProposal{}, err
	}
	if err := decideProposal(ctx, tx, p, r, ProposalRejected, nil, &reason); err != nil {
		return ReceiptProposal{}, err
	}
	return scanProposalByID(ctx, tx, r.ID)
}

// settleProposals decides the receipt's open proposal, if it has one,
// when an incoming payment applies the receipt: accepted when the
// payment is that proposal's acceptance, superseded when a person
// applied the receipt another way.
func settleProposals(ctx context.Context, tx pgx.Tx, p reqctx.Principal, receipt ledger.ItemRef, payment, accepting uuid.UUID) error {
	rows, _ := tx.Query(ctx, proposalSelect+` WHERE d.receipt_entry_year = $1 AND d.receipt_entry_id = $2 AND d.status = $3 FOR UPDATE OF d`,
		receipt.FiscalYear, receipt.EntryID, ProposalOpen)
	open, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReceiptProposal, error) { return scanProposal(r) })
	if err != nil {
		return fmt.Errorf("receivables: the open proposal of receipt %s: %w", receipt.EntryID, err)
	}
	for _, r := range open { // one at most: receipt_proposal_open
		status, paid := ProposalSuperseded, (*uuid.UUID)(nil)
		if r.ID == accepting {
			status, paid = ProposalAccepted, &payment
		}
		if err := decideProposal(ctx, tx, p, r, status, paid, nil); err != nil {
			return err
		}
	}
	return nil
}
