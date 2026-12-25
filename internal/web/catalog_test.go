package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// catalogJSON is a catalog item of the company and supplier in the
// status, with further fields (extra: a leading comma each).
func catalogJSON(id, company, supplier uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
		"supplier_id":%q,"supplier_number":"BP1","supplier_name":"Acme Supplies","item_key":"CHAIR-01","description":"Office chair","unit":"EA",
		"unit_price":{"amount":"129.00","currency":"EUR"},"price_date":"2026-12-25","price_unit":1,"status":%q,
		"prices":[{"valid_to":"2026-06-30","unit_price":{"amount":"119.00","currency":"EUR"}},{"valid_from":"2026-07-01","unit_price":{"amount":"129.00","currency":"EUR"}}]%s}`,
		id, uuid.New(), company, supplier, status, extra)
}

// catalogStub is the API of a tenant with one company, a supplier and
// three catalog items: an active one, one priced by a contract item that
// names a material, and a retired one.
type catalogStub struct {
	st                                                 *stubbed
	company, supplier, item, priced, retired, contract uuid.UUID
}

var catalogPermissions = []string{permReadCatalog, permManageCatalog, permReadCompanies, permReadSuppliers, permReadContracts}

func newCatalogStub(permissions ...string) *catalogStub {
	u := uuid.New
	c := &catalogStub{company: u(), supplier: u(), item: u(), priced: u(), retired: u(), contract: u()}
	item := catalogJSON(c.item, c.company, c.supplier, "active", "")
	priced := catalogJSON(c.priced, c.company, c.supplier, "active",
		fmt.Sprintf(`,"contract_id":%q,"contract_number":"4600000001","contract_item_no":2,"material_id":%q`, c.contract, u()))
	retired := catalogJSON(c.retired, c.company, c.supplier, "retired", "")
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                  answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities":                      answer(200, `{"items":[`+companyJSON(c.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/business-partners":                   answer(200, `{"items":[`+partnerJSON(c.supplier, "BP1", "Acme Supplies")+`]}`),
		"GET /v1/catalog-items":                       answer(200, `{"items":[`+item+`,`+priced+`,`+retired+`],"next_page_token":"c2"}`),
		"GET /v1/catalog-items/" + c.item.String():    answer(200, item),
		"GET /v1/catalog-items/" + c.priced.String():  answer(200, priced),
		"GET /v1/catalog-items/" + c.retired.String(): answer(200, retired),
	}}
	return c
}

// TestCatalogStubbed: the catalog's list of the default company, of a
// status and a text, with a next page, the new item and the mapping
// offered by their permission; an item's page with its prices over time,
// its contract item and its supplier linked by the person's permissions;
// every refusal.
func TestCatalogStubbed(t *testing.T) {
	t.Parallel()
	c := newCatalogStub(catalogPermissions...)
	_, b, _ := stubStack(t, c.st)
	company := c.company.String()
	p := b.get(ui.CatalogPath + "?status=retired&text=chair&page=c1").page(t)
	holds(t, "the list", p.mainText(), "Purchasing catalog", "CHAIR-01 Office chair BP1 Acme Supplies 129.00 EUR 1 EA None Free text Active",
		"CHAIR-01 Office chair BP1 Acme Supplies 129.00 EUR 1 EA 4600000001 Named Active", "Retired", "Map keys onto materials", "New catalog item")
	links := linksOf(p)
	for _, want := range []string{catalogItemPath(c.item), ui.NewCatalogItemPath + "?legal_entity_id=" + company,
		ui.CatalogPath + "?legal_entity_id=" + company + "&page=c2&status=retired&text=chair", ui.CatalogPath + "?legal_entity_id=" + company + "&text=chair"} {
		if !links[want] {
			t.Errorf("link %q: not on the list: %v", want, links)
		}
	}
	var asked bool
	for _, q := range c.st.queries {
		asked = asked || q.Get("legal_entity_id") == company && q.Get("status") == "retired" && q.Get("text") == "chair" && q.Get("page_token") == "c1"
	}
	if !asked {
		t.Errorf("the list asked: got %v, want the company's retired items matching chair, page c1", c.st.queries)
	}
	if v := formValues(p.form(ui.CatalogMapPath)); v.Get("legal_entity_id") != company || v.Get("idempotency_key") == "" {
		t.Errorf("the mapping's form: got %v, want the company and a key", v)
	}
	status(t, "a company that is no id", b.get(ui.CatalogPath+"?legal_entity_id=x"), http.StatusBadRequest)
	status(t, "a text too long", b.get(ui.CatalogPath+"?text="+strings.Repeat("x", 101)), http.StatusBadRequest)

	item := b.get(catalogItemPath(c.item) + "?done=created").page(t)
	holds(t, "an item", item.mainText(), "Catalog item CHAIR-01 Active", "The item is in the catalog.", "Description Office chair", "Company Acme GmbH",
		"Supplier BP1 Acme Supplies", "Price today 129.00 EUR", "Price read for 2026-12-25", "Material Free text", "– 2026-06-30 119.00 EUR",
		"2026-07-01 – 129.00 EUR", "Give a new price", "Retire the item")
	if !linksOf(item)[ui.SuppliersPath+"/"+c.supplier.String()] {
		t.Error("an item: its supplier is not linked")
	}
	for _, verb := range []string{ui.CatalogPrices, ui.CatalogRetire} {
		if v := formValues(item.form(catalogItemPath(c.item) + "/" + verb)); v.Get("if_match") != `"3"` || v.Get("idempotency_key") == "" {
			t.Errorf("%s: got %v, want the item's version and a key", verb, v)
		}
	}
	priced := b.get(catalogItemPath(c.priced)).page(t)
	holds(t, "an item priced by a contract", priced.mainText(), "4600000001 item 2", "Material Named")
	if !linksOf(priced)[contractPath(c.contract)] {
		t.Error("an item priced by a contract: the contract is not linked")
	}
	if body := b.get(catalogItemPath(c.retired)).body; strings.Contains(body, "catalog-price-button") || strings.Contains(body, "catalog-retire-button") {
		t.Error("a retired item: got a decision offered, want none")
	}

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCatalog))
	reader := b.get(ui.CatalogPath)
	if strings.Contains(reader.body, "catalog-map") || linksOf(reader.page(t))[ui.NewCatalogItemPath+"?legal_entity_id="+company] {
		t.Error("a reader: got the mapping or the new item offered, want neither")
	}
	read := b.get(catalogItemPath(c.priced))
	if l := linksOf(read.page(t)); l[contractPath(c.contract)] || l[ui.SuppliersPath+"/"+c.supplier.String()] || strings.Contains(read.body, "catalog-price-button") {
		t.Error("a reader: got a link they may not follow or a decision, want none")
	}
	c.st.routes["GET /v1/legal-entities"] = rfqUnavailable
	holds(t, "no company", b.get(ui.CatalogPath).page(t).mainText(), "No company to show")

	c.st.routes["GET /v1/catalog-items"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "the list refused", b.get(ui.CatalogPath+"?legal_entity_id="+company), http.StatusForbidden)
	status(t, "an item refused", b.get(catalogItemPath(uuid.New())), http.StatusForbidden)
	c.st.routes["GET /v1/catalog-items"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such item", b.get(catalogItemPath(uuid.New())), http.StatusNotFound)
	c.st.routes["GET /v1/catalog-items"] = rfqUnavailable
	status(t, "the list unavailable", b.get(ui.CatalogPath+"?legal_entity_id="+company), http.StatusServiceUnavailable)
	status(t, "an item unavailable", b.get(catalogItemPath(uuid.New())), http.StatusServiceUnavailable)
	status(t, "an item that is no id", b.get(ui.CatalogPath+"/x"), http.StatusNotFound)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	for _, path := range []string{ui.CatalogPath, catalogItemPath(c.item), ui.NewCatalogItemPath} {
		status(t, "who am I at "+path, b.get(path), http.StatusServiceUnavailable)
	}
}

// TestCatalogItemDecisionsStubbed: a new price is sent in the item's
// currency from the day typed at the item's version with the form's key,
// a day or an amount that is none said before any call; the retirement
// is sent at the version; the API's refusals are said on the item's page
// with what was typed kept.
func TestCatalogItemDecisionsStubbed(t *testing.T) {
	t.Parallel()
	c := newCatalogStub(catalogPermissions...)
	at := "/v1/catalog-items/" + c.item.String()
	var sent sentCall
	c.st.routes["POST "+at+"/prices"] = receive(&sent, 201, catalogJSON(c.item, c.company, c.supplier, "active", ""))
	c.st.routes["POST "+at+":retire"] = receive(&sent, 200, catalogJSON(c.item, c.company, c.supplier, "retired", ""))
	_, b, token := stubStack(t, c.st)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "valid_from": {"2027-01-01"}, "item_price": {"135.50"}, "currency": {"EUR"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	prices, retire := catalogItemPath(c.item)+"/"+ui.CatalogPrices, catalogItemPath(c.item)+"/"+ui.CatalogRetire
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no day":    {url.Values{"valid_from": {"soon"}}, "Enter a date as year-month-day"},
		"no amount": {url.Values{"item_price": {"a lot"}}, "a lot"},
		"empty":     {url.Values{"item_price": {""}}, "Retire the item"},
	} {
		sent = sentCall{}
		r := b.do(http.MethodPost, prices, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if !strings.Contains(r.page(t).mainText(), tc.says) && !strings.Contains(r.body, tc.says) || sent.key != "" {
			t.Errorf("%s: got %q sent or the page without %q, want nothing sent and the message", name, sent.body, tc.says)
		}
	}
	r := b.do(http.MethodPost, prices, form(nil))
	if r.status != http.StatusSeeOther || r.location() != catalogItemPath(c.item)+"?done="+ui.CatalogPrices {
		t.Fatalf("a price: got %d to %q, want the item's page saying so", r.status, r.location())
	}
	if want := (sentCall{`"3"`, key, `{"valid_from":"2027-01-01","unit_price":{"amount":"135.50","currency":"EUR"}}`}); sent != want {
		t.Errorf("a price: sent %+v, want %+v", sent, want)
	}
	holds(t, "priced", b.follow(r.location()).page(t).mainText(), "The new price is saved.")
	r = b.do(http.MethodPost, retire, form(nil))
	if r.status != http.StatusSeeOther || r.location() != catalogItemPath(c.item)+"?done="+ui.CatalogRetire || sent.ifMatch != `"3"` || sent.key != key || sent.body != "" {
		t.Fatalf("a retirement: got %d to %q having sent %+v, want the item's page and the version alone", r.status, r.location(), sent)
	}
	holds(t, "retired", b.follow(r.location()).page(t).mainText(), "The item is retired.")
	for code, says := range map[string]string{
		"procurement.catalog_price_overlap": "already has a price from that day",
		"procurement.catalog_item_price":    "takes no price of its own",
		"procurement.invalid_amount":        "more than zero",
		"request.version_mismatch":          "changed since you opened the page",
	} {
		c.st.routes["POST "+at+"/prices"] = answer(409, problemJSON(409, code))
		r := b.do(http.MethodPost, prices, form(nil))
		status(t, code, r, http.StatusConflict)
		holds(t, code, r.page(t).mainText(), "The price was not saved", says)
		if v := formValues(r.page(t).form(prices)); v.Get("valid_from") != "2027-01-01" || v.Get("item_price") != "135.50" {
			t.Errorf("%s: got %v, want what was typed kept", code, v)
		}
	}
	c.st.routes["POST "+at+":retire"] = answer(409, problemJSON(409, "procurement.invalid_status"))
	r = b.do(http.MethodPost, retire, form(nil))
	status(t, "a retirement refused", r, http.StatusConflict)
	holds(t, "a retirement refused", r.page(t).mainText(), "The item was not retired", "The item is retired. The page shows it as it is now.")
	c.st.routes["POST "+at+"/prices"], c.st.routes["POST "+at+":retire"] = rfqUnavailable, rfqUnavailable
	for name, path := range map[string]string{"a price": prices, "a retirement": retire} {
		status(t, name+" unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
		status(t, name+" without a version", b.do(http.MethodPost, path, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	}
	status(t, "no id", b.do(http.MethodPost, ui.CatalogPath+"/x/"+ui.CatalogRetire, form(nil)), http.StatusNotFound)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, retire, form(nil)), http.StatusServiceUnavailable)
}

// TestCatalogFormStubbed: the form of a new item for a person who may
// manage the catalog and no form for another; every field's shape said
// before any call, the supplier looked up by number; the item sent with
// the form's key; the API's refusal with what was typed kept.
func TestCatalogFormStubbed(t *testing.T) {
	t.Parallel()
	c := newCatalogStub(catalogPermissions...)
	var sent sentCall
	created := uuid.New()
	c.st.routes["POST /v1/catalog-items"] = receive(&sent, 201, catalogJSON(created, c.company, c.supplier, "active", ""))
	_, b, token := stubStack(t, c.st)
	p := b.get(ui.NewCatalogItemPath + "?legal_entity_id=" + c.company.String()).page(t)
	holds(t, "the form", p.mainText(), "New catalog item", "Item key", "Add to the catalog")
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {c.company.String()}, "supplier": {"BP1"}, "item_key": {"DESK-02"},
			"item_description": {"Desk"}, "item_unit": {"ea"}, "item_price": {"310.00"}, "currency": {"eur"}, "item_price_unit": {""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	for name, change := range map[string]url.Values{
		"no company": {"legal_entity_id": {""}}, "no supplier": {"supplier": {""}}, "no key": {"item_key": {""}}, "no description": {"item_description": {""}},
		"no unit": {"item_unit": {"each of them"}}, "no price": {"item_price": {"cheap"}}, "no currency": {"currency": {"euro"}}, "no per": {"item_price_unit": {"0"}},
		"per no number": {"item_price_unit": {"x"}},
	} {
		sent = sentCall{}
		r := b.do(http.MethodPost, ui.NewCatalogItemPath, form(change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if sent.key != "" {
			t.Errorf("%s: got %q sent, want nothing", name, sent.body)
		}
	}
	r := b.do(http.MethodPost, ui.NewCatalogItemPath, form(url.Values{"item_price_unit": {"100"}}))
	if r.status != http.StatusSeeOther || r.location() != catalogItemPath(created)+"?done=created" {
		t.Fatalf("a new item: got %d to %q, want its page saying so", r.status, r.location())
	}
	want := fmt.Sprintf(`{"legal_entity_id":%q,"supplier_id":%q,"item_key":"DESK-02","description":"Desk","unit":"EA","unit_price":{"amount":"310.00","currency":"EUR"},"price_unit":100}`,
		c.company, c.supplier)
	if sent.key != key || sent.body != want {
		t.Errorf("a new item: sent %+v, want %s under the form's key", sent, want)
	}
	c.st.routes["POST /v1/catalog-items"] = answer(409, problemJSON(409, "procurement.catalog_item_exists"))
	r = b.do(http.MethodPost, ui.NewCatalogItemPath, form(nil))
	status(t, "a key taken", r, http.StatusConflict)
	holds(t, "a key taken", r.page(t).mainText(), "The item was not added", "already has an active item of this supplier with this key")
	if v := formValues(r.page(t).form(ui.NewCatalogItemPath)); v.Get("item_key") != "DESK-02" || v.Get("currency") != "EUR" || v.Get("idempotency_key") == key {
		t.Errorf("a key taken: got %v, want what was typed kept under a new key", v)
	}
	c.st.routes["POST /v1/catalog-items"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, ui.NewCatalogItemPath, form(nil)), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, ui.NewCatalogItemPath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	status(t, "a supplier unknown", b.do(http.MethodPost, ui.NewCatalogItemPath, form(nil)), http.StatusUnprocessableEntity)

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCatalog, permManageCatalog, permReadCompanies))
	r = b.do(http.MethodPost, ui.NewCatalogItemPath, form(nil))
	status(t, "a supplier that may not be looked up", r, http.StatusUnprocessableEntity)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCatalog))
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		barred := b.do(method, ui.NewCatalogItemPath, form(nil))
		status(t, "barred "+method, barred, http.StatusForbidden)
		holds(t, "barred "+method, barred.page(t).mainText(), "You may not manage the catalog")
	}
	c.st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, ui.NewCatalogItemPath, form(nil)), http.StatusServiceUnavailable)
}

// TestCatalogMappingStubbed: the mapping is sent for the company with
// the form's key and answered with the API's report, every count the
// API's; refused, the company's catalog says why.
func TestCatalogMappingStubbed(t *testing.T) {
	t.Parallel()
	c := newCatalogStub(catalogPermissions...)
	var sent sentCall
	report := fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","mapped_items":2,"no_material_items":1,"not_mappable_items":3,
		"keys":[{"item_key":"CHAIR-01","outcome":"mapped","material_id":%q,"material_number":"CHAIR-01","material_description":"Chair","items":2},
		{"item_key":"DESK-02","outcome":"no_material","items":1},
		{"item_key":"LAMP-03","outcome":"not_mappable","material_number":"LAMP-03","reason":"ordered in BOX, none of the material's units","items":3},
		{"item_key":"X","outcome":"deferred","items":1}]}`, c.company, uuid.New())
	c.st.routes["POST /v1/catalog-material-mappings"] = receive(&sent, 200, report)
	_, b, token := stubStack(t, c.st)
	key := uuid.NewString()
	form := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {c.company.String()}}
	r := b.do(http.MethodPost, ui.CatalogMapPath, form)
	status(t, "the mapping", r, http.StatusOK)
	holds(t, "the mapping", r.page(t).mainText(), "Mapping onto materials", "Company 2000 Acme GmbH", "Items given a material 2",
		"Items whose key is no material's number 1", "Items that could not be mapped 3", "CHAIR-01 Mapped CHAIR-01 Chair – 2", "DESK-02 No such material None – 1",
		"LAMP-03 Not mappable LAMP-03 ordered in BOX, none of the material's units 3", "X deferred None – 1")
	if want := (sentCall{"", key, fmt.Sprintf(`{"legal_entity_id":%q}`, c.company)}); sent != want {
		t.Errorf("the mapping: sent %+v, want %+v", sent, want)
	}
	if !linksOf(r.page(t))[ui.CatalogPath+"?legal_entity_id="+c.company.String()] {
		t.Error("the mapping: the company's catalog is not linked back")
	}
	c.st.routes["POST /v1/catalog-material-mappings"] = answer(409, problemJSON(409, "procurement.legal_entity_not_active"))
	r = b.do(http.MethodPost, ui.CatalogMapPath, form)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The keys were not mapped", "The company is not active.", "CHAIR-01 Office chair")
	c.st.routes["POST /v1/catalog-material-mappings"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, ui.CatalogMapPath, form), http.StatusServiceUnavailable)
	status(t, "no company", b.do(http.MethodPost, ui.CatalogMapPath, url.Values{"csrf_token": {token}, "idempotency_key": {key}}), http.StatusNotFound)
	status(t, "no key", b.do(http.MethodPost, ui.CatalogMapPath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, ui.CatalogMapPath, form), http.StatusServiceUnavailable)
}
