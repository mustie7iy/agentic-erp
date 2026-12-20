package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderStub is the API of a buyer's tenant as a stub answers it: company
// 2000 (EUR) and 3000 (CAD), a draft order of company 2000 whose
// purchasing organization and second item's cost center no list holds,
// and the lists the form looks its codes up in.
type orderStub struct {
	*stubbed
	company, other, draft, supplier, org, plant, contract, center, material uuid.UUID
}

// stubOrder is the stub's order in the status with the items.
func (o orderStub) order(status string, items ...gen.PurchaseOrderItem) gen.PurchaseOrder {
	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	return gen.PurchaseOrder{ID: o.draft, Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at, DocumentNumber: "4500000007",
		LegalEntityID: o.company, SupplierID: o.supplier, Currency: "EUR", OrderDate: at, PaymentTermCode: "NT30", Status: status,
		PurchasingOrgID: gen.NewOptUUID(o.org), ContractID: gen.NewOptUUID(o.contract), Items: items, TotalAmount: eur("120.00"), Extensions: gen.Extensions{}}
}

// stubItem is an item of the stub's order on a cost center.
func stubItem(center uuid.UUID) gen.PurchaseOrderItem {
	return gen.PurchaseOrderItem{ItemNo: gen.NewOptInt32(1), Description: "Paper", Quantity: gen.Quantity{Value: "10", Unit: "EA"}, UnitPrice: eur("12.00"),
		AccountID: uuid.New(), CostCenterID: gen.NewOptUUID(center), ContractItemNo: gen.NewOptInt32(2)}
}

// orgUnitJSON is an org unit of a kind, under parent when one is given.
func orgUnitJSON(id, company uuid.UUID, kind, code, parent string) string {
	if parent != "" {
		parent = fmt.Sprintf(`,"parent_id":%q`, parent)
	}
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
		"kind":%q,"code":%q,"name":"Unit","status":"active"%s}`, id, uuid.New(), company, kind, code, parent)
}

// newOrderStub is the stub for a person holding the permissions.
func newOrderStub(t *testing.T, permissions ...string) orderStub {
	t.Helper()
	o := orderStub{company: uuid.New(), other: uuid.New(), draft: uuid.New(), supplier: uuid.New(), org: uuid.New(), plant: uuid.New(), contract: uuid.New(),
		center: uuid.New(), material: uuid.New()}
	empty := answer(200, `{"items":[]}`)
	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	o.stubbed = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(o.company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
			companyJSON(o.other, "3000", "Maple Ltd", "CA", "CAD")+`]}`),
		"GET /v1/legal-entities/": func(w http.ResponseWriter, r *http.Request) {
			answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-03-10","time_zone":"Europe/Berlin"}`, strings.Split(r.URL.Path, "/")[3]))(w, r)
		},
		"GET /v1/accounts": answer(200, `{"items":[`+reconciliationJSON(uuid.New(), "520000", "none")+`]}`),
		"GET /v1/cost-centers": answerOf(t, &gen.CostCenterPage{Items: []gen.CostCenter{{ID: o.center, Version: 1, CreatedAt: at, CreatedBy: uuid.New(),
			UpdatedAt: at, LegalEntityID: o.company, Code: "CC100", Name: "Office", Responsible: "Jane Doe", Status: "active", Periods: []gen.CostCenterPeriod{}}}}),
		"GET /v1/org-units": answer(200, `{"items":[`+orgUnitJSON(o.org, o.company, "purchasing_org", "PO01", "")+`,`+
			orgUnitJSON(o.plant, o.company, "plant", "P100", "")+`,`+orgUnitJSON(uuid.New(), o.company, "storage_location", "S1", o.plant.String())+`]}`),
		"GET /v1/materials": empty, "GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(o.supplier, "BP1", "Paper Inc")+`]}`),
		"GET /v1/units-of-measure": answer(200, `{"items":[{"code":"EA","name":"Each","standard":true,"retired":false},{"code":"OLD","name":"Old","standard":false,"retired":true}]}`),
		"GET /v1/contracts": answerOf(t, &gen.ContractPage{Items: []gen.Contract{{ID: o.contract, Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at,
			DocumentNumber: "4600000001", Kind: "value", LegalEntityID: o.company, SupplierID: o.supplier, Currency: "EUR", ValidFrom: at, ValidTo: at,
			TargetValue: eur("1.00"), ConsumedValue: eur("0.00"), Status: "active", Items: []gen.ContractItem{{MaterialKey: "-", Description: "Paper", UnitPrice: eur("1.00"), UomCode: "EA", AccountID: uuid.New()}}}}}),
	}}
	o.gives(t, o.order("draft", stubItem(o.center), stubItem(uuid.New())))
	return o
}

