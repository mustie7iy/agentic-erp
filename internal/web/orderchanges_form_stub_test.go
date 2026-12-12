package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderChangeForm is the form of a change to the stub's order as a person
// sends it unchanged but for the reason: the order's two items and two
// empty lines to add, with change's values over it.
func orderChangeForm(token string, change url.Values) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "reason": {" Less toner "}, "order_date": {"2026-03-01"},
		"payment_term_code": {"nt30"}, "item_description": {"Paper", "Toner"}, "item_quantity": {"10", "4"}, "item_unit_price": {"12.00", "3.00"},
		"item_price_unit": {"1", ""}, "item_tax_code": {"v1", ""}, "item_delivery_date": {"2026-04-01", ""}}
	for _, name := range ui.POChangeAddFields {
		v[name] = []string{"", ""}
	}
	for k, vs := range change {
		v[k] = vs
	}
	return v
}

// TestOrderChangeFormStubbed: the form of a new change holds the order's
// items and empty lines to add; a draft's the draft's, an item it left
// out ticked and one it added in its place; a person who may not write
// changes gets neither and nothing is read; an order not released and a
// change no longer a draft have no form.
func TestOrderChangeFormStubbed(t *testing.T) {
	t.Parallel()
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	_, b, _ := stubStack(t, c.stubbed)
	form := ui.NewPurchaseOrderChangePath(c.order.String())
	r := b.get(form)
	status(t, "a new change", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a new change", p.mainText(), "Propose a change to the order", "4500000001", "Item 1 (EA)", "Item 2 (KG)", "New item 1", "New item 2",
		"Prices are in EUR.", "Draft the change")
	f := formTo(p, form)
	for name, want := range map[string][]string{"reason": {""}, "order_date": {"2026-03-01"}, "payment_term_code": {"NT30"}, "item_description": {"Paper", "Toner"},
		"item_quantity": {"10", "5"}, "item_unit_price": {"12.00", "3.00"}, "item_price_unit": {"1", "1"}, "item_tax_code": {"V1", ""},
		"item_delivery_date": {"2026-04-01", ""}, "item_remove": {"1", "2"}, "new_account": {"", ""}, "if_match": nil} {
		if got := valuesOf(f, name); !slices.Equal(got, want) {
			t.Errorf("a new change's %s: got %q, want %q", name, got, want)
		}
	}
	french := b.get(form, "Accept-Language", "fr-CA")
	if got := valuesOf(formTo(french.page(t), form), "item_unit_price"); !slices.Equal(got, []string{"12,00", "3,00"}) {
		t.Errorf("the prices in French: got %q, want the decimal comma", got)
	}
	status(t, "an order that is no id", b.get("/purchasing/orders/x/changes/new"), http.StatusNotFound)
	status(t, "a change that is no id", b.get(c.changesPath()+"/x/edit"), http.StatusNotFound)

	for name, tc := range map[string]struct {
		items   func(c *changeStub) []string
		remove  []string
		ticked  int
		descr   []string
		heading string
	}{
		"a draft":                {nil, []string{"1", "2"}, 0, []string{"Paper", "Toner"}, "Item 2 (KG)"},
		"a draft taking one out": {func(c *changeStub) []string { return c.orderItems()[:1] }, []string{"1", "2"}, 1, []string{"Paper", "Toner"}, "Item 2 (KG)"},
		"a draft adding one": {func(c *changeStub) []string {
			return append(c.orderItems(), poItemJSON(3, "Ink", "2", "L", "9.50", c.account, ""))
		},
			[]string{"1", "2", "3"}, 0, []string{"Paper", "Toner", "Ink"}, "Item 3 (L)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub("released", "draft", "", nil, changeWriter...)
			if tc.items != nil {
				c.routes["GET "+c.path()] = answer(200, orderChangeJSON(c.change, c.order, c.by, "draft", "", tc.items(c)...))
			}
			_, b, _ := stubStack(t, c.stubbed)
			edit := ui.POChangeEditPath(c.order.String(), c.change.String())
			r := b.get(edit)
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			holds(t, name, p.mainText(), "Edit the change", tc.heading, "Save the draft", "Paper for the whole year")
			f := formTo(p, edit)
			if got := valuesOf(f, "item_description"); !slices.Equal(got, tc.descr) {
				t.Errorf("the items: got %q, want %q", got, tc.descr)
			}
			if got := valuesOf(f, "item_remove"); !slices.Equal(got, tc.remove) {
				t.Errorf("the boxes: got %q, want %q", got, tc.remove)
			}
			if got := strings.Count(r.body, " checked"); got != tc.ticked {
				t.Errorf("items taken out: got %d ticked, want %d", got, tc.ticked)
			}
			if got := valuesOf(f, "order_date"); !slices.Equal(got, []string{"2026-03-02"}) {
				t.Errorf("the order date: got %q, want the draft's", got)
			}
			if tc.items == nil && field(f, "if_match") != `"3"` {
				t.Errorf("If-Match: got %q, want the draft's ETag", field(f, "if_match"))
			}
		})
	}

	for name, tc := range map[string]struct {
		order, change string
		perms         []string
		edit          bool
		status        int
		says          string
	}{
		"barred, new":           {"released", "draft", []string{permReadOrders}, false, 403, "You cannot change purchase orders"},
		"barred, a draft":       {"released", "draft", []string{permReadOrders}, true, 403, "You cannot change purchase orders"},
		"an order not released": {"closed", "draft", changeWriter, false, 409, "Only a released order takes a change."},
		"no longer a draft":     {"released", "applied", changeWriter, true, 409, "Only a draft is edited."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub(tc.order, tc.change, "", nil, tc.perms...)
			_, b, token := stubStack(t, c.stubbed)
			path := ui.NewPurchaseOrderChangePath(c.order.String())
			if tc.edit {
				path = ui.POChangeEditPath(c.order.String(), c.change.String())
			}
			before := len(c.queries)
			for method, body := range map[string]url.Values{http.MethodGet: nil, http.MethodPost: orderChangeForm(token, url.Values{"if_match": {`"3"`}})} {
				r := b.do(method, path, body)
				status(t, name+" "+method, r, tc.status)
				p := r.page(t)
				holds(t, name+" "+method, p.mainText(), tc.says)
				if formTo(p, path) != nil {
					t.Errorf("%s %s: got a form, want none", name, method)
				}
			}
			if calls := len(c.queries) - before; tc.status == http.StatusForbidden && calls != 2 {
				t.Errorf("a person who may not write: got %d API calls for two requests, want who they are alone", calls)
			}
			if c.sent != "" {
				t.Errorf("got %q sent, want nothing", c.sent)
			}
		})
	}
	for name, tc := range map[string]struct {
		route  string
		status int
	}{
		"the order refused":      {"", 403},
		"the order not found":    {"", 404},
		"the change unavailable": {"change", 503},
		"who am I, unavailable":  {"me", 503},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub("released", "draft", "", nil, changeWriter...)
			route := "GET /v1/purchase-orders/" + c.order.String() + tc.route
			switch tc.route {
			case "me":
				route = "GET /v1/me"
			case "change":
				route = "GET " + c.path()
			}
			c.routes[route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			_, b, token := stubStack(t, c.stubbed)
			edit := ui.POChangeEditPath(c.order.String(), c.change.String())
			status(t, name, b.get(edit), tc.status)
			status(t, name+", sent", b.do(http.MethodPost, edit, orderChangeForm(token, url.Values{"if_match": {`"3"`}})), tc.status)
		})
	}
}

