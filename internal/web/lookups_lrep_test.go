package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// lrepNotListed is what a picker says of a value its list does not hold.
const lrepNotListed = "Choose an entry from the list."

// TestStockOrderSerialsUnderTheLookupAlone: a person who posts stock
// transports and holds the lookup's permission for codes, and no read
// of the stock, names an item's serial numbers a field a number, each
// searched in the serial numbers of the order's company. A number the
// list does not hold is said on its line and nothing is posted; the
// button for more draws the form again as sent, with five more lines
// for the item that names a number, and neither posts nor asks the
// lists; the numbers of the list are posted as the API takes them, in
// capitals, an empty field left out, at the goods issue and at the
// goods receipt. A company that is no id asks every company's list.
func TestStockOrderSerialsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	st, open, transit, _ := stockOrderStub(t, permReadStockOrders, permPostStockOrders, permLookupCodes)
	asked := kindsAsked(t, st) // the stub lists SN-1 and SN-2
	var sent sentCall
	at := "/v1/stock-transport-orders/"
	st.routes["POST "+at+open.String()+":postGoodsIssue"] = receive(&sent, 200, stockOrderJSON(t, open, "in_transit", nil))
	st.routes["POST "+at+transit.String()+":postGoodsReceipt"] = receive(&sent, 200, stockOrderJSON(t, transit, "received", nil))
	_, b, _ := stubStack(t, st)
	issue := stockOrderPath(open) + "/" + ui.StockOrderIssue
	page := b.get(stockOrderPath(open))
	status(t, "the order", page, http.StatusOK)
	company := field(formTo(page.page(t), issue), "legal_entity_id")
	if _, err := uuid.Parse(company); err != nil {
		t.Fatalf("the form's company: got %q, want the order's id", company)
	}
	wantPicks(t, "the order", page.body, map[string][]string{"stockorder-goods-issue-serials-2-1": {`data-erp-pick="search"`,
		`hx-get="/lookups/serial-number?legal_entity_id=` + company + `"`, `name="serial_numbers_2"`}})
	asked()
	post := func(path, action string, change url.Values) response {
		typed := url.Values{"item_no": {"1", "2"}, "batch_number": {"", ""}}
		for k, v := range change {
			typed[k] = v
		}
		return lcSend(t, b, path, action, typed)
	}

	r := post(stockOrderPath(open), issue, url.Values{"serial_numbers_2": {"sn-1", "SN-9"}})
	status(t, "a number the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a number the list does not hold", r.page(t).mainText(), lrepNotListed)
	holds(t, "a number the list does not hold", r.body, `value="SN-1"`, `value="SN-9"`, `id="stockorder-goods-issue-serials-2-2-error"`)
	if got, want := asked(), []string{"serial_number|" + company, "serial_number|" + company}; sent.body != "" || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("a number the list does not hold: got %q sent and the lists %v asked, want nothing sent and %v", sent.body, got, want)
	}

	r = post(stockOrderPath(open), issue, url.Values{"op": {"add"}, "serial_numbers_2": {"SN-1", "SN-9"}})
	status(t, "more asked for", r, http.StatusOK)
	if first, second := strings.Count(r.body, `name="serial_numbers_1"`), strings.Count(r.body, `name="serial_numbers_2"`); first != 1 || second != 7 {
		t.Errorf("more asked for: got %d and %d lines, want 1 of the item that names none and 7 of the one that names two", first, second)
	}
	if got := asked(); sent.body != "" || len(got) != 0 || strings.Contains(r.page(t).mainText(), lrepNotListed) {
		t.Errorf("more asked for: got %q sent and the lists %v asked, want the form as sent and nothing judged", sent.body, got)
	}

	r = post(stockOrderPath(open), issue, url.Values{"serial_numbers_1": {""}, "serial_numbers_2": {"sn-1", "", " SN-2 "}})
	status(t, "an issue", r, http.StatusSeeOther)
	if want := `{"items":[{"item_no":2,"serial_numbers":["SN-1","SN-2"]}]}`; sent.body != want {
		t.Errorf("an issue: got %s sent, want %s", sent.body, want)
	}
	sent = sentCall{}
	receipt := stockOrderPath(transit) + "/" + ui.StockOrderReceipt
	status(t, "a receipt", post(stockOrderPath(transit), receipt, url.Values{"serial_numbers_1": {"SN-2"}}), http.StatusSeeOther)
	if want := `{"items":[{"item_no":1,"serial_numbers":["SN-2"]}]}`; sent.body != want {
		t.Errorf("a receipt: got %s sent, want %s", sent.body, want)
	}
	asked()
	status(t, "a company no id", post(stockOrderPath(transit), receipt, url.Values{"legal_entity_id": {"x"}, "serial_numbers_1": {"SN-2"}}), http.StatusSeeOther)
	if got := asked(); fmt.Sprint(got) != "[serial_number|]" {
		t.Errorf("a company no id: got the lists %v asked, want the serial numbers of every company", got)
	}
}

