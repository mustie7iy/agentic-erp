package receivables

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The assistant's receipt proposals (approved list V008, second half;
// ADR-0063 As built V008, the assistant; product owner, 2026-12-25: a new
// agent type with its own narrow permission, receivables.receipt.propose,
// and the reconciliation agent not widened). For a receipt the matching
// rules leave unmatched, the receipt matching agent reads the receipt,
// what its bank statement line says and the open customer items it may
// pay, and proposes the customer and items in one of its sessions: a
// proposal as the rules make them, of rule RuleAssistant, that a person
// accepts or rejects. The agent's two operations write nothing else: they
// supersede no proposal, and they post and reserve nothing.

// Where a waiting receipt's matching stands.
const (
	// MatchUnmatched: no proposal is open for the receipt and the rules
	// make none, or only one a person rejected: the assistant may propose.
	MatchUnmatched = "unmatched"
	// MatchRules: the rules explain the receipt; a run of them proposes it.
	MatchRules = "rules"
	// MatchProposed: a proposal for the receipt waits for a person.
	MatchProposed = "proposed"
)

// maxMatchCandidates is how many open items the agent is given for a
// receipt at most: a bounded answer, and more than a person would weigh.
const maxMatchCandidates = 200

// Sessions is what receivables asks of the agents context, through the
// composition root: that a session is the calling agent's and running,
// with the agents context's problem when it is not.
type Sessions interface {
	Running(ctx context.Context, id uuid.UUID) error
}