// TestOrderChangeSendStubbed: a new change is sent as the order's
// complete items, each keeping what the order's item has that no change
// moves, with what was typed over it, and lands on the change's page; an
// added item names its account and cost center by their codes, looked
// up; the last item is taken out; a draft is patched at its version.
func TestOrderChangeSendStubbed(t *testing.T) {
	t.Parallel()
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	_, b, token := stubStack(t, c.stubbed)
	form, edit := ui.NewPurchaseOrderChangePath(c.order.String()), ui.POChangeEditPath(c.order.String(), c.change.String())
	done := b.do(http.MethodPost, form, orderChangeForm(token, nil))
	if done.status != http.StatusSeeOther || done.location() != c.changePath()+"?done=created" {
		t.Fatalf("drafted: got %d to %q, want the change's page", done.status, done.location())
	}
	holds(t, "what was sent", c.sent, `"reason":"Less toner"`, `"order_date":"2026-03-01"`, `"payment_term_code":"NT30"`,
		`{"description":"Paper","quantity":{"value":"10","unit":"EA"},"unit_price":{"amount":"12.00","currency":"EUR"},"price_unit":1,"account_id":"`+c.account.String()+
			`","tax_code":"V1","delivery_date":"2026-04-01"}`,
		`{"description":"Toner","quantity":{"value":"4","unit":"KG"},"unit_price":{"amount":"3.00","currency":"EUR"},"price_unit":1,"account_id":"`+c.account.String()+`"}`)
	if strings.Contains(c.sent, "item_no") || strings.Contains(c.sent, "received") {
		t.Errorf("what was sent: got %q, want no item numbers and none of the API's derived fields", c.sent)
	}

	b.do(http.MethodPost, form, orderChangeForm(token, url.Values{"order_date": {""}, "payment_term_code": {""}, "item_delivery_date": {"2026-05-01", "2026-05-02"},
		"item_price_unit": {"100", "10"}, "new_item_description": {"", "Ink"}, "new_item_quantity": {"", "2,5"}, "new_unit": {"", "l"},
		"new_item_unit_price": {"", "9,50"}, "new_item_price_unit": {"", "10"}, "new_item_tax_code": {"", "v1"}, "new_item_delivery_date": {"", "2026-06-01"},
		"new_account": {"", "520000"}, "new_cost_center": {"", "cc-100"}}), "Accept-Language", "fr-CA")
	holds(t, "an added item", c.sent, `"delivery_date":"2026-05-02"`, `"price_unit":100`,
		`{"description":"Ink","quantity":{"value":"2.5","unit":"L"},"unit_price":{"amount":"9.50","currency":"EUR"},"price_unit":10,"account_id":"`+c.account.String()+
			`","cost_center_id":"`+c.center.String()+`","tax_code":"V1","delivery_date":"2026-06-01"}`)
	if strings.Contains(c.sent, "order_date") || strings.Contains(c.sent, "payment_term_code") {
		t.Errorf("a header left empty: got %q sent, want neither the date nor the terms", c.sent)
	}

	b.do(http.MethodPost, form, orderChangeForm(token, url.Values{"item_remove": {"2"}, "item_quantity": {"10", "x"}}))
	if strings.Contains(c.sent, "Toner") || !strings.Contains(c.sent, "Paper") {
		t.Errorf("the last item taken out: got %q sent, want the paper alone", c.sent)
	}

	saved := b.do(http.MethodPost, edit, orderChangeForm(token, url.Values{"if_match": {`"3"`}}))
	if saved.status != http.StatusSeeOther || saved.location() != c.changePath()+"?done=saved" {
		t.Errorf("saved: got %d to %q, want the change's page", saved.status, saved.location())
	}
	holds(t, "a draft saved", c.sent, `"3" {"reason":"Less toner"`, `"value":"4"`)
	holds(t, "the page after", b.get(saved.location()).page(t).mainText(), "The change is saved.")

	// A draft that added an item: the item keeps its account from the
	// draft, the order having none in its place.
	other := uuid.New()
	c.routes["GET "+c.path()] = answer(200, orderChangeJSON(c.change, c.order, c.by, "draft", "", append(c.orderItems(), poItemJSON(3, "Ink", "2", "L", "9.50", other, ""))...))
	third := orderChangeForm(token, url.Values{"if_match": {`"3"`}, "item_description": {"Paper", "Toner", "Ink, black"}, "item_quantity": {"10", "5", "3"},
		"item_unit_price": {"12.00", "3.00", "9.50"}, "item_price_unit": {"", "", ""}, "item_tax_code": {"", "", ""}, "item_delivery_date": {"", "", ""}})
	status(t, "a draft's added item changed", b.do(http.MethodPost, edit, third), http.StatusSeeOther)
	holds(t, "a draft's added item changed", c.sent, `{"description":"Ink, black","quantity":{"value":"3","unit":"L"},"unit_price":{"amount":"9.50","currency":"EUR"},"price_unit":1,"account_id":"`+
		other.String()+`"}`)
}

