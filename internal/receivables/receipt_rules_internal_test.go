package receivables

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// openItem is an open item of the customer for the rules' tests: its
// entry's number, its amount in EUR and the day it is due.
func openItem(customer uuid.UUID, number string, amount money.Minor, due int) ledger.ReceivableItem {
	day := time.Date(2026, 3, due, 0, 0, 0, 0, time.UTC)
	return ledger.ReceivableItem{ItemRef: ledger.ItemRef{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}, PartnerID: customer, DocumentDate: day,
		PostingDate: day, Currency: "EUR", Amount: amount, Number: number}
}

// TestMentions: a number is named when it stands as a word of its own.
func TestMentions(t *testing.T) {
	for _, c := range []struct {
		name, text, number string
		want               bool
	}{
		{"alone", "DR000014", "DR000014", true},
		{"in a sentence, another case", "Paying dr000014 today", "DR000014", true},
		{"between marks", "INV/DR000014;", "DR000014", true},
		{"inside a longer number", "9DR0000147", "DR000014", false},
		{"inside first, alone later", "XDR000014 and DR000014", "DR000014", true},
		{"a prefix of a longer one", "DR0000145", "DR000014", false},
		{"too short to look for", "pay 123 now", "123", false},
		{"blank", "anything", "  ", false},
		{"not there", "Payment", "DR000014", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := mentions(c.text, c.number); got != c.want {
				t.Errorf("mentions(%q, %q): got %v, want %v", c.text, c.number, got, c.want)
			}
		})
	}
}