// People names principals (identity context, through the composition
// root): the agent an assistant's proposal came from.
type People interface {
	PersonNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// ReceiptMatch is what the receipt matching agent reads of a waiting
// receipt: the receipt, the texts and payer's names of its statement
// line, the customers the payer is, where its matching stands and, while
// it is unmatched, the open items it may pay, with how many more there
// are. The payer's account numbers are not part of it.
type ReceiptMatch struct {
	LegalEntity  tenancy.Entity
	Receipt      ledger.Receipt
	Texts        []string
	PayerNames   []string
	Payers       []uuid.UUID
	State        string
	OpenProposal *uuid.UUID
	Items        []ledger.ReceivableItem
	Omitted      int
}

// MatchProposal is the agent's proposal for a receipt: the customer, the
// customer's open items the receipt pays, why, and its confidence class.
type MatchProposal struct {
	SessionID     uuid.UUID
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	Items         []ledger.ItemRef
	Reason        string
	Confidence    string
}

// matching is one receipt's matching as it stands: the company's waiting
// receipts, open customer items and earlier proposals (w), the receipt,
// what its statement line says, its payers, its open proposal if it has
// one, and its state.
type matching struct {
	w            proposing
	receipt      ledger.Receipt
	said         Remittance
	payers       []uuid.UUID
	openProposal *uuid.UUID
	state        string
}

// matchCompany is the company of a receipt's matching: one the caller may
// act in.
func (e *Endpoints) matchCompany(ctx context.Context, legalEntity uuid.UUID) (tenancy.Entity, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("receivables: company access: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, legalEntity, "legal_entity_id")
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("receivables: legal entity of a receipt's matching: %w", err)
	}
	return le, nil
}

// matchingOf reads how the receipt's matching stands, writing nothing: an
// open proposal that no longer holds is left for a run of the rules to
// supersede, and holds no item meanwhile. A journal entry that is no
// receipt waiting in the company is not found.
func (e *Endpoints) matchingOf(ctx context.Context, tx pgx.Tx, le tenancy.Entity, receipt uuid.UUID) (matching, error) {
	m := matching{w: proposing{le: le, held: map[ledger.ItemRef]bool{}, decided: map[uuid.UUID]earlier{}}}
	accounts, err := e.incomingAccounts(ctx, le)
	if err != nil {
		return matching{}, err
	}
	if m.w.receipts, err = e.Receipts.Receipts(ctx, nil, le.ID, accountIDs(accounts, ""), ledger.ReceiptFilter{}); err != nil {
		return matching{}, fmt.Errorf("receivables: receipts waiting in company %s: %w", le.Code, err)
	}
	i := slices.IndexFunc(m.w.receipts, func(r ledger.Receipt) bool { return r.Item.EntryID == receipt })
	if i < 0 {
		return matching{}, problem.NotFoundOf("unapplied receipt")
	}
	m.receipt = m.w.receipts[i]
	if m.w.open, err = e.OpenItems.Receivable(ctx, le.ID, nil); err != nil {
		return matching{}, fmt.Errorf("receivables: open customer items of company %s: %w", le.Code, err)
	}
	earlierOnes, err := earlierProposals(ctx, tx, &m.w, "")
	if err != nil {
		return matching{}, err
	}
	for _, r := range earlierOnes {
		m.note(r)
	}
	remittances, err := e.Remittances.Remittances(ctx, []ledger.ItemRef{m.receipt.Item})
	if err != nil {
		return matching{}, fmt.Errorf("receivables: remittance of receipt %s: %w", m.receipt.Number, err)
	}
	m.said = remittances[receipt]
	if m.payers, err = e.Payers.Customers(ctx, m.receipt.PostingDate, m.said.Accounts, m.said.Names); err != nil {
		return matching{}, fmt.Errorf("receivables: the payer of receipt %s: %w", m.receipt.Number, err)
	}
	m.state = m.stateNow()
	return m, nil
}

// note takes an earlier proposal of the company into the state: a
// rejected one's signature, an open one as its receipt's, and the items
// of an open one that still holds as held.
func (m *matching) note(r ReceiptProposal) {
	d := m.w.decided[r.ReceiptEntryID]
	if r.Status == ProposalRejected {
		d.rejected = append(d.rejected, signatureOf(r))
		m.w.decided[r.ReceiptEntryID] = d
		return
	}
	d.open = true
	m.w.decided[r.ReceiptEntryID] = d
	if r.ReceiptEntryID == m.receipt.Item.EntryID {
		m.openProposal = &r.ID
	}
	if m.w.asProposed(r) {
		m.w.take(r.refs())
	}
}

// facts is the receipt as the rules read it.
func (m *matching) facts() receiptFacts {
	return receiptFacts{Amount: m.receipt.Amount, Currency: m.receipt.Currency, Texts: m.said.Texts, Payers: m.payers, Held: m.w.held}
}

// rejected reports whether a person rejected this proposal for the
// receipt before.
func (m *matching) rejected(found proposedItems) bool {
	return slices.Contains(m.w.decided[m.receipt.Item.EntryID].rejected, found.signature())
}

// stateNow is where the receipt's matching stands: the rules are asked
// as a run asks them, so the assistant proposes only what they leave.
func (m *matching) stateNow() string {
	if m.openProposal != nil {
		return MatchProposed
	}
	if found, ok := proposeFor(m.facts(), m.w.open); ok && !m.rejected(found) {
		return MatchRules
	}
	return MatchUnmatched
}

// ordinary are the company's open items the receipt may pay: no special
// G/L item and none in another currency, as the rules read them.
func (m *matching) ordinary() []ledger.ReceivableItem {
	return slices.DeleteFunc(slices.Clone(m.w.open), func(it ledger.ReceivableItem) bool {
		return it.SpecialGL != nil || it.Currency != m.receipt.Currency
	})
}

// candidates are the open items the agent is given: the ordinary ones no
// other open proposal names, a payer's first, then oldest first, cut to
// maxMatchCandidates; omitted counts the rest.
func (m *matching) candidates() (items []ledger.ReceivableItem, omitted int) {
	items = slices.DeleteFunc(m.ordinary(), func(it ledger.ReceivableItem) bool { return m.w.held[it.ItemRef] })
	oldestFirst(items)
	payer := func(it ledger.ReceivableItem) int {
		if slices.Contains(m.payers, it.PartnerID) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(items, func(a, b ledger.ReceivableItem) int { return cmp.Compare(payer(a), payer(b)) })
	if len(items) > maxMatchCandidates {
		return items[:maxMatchCandidates], len(items) - maxMatchCandidates
	}
	return items, 0
}

// MatchCandidates returns what the receipt matching agent reads of the
// receipt: a waiting receipt of a company the caller may act in.
func (e *Endpoints) MatchCandidates(ctx context.Context, legalEntity, receipt uuid.UUID) (ReceiptMatch, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return ReceiptMatch{}, err
	}
	le, err := e.matchCompany(ctx, legalEntity)
	if err != nil {
		return ReceiptMatch{}, err
	}
	m, err := e.matchingOf(ctx, tx, le, receipt)
	if err != nil {
		return ReceiptMatch{}, err
	}
	out := ReceiptMatch{LegalEntity: le, Receipt: m.receipt, Texts: m.said.Texts, PayerNames: m.said.Names, Payers: m.payers, State: m.state,
		OpenProposal: m.openProposal}
	if m.state == MatchUnmatched {
		out.Items, out.Omitted = m.candidates()
	}
	return out, nil
}

// ProposeMatch records the calling agent's proposal for a receipt the
// rules leave unmatched, in its running session. created is false when
// the session proposed the same for the receipt before: that proposal is
// returned as it is now, so a proposal whose answer was lost is found
// and not made twice. Whoever proposes for the company's receipts waits
// for each other (lockProposing).
func (e *Endpoints) ProposeMatch(ctx context.Context, receipt uuid.UUID, in MatchProposal) (_ ReceiptProposal, created bool, err error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return ReceiptProposal{}, false, err
	}
	if err := problem.RequireText("reason", in.Reason); err != nil {
		return ReceiptProposal{}, false, err
	}
	if !slices.Contains([]string{ConfidenceHigh, ConfidenceMedium, ConfidenceLow}, in.Confidence) {
		return ReceiptProposal{}, false, problem.Invalid("request.validation_failed", "confidence", "one of high, medium, low")
	}
	if err := e.Sessions.Running(ctx, in.SessionID); err != nil {
		return ReceiptProposal{}, false, err
	}
	le, err := e.matchCompany(ctx, in.LegalEntityID)
	if err != nil {
		return ReceiptProposal{}, false, err
	}
	if err := lockProposing(ctx, tx, le); err != nil {
		return ReceiptProposal{}, false, err
	}
	if prior, ok, err := sessionProposal(ctx, tx, le, receipt, in); ok || err != nil {
		return prior, false, err
	}
	m, err := e.matchingOf(ctx, tx, le, receipt)
	if err != nil {
		return ReceiptProposal{}, false, err
	}
	found, err := m.proposable(in)
	if err != nil {
		return ReceiptProposal{}, false, err
	}
	made, err := insertProposal(ctx, tx, p, &m.w, m.receipt, found, &in.SessionID)
	return made, err == nil, err
}