// TestOrderChangeFormRefusalsStubbed: what is wrong with the form is said
// on its field before any call and what was typed is kept; a form that
// is not the page's is refused; what the API refuses is said in the
// screen's words, an item's field on its line.
func TestOrderChangeFormRefusalsStubbed(t *testing.T) {
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	_, b, token := stubStack(t, c.stubbed)
	form, edit := ui.NewPurchaseOrderChangePath(c.order.String()), ui.POChangeEditPath(c.order.String(), c.change.String())
	added := func(description, quantity, unit, price, account, center string) url.Values {
		return url.Values{"new_item_description": {description, ""}, "new_item_quantity": {quantity, ""}, "new_unit": {unit, ""},
			"new_item_unit_price": {price, ""}, "new_account": {account, ""}, "new_cost_center": {center, ""}}
	}
	with := func(a url.Values, k string, v ...string) url.Values {
		a[k] = v
		return a
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   []string
	}{
		"no reason":           {url.Values{"reason": {" "}}, []string{"Give the reason for the change."}},
		"a long reason":       {url.Values{"reason": {strings.Repeat("x", 2001)}}, []string{"A reason has at most 2,000 characters."}},
		"no date":             {url.Values{"order_date": {"1 March"}}, []string{"Enter a date as year-month-day"}},
		"no payment term":     {url.Values{"payment_term_code": {"THIRTY DAYS NET"}}, []string{"A payment term's code has at most 10"}},
		"no description":      {url.Values{"item_description": {"", "Toner"}}, []string{"Give the item's description."}},
		"a long description":  {url.Values{"item_description": {strings.Repeat("x", 201), "Toner"}}, []string{"A text has at most 200 characters."}},
		"no quantity":         {url.Values{"item_quantity": {"", "5"}}, []string{"Enter the item's quantity."}},
		"a quantity of none":  {url.Values{"item_quantity": {"0.0", "5"}}, []string{"Enter the quantity as digits above zero"}},
		"a quantity below":    {url.Values{"item_quantity": {"-1", "5"}}, []string{"Enter the quantity as digits above zero"}},
		"a quantity in words": {url.Values{"item_quantity": {"ten", "5"}}, []string{"Enter the quantity as digits above zero"}},
		"no price":            {url.Values{"item_unit_price": {"", "3.00"}}, []string{"Enter the item's price."}},
		"a price below":       {url.Values{"item_unit_price": {"-12.00", "3.00"}}, []string{"A price is not negative."}},
		"a grouped price":     {url.Values{"item_unit_price": {"1,200.00", "3.00"}}, []string{"Enter the price as digits"}},
		"a price for none":    {url.Values{"item_price_unit": {"0", ""}}, []string{"Enter a whole number of 1 or more"}},
		"a price for some":    {url.Values{"item_price_unit": {"a few", ""}}, []string{"Enter a whole number of 1 or more"}},
		"a tax code":          {url.Values{"item_tax_code": {"VAT19", ""}}, []string{"A tax code has 1 to 4 letters or digits."}},
		"a delivery date":     {url.Values{"item_delivery_date": {"April", ""}}, []string{"Enter a date as year-month-day"}},
		"the first taken out": {url.Values{"item_remove": {"1"}}, []string{"Only the order's last items are taken out"}},
		"every item taken":    {url.Values{"item_remove": {"1", "2"}}, []string{"An order keeps at least one item."}},
		"taken out and added": {with(added("Ink", "2", "L", "9.50", "520000", ""), "item_remove", "2"), []string{"Take items out or add items, not both in one change"}},
		"added: nothing but a description": {added("Ink", "", "", "", "", ""), []string{"Enter the item's quantity.", "Enter the item's price.", "A quantity needs its unit.",
			"Enter the account's number."}},
		"added: a unit":               {added("Ink", "2", "kilograms", "9.50", "520000", ""), []string{"A unit has 1 to 6 capital letters or digits"}},
		"added: a cost center":        {added("Ink", "2", "L", "9.50", "520000", "the office's"), []string{"A code has at most 10 letters"}},
		"added: an account not known": {added("Ink", "2", "L", "9.50", "999999", ""), []string{"No account of the company's chart has this number."}},
		"added: a center not known":   {added("Ink", "2", "L", "9.50", "520000", "CC-999"), []string{"The company has no cost center with this code."}},
	} {
		t.Run(name, func(t *testing.T) {
			c.sent = ""
			r := b.do(http.MethodPost, form, orderChangeForm(token, tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says...)
			if c.sent != "" {
				t.Errorf("got %q sent, want nothing", c.sent)
			}
			f := formTo(p, form)
			for field, typed := range tc.change {
				want := typed
				if strings.HasPrefix(field, "new_") {
					want = append(slices.Clone(typed[:1]), "", "") // the line typed, then two empty ones
				}
				if field == "item_remove" {
					continue
				}
				if got := valuesOf(f, field); !slices.Equal(got, want) && strings.TrimSpace(want[0]) != "" {
					t.Errorf("what was typed in %s: got %q, want %q kept", field, got, want)
				}
			}
			if got, want := strings.Count(r.body, " checked"), len(tc.change["item_remove"]); got != want {
				t.Errorf("items taken out: got %d ticked, want %d kept", got, want)
			}
		})
	}

	// The draft is at "3" now; a form opened at "2" and refused here keeps
	// "2", so its next send meets the 412 rather than overwrite unseen.
	opened := b.do(http.MethodPost, edit, orderChangeForm(token, url.Values{"if_match": {`"2"`}, "reason": {" "}}))
	status(t, "a draft changed meanwhile, refused here", opened, http.StatusUnprocessableEntity)
	if got := field(formTo(opened.page(t), edit), "if_match"); got != `"2"` {
		t.Errorf("a refused draft's version: got %q, want the opened %q", got, `"2"`)
	}

	twenty := make([]string, 21)
	many := url.Values{}
	for _, name := range ui.POChangeAddFields {
		many[name] = twenty
	}
	for name, tc := range map[string]struct {
		path   string
		change url.Values
		status int
	}{
		"no key":                 {form, url.Values{"idempotency_key": {"x"}}, 400},
		"an item's field short":  {form, url.Values{"item_quantity": {"10"}}, 400},
		"an added field short":   {form, url.Values{"new_unit": {"EA"}}, 400},
		"too many lines":         {form, many, 400},
		"a draft, no version":    {edit, nil, 400},
		"an order that is no id": {"/purchasing/orders/x/changes/new", nil, 404},
		"a change that is no id": {c.changesPath() + "/x/edit", nil, 404},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, orderChangeForm(token, tc.change)), tc.status)
	}

	problem := `{"type":"about:blank","title":"Stubbed","status":422,"code":"procurement.invalid_change","errors":[
		{"field":"items[1].quantity","code":"procurement.invalid_change","message":"at least the 5 received"},
		{"field":"items[0]","code":"procurement.invalid_change","message":"an item keeps its account"},
		{"field":"items[2].account_id","code":"procurement.account_not_postable","message":"blocked"}]}`
	for name, tc := range map[string]struct {
		path, route string
		status      int
		body        string
		says        []string
	}{
		"create: fields refused": {form, "POST /v1/purchase-orders/" + c.order.String() + "/changes", 422, problem, []string{"The change was not drafted",
			"The change was refused: an item keeps its account", "The ERP refused this item's quantity (procurement.invalid_change).",
			"The ERP refused this item (procurement.invalid_change).", "The ERP refused this item's account_id (procurement.account_not_postable)."}},
		"create: a change open": {form, "POST /v1/purchase-orders/" + c.order.String() + "/changes", 409, problemJSON(409, "procurement.change_open"),
			[]string{"The order already has an open change."}},
		"save: a version passed": {edit, "PATCH " + c.path(), 412, problemJSON(412, "request.version_mismatch"), []string{"The change was not saved",
			"The change was changed meanwhile."}},
	} {
		t.Run(name, func(t *testing.T) {
			c.routes[tc.route] = answer(tc.status, tc.body)
			sent := orderChangeForm(token, with(added("Ink", "2", "L", "9.50", "520000", ""), "if_match", `"3"`))
			r := b.do(http.MethodPost, tc.path, sent)
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says...)
			if got := valuesOf(formTo(p, tc.path), "reason"); !slices.Equal(got, []string{"Less toner"}) {
				t.Errorf("the reason typed: got %q, want it kept", got)
			}
		})
	}
	c.routes["PATCH "+c.path()] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "save: unavailable", b.do(http.MethodPost, edit, orderChangeForm(token, url.Values{"if_match": {`"3"`}})), http.StatusServiceUnavailable)
	c.routes["GET /v1/accounts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	refused := b.do(http.MethodPost, form, orderChangeForm(token, added("Ink", "2", "L", "9.50", "520000", "")))
	status(t, "an account not to be looked up", refused, http.StatusUnprocessableEntity)
	holds(t, "an account not to be looked up", refused.page(t).mainText(), "You may not look this up")
}
