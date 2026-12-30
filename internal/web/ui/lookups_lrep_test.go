package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// lrepStockOrder is an open order's page whose goods issue names two
// serial numbers of its item, drawn as picks gives the list.
func lrepStockOrder(picks SerialPicks) templ.Component {
	return stockOrderDocument(StockOrderPage{Number: "ST100001", Status: Label{Key: i18n.StockOrderStatusOpen}, Date: day, Serials: picks,
		Items:   []StockOrderItem{{No: 1, Material: "MA1", Typed: StockOrderBatch{Serials: []Picked{{Value: "S1"}, {Value: "S2", Error: i18n.DSPickNotListed}}}}, {No: 2, Material: "MA2"}},
		Actions: []StockOrderAction{{Verb: StockOrderIssue, Action: StockOrderPath("7") + "/" + StockOrderIssue, CSRF: "c", ETag: `"3"`, Key: "k"}}})
}

// TestSerialNumberLines: a posting's form names an item's serial numbers
// a line a number, each a search of the serial numbers' list under the
// item's own name: those sent, then one empty line, or five for an item
// that names one once more were asked for; asked with the company the
// form travels with, or with none; with what is wrong said on its line
// and the button that asks for more. A person who may not read the list
// types each number, told so once. A form without items draws none.
func TestSerialNumberLines(t *testing.T) {
	t.Parallel()
	listed := listedOf(LookupSerialNumber)
	for name, tc := range map[string]struct {
		page         templ.Component
		id           string
		wants        []string
		first, other int
		holds, lacks []string
	}{
		"in the company": {lrepStockOrder(SerialPicks{List: listed, Company: "c1"}), "stockorder-goods-issue-serials-1-1",
			[]string{`name="serial_numbers_1"`, `value="S1"`, `data-erp-pick="search"`, `hx-get="/lookups/serial-number?legal_entity_id=c1"`, `&#34;form&#34;:&#34;1&#34;`}, 3, 1,
			[]string{`name="legal_entity_id" type="hidden" value="c1"`, `id="stockorder-goods-issue-serials-1-2-error"`, "Choose an entry from the list.",
				`id="stockorder-goods-issue-serials-more"`, `name="op"`, `value="add"`, "Item 1 (MA1), number 3", "More serial numbers"}, nil},
		"more asked for": {lrepStockOrder(SerialPicks{List: listed, More: true}), "stockorder-goods-issue-serials-1-7",
			[]string{`name="serial_numbers_1"`, `value=""`, `hx-get="/lookups/serial-number"`}, 7, 1, nil, []string{"legal_entity_id=", `id="stockorder-goods-issue-serials-2-2"`}},
		"unread": {lrepStockOrder(SerialPicks{List: unreadOf(LookupSerialNumber), Company: "c1"}), "stockorder-goods-issue-serials-2-1",
			[]string{`name="serial_numbers_2"`, `data-erp-pick="typed"`}, 3, 1, []string{"You may not see this list: type the code."}, []string{"hx-get"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := markup(t, tc.page)
			got := field(t, page, tc.id)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("%s: got %s, want %s in it", tc.id, got, want)
				}
			}
			if own, more := strings.Index(page, `id="stockorder-goods-issue-button"`), strings.Index(page, `id="stockorder-goods-issue-serials-more"`); own < 0 || more < own {
				t.Errorf("buttons: got the form's own at %d and the one for more at %d, want the form's own first: the one Enter presses", own, more)
			}
			if n := strings.Count(page, `name="serial_numbers_1"`); n != tc.first {
				t.Errorf("the first item's lines: got %d, want %d", n, tc.first)
			}
			if n := strings.Count(page, `name="serial_numbers_2"`); n != tc.other {
				t.Errorf("the other item's lines: got %d, want %d", n, tc.other)
			}
			for _, want := range tc.holds {
				if !strings.Contains(page, want) {
					t.Errorf("got no %s in the page", want)
				}
			}
			for _, not := range tc.lacks {
				if strings.Contains(page, not) {
					t.Errorf("got %s in the page, want none", not)
				}
			}
		})
	}
	lines, more := serialLines("x", nil, SerialPicks{List: listed})
	if got := markup(t, lines) + markup(t, more); got != "" {
		t.Errorf("a form without items: got %s, want nothing", got)
	}
}