// TestIntercompanyIssueSerialsUnderTheLookupAlone: the goods issue of an
// intercompany order names its serial numbers the same way, searched
// in every company the person may act in: one the list does not hold
// is refused before anything is sent, the button for more draws the
// form as sent and says nothing of a storage location not chosen yet,
// and the numbers of the list are sent.
func TestIntercompanyIssueSerialsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	id, company, supplier, plant, store := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := "/v1/purchase-orders/" + id.String()
	ic := `,"supplying_plant_id":"` + plant.String() + `","supplying_plant_code":"P300","supplying_plant_name":"Boston"`
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", ic))
	st.routes["GET /v1/me"] = answer(200, meJSON(append([]string{permPostStockOrders, permLookupCodes}, poAllPermissions...)...))
	st.routes["GET /v1/org-units"] = answer(200, `{"items":[`+orderEntryUnitJSON(plant, company, "plant", "P300")+`,`+
		strings.TrimSuffix(orderEntryUnitJSON(store, company, "storage_location", "S300"), "}")+`,"parent_id":"`+plant.String()+`"}]}`)
	asked := kindsAsked(t, st) // the stub lists SN-1 and SN-2
	var sent string
	st.routes["POST "+at+":postIntercompanyGoodsIssue"] = poSent(&sent, 200, poJSON(id, company, supplier, "released", ic))
	_, b, _ := stubStack(t, st)
	path := ui.PurchaseOrderIssuePath(id.String())
	page := b.get(path)
	status(t, "the page", page, http.StatusOK)
	wantPicks(t, "the page", page.body, map[string][]string{"po-issue-serials-2-1": {`data-erp-pick="search"`, `hx-get="/lookups/serial-number"`,
		`name="serial_numbers_2"`}})
	post := func(change url.Values) response {
		typed := url.Values{"issue_location": {"S300", "S300"}, "batch_number": {"", ""}}
		for k, v := range change {
			typed[k] = v
		}
		return lcSend(t, b, path, path, typed)
	}
	asked()
	r := post(url.Values{"serial_numbers_2": {"SN-9"}})
	status(t, "a number the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a number the list does not hold", r.page(t).mainText(), lrepNotListed)
	if got := asked(); sent != "" || fmt.Sprint(got) != "[serial_number|]" {
		t.Errorf("a number the list does not hold: got %q sent and the lists %v asked, want nothing sent and the serial numbers asked once", sent, got)
	}
	r = post(url.Values{"op": {"add"}, "issue_location": {"", ""}, "serial_numbers_2": {"sn-1"}})
	status(t, "more asked for", r, http.StatusOK)
	if n := strings.Count(r.body, `name="serial_numbers_2"`); n != 6 || sent != "" || strings.Contains(r.page(t).mainText(), "Enter the storage location") {
		t.Errorf("more asked for: got %d lines and %q sent, want 6 lines, nothing sent and nothing said of the fields", n, sent)
	}
	holds(t, "more asked for", r.body, `value="SN-1"`)
	status(t, "an issue", post(url.Values{"serial_numbers_2": {"sn-1", "SN-2"}}), http.StatusSeeOther)
	if want := `"serial_numbers":["SN-1","SN-2"]`; !strings.Contains(sent, want) {
		t.Errorf("an issue: got %s sent, want %s in it", sent, want)
	}
}

