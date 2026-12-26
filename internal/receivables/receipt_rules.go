package receivables

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The rules that propose how a receipt is applied (ADR-0063 As built
// V008). They read what the bank statement line says of the payment and
// the company's open customer items in the receipt's currency, and
// propose only what explains the receipt exactly: the items proposed add
// up to it, so accepting a proposal applies the receipt in full, as §6
// asks, with no difference, residual or amount on account for a person to
// decide. The first rule that finds its one answer decides; a receipt no
// rule explains is left to a person (or to the assistant, slice B).

// The rules, in the order they are tried, and the confidence class each
// gives its proposal.
const (
	// RuleInvoiceReference: the remittance text names open items of one
	// customer by their document numbers or references.
	RuleInvoiceReference = "invoice_reference"
	// RulePayerAmount: the payer is one customer, by bank account or name,
	// and one open item of that customer is of the receipt's amount.
	RulePayerAmount = "payer_amount"
	// RulePayerItems: the payer is one customer, and that customer's open
	// items, all of them or the oldest by due date, add up to the receipt.
	RulePayerItems = "payer_items"
	// RuleAmount: one open item in the company is of the receipt's amount.
	RuleAmount = "amount"
	// RuleAssistant is no rule of these: the receipt matching agent
	// proposed the items for a receipt the rules left (receipt_match.go).
	RuleAssistant = "assistant"

	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

// maxProposalItems is how many items a proposal names at most
// (receipt_proposal_item_no_check); minReferenceLength how long a number
// or reference must be to be looked for in a remittance text, so that a
// reference such as "1" does not find every amount and date.
const (
	maxProposalItems   = 999
	minReferenceLength = 4
)

// receiptFacts is what the rules read of a receipt: its amount, above
// zero, in its currency, the texts of its bank statement line (the
// line's own and its transactions' remittance texts) and the customers
// its payers are, by bank account or name.
type receiptFacts struct {
	Amount   money.Minor
	Currency string
	Texts    []string
	Payers   []uuid.UUID
	// Held are the open items other open proposals name. A rule judges
	// "the only one" and "named" on every open item, held or not, and
	// proposes none that is held: an item two receipts could pay is no
	// answer for the second. A receipt whose text names a held item gets
	// no proposal from any rule.
	Held map[ledger.ItemRef]bool
}

// held reports whether another open proposal names one of the items.
func (r receiptFacts) held(items []ledger.ReceivableItem) bool {
	return slices.ContainsFunc(items, func(it ledger.ReceivableItem) bool { return r.Held[it.ItemRef] })
}

// proposedItems is what a rule proposes: the customer and the customer's
// open items the receipt pays, oldest first, with the rule, its
// confidence class and its reason in words.
type proposedItems struct {
	Customer   uuid.UUID
	Rule       string
	Confidence string
	Reason     string
	Items      []ledger.ReceivableItem
}

// signature identifies what is proposed, the customer and the items
// whatever their order: a proposal a person rejected is not made again.
func (p proposedItems) signature() string {
	refs := make([]string, len(p.Items))
	for i, it := range p.Items {
		refs[i] = fmt.Sprintf("%d/%s/%d", it.FiscalYear, it.EntryID, it.LineNo)
	}
	slices.Sort(refs)
	sum := sha256.Sum256([]byte(p.Customer.String() + "|" + strings.Join(refs, "|")))
	return hex.EncodeToString(sum[:])
}

// proposeFor applies the rules to a receipt in their order and returns
// the first proposal one makes; ok is false when none explains the
// receipt. Only ordinary open items in the receipt's currency are read:
// a special G/L item (a down payment) is not paid by applying a receipt,
// and an item in another currency needs a rate a person agrees to.
func proposeFor(r receiptFacts, open []ledger.ReceivableItem) (proposedItems, bool) {
	items := slices.DeleteFunc(slices.Clone(open), func(it ledger.ReceivableItem) bool { return it.SpecialGL != nil || it.Currency != r.Currency })
	oldestFirst(items)
	if r.held(named(r, items)) { // what the text names is another receipt's: no rule answers against the text
		return proposedItems{}, false
	}
	for _, rule := range []func(receiptFacts, []ledger.ReceivableItem) (proposedItems, bool){byReference, byPayerAmount, byPayerItems, byAmount} {
		if p, ok := rule(r, items); ok {
			return p, true
		}
	}
	return proposedItems{}, false
}

// oldestFirst orders items by net due date, then posting date, document
// number and line: the order a receipt is applied in, and one that does
// not depend on how the database returned them.
func oldestFirst(items []ledger.ReceivableItem) {
	slices.SortFunc(items, func(a, b ledger.ReceivableItem) int {
		return cmp.Or(a.NetDueDate().Compare(b.NetDueDate()), a.PostingDate.Compare(b.PostingDate), cmp.Compare(a.Number, b.Number),
			cmp.Compare(a.EntryID.String(), b.EntryID.String()), cmp.Compare(a.LineNo, b.LineNo))
	})
}

// byReference proposes the open debit items the receipt's texts name by
// document number or reference, when they are one customer's and add up
// to the receipt.
func byReference(r receiptFacts, items []ledger.ReceivableItem) (proposedItems, bool) {
	named := named(r, items)
	if len(named) == 0 || !explains(r, named) || slices.ContainsFunc(named, func(it ledger.ReceivableItem) bool { return it.PartnerID != named[0].PartnerID }) {
		return proposedItems{}, false
	}
	return proposedItems{Customer: named[0].PartnerID, Rule: RuleInvoiceReference, Confidence: ConfidenceHigh, Items: named,
		Reason: fmt.Sprintf("The remittance text names %s of one customer, open and adding up to the receipt.", numbered(named))}, true
}

// named are the open debit items the receipt's texts name.
func named(r receiptFacts, items []ledger.ReceivableItem) []ledger.ReceivableItem {
	var out []ledger.ReceivableItem
	for _, it := range items {
		if it.Amount > 0 && slices.ContainsFunc(r.Texts, func(text string) bool { return names(text, it) }) {
			out = append(out, it)
		}
	}
	return out
}

// names reports whether the text names the item: its entry's document
// number or its reference stands in it as a word.
func names(text string, it ledger.ReceivableItem) bool {
	if mentions(text, it.Number) {
		return true
	}
	return it.Reference != nil && mentions(text, *it.Reference)
}

// mentions reports whether number stands in text as a word of its own,
// whatever the case: not inside a longer number or word, so that 1001
// is not found in 110012.
func mentions(text, number string) bool {
	number = strings.ToUpper(strings.TrimSpace(number))
	if len(number) < minReferenceLength {
		return false
	}
	text = strings.ToUpper(text)
	for from := 0; from < len(text); {
		i := strings.Index(text[from:], number)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(number)
		if !wordByte(text, start-1) && !wordByte(text, end) {
			return true
		}
		from = start + 1
	}
	return false
}

// wordByte reports whether the byte at i of s, when there is one, is a
// letter or digit of a document number.
func wordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')
}

// byPayerAmount proposes the one open debit item of the receipt's one
// payer that is of the receipt's amount.
func byPayerAmount(r receiptFacts, items []ledger.ReceivableItem) (proposedItems, bool) {
	mine, ok := payerItems(r, items)
	if !ok {
		return proposedItems{}, false
	}
	same := slices.DeleteFunc(mine, func(it ledger.ReceivableItem) bool { return it.Amount != r.Amount })
	if len(same) != 1 || r.held(same) {
		return proposedItems{}, false
	}
	return proposedItems{Customer: r.Payers[0], Rule: RulePayerAmount, Confidence: ConfidenceMedium, Items: same,
		Reason: fmt.Sprintf("The payer's bank account or name is one customer's, and %s is that customer's only open item of the receipt's amount.", numbered(same))}, true
}

// payerItems are the open items of the receipt's payer, oldest first; ok
// is false unless the payer is exactly one customer.
func payerItems(r receiptFacts, items []ledger.ReceivableItem) ([]ledger.ReceivableItem, bool) {
	if len(r.Payers) != 1 {
		return nil, false
	}
	return slices.DeleteFunc(slices.Clone(items), func(it ledger.ReceivableItem) bool { return it.PartnerID != r.Payers[0] }), true
}

// byPayerItems proposes, for the receipt's one payer, all of the
// customer's open items when they add up to the receipt, credits netted,
// else the customer's oldest open debit items by due date that do. The
// customer's items another open proposal names are left aside, and the
// reason says so: they are spoken for by another receipt.
func byPayerItems(r receiptFacts, items []ledger.ReceivableItem) (proposedItems, bool) {
	mine, ok := payerItems(r, items)
	if !ok {
		return proposedItems{}, false
	}
	free := slices.DeleteFunc(slices.Clone(mine), func(it ledger.ReceivableItem) bool { return r.Held[it.ItemRef] })
	if len(free) == 0 {
		return proposedItems{}, false
	}
	aside := ""
	if len(free) != len(mine) {
		aside = " no other proposal names"
	}
	if explains(r, free) {
		return proposedItems{Customer: r.Payers[0], Rule: RulePayerItems, Confidence: ConfidenceMedium, Items: free,
			Reason: fmt.Sprintf("The payer's bank account or name is one customer's, and all of that customer's open items%s, %s, add up to the receipt.",
				aside, numbered(free))}, true
	}
	debits := slices.DeleteFunc(free, func(it ledger.ReceivableItem) bool { return it.Amount < 0 })
	for n := 1; n <= len(debits); n++ {
		if explains(r, debits[:n]) {
			return proposedItems{Customer: r.Payers[0], Rule: RulePayerItems, Confidence: ConfidenceMedium, Items: debits[:n],
				Reason: fmt.Sprintf("The payer's bank account or name is one customer's, and that customer's oldest open items by due date%s, %s, add up to the receipt.",
					aside, numbered(debits[:n]))}, true
		}
	}
	return proposedItems{}, false
}

// byAmount proposes the one open debit item in the company that is of
// the receipt's amount, whoever paid.
func byAmount(r receiptFacts, items []ledger.ReceivableItem) (proposedItems, bool) {
	same := slices.DeleteFunc(slices.Clone(items), func(it ledger.ReceivableItem) bool { return it.Amount != r.Amount })
	if len(same) != 1 || r.held(same) {
		return proposedItems{}, false
	}
	return proposedItems{Customer: same[0].PartnerID, Rule: RuleAmount, Confidence: ConfidenceLow, Items: same,
		Reason: fmt.Sprintf("%s is the company's only open customer item of the receipt's amount; nothing else on the statement line ties the payment to it.", numbered(same))}, true
}

// explains reports whether the items, at most as many as a proposal
// names, add up to the receipt exactly.
func explains(r receiptFacts, items []ledger.ReceivableItem) bool {
	if len(items) > maxProposalItems {
		return false
	}
	amounts := make([]money.Minor, len(items))
	for i, it := range items {
		amounts[i] = it.Amount
	}
	sum, err := money.Sum(amounts...)
	return err == nil && sum == r.Amount
}

// numbered names items by their entries' document numbers, for a reason:
// the first five, then how many more.
func numbered(items []ledger.ReceivableItem) string {
	const shown = 5
	var numbers []string
	for _, it := range items[:min(len(items), shown)] {
		numbers = append(numbers, it.Number)
	}
	s := "document " + strings.Join(numbers, ", ")
	if len(items) > shown {
		s += fmt.Sprintf(" and %d more", len(items)-shown)
	}
	return s
}
