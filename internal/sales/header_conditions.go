package sales

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// HeaderInput is a header condition as a client enters it on a quotation
// or a sales order (V266): a header condition type of the pricing
// procedure and its rate, a percent for a type of kind discount_percent,
// an amount in the document's currency for one of kind discount_amount.
type HeaderInput struct {
	ConditionType string
	Percent       *string
	Amount        *Amount
}

// HeaderCondition is a header condition of a document as entered and
// kept (V266): its type, named and of the kind it had when the document
// was made, and its rate, a percent or an amount in minor units of the
// document's currency. The items it applies to carry what it took off
// each as an item condition of its type marked Header.
type HeaderCondition struct {
	Type    string       `json:"condition_type"`
	Name    string       `json:"name"`
	Kind    string       `json:"kind"`
	Percent *string      `json:"percent,omitempty"`
	Amount  *money.Minor `json:"amount,omitempty"`
}

// headerConditions checks the header conditions entered on a document
// against its pricing procedure (V266) and returns them in the
// procedure's order, an empty list for none, as the database keeps it;
// the contract bounds how many there are. Each names a header condition
// type of the procedure (422 sales.unknown_condition_type naming its
// condition_type), once
// (request.validation_failed), with the rate of its kind alone
// (sales.price_or_percent naming the field given or missing): a percent
// more than 0 and less than 100 (sales.invalid_percent), or an amount in
// the document's currency (sales.currency_mismatch) more than zero
// (sales.amount_not_positive).
func headerConditions(doc document, in []HeaderInput) ([]HeaderCondition, error) {
	out := make([]HeaderCondition, len(in))
	at := make([]int, len(in)) // each condition's step in the procedure
	for i, h := range in {
		field := fmt.Sprintf("header_conditions[%d]", i)
		step := slices.IndexFunc(doc.procedure, func(t config.ConditionType) bool { return t.Code == h.ConditionType && t.Header })
		if step < 0 {
			return nil, problem.Invalid("sales.unknown_condition_type", field+".condition_type",
				"Condition type "+h.ConditionType+" is not a header condition type of the pricing procedure (pricing.procedure).")
		}
		if slices.Contains(at[:i], step) {
			return nil, problem.Invalid("request.validation_failed", field+".condition_type", "A document names each header condition type once.")
		}
		c, err := headerRate(doc, doc.procedure[step], h, field)
		if err != nil {
			return nil, err
		}
		out[i], at[i] = c, step
	}
	byStep := make([]int, len(in))
	for i := range byStep {
		byStep[i] = i
	}
	slices.SortFunc(byStep, func(a, b int) int { return at[a] - at[b] })
	sorted := make([]HeaderCondition, len(in))
	for i, j := range byStep {
		sorted[i] = out[j]
	}
	return sorted, nil
}

// headerRate is the rate a header condition of type t gives, checked as
// headerConditions says.
func headerRate(doc document, t config.ConditionType, h HeaderInput, field string) (HeaderCondition, error) {
	c := HeaderCondition{Type: t.Code, Name: t.Name, Kind: t.Kind}
	percent := t.Kind == config.ConditionDiscountPercent
	switch {
	case percent && h.Amount != nil:
		return c, problem.Invalid("sales.price_or_percent", field+".amount", "Header condition type "+t.Code+" is a percentage: it gives percent.")
	case !percent && h.Percent != nil:
		return c, problem.Invalid("sales.price_or_percent", field+".percent", "Header condition type "+t.Code+" is an amount: it gives amount.")
	case percent && h.Percent == nil:
		return c, problem.Invalid("sales.price_or_percent", field+".percent", "Header condition type "+t.Code+" gives percent.")
	case !percent && h.Amount == nil:
		return c, problem.Invalid("sales.price_or_percent", field+".amount", "Header condition type "+t.Code+" gives amount.")
	case percent:
		r, err := discountRate(*h.Percent, field+".percent")
		c.Percent = r.percent
		return c, err
	}
	if h.Amount.Currency != doc.currency {
		return c, problem.Invalid("sales.currency_mismatch", field+".amount.currency", "Every amount of a sales document is in its currency, "+doc.currency+".")
	}
	amount, err := currency.ParseAmount(h.Amount.Value, doc.currency, doc.exp, field+".amount.amount")
	if err != nil {
		return c, fmt.Errorf("sales: amount of header condition %s: %w", t.Code, err)
	}
	if amount <= 0 {
		return c, problem.Invalid("sales.amount_not_positive", field+".amount.amount", "A header condition's amount is more than zero.")
	}
	c.Amount = &amount
	return c, nil
}

// headedItems checks and prices a new document's items (items) and
// applies its header conditions to them (V266), returning the items, the
// header conditions in the procedure's order and the items' sum.
func (e *Endpoints) headedItems(ctx context.Context, tx pgx.Tx, doc document, in []ItemInput, entered []HeaderInput) ([]Item, []HeaderCondition, money.Minor, error) {
	headers, err := headerConditions(doc, entered)
	if err != nil {
		return nil, nil, 0, err
	}
	items, net, err := e.items(ctx, tx, doc, in)
	if err != nil || len(headers) == 0 {
		return items, headers, net, err
	}
	if err := applyHeaders(headers, items, entered); err != nil {
		return nil, nil, 0, err
	}
	nets := make([]money.Minor, len(items))
	for i, it := range items {
		nets[i] = it.Net
	}
	// Header discounts only lower the items' values, whose sum is in range:
	// money.Sum's only error, the range, cannot arise.
	net, _ = money.Sum(nets...)
	return items, headers, net, nil
}