// TestSerialNumberForms: the purchase order's goods issue, searched in
// every company the person may act in, and the returns order's receipt,
// in the order's company, name their serial numbers the same way (the
// returns receipt saying that it takes a number the list does not hold,
// the others that a number is chosen from the list), and
// the receipt's lines hold no field of several numbers any more.
func TestSerialNumberForms(t *testing.T) {
	t.Parallel()
	pages := components()
	for name, tc := range map[string]struct {
		page, id string
		wants    []string
	}{
		"issue":   {"POIssue form", "po-issue-serials-1-1", []string{`name="serial_numbers_1"`, `value="S1"`, `data-erp-pick="search"`, `hx-get="/lookups/serial-number"`}},
		"empty":   {"POIssue form", "po-issue-serials-1-2", []string{`name="serial_numbers_1"`, `value=""`}},
		"receipt": {"ReturnsOrder", "returns-receive-serials-1-2", []string{`name="serial_numbers_1"`, `value="SX"`, `hx-get="/lookups/serial-number?legal_entity_id=c1"`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, drawn := pages[tc.page]
			if !drawn {
				t.Fatalf("no component %s", tc.page)
			}
			page := markup(t, c)
			got := field(t, page, tc.id)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("%s: got %s, want %s in it", tc.id, got, want)
				}
			}
			if open := strings.Contains(page, "or type the whole number of a unit the list does not hold"); open != (tc.page == "ReturnsOrder") {
				t.Errorf("got the hint of a field that takes a number the list does not hold: %t, want it on the returns receipt alone", open)
			}
			if strings.Contains(page, `name="serial_numbers"`) {
				t.Errorf("got a field of several serial numbers in the page, want a line a number")
			}
		})
	}
}

// TestAllocBasisAccountLines: a cycle's basis accounts are a line an
// account under one name, each searched in the company's accounts, with
// an empty line after those sent, what is wrong with one on its line,
// what the API said of them all over the lines, and the button that
// asks for another; a person without the list types them with the
// form's suggestions. The summary of what is wrong is drawn for them.
func TestAllocBasisAccountLines(t *testing.T) {
	t.Parallel()
	picked := allocCycleForm(true)
	picked.Picks = lcAllocPicks()
	refused := allocCycleForm(false)
	refused.Errors = map[string]FormSaid{FieldAllocBasisAccounts: {Code: "controlling.basis_account_invalid"}}
	for name, tc := range map[string]struct {
		form  AllocCycleForm
		lines int
		id    string
		wants []string
		holds []string
		lacks []string
	}{
		"picked": {picked, 3, "alloc-cycle-basis-accounts-3", []string{`name="basis_accounts"`, `value=""`, `data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=c1"`},
			[]string{`id="alloc-cycle-basis-accounts-2-error"`, `id="alloc-cycle-add-basis"`, `value="add-basis"`, `id="alloc-cycle-errors"`}, nil},
		"typed": {allocCycleForm(true), 3, "alloc-cycle-basis-accounts-1", []string{`value="699000"`, `list="alloc-accounts"`}, nil, []string{`data-erp-pick="search"`}},
		"refused": {refused, 1, "alloc-cycle-basis-accounts-1", []string{`value=""`},
			[]string{`id="alloc-basis-accounts-error"`, "controlling.basis_account_invalid", `id="alloc-cycle-errors"`}, nil},
		"plain": {allocCycleForm(false), 1, "alloc-cycle-basis-accounts-1", []string{`value=""`}, nil, []string{`id="alloc-cycle-errors"`, `id="alloc-basis-accounts-error"`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := markup(t, allocCycleFormOf(tc.form))
			if n := strings.Count(page, `name="basis_accounts"`); n != tc.lines {
				t.Errorf("lines: got %d, want %d", n, tc.lines)
			}
			got := field(t, page, tc.id)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("%s: got %s, want %s in it", tc.id, got, want)
				}
			}
			for _, want := range tc.holds {
				if !strings.Contains(page, want) {
					t.Errorf("got no %s in the page", want)
				}
			}
			for _, not := range tc.lacks {
				if strings.Contains(page, not) {
					t.Errorf("got %s in the page, want none", not)
				}
			}
		})
	}
}