// TestReturnsReceiptSerialsUnderTheLookupAlone: a returns receipt names
// the serial numbers of the units that came back a field a number,
// searched in the serial numbers of the returns order's company. One
// the list does not hold is said on its line and nothing is confirmed;
// the button for more draws the form as sent under its key, judging
// nothing; the numbers of the list are sent.
func TestReturnsReceiptSerialsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	rs, b, token := newReturnsStub(t, append([]string{permLookupCodes}, returnsPerms...)...)
	asked := kindsAsked(t, rs.st) // the stub lists SN-1 and SN-2
	action := rs.confirmedPath + "/" + ui.ReturnsReceipts
	page := b.get(rs.confirmedPath)
	company := field(formTo(page.page(t), action), "legal_entity_id")
	if company != rs.company.String() {
		t.Fatalf("the form's company: got %q, want the order's, %s", company, rs.company)
	}
	wantPicks(t, "the receipt's form", page.body, map[string][]string{"returns-receive-serials-1-1": {`data-erp-pick="search"`,
		`hx-get="/lookups/serial-number?legal_entity_id=` + company + `"`, `name="serial_numbers_1"`}})
	var got sentCall
	rs.st.routes["POST /v1/returns-orders/"+rs.confirmed.String()+"/receipts"] = receive(&got, 201, `{"id":"`+rs.receipt.String()+
		`","receipt_no":3,"returns_order_id":"`+rs.confirmed.String()+`","returns_order_number":"RO2","receipt_date":"2026-11-21","items":[],
		"created_at":"2026-11-21T00:00:00Z","created_by":"`+rs.receipt.String()+`"}`)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {key}, ui.FieldCompany: {company}, ui.FieldDate: {"2026-11-21"}, ui.FieldRetItem: {"1"},
			ui.FieldRetUnit: {"KG"}, ui.FieldRetQuantity: {"2"}, ui.FieldRetLocation: {rs.location.String()}, ui.FieldRetBatch: {""},
			ui.FieldRetDelivery: {rs.delivery.String()}}
		for k, val := range change {
			v[k] = val
		}
		return v
	}
	asked()
	r := b.do(http.MethodPost, action, form(url.Values{ui.SerialField(1): {"SN-1", "sn-9"}}))
	status(t, "a number the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a number the list does not hold", r.page(t).mainText(), lrepNotListed)
	holds(t, "a number the list does not hold", r.body, `value="SN-9"`, `id="returns-receive-serials-1-2-error"`, `value="`+key+`"`)
	if list := asked(); got.body != "" || fmt.Sprint(list) != fmt.Sprint([]string{"serial_number|" + company, "serial_number|" + company}) {
		t.Errorf("a number the list does not hold: got %s sent and the lists %v asked, want nothing sent and the company's serial numbers", got.body, list)
	}
	r = b.do(http.MethodPost, action, form(url.Values{"op": {"add"}, ui.FieldDate: {""}, ui.FieldRetQuantity: {""}, ui.SerialField(1): {"SN-1"}}))
	status(t, "more asked for", r, http.StatusOK)
	text := r.page(t).mainText()
	if n := strings.Count(r.body, `name="serial_numbers_1"`); n != 6 || got.body != "" || strings.Contains(text, "Enter a quantity") || strings.Contains(text, lrepNotListed) {
		t.Errorf("more asked for: got %d lines and %s sent, want 6 lines, nothing sent and nothing judged", n, got.body)
	}
	holds(t, "more asked for", r.body, `value="SN-1"`, `value="`+key+`"`)
	status(t, "a receipt", b.do(http.MethodPost, action, form(url.Values{ui.SerialField(1): {"sn-1", "", "SN-2"}})), http.StatusSeeOther)
	if want := `"serial_numbers":["SN-1","SN-2"]`; !strings.Contains(got.body, want) || got.key != key {
		t.Errorf("a receipt: got %s sent under %q, want %s in it under the form's key", got.body, got.key, want)
	}
}