// applyHeaders applies a new document's header conditions to its items
// priced from the price records, in the procedure's order (V266): a
// percentage to each item's value before it, rounded half away from zero
// to the minor unit as an item's discount is (money.Scale); an amount
// shared out among the items by their values before it, largest
// remainder first, ties to the earlier item in item-number order
// (money.ShareOut), so the shares add up to it exactly.
// Each item keeps what it took as an item condition of the type, marked
// Header; its net value stays more than zero (422
// sales.amount_not_positive naming the header condition). An item whose
// price was entered takes none, as it takes no item condition: an entered
// price is the item's final net price (PO 2026-11-12, T80c). A header
// condition that finds no item to apply to is refused (422
// sales.header_condition_unapplied naming it). entered is the request's
// own list, which a refusal names the condition by.
func applyHeaders(headers []HeaderCondition, items []Item, entered []HeaderInput) error {
	var priced []int
	for i, it := range items {
		if it.PriceSource == PriceList {
			priced = append(priced, i)
		}
	}
	for _, h := range headers {
		field := fmt.Sprintf("header_conditions[%d]", slices.IndexFunc(entered, func(in HeaderInput) bool { return in.ConditionType == h.Type }))
		if len(priced) == 0 {
			return problem.Invalid("sales.header_condition_unapplied", field, "Header condition "+h.Type+" applies to the items priced from the price "+
				"records; every item of this document has an entered price, its final net price.")
		}
		var shares []money.Minor
		if h.Amount != nil {
			weights := make([]money.Minor, len(priced))
			for j, i := range priced {
				weights[j] = items[i].Net
			}
			shares = money.ShareOut(*h.Amount, weights) // every weight is more than zero
		}
		for j, i := range priced {
			var share *money.Minor
			if shares != nil {
				share = &shares[j]
			}
			if err := headed(&items[i], h, share, field); err != nil {
				return err
			}
		}
	}
	return nil
}

// headed applies header condition h to item it: a percentage of its value
// before it, or the item's share of an amount (share, nil for none: the
// item takes no condition of an amount). The item's net value stays more
// than zero (422 sales.amount_not_positive naming field).
func headed(it *Item, h HeaderCondition, share *money.Minor, field string) error {
	c := Condition{Type: h.Type, Name: h.Name, Kind: h.Kind, Header: true}
	switch {
	case h.Percent != nil:
		// The percentage is a plain decimal below 100 (discountRate), so the
		// discount is within the value's range and Scale cannot fail.
		off, _ := money.Scale(it.Net, *h.Percent, 100)
		c.Percent, c.Amount = h.Percent, -off
	case share == nil:
		return nil
	default:
		c.Amount = -*share
	}
	it.Net += c.Amount // a discount, at most the value it is taken from: in range
	if it.Net <= 0 {
		return problem.Invalid("sales.amount_not_positive", field, fmt.Sprintf("An item's net value is more than zero after each condition; "+
			"header condition %s leaves item %d's at nothing or less.", h.Type, it.ItemNo))
	}
	it.Conditions = append(it.Conditions, c)
	return nil
}

// reheaded applies a document's header conditions again to an item a
// change priced again (V266), before the item as it stood, nil for an
// item the change adds: a percentage to its new value, and the share of
// an amount it took before, which stays with it; an added item takes no
// share of an amount, which was shared out when the document was made.
// An item whose price is entered takes none. field is the request's item
// a refusal names.
func reheaded(headers []HeaderCondition, it Item, before *Item, field string) (Item, error) {
	if len(headers) == 0 || it.PriceSource != PriceList {
		return it, nil
	}
	it.Conditions = slices.Clone(it.Conditions)
	for _, h := range headers {
		var share *money.Minor
		if before != nil && h.Amount != nil {
			if i := slices.IndexFunc(before.Conditions, func(c Condition) bool { return c.Header && c.Type == h.Type }); i >= 0 {
				taken := -before.Conditions[i].Amount
				share = &taken
			}
		}
		if err := headed(&it, h, share, field); err != nil {
			return Item{}, err
		}
	}
	return it, nil
}

// headerTotals are what each header condition of a document takes off its
// standing items in all: the sum of its items' conditions of the type,
// marked Header, as the items stand (an item whose rest is rejected keeps
// its parts' shares); an error for a sum out of range, which a change
// refuses before it is kept (headersInRange), so a document read back
// sums in range.
func headerTotals(headers []HeaderCondition, items []Item) ([]money.Minor, error) {
	out := make([]money.Minor, len(headers))
	for i, h := range headers {
		var amounts []money.Minor
		for _, it := range items {
			for _, c := range it.Conditions {
				if c.Header && c.Type == h.Type {
					amounts = append(amounts, c.Amount)
				}
			}
		}
		total, err := money.Sum(amounts...)
		if err != nil {
			return out, fmt.Errorf("sales: total of header condition %s: %w", h.Type, err) // the totals so far: a read indexes them all
		}
		out[i] = total
	}
	return out, nil
}

// headersInRange refuses a change that would leave a header condition's
// total out of range (422 sales.amount_too_large): the items' values
// before their header parts are not summed on a change, only their nets.
func headersInRange(headers []HeaderCondition, items []Item) error {
	if _, err := headerTotals(headers, items); err != nil { // money.Sum's only error is the range
		return errTooLarge()
	}
	return nil
}