// gives makes the stub's order po.
func (o orderStub) gives(t *testing.T, po gen.PurchaseOrder) {
	t.Helper()
	body := answerOf(t, &po)
	o.routes["GET /v1/purchase-orders/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"1"`)
		body(w, r)
	}
}

// orderSent is a form as a browser sends it: the header's fields and the
// lines, each field of each line.
func orderSent(token string, header map[string]string, lines ...orderLineTyped) url.Values {
	v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"1"`}}
	for k, val := range header {
		v.Set(k, val)
	}
	for _, l := range lines {
		for _, fd := range ui.POFormLineFields {
			v.Add(fd.Name, l[fd.Name])
		}
		v.Add(ui.FieldPOLineKept, "|")
	}
	return v
}

var buyerPermissions = []string{permCreateOrders, permReadOrders, permReadCompanies, permReadAccounts, permReadCenters, permReadSuppliers,
	permReadMaterials, permReadRequisitions}

// TestOrderEditStubbed: a draft's form names what no list holds by its
// id (the supplier unexpanded, a cost center, the purchasing organization
// when the org units cannot be read) and shows a contract's item; sent
// with ids typed, the change carries them; a line is added; the API's
// refusal of the change, of the order's read, and an order too long for
// the form are said.
func TestOrderEditStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderStub(t, buyerPermissions...)
	s, b, token := stubStack(t, o.stubbed)
	edit := ui.PurchaseOrderEditPath(o.draft.String())
	v := formValues(b.get(edit).page(t).form(edit))
	for name, want := range map[string]string{ui.FieldSupplier: o.supplier.String(), ui.FieldPOPurchasingOrg: "PO01", ui.FieldPOContract: o.contract.String(),
		ui.FieldPOCostCenter: "CC100", ui.FieldPOContractItem: "2"} {
		if got := v.Get(name); got != want {
			t.Errorf("the draft's form, %s: got %q, want %q", name, got, want)
		}
	}
	if got := v[ui.FieldPOCostCenter]; len(got) != 2 || len(got[1]) != 36 {
		t.Errorf("a cost center no page holds: got %q, want its id", got)
	}
	o.routes["GET /v1/org-units"] = answer(500, problemJSON(500, "platform.internal"))
	if got := formValues(b.get(edit).page(t).form(edit)).Get(ui.FieldPOPurchasingOrg); got != o.org.String() {
		t.Errorf("a purchasing organization that cannot be read: got %q, want its id", got)
	}
	if !strings.Contains(s.logs.String(), "a list of a form could not be read") || strings.Contains(s.logs.String(), "Stubbed") {
		t.Error("the org units' failure: want it logged by its operation, status and code, without the answer")
	}
	line := orderLineTyped{ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000",
		ui.FieldPOPlant: o.plant.String()}
	ids := map[string]string{ui.FieldSupplier: o.supplier.String(), ui.FieldPOOrderDate: "2026-03-10", ui.FieldCurrency: "EUR",
		ui.FieldPOPurchasingOrg: o.org.String(), ui.FieldPOContract: o.contract.String()}
	var sent string
	o.routes["PATCH /v1/purchase-orders/"] = func(w http.ResponseWriter, r *http.Request) {
		buf := new(strings.Builder)
		_, _ = fmt.Fprint(buf, r.Header.Get("If-Match"), " ") // a test's own stub
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body) // a test's own stub
		sent = buf.String() + string(body)
		o.routes["GET /v1/purchase-orders/"](w, r)
	}
	r := b.do(http.MethodPost, edit, orderSent(token, ids, line))
	if r.status != http.StatusSeeOther || r.location() != ui.PurchaseOrderPath(o.draft.String())+"?done=saved" {
		t.Fatalf("a change of ids: got %d to %q, want the order's page: %s", r.status, r.location(), r.body)
	}
	holds(t, "the change sent", sent, `"1" `, `"supplier_id":"`+o.supplier.String(), `"purchasing_org_id":"`+o.org.String(), `"contract_id":"`+o.contract.String(),
		`"plant_id":"`+o.plant.String())
	ids[ui.FieldPOContract], ids[ui.FieldPOPurchasingOrg] = "4600000001", ""
	status(t, "a contract by its number", b.do(http.MethodPost, edit, orderSent(token, ids, line)), http.StatusSeeOther)
	holds(t, "the change sent", sent, `"contract_id":"`+o.contract.String(), `"purchasing_org_id":null`)
	added := orderSent(token, ids, line)
	added.Set(ui.FieldOp, ui.OpAdd)
	ap := b.do(http.MethodPost, edit, added)
	status(t, "a line added", ap, http.StatusOK)
	if got := formValues(ap.page(t).form(edit)); len(got[ui.FieldPOMaterial]) != 2 || got.Get(ui.FieldIfMatch) != `"1"` {
		t.Errorf("a line added: got %d lines at %q, want two at the ETag the form was opened with", len(got[ui.FieldPOMaterial]), got.Get(ui.FieldIfMatch))
	}
	o.routes["PATCH /v1/purchase-orders/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	changed := b.do(http.MethodPost, edit, orderSent(token, ids, line))
	status(t, "changed meanwhile", changed, http.StatusPreconditionFailed)
	holds(t, "changed meanwhile", changed.page(t).mainText(), "The order was not saved", "changed the order")
	o.routes["PATCH /v1/purchase-orders/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API fails", b.do(http.MethodPost, edit, orderSent(token, ids, line)), http.StatusServiceUnavailable)
	noKey := orderSent(token, ids, line)
	noKey.Del(ui.FieldIdempotency)
	status(t, "a form that is not the page's", b.do(http.MethodPost, edit, noKey), http.StatusBadRequest)
	status(t, "a new form that is not the page's", b.do(http.MethodPost, ui.NewPurchaseOrderPath, noKey), http.StatusBadRequest)

	items := make([]gen.PurchaseOrderItem, ui.MaxFormLines+1)
	for i := range items {
		items[i] = stubItem(o.center)
	}
	o.gives(t, o.order("draft", items...))
	long := b.get(edit)
	status(t, "an order too long", long, http.StatusOK)
	lp := long.page(t)
	holds(t, "an order too long", lp.mainText(), "4500000007", "too many lines to change here")
	if byID(lp, "poform") != nil {
		t.Error("an order too long: got the form, want none")
	}
	o.routes["GET /v1/purchase-orders/"] = answer(403, problemJSON(403, "identity.company_not_allowed"))
	refused := b.get(edit)
	status(t, "an order of another company", refused, http.StatusForbidden)
	holds(t, "an order of another company", refused.page(t).mainText(), "The order cannot be changed here")
	o.routes["GET /v1/purchase-orders/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the order's read fails", b.get(edit), http.StatusServiceUnavailable)
}