// TestRuleEdges: what the rules do at their edges, which the API tests do
// not reach: an item named by its reference, credits netted, a payer
// without items, items in another currency or special, sums that cannot
// be a receipt, items another open proposal names, and long lists in a
// reason.
func TestRuleEdges(t *testing.T) {
	c, other := uuid.New(), uuid.New()
	receipt := func(amount money.Minor, text string, payers ...uuid.UUID) receiptFacts {
		return receiptFacts{Amount: amount, Currency: "EUR", Texts: []string{text}, Payers: payers}
	}
	t.Run("named by its reference", func(t *testing.T) {
		it, ref := openItem(c, "DR000001", 500, 1), "PO-7781"
		it.Reference = &ref
		if p, ok := proposeFor(receipt(500, "your po-7781"), []ledger.ReceivableItem{it, openItem(other, "DR000002", 500, 2)}); !ok || p.Rule != RuleInvoiceReference {
			t.Errorf("got %v %v, want the item by its reference", p.Rule, ok)
		}
	})
	t.Run("credits netted", func(t *testing.T) {
		p, ok := proposeFor(receipt(700, "", c), []ledger.ReceivableItem{openItem(c, "DR000001", 1000, 1), openItem(c, "DG000001", -300, 2)})
		if !ok || p.Rule != RulePayerItems || len(p.Items) != 2 || p.Confidence != ConfidenceMedium {
			t.Errorf("got %v %v with %d items, want payer_items with the invoice and the credit", p.Rule, ok, len(p.Items))
		}
	})
	t.Run("a payer without open items", func(t *testing.T) {
		if p, ok := proposeFor(receipt(700, "", c), []ledger.ReceivableItem{openItem(other, "DR000001", 100, 1)}); ok {
			t.Errorf("got %v, want no proposal", p)
		}
	})
	t.Run("another currency and a special item", func(t *testing.T) {
		usd, special, gl := openItem(c, "DR000001", 500, 1), openItem(c, "DR000002", 500, 2), "A"
		usd.Currency, special.SpecialGL = "USD", &gl
		if p, ok := proposeFor(receipt(500, "DR000001 DR000002", c), []ledger.ReceivableItem{usd, special}); ok {
			t.Errorf("got %v, want no proposal", p)
		}
	})
	t.Run("another proposal's items", func(t *testing.T) {
		x, y := openItem(c, "DR000001", 500, 1), openItem(other, "DR000002", 500, 2)
		held := receipt(500, "")
		held.Held = map[ledger.ItemRef]bool{x.ItemRef: true}
		if p, ok := proposeFor(held, []ledger.ReceivableItem{x, y}); ok {
			t.Errorf("two items of the amount, one another proposal's: got %v, want no proposal (the other is not the only one)", p.Rule)
		}
		held.Texts = []string{"DR000001"}
		if p, ok := proposeFor(held, []ledger.ReceivableItem{x}); ok {
			t.Errorf("the item named is another proposal's: got %v, want no proposal", p.Rule)
		}
		held.Payers = []uuid.UUID{c}
		if p, ok := proposeFor(held, []ledger.ReceivableItem{x, openItem(c, "DR000007", 500, 7)}); ok {
			t.Errorf("the item named is another proposal's, the payer has another of the amount: got %v, want no proposal against the text", p.Rule)
		}
		held.Texts = nil
		if p, ok := proposeFor(held, []ledger.ReceivableItem{x, openItem(c, "DR000003", 700, 3)}); ok {
			t.Errorf("the payer's one item of the amount is another proposal's: got %v, want no proposal", p.Rule)
		}
		if p, ok := proposeFor(held, []ledger.ReceivableItem{x}); ok {
			t.Errorf("the payer's only item is another proposal's: got %v, want no proposal", p.Rule)
		}
		rest := []ledger.ReceivableItem{x, openItem(c, "DR000004", 200, 4), openItem(c, "DR000005", 300, 5), openItem(c, "DR000006", 900, 6)}
		for name, items := range map[string][]ledger.ReceivableItem{"all the rest": rest[:3], "the oldest of the rest": rest} {
			p, ok := proposeFor(held, items)
			if !ok || p.Rule != RulePayerItems || len(p.Items) != 2 || !strings.Contains(p.Reason, " no other proposal names, document DR000004, DR000005,") {
				t.Errorf("%s: got %v %v %q, want the two items no other proposal names, the reason saying so", name, p.Rule, ok, p.Reason)
			}
		}
	})
	t.Run("a sum beyond what an amount holds", func(t *testing.T) {
		if explains(receipt(1, ""), []ledger.ReceivableItem{openItem(c, "DR000001", math.MaxInt64, 1), openItem(c, "DR000002", math.MaxInt64, 2)}) {
			t.Error("got explained, want not")
		}
	})
	t.Run("more items than a proposal names", func(t *testing.T) {
		many := make([]ledger.ReceivableItem, maxProposalItems+1)
		for i := range many {
			many[i] = openItem(c, "DR000001", 1, 1)
		}
		if explains(receipt(money.Minor(len(many)), ""), many) {
			t.Error("got explained, want not")
		}
	})
	t.Run("a long list in a reason", func(t *testing.T) {
		var items []ledger.ReceivableItem
		for i, n := range []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7"} {
			items = append(items, openItem(c, n, 1, i+1))
		}
		if got, want := numbered(items), "document A1, A2, A3, A4, A5 and 2 more"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("the same order whatever the input's", func(t *testing.T) {
		a, b := openItem(c, "DR000002", 100, 5), openItem(c, "DR000001", 100, 5)
		x, y := proposedItems{Customer: c, Items: []ledger.ReceivableItem{a, b}}, proposedItems{Customer: c, Items: []ledger.ReceivableItem{b, a}}
		if x.signature() != y.signature() {
			t.Error("signatures differ with the items' order")
		}
		items := []ledger.ReceivableItem{a, b}
		oldestFirst(items)
		if items[0].Number != "DR000001" {
			t.Errorf("oldest first: got %s first, want DR000001 (same day, lower number)", items[0].Number)
		}
	})
}

// TestAsProposed: an open proposal holds while its receipt waits and
// each of its items is open at the amount proposed; a receipt that waits
// no more (reversed, say), an item cleared or one open at another amount
// outdates it.
func TestAsProposed(t *testing.T) {
	customer := uuid.New()
	item := openItem(customer, "DR000014", 10000, 10)
	receipt := ledger.Receipt{Item: ledger.ItemRef{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 2}}
	proposal := ReceiptProposal{ReceiptEntryID: receipt.Item.EntryID, CustomerID: customer,
		Items: []ProposalItem{{FiscalYear: item.FiscalYear, EntryID: item.EntryID, LineNo: item.LineNo, Amount: item.Amount}}}
	less := item
	less.Amount = 9000
	for _, c := range []struct {
		name string
		w    proposing
		want bool
	}{
		{"as proposed", proposing{receipts: []ledger.Receipt{receipt}, open: []ledger.ReceivableItem{item}}, true},
		{"the receipt waits no more", proposing{open: []ledger.ReceivableItem{item}}, false},
		{"the item is cleared", proposing{receipts: []ledger.Receipt{receipt}}, false},
		{"the item is open at less", proposing{receipts: []ledger.Receipt{receipt}, open: []ledger.ReceivableItem{less}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.w.asProposed(proposal); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