// signature is what the agent proposes as a stored proposal's signature
// names it: the customer and the items, whatever their order.
func (in MatchProposal) signature() string {
	found := proposedItems{Customer: in.CustomerID, Items: make([]ledger.ReceivableItem, len(in.Items))}
	for i, ref := range in.Items {
		found.Items[i].ItemRef = ref
	}
	return found.signature()
}

// sessionProposal is the session's proposal for the receipt, when it made
// one: the same customer and items answer it again, as it is now,
// whatever became of the receipt since; another proposal is refused.
func sessionProposal(ctx context.Context, tx pgx.Tx, le tenancy.Entity, receipt uuid.UUID, in MatchProposal) (ReceiptProposal, bool, error) {
	rows, _ := tx.Query(ctx, proposalSelect+` WHERE d.session_id = $1 AND d.receipt_entry_id = $2 AND d.legal_entity_id = $3`, in.SessionID, receipt, le.ID)
	prior, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReceiptProposal, error) { return scanProposal(r) })
	if err != nil {
		return ReceiptProposal{}, false, fmt.Errorf("receivables: the proposal of session %s for receipt %s: %w", in.SessionID, receipt, err)
	}
	if len(prior) == 0 {
		return ReceiptProposal{}, false, nil
	}
	if signatureOf(prior[0]) != in.signature() { // one at most: receipt_proposal_session
		return ReceiptProposal{}, false, problem.Conflict("receivables.receipt_has_proposal", "This session proposed otherwise for the receipt already.")
	}
	return prior[0], true, nil
}