// TestOrderNewStubbed: the new order's form among two companies: with
// htmx the company chosen swaps the form alone, its currency the
// company's; a company changed without it is rendered for the company
// and not sent; a line is added; a company that is none is asked for; a
// requisition without its supplier's number names the supplier by id and
// one the API fails on is the API's failure; a form sent with fewer
// fields than lines reads the missing ones as empty.
func TestOrderNewStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderStub(t, buyerPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	line := orderLineTyped{ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000"}
	header := map[string]string{ui.FieldCompany: o.other.String(), ui.FieldFilledFor: o.company.String(), ui.FieldFilledOn: "2026-03-10",
		ui.FieldCurrency: "EUR", ui.FieldPOOrderDate: "2026-03-10", ui.FieldSupplier: "BP1"}
	hx, headers := asHTMX(orderSent(token, header, line), ui.OpCompany)
	swap := b.do(http.MethodPost, ui.NewPurchaseOrderPath, hx, headers...)
	status(t, "the company chosen", swap, http.StatusOK)
	if strings.Contains(swap.body, "<main") || !strings.Contains(swap.body, `id="poform"`) {
		t.Errorf("the company chosen with htmx: got %.80q, want the form alone", swap.body)
	}
	holds(t, "the company chosen", swap.body, `value="CAD"`, `value="Paper"`)
	switched := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, header, line))
	status(t, "the company changed without htmx", switched, http.StatusUnprocessableEntity)
	holds(t, "the company changed without htmx", switched.page(t).mainText(), "The company was changed")
	header[ui.FieldCompany], header[ui.FieldFilledFor] = o.company.String(), o.company.String()
	added := orderSent(token, header, line)
	added.Set(ui.FieldOp, ui.OpAdd)
	ap := b.do(http.MethodPost, ui.NewPurchaseOrderPath, added)
	status(t, "a line added", ap, http.StatusOK)
	if got := formValues(ap.page(t).form(ui.NewPurchaseOrderPath))[ui.FieldPOMaterial]; len(got) != 2 {
		t.Errorf("a line added: got %d lines, want two", len(got))
	}
	short := orderSent(token, header, line)
	short.Add(ui.FieldPOMaterial, "")
	short.Set(ui.FieldOp, ui.OpAdd)
	if got := formValues(b.do(http.MethodPost, ui.NewPurchaseOrderPath, short).page(t).form(ui.NewPurchaseOrderPath))[ui.FieldPOMaterial]; len(got) != 3 {
		t.Errorf("a form with fewer fields than lines: got %d lines, want the two sent and the one added", len(got))
	}
	header[ui.FieldCompany], header[ui.FieldFilledFor] = "x", ""
	none := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, header, line))
	status(t, "a company that is no id", none, http.StatusUnprocessableEntity)
	holds(t, "a company that is no id", none.page(t).mainText(), "Choose the company.")
	header[ui.FieldCompany] = uuid.NewString()
	foreign := orderSent(token, header, line)
	foreign.Set(ui.FieldOp, ui.OpCompany)
	status(t, "a company the person may not see", b.do(http.MethodPost, ui.NewPurchaseOrderPath, foreign), http.StatusOK)

	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	req := gen.Requisition{ID: uuid.New(), Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at, DocumentNumber: "1000000001", LegalEntityID: o.company,
		RequesterID: uuid.New(), SupplierID: gen.NewOptUUID(o.supplier), Currency: "EUR", RequisitionDate: at, Status: "approved", TotalAmount: eur("20.00"),
		Extensions: gen.Extensions{}, Items: []gen.RequisitionItem{{Description: "Stand", Quantity: gen.Quantity{Value: "2", Unit: "EA"}, UnitPrice: eur("10.00"),
			AccountID: uuid.New(), MaterialID: gen.NewOptUUID(o.material)}}}
	o.routes["GET /v1/requisitions/"] = answerOf(t, &req)
	rv := formValues(b.get(ui.NewPurchaseOrderFor(req.ID.String())).page(t).form(ui.NewPurchaseOrderPath))
	for name, want := range map[string]string{ui.FieldSupplier: o.supplier.String(), ui.FieldPOMaterial: o.material.String(), ui.FieldPOAccount: req.Items[0].AccountID.String()} {
		if got := rv.Get(name); got != want {
			t.Errorf("a requisition's form, %s: got %q, want the id %q", name, got, want)
		}
	}
	o.routes["GET /v1/requisitions/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the requisition's read fails", b.get(ui.NewPurchaseOrderFor(req.ID.String())), http.StatusServiceUnavailable)
	o.routes["POST /v1/purchase-orders"] = answer(500, problemJSON(500, "platform.internal"))
	header[ui.FieldCompany], header[ui.FieldFilledFor] = o.company.String(), o.company.String()
	status(t, "the create fails", b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderSent(token, header, line)), http.StatusServiceUnavailable)
}

