package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The purchasing forms' pick lists (lookup roll-out, wave 2, lane lp;
// product owner 2026-12-27, ADR-0087): each form by a person who holds
// its own permission and the lookup's two, and no read of the suppliers,
// the accounts, the cost centers, the materials or the org units.

// withID is a pick list's entry that carries its record's id.
func withID(code, name string, id uuid.UUID) gen.LookupEntry {
	return gen.LookupEntry{Code: code, Name: name, ID: gen.NewOptUUID(id)}
}

// purchasingPicks are the ids behind the lists the purchasing forms
// search, and the lists themselves.
type purchasingPicks struct {
	supplier, account, center, material, org, plant, location uuid.UUID
}

func newPurchasingPicks() purchasingPicks {
	u := uuid.New
	return purchasingPicks{supplier: u(), account: u(), center: u(), material: u(), org: u(), plant: u(), location: u()}
}

func (p purchasingPicks) lists() map[string][]gen.LookupEntry {
	return map[string][]gen.LookupEntry{
		"supplier":         {withID("BP100001", "Acme Supplies", p.supplier), entry("BP7", "No id")},
		"account":          {withID("6420", "Office supplies", p.account)},
		"cost_center":      {withID("SALES", "Sales", p.center)},
		"material":         {withID("M-100", "Bolt M8", p.material), entry("M-0", "No id")},
		"purchasing_org":   {withID("PO01", "Central purchasing", p.org)},
		"plant":            {withID("P100", "Main plant", p.plant)},
		"storage_location": {withID("P100/FG01", "Finished goods", p.location)},
	}
}

// ownReads are the records' own lists, which a person who holds the
// lookup's permissions alone is refused.
var ownReads = []string{"GET /v1/business-partners", "GET /v1/accounts", "GET /v1/cost-centers", "GET /v1/materials", "GET /v1/org-units"}

