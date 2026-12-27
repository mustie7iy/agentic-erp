package receivables

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// matchingOn is a receipt of the amount in EUR with the company's open
// items, as matchingOf builds it before it reads the earlier proposals.
func matchingOn(amount money.Minor, open ...ledger.ReceivableItem) *matching {
	receipt := ledger.Receipt{Item: ledger.ItemRef{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}, Number: "SA100001", Currency: "EUR", Exponent: 2, Amount: amount}
	return &matching{receipt: receipt, w: proposing{receipts: []ledger.Receipt{receipt}, open: open, held: map[ledger.ItemRef]bool{},
		decided: map[uuid.UUID]earlier{}}}
}

// proposalOf is a stored proposal of the status for the receipt naming
// the items at the amounts given.
func proposalOf(receipt uuid.UUID, status string, items ...ledger.ReceivableItem) ReceiptProposal {
	r := ReceiptProposal{ID: uuid.New(), ReceiptEntryID: receipt, Status: status}
	for i, it := range items {
		r.CustomerID = it.PartnerID
		r.Items = append(r.Items, ProposalItem{ItemNo: int32(i + 1), FiscalYear: it.FiscalYear, EntryID: it.EntryID, LineNo: it.LineNo, Amount: it.Amount}) //nolint:gosec // a few items
	}
	return r
}

// TestMatchingNote: an open proposal that still holds keeps its items
// from a second receipt; one that no longer holds (an item paid in part
// since) keeps none, though its receipt still counts as proposed; a
// rejected one is remembered by what it named; and the receipt's own open
// proposal makes it proposed.
func TestMatchingNote(t *testing.T) {
	customer := uuid.New()
	a, b, c := openItem(customer, "DR000001", 10000, 1), openItem(customer, "DR000002", 4000, 2), openItem(customer, "DR000003", 6000, 3)
	m := matchingOn(10000, a, b, c)
	other := ledger.Receipt{Item: ledger.ItemRef{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}, Currency: "EUR", Amount: 4000}
	m.w.receipts = append(m.w.receipts, other)
	stale := b
	stale.Amount = 9999 // proposed when more was open of it
	m.note(proposalOf(other.Item.EntryID, ProposalOpen, stale))
	if m.w.held[b.ItemRef] {
		t.Error("an open proposal that no longer holds: its item is held, want it free")
	}
	if !m.w.decided[other.Item.EntryID].open {
		t.Error("an open proposal that no longer holds: its receipt is not proposed, want it proposed")
	}
	if m.openProposal != nil {
		t.Errorf("an open proposal that no longer holds: got %v as this receipt's, want none", m.openProposal)
	}
	m.note(proposalOf(other.Item.EntryID, ProposalOpen, c))
	if !m.w.held[c.ItemRef] {
		t.Error("an open proposal that holds: its item is not held")
	}
	rejected := proposalOf(m.receipt.Item.EntryID, ProposalRejected, a)
	m.note(rejected)
	if !m.rejected(proposedItems{Customer: customer, Items: []ledger.ReceivableItem{a}}) || m.rejected(proposedItems{Customer: customer, Items: []ledger.ReceivableItem{b}}) {
		t.Error("a rejected proposal: want what it named remembered, and nothing else")
	}
	// The rules would propose a, the one item of the amount; it was rejected, so the receipt is unmatched.
	if got := m.stateNow(); got != MatchUnmatched {
		t.Errorf("state after the rules' answer was rejected: got %s, want %s", got, MatchUnmatched)
	}
	mine := proposalOf(m.receipt.Item.EntryID, ProposalOpen, a)
	m.note(mine)
	if m.openProposal == nil {
		t.Fatal("the receipt's own open proposal: got none, want it named")
	}
	if *m.openProposal != mine.ID {
		t.Errorf("the receipt's own open proposal: got %s, want %s", *m.openProposal, mine.ID)
	}
	if state := m.stateNow(); state != MatchProposed {
		t.Errorf("the receipt's own open proposal: got state %s, want proposed", state)
	}
}