// proposable checks the agent's proposal against the receipt's matching
// and returns it as a proposal's content, its items oldest first: the
// receipt is unmatched, the items are ordinary open items of the one
// customer that no other open proposal names, each named once, they add
// up to the receipt exactly, and a person did not reject the same before.
func (m *matching) proposable(in MatchProposal) (proposedItems, error) {
	switch m.state {
	case MatchProposed:
		return proposedItems{}, problem.Conflict("receivables.receipt_has_proposal",
			"Receipt "+m.receipt.Number+" has an open proposal for a person to decide; it takes no second.")
	case MatchRules:
		return proposedItems{}, problem.Conflict("receivables.receipt_for_rules",
			"The matching rules explain receipt "+m.receipt.Number+"; a run of them proposes it, not the assistant.")
	}
	items, err := m.named(in)
	if err != nil {
		return proposedItems{}, err
	}
	if !explains(m.facts(), items) {
		return proposedItems{}, problem.InvalidDetail("receivables.proposal_not_exact",
			fmt.Sprintf("The items do not add up to the receipt's %s %s; a proposal explains the receipt exactly, with no difference left.",
				m.receipt.Amount.Plain(m.receipt.Exponent), m.receipt.Currency), "items", "add up to the receipt's amount")
	}
	oldestFirst(items)
	found := proposedItems{Customer: in.CustomerID, Rule: RuleAssistant, Confidence: in.Confidence, Reason: in.Reason, Items: items}
	if m.rejected(found) {
		return proposedItems{}, problem.Conflict("receivables.proposal_rejected_before",
			"A person rejected this customer and these items for receipt "+m.receipt.Number+" before; they are not proposed again.")
	}
	return found, nil
}

// named are the open items the proposal names, each an ordinary open
// item of its customer that no other open proposal names, named once.
func (m *matching) named(in MatchProposal) ([]ledger.ReceivableItem, error) {
	open := map[ledger.ItemRef]ledger.ReceivableItem{}
	for _, it := range m.ordinary() {
		open[it.ItemRef] = it
	}
	var items []ledger.ReceivableItem
	var refused []problem.FieldError
	seen := map[ledger.ItemRef]bool{}
	for i, ref := range in.Items {
		field := fmt.Sprintf("items[%d]", i)
		it, ok := open[ref]
		switch {
		case seen[ref]:
			return nil, problem.Unprocessable("request.validation_failed", "The request is not valid: an item is named once.",
				problem.FieldError{Field: field, Code: "invalid", Message: "named before in items"})
		case !ok || it.PartnerID != in.CustomerID:
			refused = append(refused, problem.FieldError{Field: field, Code: "not_open", Message: "no ordinary open item of the customer in the receipt's currency"})
		case m.w.held[ref]:
			refused = append(refused, problem.FieldError{Field: field, Code: "in_proposal", Message: "named by another receipt's open proposal"})
		default:
			items = append(items, it)
		}
		seen[ref] = true
	}
	if len(refused) > 0 {
		return nil, problem.Unprocessable("receivables.proposal_item_not_open",
			"A proposal names ordinary open items of its customer, in the company and in the receipt's currency, that no other open proposal names.", refused...)
	}
	return items, nil
}