// search and choice are what a search picker's and a drop-down's control
// hold.
func search(kind string, more ...string) []string {
	return append([]string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/` + kind + `"`}, more...)
}

var (
	choice = []string{`<select`, `data-erp-pick="list"`}
	shared = func(list string) []string { return []string{`<input`, `data-erp-pick="search"`, `list="` + list + `"`} }
)

// TestOrderFormPickLists: a buyer who holds the lookup's permissions and
// no read of the records is offered every code of the order's form from
// a list, in the form's company, and saves the order with what was
// picked: the supplier, the purchasing organization, the material, the
// account, the cost center, the plant and its storage location by their
// ids, found through the API's lookup; none of the records' own lists
// is read. A code its list does not hold, a storage location of another
// plant and an entry without an id say so on their fields and nothing is
// sent. The draft's form then names every code from the lists.
func TestOrderFormPickLists(t *testing.T) {
	t.Parallel()
	o := newOrderStub(t, append([]string{permCreateOrders, permReadOrders, permReadCompanies}, lookupPermissions...)...)
	p := newPurchasingPicks()
	asked := pickLists(t, o.stubbed, p.lists())
	own := refusedReads(o.stubbed, ownReads...)
	_, b, token := stubStack(t, o.stubbed)
	company := o.company.String()
	r := b.get(ui.NewPurchaseOrderPath + "?" + ui.FieldCompany + "=" + company)
	status(t, "the form", r, http.StatusOK)
	in := `hx-include="#poform-company"`
	wantPicks(t, "the form", r.body, map[string][]string{
		"poform-supplier": search("supplier", in), "poform-currency": choice, "poform-term": choice, "poform-org": choice,
		"line-1-item_material": search("material"), "line-1-item_unit": shared("poform-units"), "line-1-item_tax_code": shared("poform-tax-codes"),
		"line-1-item_account": search("account", in), "line-1-item_cost_center": search("cost-center", in),
		"line-1-item_plant": shared("poform-plants"), "line-1-item_storage_location": shared("poform-locations"),
		"poform-default_item_plant": choice, "poform-default_item_storage_location": choice, "poform-default_item_tax_code": choice,
		"poform-default_item_account": search("account", in), "poform-default_item_cost_center": search("cost-center", in),
	})
	holds(t, "the form", r.body, `<option value="PO01">PO01 Central purchasing</option>`, `<option value="P100/FG01">P100/FG01 Finished goods</option>`,
		`<option value="NT30">NT30 30 days net</option>`)
	if got, want := asked(), []string{"currency|", "input_tax_code|" + company, "payment_term|", "unit_of_measure|"}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %q read, want %q", got, want)
	}
	var got sentCall
	o.routes["POST /v1/purchase-orders"] = receive(&got, 201, marshalled(t, ptr(o.order("draft", stubItem(o.center)))))
	header := map[string]string{ui.FieldCompany: company, ui.FieldFilledFor: company, ui.FieldSupplier: "bp100001", ui.FieldPOOrderDate: "2026-03-10",
		ui.FieldCurrency: "EUR", ui.FieldPOPurchasingOrg: "PO01"}
	line := orderLineTyped{ui.FieldPOMaterial: "m-100", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "6420",
		ui.FieldPOCostCenter: "sales", ui.FieldPOTaxCode: "P1", ui.FieldPOPlant: "P100", ui.FieldPOLocation: "p100/fg01"}
	with := func(field, value string) orderLineTyped {
		out := orderLineTyped{}
		for k, v := range line {
			out[k] = v
		}
		out[field] = value
		return out
	}
	if r := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, header, line)); r.status != http.StatusSeeOther {
		t.Fatalf("the order: got %d (%s), want it saved", r.status, r.page(t).mainText())
	}
	for _, want := range []string{`"supplier_id":"` + p.supplier.String() + `"`, `"purchasing_org_id":"` + p.org.String() + `"`,
		`"material_id":"` + p.material.String() + `"`, `"account_id":"` + p.account.String() + `"`, `"cost_center_id":"` + p.center.String() + `"`,
		`"plant_id":"` + p.plant.String() + `"`, `"storage_location_id":"` + p.location.String() + `"`, `"tax_code":"P1"`, `"description":"Bolt M8"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the order: got %s sent, want %s in it", got.body, want)
		}
	}
	got = sentCall{}
	const notListed = "Choose an entry from the list."
	for name, tc := range map[string]struct {
		header map[string]string
		line   orderLineTyped
		says   string
	}{
		"a supplier the list does not hold":      {map[string]string{ui.FieldSupplier: "BP9"}, line, notListed},
		"a supplier without an id":               {map[string]string{ui.FieldSupplier: "BP7"}, line, notListed},
		"an organization the list does not hold": {map[string]string{ui.FieldPOPurchasingOrg: "PO99"}, line, notListed},
		"a material the list does not hold":      {nil, with(ui.FieldPOMaterial, "M-9"), notListed},
		"a material without an id":               {nil, with(ui.FieldPOMaterial, "M-0"), notListed},
		"a unit the list does not hold":          {nil, with(ui.FieldPOUnit, "PAL"), notListed},
		"a tax code the list does not hold":      {nil, with(ui.FieldPOTaxCode, "A1"), notListed},
		"an account the list does not hold":      {nil, with(ui.FieldPOAccount, "9999"), notListed},
		"a cost center the list does not hold":   {nil, with(ui.FieldPOCostCenter, "NOPE"), notListed},
		"a plant the list does not hold":         {nil, with(ui.FieldPOPlant, "P900"), notListed},
		"a storage location of another plant":    {nil, with(ui.FieldPOLocation, "P200/FG01"), "The plant has no storage location with this code."},
		"a storage location without its plant":   {nil, with(ui.FieldPOLocation, "FG01"), "The plant has no storage location with this code."},
		"a storage location the list lacks":      {nil, with(ui.FieldPOLocation, "P100/XX"), notListed},
	} {
		h := map[string]string{}
		for k, v := range header {
			h[k] = v
		}
		for k, v := range tc.header {
			h[k] = v
		}
		r := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, h, tc.line, tc.line))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
	}
	if got.body != "" {
		t.Errorf("a field that is wrong: got %s sent, want nothing sent", got.body)
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the records' own lists read %d times, want none: the lookup finds what was picked", n)
	}

	item := stubItem(p.center)
	item.AccountID, item.MaterialID, item.PlantID, item.StorageLocationID = p.account, gen.NewOptUUID(p.material), gen.NewOptUUID(p.plant), gen.NewOptUUID(p.location)
	item.PlantCode, item.StorageLocationCode = gen.NewOptString("P100"), gen.NewOptString("FG01")
	po := o.order("draft", item)
	po.SupplierID, po.PurchasingOrgID, po.ContractID = p.supplier, gen.NewOptUUID(p.org), gen.OptUUID{}
	o.gives(t, po)
	edit := ui.PurchaseOrderEditPath(o.draft.String())
	e := b.get(edit)
	status(t, "the draft's form", e, http.StatusOK)
	v := formValues(e.page(t).form(edit))
	for name, want := range map[string]string{ui.FieldSupplier: "BP100001", ui.FieldPOPurchasingOrg: "PO01", ui.FieldPOMaterial: "M-100", ui.FieldPOAccount: "6420",
		ui.FieldPOCostCenter: "SALES", ui.FieldPOPlant: "P100", ui.FieldPOLocation: "P100/FG01"} {
		if got := v.Get(name); got != want {
			t.Errorf("the draft's form, %s: got %q, want %q from the lists", name, got, want)
		}
	}
	wantPicks(t, "the draft's form", e.body, map[string][]string{"poform-supplier": search("supplier?legal_entity_id=" + company),
		"line-1-item_account": search("account?legal_entity_id=" + company)})
}

// TestOrderFormAccountIsThePickLists: a buyer who reads the accounts
// too is held to the picker's rule all the same: an account the chart's
// own page holds but the pick list flags as no longer chosen (blocked
// for posting in the company) is refused on its field and nothing is
// sent. A draft that names a cost center no longer chosen shows its
// code, not its id.
func TestOrderFormAccountIsThePickLists(t *testing.T) {
	t.Parallel()
	o := newOrderStub(t, append([]string{permCreateOrders, permReadOrders, permReadCompanies, permReadAccounts}, lookupPermissions...)...)
	p := newPurchasingPicks()
	lists := p.lists()
	blocked := withID("520000", "Blocked for posting", uuid.New())
	blocked.Inactive = gen.NewOptBool(true)
	lists["account"] = append(lists["account"], blocked)
	retired := withID("OLD", "Closed department", uuid.New())
	retired.Inactive = gen.NewOptBool(true)
	lists["cost_center"] = append(lists["cost_center"], retired)
	pickLists(t, o.stubbed, lists)
	var got sentCall
	o.routes["POST /v1/purchase-orders"] = receive(&got, 201, marshalled(t, ptr(o.order("draft", stubItem(o.center)))))
	_, b, token := stubStack(t, o.stubbed)
	company := o.company.String()
	header := map[string]string{ui.FieldCompany: company, ui.FieldFilledFor: company, ui.FieldSupplier: "BP100001", ui.FieldPOOrderDate: "2026-03-10",
		ui.FieldCurrency: "EUR", ui.FieldPOPurchasingOrg: "PO01"}
	line := orderLineTyped{ui.FieldPOMaterial: "M-100", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000",
		ui.FieldPOCostCenter: "SALES", ui.FieldPOTaxCode: "P1", ui.FieldPOPlant: "P100", ui.FieldPOLocation: "P100/FG01"}
	r := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, header, line))
	status(t, "an account no longer chosen", r, http.StatusUnprocessableEntity)
	holds(t, "an account no longer chosen", r.page(t).mainText(), "Choose an entry from the list.")
	if got.body != "" {
		t.Errorf("got %s sent, want nothing sent", got.body)
	}
	o.gives(t, o.order("draft", stubItem(retired.ID.Value)))
	edit := ui.PurchaseOrderEditPath(o.draft.String())
	e := b.get(edit)
	status(t, "the draft's form", e, http.StatusOK)
	if got := formValues(e.page(t).form(edit)).Get(ui.FieldPOCostCenter); got != "OLD" {
		t.Errorf("the draft's form: got the cost center %q, want OLD, the code of the one no longer chosen", got)
	}
}

// TestRequisitionAndContractPickLists: the requisition's and the
// contract's forms offer their supplier, searched in the form's company,
// their currency and their lines' units, accounts and cost centers from
// lists, and send what was picked by its id under the lookup's
// permissions; a unit, an account or a supplier its list does not hold
// says so and nothing is sent.
func TestRequisitionAndContractPickLists(t *testing.T) {
	t.Parallel()
	p := newPurchasingPicks()
	const notListed = "Choose an entry from the list."
	t.Run("requisition", func(t *testing.T) {
		t.Parallel()
		rs := newRequisitionStub(append([]string{permReadRequisitions, permWriteRequisitions, permReadCompanies}, lookupPermissions...)...)
		st := &stubbed{routes: rs.routes}
		pickLists(t, st, p.lists())
		own := refusedReads(st, ownReads...)
		var got sentCall
		made := uuid.New()
		st.routes["POST /v1/requisitions"] = receive(&got, 201, requisitionJSON(made, rs.company, rs.me, "draft", requisitionItemJSON(1, p.account, ""), ""))
		// The draft names its supplier by id alone: the API expands a
		// supplier only for a person who reads suppliers.
		st.routes["GET /v1/requisitions/"] = tagged(`"3"`, requisitionJSON(made, rs.company, rs.me, "draft", requisitionItemJSON(1, p.account, ""),
			`,"supplier_id":"`+p.supplier.String()+`"`))
		_, b, token := stubStack(t, st)
		const path = "/purchasing/requisitions/new"
		r := b.get(path + "?legal_entity_id=" + rs.company.String())
		status(t, "the form", r, http.StatusOK)
		in := `hx-include="#requisition-company"`
		wantPicks(t, "the form", r.body, map[string][]string{
			"requisition-currency": choice, "requisition-supplier": search("supplier", in), "requisition-1-pr_unit": shared("requisition-units"),
			"requisition-1-pr_account": search("account", in), "requisition-1-pr_cost_center": search("cost-center", in)})
		form := func(change url.Values) url.Values {
			v := requisitionLineValues(url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {rs.company.String()},
				"currency": {"EUR"}, "supplier": {"bp100001"}, "pr_account": {"6420"}, "pr_cost_center": {"sales"}})
			for k, vs := range change {
				v[k] = vs
			}
			return v
		}
		if r := b.do(http.MethodPost, path, form(nil)); r.status != http.StatusSeeOther {
			t.Fatalf("the requisition: got %d (%s), want it saved", r.status, r.page(t).mainText())
		}
		holds(t, "the requisition sent", got.body, `"supplier_id":"`+p.supplier.String()+`"`, `"account_id":"`+p.account.String()+`"`,
			`"cost_center_id":"`+p.center.String()+`"`, `"unit":"EA"`)
		got = sentCall{}
		for name, change := range map[string]url.Values{"a unit": {"pr_unit": {"PAL"}}, "an account": {"pr_account": {"9999"}}, "a supplier": {"supplier": {"BP9"}},
			"a cost center": {"pr_cost_center": {"NOPE"}}} {
			r := b.do(http.MethodPost, path, form(change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name+" the list does not hold", r.page(t).mainText(), notListed)
		}
		if got.body != "" || own.Load() != 0 {
			t.Errorf("a field that is wrong: got %s sent and %d of the records' own reads, want neither", got.body, own.Load())
		}
		edit := ui.RequisitionEditPath(made.String())
		e := b.get(edit)
		status(t, "the draft's form", e, http.StatusOK)
		if got := formValues(e.page(t).form(edit)).Get("supplier"); got != "BP100001" {
			t.Errorf("the draft's form: got the supplier %q, want BP100001 from the list", got)
		}
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		c := newContractStub(append([]string{permReadContracts, permManageContracts, permReadCompanies}, lookupPermissions...)...)
		p := p
		p.account, p.supplier = c.account, c.supplier // the draft's item is on the account the list holds as 6420, its supplier BP100001
		pickLists(t, c.st, p.lists())
		own := refusedReads(c.st, ownReads...)
		var got sentCall
		c.st.routes["POST /v1/contracts"] = receive(&got, 201, contractJSON(c.draft, c.company, p.supplier, p.account, kindContract, "draft", ""))
		_, b, token := stubStack(t, c.st)
		const path = "/purchasing/contracts/new"
		r := b.get(path + "?legal_entity_id=" + c.company.String())
		status(t, "the form", r, http.StatusOK)
		in := `hx-include="#contract-company"`
		wantPicks(t, "the form", r.body, map[string][]string{"contract-supplier": search("supplier", in), "contract-currency": choice})
		holds(t, "the form", r.body, `hx-get="/lookups/item-key"`)
		holds(t, "the form", r.body, `list="contract-units"`, `hx-get="/lookups/account"`)
		form := func(change url.Values) url.Values {
			v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "kind": {kindContract}, "legal_entity_id": {c.company.String()},
				"supplier": {"bp100001"}, "currency": {"EUR"}, "valid_from": {"2026-01-01"}, "valid_to": {"2026-12-31"}, "target_value": {"50000.00"},
				"item_key": {"CHAIR-01"}, "item_description": {"Office chairs"}, "item_price": {"412.50"}, "item_price_unit": {""}, "item_unit": {"ea"},
				"item_account": {"6420"}}
			for k, vs := range change {
				v[k] = vs
			}
			return v
		}
		if r := b.do(http.MethodPost, path, form(nil)); r.status != http.StatusSeeOther {
			t.Fatalf("the contract: got %d (%s), want it created", r.status, r.page(t).mainText())
		}
		holds(t, "the contract sent", got.body, `"supplier_id":"`+p.supplier.String()+`"`, `"account_id":"`+p.account.String()+`"`, `"uom_code":"EA"`)
		got = sentCall{}
		for name, change := range map[string]url.Values{"a unit": {"item_unit": {"PAL"}}, "an account": {"item_account": {"9999"}}, "a supplier": {"supplier": {"BP9"}}} {
			r := b.do(http.MethodPost, path, form(change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name+" the list does not hold", r.page(t).mainText(), notListed)
		}
		if got.body != "" || own.Load() != 0 {
			t.Errorf("a field that is wrong: got %s sent and %d of the records' own reads, want neither", got.body, own.Load())
		}
		// A contract may agree on what is no material, catalog item or priced key yet: its key is sent as typed.
		if r := b.do(http.MethodPost, path, form(url.Values{"item_key": {"Cleaning-2027"}})); r.status != http.StatusSeeOther {
			t.Fatalf("a key not in use yet: got %d (%s), want the contract created", r.status, r.page(t).mainText())
		}
		holds(t, "a key not in use yet", got.body, `"material_key":"Cleaning-2027"`)
		edit := b.get(ui.ContractEditPath(c.draft.String()))
		status(t, "the draft's form", edit, http.StatusOK)
		holds(t, "the draft's form", edit.body, `hx-get="/lookups/account?legal_entity_id=`+c.company.String()+`"`, `list="contract-units"`, `value="6420"`,
			"BP100001 Acme Supplies")
	})
}

// TestRfqAndChangePickLists: a request for quotation's form and an
// order change's offer their currency, payment terms, units, tax codes,
// accounts and cost centers from lists, in the form's company, and send
// what was picked by its id under the lookup's permissions; what a list
// does not hold says so and nothing is sent. A quotation's currency is
// a drop-down.
func TestRfqAndChangePickLists(t *testing.T) {
	t.Parallel()
	p := newPurchasingPicks()
	const notListed = "Choose an entry from the list."
	t.Run("request", func(t *testing.T) {
		t.Parallel()
		x := newRfqStub()
		var sent string
		st := &stubbed{routes: map[string]http.HandlerFunc{
			"GET /v1/me":                answer(200, meJSON(append([]string{permReadRfqs, permManageRfqs, permReadCompanies}, lookupPermissions...)...)),
			"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(x.first, "BP1", "Tyrell")+`]}`),
			"GET /v1/rfqs/":             answer(200, x.rfq(t, "published", nil)),
			"POST /v1/rfqs":             sentTo(&sent, 201, x.rfq(t, "draft", nil)),
		}}
		pickLists(t, st, p.lists())
		own := refusedReads(st, "GET /v1/accounts")
		_, b, token := stubStack(t, st)
		r := b.get(ui.NewRfqPath)
		status(t, "the form", r, http.StatusOK)
		wantPicks(t, "the form", r.body, map[string][]string{"rfq-currency": choice, "rfq-item_unit-1": shared("rfq-units"),
			"rfq-item_account-1": search("account", `hx-include="#rfq-company"`), "rfq-item_key-1": search("item-key", `hx-include="#rfq-company"`)})
		form := func(change url.Values) url.Values {
			v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {x.company.String()}, "currency": {"EUR"},
				"due_date": {"2027-01-15"}, "suppliers": {"BP1"}, "item_key": {"CHAIR-01"}, "item_description": {"Office chairs"}, "item_quantity": {"40"},
				"item_unit": {"ea"}, "item_account": {"6420"}, "item_delivery": {""}}
			for k, vs := range change {
				v[k] = vs
			}
			return v
		}
		if r := b.do(http.MethodPost, ui.NewRfqPath, form(nil)); r.status != http.StatusSeeOther {
			t.Fatalf("the request: got %d (%s), want it created", r.status, r.page(t).mainText())
		}
		holds(t, "the request sent", sent, `"account_id":"`+p.account.String()+`"`, `"quantity":{"value":"40","unit":"EA"}`)
		sent = ""
		for name, change := range map[string]url.Values{"a unit": {"item_unit": {"PAL"}}, "an account": {"item_account": {"9999"}}} {
			r := b.do(http.MethodPost, ui.NewRfqPath, form(change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name+" the list does not hold", r.page(t).mainText(), notListed)
		}
		if sent != "" || own.Load() != 0 {
			t.Errorf("a field that is wrong: got %s sent and %d reads of the accounts, want neither", sent, own.Load())
		}
		// A request may ask for what is no material, catalog item or priced key yet: its key is sent as typed.
		if r := b.do(http.MethodPost, ui.NewRfqPath, form(url.Values{"item_key": {"Cleaning-2027"}})); r.status != http.StatusSeeOther {
			t.Fatalf("a key not in use yet: got %d (%s), want the request created", r.status, r.page(t).mainText())
		}
		holds(t, "a key not in use yet", sent, `"material_key":"Cleaning-2027"`)
		quote := b.get(ui.NewRfqQuotationPath(x.id.String()))
		status(t, "a quotation's form", quote, http.StatusOK)
		wantPicks(t, "a quotation's form", quote.body, map[string][]string{"rfq-quote-currency": choice})
		holds(t, "a quotation's form", quote.body, `<option selected value="EUR">EUR Euro</option>`)
	})
	t.Run("order change", func(t *testing.T) {
		t.Parallel()
		c := newChangeStub("released", "draft", "", nil, append([]string{permReadOrders, permCreateOrders}, lookupPermissions...)...)
		lists := p.lists()
		lists["input_tax_code"] = []gen.LookupEntry{entry("V1", "Input tax 19%")}
		pickLists(t, c.stubbed, lists)
		own := refusedReads(c.stubbed, "GET /v1/accounts", "GET /v1/cost-centers")
		_, b, token := stubStack(t, c.stubbed)
		form := ui.NewPurchaseOrderChangePath(c.order.String())
		r := b.get(form)
		status(t, "the form", r, http.StatusOK)
		in := "?legal_entity_id=" + c.company.String()
		wantPicks(t, "the form", r.body, map[string][]string{"pochange-term": choice,
			ui.POChangeCellID(ui.POChangeItems, 1, 4): shared("pochange-tax-codes"), ui.POChangeCellID(ui.POChangeAdds, 1, 2): shared("pochange-units"),
			ui.POChangeCellID(ui.POChangeAdds, 1, 5): shared("pochange-tax-codes"), ui.POChangeCellID(ui.POChangeAdds, 1, 7): search("account" + in),
			ui.POChangeCellID(ui.POChangeAdds, 1, 8): search("cost-center" + in)})
		added := url.Values{"new_item_description": {"", "Ink"}, "new_item_quantity": {"", "2"}, "new_unit": {"", "kg"}, "new_item_unit_price": {"", "9.50"},
			"new_item_price_unit": {"", ""}, "new_item_tax_code": {"", "v1"}, "new_item_delivery_date": {"", ""}, "new_account": {"", "6420"},
			"new_cost_center": {"", "sales"}}
		with := func(field string, values ...string) url.Values {
			out := url.Values{}
			for k, vs := range added {
				out[k] = vs
			}
			out[field] = values
			return out
		}
		if r := b.do(http.MethodPost, form, orderChangeForm(token, added)); r.status != http.StatusSeeOther {
			t.Fatalf("the change: got %d (%s), want it drafted", r.status, r.page(t).mainText())
		}
		holds(t, "the change sent", c.sent, `"account_id":"`+p.account.String()+`","cost_center_id":"`+p.center.String()+`","tax_code":"V1"`,
			`"quantity":{"value":"2","unit":"KG"}`)
		c.sent = ""
		for name, change := range map[string]url.Values{"an item's tax code": with("item_tax_code", "ZZ", ""), "an added item's tax code": with("new_item_tax_code", "", "ZZ"),
			"an added item's unit": with("new_unit", "", "PAL"), "an account": with("new_account", "", "9999"), "a cost center": with("new_cost_center", "", "NOPE"),
			"a tax code with no item added": {"item_tax_code": {"ZZ", ""}}} {
			r := b.do(http.MethodPost, form, orderChangeForm(token, change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name+" the list does not hold", r.page(t).mainText(), notListed)
		}
		if c.sent != "" || own.Load() != 0 {
			t.Errorf("a field that is wrong: got %s sent and %d of the records' own reads, want neither", c.sent, own.Load())
		}
	})
}

// TestStockOrderPickLists: a stock transport order's form offers its
// plants and their storage locations from the org units it reads, its
// materials from their list and its units from theirs; the order is
// sent with the material picked by its id and each storage location
// under its plant; a storage location of the other plant, a material its
// list does not hold and a material picked without a unit say so. A
// posting's batch is searched among the batch numbers, and one the list
// does not hold is refused before anything is sent; so is the batch of
// an intercompany order's goods issue, whose storage location is a
// drop-down of the supplying plant's.
func TestStockOrderPickLists(t *testing.T) {
	t.Parallel()
	const notListed = "Choose an entry from the list."
	perms := append([]string{permReadStockOrders, permWriteStockOrders, permPostStockOrders, permReadCompanies}, lookupPermissions...)
	p := newPurchasingPicks()
	t.Run("the order", func(t *testing.T) {
		t.Parallel()
		st, open, _, _ := stockOrderStub(t, perms...)
		pickLists(t, st, p.lists())
		own := refusedReads(st, "GET /v1/materials")
		var sent sentCall
		created := uuid.New()
		st.routes["POST /v1/stock-transport-orders"] = receive(&sent, 201, stockOrderJSON(t, created, "open", nil))
		st.routes["POST /v1/stock-transport-orders/"+open.String()+":postGoodsIssue"] = receive(&sent, 200, stockOrderJSON(t, open, "in_transit", nil))
		_, b, token := stubStack(t, st)
		r := b.get(ui.NewStockOrderPath)
		status(t, "the form", r, http.StatusOK)
		wantPicks(t, "the form", r.body, map[string][]string{"stockorder-from": choice, "stockorder-to": choice, "stockorder-item_unit-1": choice,
			"stockorder-item_material-1": search("material"), "stockorder-item_from_location-1": shared("stockorder-locations"),
			"stockorder-item_to_location-2": shared("stockorder-locations")})
		holds(t, "the form", r.body, `<option value="P100">P100 `, `<option value="P200/P200S">P200/P200S `, `<option value="EA">EA Each</option>`)
		if strings.Count(r.body, `<option value="DUP">`) != 2 { // once in each plant's drop-down
			t.Error("the form: want a plant's code of two companies listed once")
		}
		form := func(change url.Values) url.Values {
			v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "supplying_plant": {"P100"}, "receiving_plant": {"P200"},
				"item_material": {"m-100", "", ""}, "item_quantity": {"2", "", ""}, "item_unit": {"EA", "", ""}, "item_from_location": {"p100/P100S", "", ""},
				"item_to_location": {"P200/P200S", "", ""}}
			for k, vs := range change {
				v[k] = vs
			}
			return v
		}
		if r := b.do(http.MethodPost, ui.NewStockOrderPath, form(nil)); r.status != http.StatusSeeOther {
			t.Fatalf("the order: got %d (%s), want it created", r.status, r.page(t).mainText())
		}
		holds(t, "the order sent", sent.body, `"material_id":"`+p.material.String()+`"`, `"unit":"EA"`, `"supplying_storage_location_id"`)
		sent = sentCall{}
		for name, tc := range map[string]struct {
			change url.Values
			says   string
		}{
			"the other plant's storage location":  {url.Values{"item_from_location": {"P200/P200S", "", ""}}, "The plant has no active storage location with this code."},
			"a material the list does not hold":   {url.Values{"item_material": {"M-9", "", ""}}, notListed},
			"a material picked and no unit named": {url.Values{"item_unit": {"", "", ""}}, "A quantity needs its unit."},
		} {
			r := b.do(http.MethodPost, ui.NewStockOrderPath, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		}
		page := b.get(stockOrderPath(open))
		status(t, "the order's page", page, http.StatusOK)
		wantPicks(t, "the order's page", page.body, map[string][]string{"stockorder-goods-issue-batch-1": search("batch")})
		post := func(batch string) response {
			return b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderIssue, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
				"if_match": {`"3"`}, "item_no": {"1"}, "batch_number": {batch}, "serial_numbers_1": {""}})
		}
		refused := post("B-7")
		status(t, "a batch the list does not hold", refused, http.StatusUnprocessableEntity)
		holds(t, "a batch the list does not hold", refused.page(t).mainText(), notListed)
		if !strings.Contains(refused.body, `value="B-7"`) || sent.body != "" || own.Load() != 0 {
			t.Errorf("a batch the list does not hold: got %q sent and %d reads of the materials, want what was typed kept and neither", sent.body, own.Load())
		}
		if r := post("B-2611"); r.status != http.StatusSeeOther || !strings.Contains(sent.body, `"batch_number":"B-2611"`) {
			t.Errorf("a batch of the list: got %d and %q sent, want it posted", r.status, sent.body)
		}
	})
	t.Run("a material's base unit", func(t *testing.T) {
		t.Parallel()
		st, _, _, _ := stockOrderStub(t, append([]string{permReadMaterials}, perms...)...)
		rec := httptest.NewRecorder()
		st.routes["GET /v1/materials"](rec, httptest.NewRequest(http.MethodGet, "/v1/materials", nil))
		var held gen.MaterialPage
		if err := json.Unmarshal(rec.Body.Bytes(), &held); err != nil || len(held.Items) != 1 {
			t.Fatalf("the stub's material: got %v (%v), want one", held.Items, err)
		}
		material := held.Items[0].ID // the list names the material the materials' own read holds
		pickLists(t, st, map[string][]gen.LookupEntry{"material": {withID("MA1", "Bracket", material)}})
		var sent sentCall
		st.routes["POST /v1/stock-transport-orders"] = receive(&sent, 201, stockOrderJSON(t, uuid.New(), "open", nil))
		_, b, token := stubStack(t, st)
		r := b.do(http.MethodPost, ui.NewStockOrderPath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "supplying_plant": {"P100"},
			"receiving_plant": {"P200"}, "item_material": {"MA1"}, "item_quantity": {"2"}, "item_unit": {""}, "item_from_location": {"P100/P100S"},
			"item_to_location": {"P200/P200S"}})
		if r.status != http.StatusSeeOther || !strings.Contains(sent.body, `"unit":"EA"`) || !strings.Contains(sent.body, material.String()) {
			t.Errorf("a material picked by a person who reads the materials: got %d and %s sent, want the material's base unit", r.status, sent.body)
		}
	})
	t.Run("an intercompany goods issue", func(t *testing.T) {
		t.Parallel()
		id, company, supplier, plant, store := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		at := "/v1/purchase-orders/" + id.String()
		ic := `,"supplying_plant_id":"` + plant.String() + `","supplying_plant_code":"P300","supplying_plant_name":"Boston"`
		st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", ic))
		st.routes["GET /v1/me"] = answer(200, meJSON(append(append([]string{permPostStockOrders}, poAllPermissions...), lookupPermissions...)...))
		st.routes["GET /v1/org-units"] = answer(200, `{"items":[`+orderEntryUnitJSON(plant, company, "plant", "P300")+`,`+
			strings.TrimSuffix(orderEntryUnitJSON(store, company, "storage_location", "S300"), "}")+`,"parent_id":"`+plant.String()+`"}]}`)
		pickLists(t, st, nil)
		var sent string
		st.routes["POST "+at+":postIntercompanyGoodsIssue"] = poSent(&sent, 200, poJSON(id, company, supplier, "released", ic))
		_, b, token := stubStack(t, st)
		path := ui.PurchaseOrderIssuePath(id.String())
		r := b.get(path)
		status(t, "the page", r, http.StatusOK)
		wantPicks(t, "the page", r.body, map[string][]string{"po-issue-location-1": choice, "po-issue-batch-2": search("batch")})
		holds(t, "the page", r.body, `value="S300"`)
		post := func(batch string) response {
			return b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`},
				"issue_location": {"S300", "S300"}, "batch_number": {"", batch}, "serial_numbers_2": {""}})
		}
		refused := post("B-7")
		status(t, "a batch the list does not hold", refused, http.StatusUnprocessableEntity)
		holds(t, "a batch the list does not hold", refused.page(t).mainText(), notListed)
		if sent != "" {
			t.Errorf("a batch the list does not hold: got %q sent, want nothing", sent)
		}
		if r := post("B-2611"); r.status != http.StatusSeeOther || !strings.Contains(sent, `"batch_number":"B-2611"`) {
			t.Errorf("a batch of the list: got %d and %q sent, want it posted", r.status, sent)
		}
	})
}