// TestMatchingState: a receipt the rules explain is theirs; one they do
// not is unmatched.
func TestMatchingState(t *testing.T) {
	customer := uuid.New()
	for name, c := range map[string]struct {
		amount money.Minor
		want   string
	}{
		"the one item of the amount":   {10000, MatchRules},
		"no item or sum the rules see": {14000, MatchUnmatched},
	} {
		t.Run(name, func(t *testing.T) {
			m := matchingOn(c.amount, openItem(customer, "DR000001", 10000, 1), openItem(customer, "DR000002", 4000, 2))
			if got := m.stateNow(); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestMatchCandidates: the agent is given the ordinary open items in the
// receipt's currency that no open proposal names, a payer's first, then
// oldest first, at most maxMatchCandidates, with how many more there are.
func TestMatchCandidates(t *testing.T) {
	payer, someone := uuid.New(), uuid.New()
	old, mine, held := openItem(someone, "DR000001", 100, 1), openItem(payer, "DR000002", 200, 5), openItem(payer, "DR000003", 300, 2)
	foreign, special := openItem(payer, "DR000004", 400, 1), openItem(payer, "DR000005", 500, 1)
	foreign.Currency = "USD"
	special.SpecialGL = new("A")
	m := matchingOn(1000, old, mine, held, foreign, special)
	m.payers = []uuid.UUID{payer}
	m.w.held[held.ItemRef] = true
	items, omitted := m.candidates()
	if got := fmt.Sprint(numbersOf(items)); got != "[DR000002 DR000001]" || omitted != 0 {
		t.Errorf("candidates: got %s and %d omitted, want the payer's DR000002 then DR000001, none omitted", got, omitted)
	}
	many := matchingOn(1000)
	for i := range maxMatchCandidates + 3 {
		many.w.open = append(many.w.open, openItem(someone, fmt.Sprintf("DR%06d", i), 100, 1+i%28))
	}
	items, omitted = many.candidates()
	if len(items) != maxMatchCandidates || omitted != 3 {
		t.Errorf("more than the agent is given: got %d and %d omitted, want %d and 3", len(items), omitted, maxMatchCandidates)
	}
}

func numbersOf(items []ledger.ReceivableItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Number
	}
	return out
}

// TestMatchNamed: a proposal names ordinary open items of its customer in
// the receipt's currency that no other open proposal names, each once;
// every item that is not is refused by its place in the request.
func TestMatchNamed(t *testing.T) {
	customer, someone := uuid.New(), uuid.New()
	a, b, theirs, held := openItem(customer, "DR000001", 6000, 1), openItem(customer, "DR000002", 4000, 2), openItem(someone, "DR000003", 4000, 2),
		openItem(customer, "DR000004", 4000, 3)
	foreign, special := openItem(customer, "DR000005", 4000, 1), openItem(customer, "DR000006", 4000, 1)
	foreign.Currency = "USD"
	special.SpecialGL = new("A")
	m := matchingOn(10000, a, b, theirs, held, foreign, special)
	m.w.held[held.ItemRef] = true
	for name, c := range map[string]struct {
		items  []ledger.ItemRef
		code   string
		fields string
	}{
		"its customer's open items": {[]ledger.ItemRef{b.ItemRef, a.ItemRef}, "", ""},
		"an item named twice":       {[]ledger.ItemRef{a.ItemRef, a.ItemRef}, "request.validation_failed", "items[1]:invalid"},
		"another customer's, a held, a foreign, a special and an unknown one": {[]ledger.ItemRef{a.ItemRef, theirs.ItemRef, held.ItemRef, foreign.ItemRef,
			special.ItemRef, {FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}}, "receivables.proposal_item_not_open",
			"items[1]:not_open items[2]:in_proposal items[3]:not_open items[4]:not_open items[5]:not_open"},
	} {
		t.Run(name, func(t *testing.T) {
			items, err := m.named(MatchProposal{CustomerID: customer, Items: c.items})
			if c.code == "" {
				if err != nil || len(items) != len(c.items) {
					t.Fatalf("got %d items and %v, want %d and no error", len(items), err, len(c.items))
				}
				return
			}
			p := problem.From(err)
			var fields string
			for i, f := range p.Errors {
				if i > 0 {
					fields += " "
				}
				fields += f.Field + ":" + f.Code
			}
			if p.Code != c.code || fields != c.fields {
				t.Errorf("got %s naming %s, want %s naming %s", p.Code, fields, c.code, c.fields)
			}
		})
	}
}

// TestMatchCustomers: the payer's customers are named by number, in the
// order of their numbers however they were found.
func TestMatchCustomers(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := matchCustomers([]uuid.UUID{a, b}, map[uuid.UUID]partner.Named{a: {Number: "BP2", Name: "Second"}, b: {Number: "BP1", Name: "First"}})
	if len(got) != 2 {
		t.Fatalf("got %+v, want two customers", got)
	}
	if got[0].CustomerID != b {
		t.Errorf("the first customer: got %s, want %s", got[0].CustomerID, b)
	}
	if got[0].CustomerName != "First" {
		t.Errorf("the first customer's name: got %s, want First", got[0].CustomerName)
	}
	if got[1].CustomerNumber != "BP2" {
		t.Errorf("the second customer's number: got %s, want BP2", got[1].CustomerNumber)
	}
}
