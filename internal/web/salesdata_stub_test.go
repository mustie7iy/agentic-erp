package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestSalesDataStubbed: the customer's page leads to a company's sales
// data and to setting it up in another; the change sends what changed
// at the version read (a group emptied as null), the setting up the
// company, group and rule; nothing changed, a group too long, a rule the
// form does not offer and no company are said before the API; refusals
// are said with what was typed kept; a person who may not set sales data
// is not led there and is told so.
func TestSalesDataStubbed(t *testing.T) {
	id, first, second := uuid.New(), uuid.New(), uuid.New()
	data := gen.CustomerSalesData{ID: uuid.New(), Version: 4, CreatedAt: stubDay, CreatedBy: id, UpdatedAt: stubDay, LegalEntityID: first, CompanyCode: "2000",
		CompanyName: "Acme GmbH", CustomerID: id, CustomerNumber: "C0001", CustomerName: "Northwind", PriceGroup: gen.NewOptString("RETAIL"),
		PartialDelivery: "complete_item"}
	sales := gen.CustomerSalesDataPage{Items: []gen.CustomerSalesData{data}}
	perms := append([]string{permWriteSalesData}, customerPerms...)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                               func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(perms...))(w, r) },
		"GET /v1/legal-entities":                   answer(200, stubCompanyJSON(first)),
		"GET /v1/business-partners/" + id.String(): answer(200, customerJSON(id, first, second)),
		"GET /v1/credit-limits":                    answerOf(t, &gen.CustomerCreditLimitPage{}),
		"GET /v1/customer-sales-data":              answerOf(t, &sales),
		"GET /v1/credit-exposure":                  answerOf(t, ptr(stubExposure(id, first, false))),
	}}
	_, b, token := stubStack(t, st)
	change, setUp := ui.CustomerSalesDataPath(id.String(), first.String()), ui.CustomerSalesDataPath(id.String(), "")
	page := b.get(customerPath(id))
	holds(t, "the customer", page.page(t).mainText(), "Complete items", "Set up sales data in a company")
	for _, link := range []string{change, setUp} {
		if !strings.Contains(page.body, `href="`+link+`"`) {
			t.Errorf("the customer: got no link to %s", link)
		}
	}
	f := b.get(change)
	status(t, "the change", f, http.StatusOK)
	v := formValues(f.page(t).form(setUp))
	if v.Get(ui.FieldPriceGroup) != "RETAIL" || v.Get(ui.FieldIfMatch) != `"4"` || v.Get(ui.FieldSalesDataID) != data.ID.String() {
		t.Fatalf("the change's form: got %v, want the group, the version and the sales data", v)
	}
	v.Set("csrf_token", token)
	var got sentCall
	route := "PATCH /v1/customer-sales-data/" + data.ID.String()
	st.routes[route] = receive(&got, 200, mustJSON(t, &data))
	v.Set(ui.FieldPriceGroup, "")
	r := b.do(http.MethodPost, setUp, v)
	if r.status != http.StatusSeeOther || r.location() != customerPath(id)+"?done=sales_data" || got.body != `{"price_group":null}` || got.ifMatch != `"4"` {
		t.Fatalf("the change: got %d to %q with %s at %q, want the group emptied at the version read", r.status, r.location(), got.body, got.ifMatch)
	}
	holds(t, "saved", b.follow(r.location()).page(t).mainText(), "The sales data was saved.")
	v.Set(ui.FieldPriceGroup, "wholesale")
	v.Set(ui.FieldPartialDelivery, "allowed")
	b.do(http.MethodPost, setUp, v)
	if got.body != `{"price_group":"WHOLESALE","partial_delivery":"allowed"}` {
		t.Errorf("the change: got %s, want the group in capitals and the rule", got.body)
	}
	st.routes[route] = answer(422, problemJSON(422, "sales.unknown_price_group"))
	r = b.do(http.MethodPost, setUp, v)
	status(t, "an unknown group", r, http.StatusUnprocessableEntity)
	holds(t, "an unknown group", r.page(t).mainText(), "The sales data was not saved", "not one of the configuration's")
	if !strings.Contains(r.body, `value="WHOLESALE"`) {
		t.Error("an unknown group: got the group typed dropped")
	}
	stillChange := func(t *testing.T, name string, r response) {
		t.Helper()
		again := formValues(r.page(t).form(setUp))
		if got := again.Get(ui.FieldSalesDataID); got != data.ID.String() {
			t.Errorf("%s: got sales data %q in the form shown again, want the change of %s", name, got, data.ID)
		}
		if got := again.Get(ui.FieldIfMatch); got != `"4"` {
			t.Errorf("%s: got If-Match %q in the form shown again, want the version read", name, got)
		}
		if got := again.Get(ui.FieldCompany); got != first.String() {
			t.Errorf("%s: got company %q in the form shown again, want the changed one %s", name, got, first)
		}
	}
	stillChange(t, "an unknown group", r)
	st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, setUp, v), http.StatusServiceUnavailable)
	for name, tc := range map[string]struct {
		change url.Values
		want   string
	}{
		"nothing changed": {url.Values{ui.FieldPriceGroup: {"RETAIL"}, ui.FieldPartialDelivery: {"complete_item"}}, "Nothing was changed"},
		"a long group":    {url.Values{ui.FieldPriceGroup: {"ABCDEFGHIJK"}}, "Enter at most 10 characters."},
		"an odd rule":     {url.Values{ui.FieldPartialDelivery: {"never"}}, "Choose a rule from the list."},
	} {
		t.Run(name, func(t *testing.T) {
			sent := url.Values{}
			for k, val := range v {
				sent[k] = val
			}
			for k, val := range tc.change {
				sent[k] = val
			}
			r := b.do(http.MethodPost, setUp, sent)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.want)
			stillChange(t, name, r)
		})
	}

	n := b.get(setUp)
	holds(t, "setting up", n.page(t).mainText(), second.String())
	nv := formValues(n.page(t).form(setUp))
	nv.Set("csrf_token", token)
	nv.Set(ui.FieldCompany, second.String())
	nv.Set(ui.FieldPriceGroup, "02")
	st.routes["POST /v1/customer-sales-data"] = receive(&got, 201, mustJSON(t, &data))
	r = b.do(http.MethodPost, setUp, nv)
	want := `{"legal_entity_id":"` + second.String() + `","customer_id":"` + id.String() + `","price_group":"02","partial_delivery":"allowed"}`
	if r.status != http.StatusSeeOther || got.body != want {
		t.Errorf("setting up: got %d with %s, want %s", r.status, got.body, want)
	}
	nv.Set(ui.FieldCompany, "")
	status(t, "no company", b.do(http.MethodPost, setUp, nv), http.StatusUnprocessableEntity)
	sales.Items = append(sales.Items, data)
	sales.Items[1].LegalEntityID = second
	st.routes["GET /v1/customer-sales-data"] = answerOf(t, &sales)
	holds(t, "every company set up", b.get(setUp).page(t).mainText(), "No company left to set up")

	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"no customer":         {http.MethodGet, ui.CustomersPath + "/x/" + ui.CustomerSalesDataSub, http.StatusNotFound},
		"no customer to save": {http.MethodPost, ui.CustomersPath + "/x/" + ui.CustomerSalesDataSub, http.StatusNotFound},
		"no key":              {http.MethodPost, setUp, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), tc.status)
		})
	}
	st.routes["GET /v1/customer-sales-data"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "the sales data refused", b.get(setUp), http.StatusForbidden)
	st.routes["GET /v1/customer-sales-data"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the sales data unread", b.get(setUp), http.StatusServiceUnavailable)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such customer", b.get(setUp), http.StatusNotFound)
	perms = customerPerms
	if strings.Contains(b.get(customerPath(id)).body, setUp) {
		t.Error("a person who may not set sales data: got the form linked")
	}
	status(t, "barred", b.get(setUp), http.StatusForbidden)
}