// TestPurchasingFiltersAndCatalogPickLists: the spend's fiscal year is a
// drop-down of the company's years, of every company's when none is
// chosen, and all years first; the delivery performance's material is a
// search of the materials, and a number its list does not hold says so;
// the catalog's form offers its supplier, searched in the form's
// company, its unit and its currency from lists and sends the supplier
// picked by its id.
func TestPurchasingFiltersAndCatalogPickLists(t *testing.T) {
	t.Parallel()
	const notListed = "Choose an entry from the list."
	t.Run("spend", func(t *testing.T) {
		t.Parallel()
		company := uuid.New()
		st, _ := spendStub(company, permReadCompanies, permLookupCodes)
		asked := kindsAsked(t, st)
		_, b, _ := stubStack(t, st)
		r := b.get("/purchasing/spend?fiscal_year=2026&legal_entity_id=" + company.String())
		status(t, "a company's dashboard", r, http.StatusOK)
		year := controlOf(t, r.body, "spend-year")
		if !strings.Contains(year, `<select`) || !strings.Contains(r.body, `<option selected value="2026">2026`) || !strings.Contains(r.body, `<option value="">All</option>`) {
			t.Errorf("the fiscal year: got %s, want a drop-down of the company's years with 2026 chosen after all of them", year)
		}
		status(t, "every company's dashboard", b.get("/purchasing/spend"), http.StatusOK)
		if got, want := asked(), []string{"fiscal_year|" + company.String(), "fiscal_year|" + company.String()}; !slices.Equal(got, want) {
			t.Errorf("got the lists %q read, want %q", got, want)
		}
	})
	t.Run("delivery performance", func(t *testing.T) {
		t.Parallel()
		d := newDeliveryStub(permReadCompanies, permReadMaterials, permReadOrders, permLookupCodes)
		pickLists(t, d.stubbed, map[string][]gen.LookupEntry{"material": {entry("M-100", "Copy paper")}})
		_, b, _ := stubStack(t, d.stubbed)
		path := ui.DeliveryPerformancePath + "?plant=" + d.plant.String() + "&material="
		r := b.get(path + "M-100")
		status(t, "a material of the list", r, http.StatusOK)
		wantPicks(t, "the filters", r.body, map[string][]string{"delivery-material": search("material")})
		if strings.Contains(r.body, `list="delivery-materials"`) {
			t.Error("the filters: got the plant's materials suggested beside the search, want the search alone")
		}
		none := b.get(path + "M-900")
		status(t, "a material the list does not hold", none, http.StatusUnprocessableEntity)
		holds(t, "a material the list does not hold", none.page(t).mainText(), notListed)
	})
	t.Run("catalog", func(t *testing.T) {
		t.Parallel()
		p := newPurchasingPicks()
		c := newCatalogStub(append([]string{permReadCatalog, permManageCatalog, permReadCompanies}, lookupPermissions...)...)
		pickLists(t, c.st, p.lists())
		own := refusedReads(c.st, "GET /v1/business-partners")
		var sent sentCall
		c.st.routes["POST /v1/catalog-items"] = receive(&sent, 201, catalogJSON(uuid.New(), c.company, p.supplier, "active", ""))
		_, b, token := stubStack(t, c.st)
		r := b.get(ui.NewCatalogItemPath + "?legal_entity_id=" + c.company.String())
		status(t, "the form", r, http.StatusOK)
		wantPicks(t, "the form", r.body, map[string][]string{"catalog-supplier": search("supplier", `hx-include="#catalog-form-company"`),
			"catalog-unit": choice, "catalog-currency": choice})
		form := func(supplier string) url.Values {
			return url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {c.company.String()}, "supplier": {supplier},
				"item_key": {"DESK-02"}, "item_description": {"Desk"}, "item_unit": {"EA"}, "item_price": {"310.00"}, "currency": {"EUR"}, "item_price_unit": {""}}
		}
		if r := b.do(http.MethodPost, ui.NewCatalogItemPath, form("bp100001")); r.status != http.StatusSeeOther {
			t.Fatalf("the item: got %d (%s), want it created", r.status, r.page(t).mainText())
		}
		holds(t, "the item sent", sent.body, `"supplier_id":"`+p.supplier.String()+`"`)
		sent = sentCall{}
		none := b.do(http.MethodPost, ui.NewCatalogItemPath, form("BP9"))
		status(t, "a supplier the list does not hold", none, http.StatusUnprocessableEntity)
		holds(t, "a supplier the list does not hold", none.page(t).mainText(), notListed)
		if sent.body != "" || own.Load() != 0 {
			t.Errorf("a supplier the list does not hold: got %s sent and %d reads of the suppliers, want neither", sent.body, own.Load())
		}
	})
}

// TestSupplierSuggestionsUnread: the suppliers a form of another lane
// still suggests are none for a person who may not read suppliers, and
// none when they cannot be read.
func TestSupplierSuggestionsUnread(t *testing.T) {
	t.Parallel()
	c := newContractStub()
	s, _, _ := stubStack(t, c.st)
	if got := s.srv.supplierSuggestions(t.Context(), me{}); got != nil {
		t.Errorf("a person who may not read suppliers: got %v suggested, want none", got)
	}
	c.st.routes["GET /v1/business-partners"] = answer(500, problemJSON(500, "platform.internal"))
	if got := s.srv.supplierSuggestions(t.Context(), me{permissions: map[string]bool{permReadSuppliers: true}}); got != nil {
		t.Errorf("suppliers that cannot be read: got %v suggested, want none", got)
	}
}