// TestOrderLookupsStubbed: a list that cannot be read is said on the
// field that needed it (refused for a permission the person lacks, failed
// otherwise) and the order is not sent; more codes than the form looks
// up one by one are said on the lines beyond; the suggestions hold only
// the lists the person may read and that could be read.
func TestOrderLookupsStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderStub(t, permCreateOrders, permReadOrders, permReadAccounts, permReadSuppliers, permReadMaterials)
	_, b, token := stubStack(t, o.stubbed)
	edit := ui.PurchaseOrderEditPath(o.draft.String())
	failed := answer(500, problemJSON(500, "platform.internal"))
	o.routes["GET /v1/contracts"], o.routes["GET /v1/materials"] = failed, failed
	header := map[string]string{ui.FieldSupplier: "BP1", ui.FieldPOOrderDate: "2026-03-10", ui.FieldCurrency: "EUR", ui.FieldPOContract: "4600000001",
		ui.FieldPOPurchasingOrg: "PO01"}
	line := orderLineTyped{ui.FieldPOMaterial: "M-1", ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00",
		ui.FieldPOAccount: "520000", ui.FieldPOPlant: "P100"}
	r := b.do(http.MethodPost, edit, orderSent(token, header, line))
	status(t, "lists that cannot be read", r, http.StatusUnprocessableEntity)
	text := r.page(t).mainText()
	if n := strings.Count(text, "This could not be looked up just now"); n != 2 {
		t.Errorf("the contracts and the materials failed: got %d fields saying so, want both: %s", n, text)
	}
	if n := strings.Count(text, "You may not look this up"); n != 2 {
		t.Errorf("the org units a person may not read: got %d fields saying so, want the purchasing organization and the plant: %s", n, text)
	}
	o.routes["GET /v1/business-partners"] = failed
	sup := b.do(http.MethodPost, edit, orderSent(token, header, line))
	status(t, "the suppliers cannot be read", sup, http.StatusUnprocessableEntity)
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(o.supplier, "BP1", "Paper Inc")+`]}`)
	o.routes["GET /v1/contracts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "contracts the person may not read", b.do(http.MethodPost, edit, orderSent(token, header, line)).page(t).mainText(), "Contract (optional)",
		"You may not look this up")
	status(t, "the draft's form without its centers", b.get(edit), http.StatusOK)
	o.routes["GET /v1/materials"] = answer(200, `{"items":[]}`)
	var many []orderLineTyped
	for i := range maxCodeLookups + 1 {
		many = append(many, orderLineTyped{ui.FieldPOMaterial: fmt.Sprintf("M-%d", i), ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA",
			ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000"})
	}
	holds(t, "more codes than are looked up", b.do(http.MethodPost, edit, orderSent(token, header, many...)).page(t).mainText(), "than are looked up at once")

	suggestions := ui.POFormSuggestionsFor(o.company.String())
	got := b.get(suggestions).body
	holds(t, "the suggestions", got, "BP1 Paper Inc", `value="EA"`)
	for _, not := range []string{"CC100", "P100", "PO01", "OLD"} {
		if strings.Contains(got, not) {
			t.Errorf("the suggestions of a person who may read neither centers nor org units: got %s among them", not)
		}
	}
	o.routes["GET /v1/me"] = answer(200, meJSON(buyerPermissions...))
	o.routes["GET /v1/materials"] = failed
	holds(t, "a buyer's suggestions", b.get(suggestions).body, "CC100 Office", "P100 Unit", "PO01 Unit", "S1 Unit")
	status(t, "the draft's form without its materials", b.get(edit), http.StatusOK)
	o.routes["GET /v1/me"] = failed
	status(t, "the person cannot be read", b.get(suggestions), http.StatusServiceUnavailable)
}
