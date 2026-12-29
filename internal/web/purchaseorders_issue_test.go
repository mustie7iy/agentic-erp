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

// TestIntercompanyGoodsIssueStubbed: the goods issue's page of a released
// intercompany order, linked from the order's page: the form for a
// person who may post stock transports, each item's storage location
// looked up under the supplying plant and what is missing or unknown
// said before any write; the issue sent at the order's version with the
// form's key; the API's refusal with what was typed kept; the material
// document once posted; no form on an order that is not intercompany,
// not released or issued already, or for a person who may not post.
func TestIntercompanyGoodsIssueStubbed(t *testing.T) {
	t.Parallel()
	id, company, supplier, plant, store, elsewhere := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := "/v1/purchase-orders/" + id.String()
	ic := fmt.Sprintf(`,"supplying_plant_id":%q,"supplying_plant_code":"P300","supplying_plant_name":"Boston"`, plant)
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", ic))
	perms := append([]string{permPostStockOrders, permReadStock}, poAllPermissions...)
	st.routes["GET /v1/me"] = answer(200, meJSON(perms...))
	unit := func(id, parent uuid.UUID, kind, code string) string {
		return strings.TrimSuffix(orderEntryUnitJSON(id, company, kind, code), "}") + fmt.Sprintf(`,"parent_id":%q}`, parent)
	}
	st.routes["GET /v1/org-units"] = answer(200, `{"items":[`+orderEntryUnitJSON(plant, company, "plant", "P300")+`,`+
		unit(store, plant, "storage_location", "S300")+`,`+unit(elsewhere, uuid.New(), "storage_location", "S999")+`]}`)
	var sent string
	st.routes["POST "+at+":postIntercompanyGoodsIssue"] = poSent(&sent, 200, poJSON(id, company, supplier, "released", ic))
	_, b, token := stubStack(t, st)
	path := ui.PurchaseOrderIssuePath(id.String())
	if !linksOf(b.get(purchaseOrderPath(id)).page(t))[path] {
		t.Error("a released intercompany order: its goods issue is not linked")
	}
	p := b.get(path).page(t)
	holds(t, "the page", p.mainText(), "Intercompany goods issue 4500000001 Released", "Supplying plant P300 Boston", "Goods issue Not posted",
		"1 Paper 10 EA", "2 Toner 5 KG", "Item 2 (Toner): storage location", "Post the goods issue")
	if v := formValues(p.form(path)); v.Get("if_match") != `"3"` || v.Get("idempotency_key") == "" {
		t.Errorf("the form: got %v, want the order's version and a key", v)
	}
	if !strings.Contains(p.raw, "S300") || strings.Contains(p.raw, "S999") {
		t.Error("the form: want the supplying plant's storage locations suggested, and no other plant's")
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "issue_location": {"s300", "S300"},
			"batch_number": {"", "B-7"}, "serial_numbers_1": {""}, "serial_numbers_2": {"S1", " s2 ", ""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no storage location":        {url.Values{"issue_location": {"S300"}}, "storage location"},
		"another plant's location":   {url.Values{"issue_location": {"S300", "S999"}}, "S999"},
		"a storage location unknown": {url.Values{"issue_location": {"NOPE", "S300"}}, "NOPE"},
	} {
		sent = ""
		r := b.do(http.MethodPost, path, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if sent != "" || !strings.Contains(r.body, tc.says) || !strings.Contains(r.body, `value="B-7"`) {
			t.Errorf("%s: got %q sent, want nothing sent and what was typed kept", name, sent)
		}
	}
	r := b.do(http.MethodPost, path, form(nil))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=issued" {
		t.Fatalf("an issue: got %d to %q, want the page saying so", r.status, r.location())
	}
	want := fmt.Sprintf(`"3" %s {"items":[{"po_item_no":1,"storage_location_id":%q},{"po_item_no":2,"storage_location_id":%q,"batch_number":"B-7","serial_numbers":["S1","S2"]}]}`,
		key, store, store)
	if !strings.HasSuffix(sent, want) {
		t.Errorf("an issue: sent %q, want %q", sent, want)
	}
	for code, says := range map[string]string{
		"inventory.insufficient_stock":    "does not hold enough stock",
		"procurement.intercompany_issued": "goods issue is posted already",
		"ledger.period_not_open":          "posting period is not open",
	} {
		st.routes["POST "+at+":postIntercompanyGoodsIssue"] = answer(409, problemJSON(409, code))
		r := b.do(http.MethodPost, path, form(nil))
		status(t, code, r, http.StatusConflict)
		holds(t, code, r.page(t).mainText(), "The goods issue was not posted", says)
		if !strings.Contains(r.body, `value="S300"`) || !strings.Contains(r.body, `value="B-7"`) {
			t.Errorf("%s: got what was typed dropped, want it kept", code)
		}
	}
	st.routes["POST "+at+":postIntercompanyGoodsIssue"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
	status(t, "no version", b.do(http.MethodPost, path, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, ui.PurchaseOrdersPath+"/x/"+ui.POIssueVerb, form(nil)), http.StatusNotFound)
	status(t, "no id read", b.get(ui.PurchaseOrdersPath+"/x/"+ui.POIssueVerb), http.StatusNotFound)

	issued := ic + fmt.Sprintf(`,"issue_document_id":%q,"issue_document_number":"4900000009","issue_date":"2026-03-12"`, uuid.New())
	st.routes["GET "+at] = answer(200, poJSON(id, company, supplier, "released", issued))
	done := b.get(path + "?done=issued")
	holds(t, "issued", done.page(t).mainText(), "The goods issue is posted: the stock is in transit to the receiving company.", "Goods issue 4900000009 2026-03-12")
	if strings.Contains(done.body, "po-issue-button") || !strings.Contains(done.body, ui.MovementsPath+"/") {
		t.Error("issued: want the material document linked and no form")
	}
	status(t, "issued already", b.do(http.MethodPost, path, form(nil)), http.StatusConflict)
	st.routes["GET /v1/me"] = answer(200, meJSON(poAllPermissions...))
	if reader := b.get(path); strings.Contains(reader.body, ui.MovementsPath+"/") {
		t.Error("a person who may not read stock: got the material document linked, want its number alone")
	}
	st.routes["GET "+at] = answer(200, poJSON(id, company, supplier, "released", ic))
	if reader := b.get(path); reader.status != http.StatusOK || strings.Contains(reader.body, "po-issue-button") {
		t.Errorf("a person who may not post: got %d with the form, want the page without it", reader.status)
	}
	status(t, "a person who may not post", b.do(http.MethodPost, path, form(nil)), http.StatusConflict)
	st.routes["GET /v1/me"] = answer(200, meJSON(perms...))
	st.routes["GET "+at] = answer(200, poJSON(id, company, supplier, "draft", ic))
	if draft := b.get(path); strings.Contains(draft.body, "po-issue-button") || linksOf(b.get(purchaseOrderPath(id)).page(t))[path] {
		t.Error("a draft order: got its goods issue offered, want none")
	}
	st.routes["GET "+at] = answer(200, poJSON(id, company, supplier, "released", ""))
	plain := b.get(path)
	holds(t, "no intercompany order", plain.page(t).mainText(), "This order has no intercompany goods issue")
	if linksOf(b.get(purchaseOrderPath(id)).page(t))[path] {
		t.Error("an order of no supplying plant: got a goods issue linked, want none")
	}
	st.routes["GET "+at] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such order", b.get(path), http.StatusNotFound)
	status(t, "no such order, sent", b.do(http.MethodPost, path, form(nil)), http.StatusNotFound)
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.get(path), http.StatusServiceUnavailable)
	status(t, "who am I, sent", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}