// TestAllocBasisAccountsUnderTheLookupAlone: a person who holds the
// lookup's permissions and no read of the accounts names a cycle's
// basis accounts a line an account, each searched in the company's
// accounts and found there with the id the cycle takes. The button for
// another draws the form as sent with an empty line and sends nothing;
// an account the list does not hold is said on its line; what the API
// refuses of the basis accounts is said over their lines. The accounts'
// own list is never read.
func TestAllocBasisAccountsUnderTheLookupAlone(t *testing.T) {
	t.Parallel()
	as, b, _ := newAllocStub(t)
	as.perms.Store(append(lacking(allocPerms, permReadCenters, permReadAccounts), lookupPermissions...))
	var own atomic.Int32
	lcRefused(as.st.routes, &own, "GET /v1/cost-centers", "GET /v1/accounts")
	office := uuid.New()
	as.st.routes["GET /v1/lookups/"] = lcLists(t, map[string]uuid.UUID{"cost_center 1000": as.admin, "cost_center 2000": as.sales,
		"account 699000": as.account, "account 520000": office}).serve()
	company := "legal_entity_id=" + as.company.String()
	cycles := "/allocation-cycles/new?" + company
	page := b.get(cycles)
	status(t, "the form", page, http.StatusOK)
	lcControls(t, "the form", page.body, map[string][]string{"alloc-cycle-basis-accounts-1": {`data-erp-pick="search"`, `name="basis_accounts"`,
		`hx-get="/lookups/account?` + company + `"`}})
	cycle := func(change url.Values) response {
		typed := url.Values{"code": {"shared"}, "name": {"Shared services"}, "kind": {"distribution"}, "share_basis": {"actual_values"}, "sender": {"1000"},
			"receiver": {"2000"}}
		for k, v := range change {
			typed[k] = v
		}
		return lcSend(t, b, cycles, "/allocation-cycles/new", typed)
	}
	r := cycle(url.Values{"op": {ui.OpAddBasis}, "basis_accounts": {"699000", ""}})
	status(t, "another asked for", r, http.StatusOK)
	if lines, receivers := strings.Count(r.body, `name="basis_accounts"`), strings.Count(r.body, `name="receiver"`); lines != 2 || receivers != 1 {
		t.Errorf("another asked for: got %d basis accounts and %d receivers, want the one sent with an empty line and the receiver's line alone", lines, receivers)
	}
	holds(t, "another asked for", r.body, `value="699000"`)
	r = cycle(url.Values{"basis_accounts": {"699000", "111111"}})
	status(t, "an account the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "an account the list does not hold", r.page(t).mainText(), lrepNotListed)
	holds(t, "an account the list does not hold", r.body, `id="alloc-cycle-basis-accounts-2-error"`, `value="111111"`)
	if n := as.writes("createAllocationCycle"); n != 0 {
		t.Fatalf("got %d cycles sent, want none yet", n)
	}
	status(t, "a cycle", cycle(url.Values{"basis_accounts": {"699000", "", " 520000 "}}), http.StatusSeeOther)
	sent, _ := as.last("createAllocationCycle")
	if want := fmt.Sprintf(`"basis_account_ids":[%q,%q]`, as.account, office); !strings.Contains(sent.body, want) {
		t.Errorf("a cycle: got %s sent, want %s in it", sent.body, want)
	}
	as.answerWith("createAllocationCycle", allocRefused(422, "controlling.allocation_cycle_invalid", "basis_account_ids"))
	r = cycle(url.Values{"basis_accounts": {"699000"}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.body, `id="alloc-basis-accounts-error"`, `value="699000"`)
	if n := own.Load(); n != 0 {
		t.Errorf("got the cost centers or the accounts read %d times, want none: the lookup finds what was picked", n)
	}
}
