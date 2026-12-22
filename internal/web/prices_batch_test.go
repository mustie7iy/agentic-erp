package web

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// priceBatchJSON is a recorded batch of the company.
func priceBatchJSON(id, company uuid.UUID, origin string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-12-21T09:00:00Z","created_by":%q,"updated_at":"2026-12-21T09:00:00Z",
		"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","origin":%q,"reason":"Price increase","records":2}`, id, uuid.New(), company, origin)
}

// pricePreviewJSON is a preview of three records: a customer's price
// changed from an earlier one, a price group's fixed discount, and an
// upload's line of a percentage.
func pricePreviewJSON(company uuid.UUID, customer uuid.UUID) string {
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","count":3,"records":[
		{"item_key":"M-1","customer_id":%q,"customer_number":"BP1","customer_name":"Northwind","kind":"price","unit":"EA",
		 "unit_price":{"amount":"12.94","currency":"EUR"},"price_unit":1,"valid_from":"2027-01-01","valid_to":"2027-12-31","scale":[],
		 "based_on":{"price_id":%q,"unit_price":{"amount":"12.50","currency":"EUR"},"valid_from":"2026-11-01"}},
		{"item_key":"M-2","price_group":"02","kind":"discount_amount","condition_type":"ZFIX","amount":{"amount":"5.00","currency":"EUR"},
		 "valid_from":"2027-01-01","scale":[],"based_on":{"price_id":%q,"amount":{"amount":"4.00","currency":"EUR"},"valid_from":"2026-01-01"}},
		{"line":3,"item_key":"M-3","kind":"discount_percent","percent":"2","valid_from":"2027-01-01","scale":[]}]}`,
		company, customer, uuid.New(), uuid.New())
}

// newPriceBatchStub is the order entry's stub with the batches' answers,
// each write kept by newOrderEntryStub's records.
func newPriceBatchStub(t *testing.T, permissions ...string) (orderEntryStub, uuid.UUID) {
	t.Helper()
	o := newOrderEntryStub(t, permissions...)
	batch := uuid.New()
	preview := answer(200, pricePreviewJSON(o.company, o.customer))
	o.routes["POST /v1/sales-price-changes/preview"] = o.records(preview, 0)
	o.routes["POST /v1/sales-price-uploads/preview"] = o.records(preview, 0)
	o.routes["POST /v1/sales-price-changes"] = o.records(answer(200, priceBatchJSON(batch, o.company, "change")), 0)
	o.routes["POST /v1/sales-price-uploads"] = o.records(answer(200, priceBatchJSON(batch, o.company, "upload")), 0)
	return o, batch
}

// priceUploadOf posts the upload's form to path: its fields and, when
// not nil, the file.
func priceUploadOf(b *browser, path, token string, fields map[string]string, file []byte) response {
	b.s.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("csrf_token", token) // into memory
	for k, v := range fields {
		_ = w.WriteField(k, v) // into memory
	}
	if file != nil {
		part, _ := w.CreateFormFile(ui.FieldFile, "prices.csv") // into memory
		_, _ = part.Write(file)
	}
	_ = w.Close()
	return b.raw(http.MethodPost, path, &body, w.FormDataContentType())
}

// TestPriceChangeStubbed: the change's form opens for the first company
// from its day; asked, the change the API previews holds the typed
// values in the API's shapes and the page shows its records with the
// ones they change, and the record's form sends exactly them with its
// key, the person going on to the batch's records; wrong shapes are said
// beside their fields and nothing is previewed; the API's refusal is
// said beside the fields it names (the preview's form is the record's,
// by its id: the change's own form asks again).
func TestPriceChangeStubbed(t *testing.T) {
	t.Parallel()
	o, batch := newPriceBatchStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	p := b.get(ui.SalesPriceChangePath).page(t)
	if v := formValues(p.form(ui.SalesPriceChangePath)); v.Get(ui.FieldOrderEntryFrom) != "2026-03-10" || v.Get(ui.FieldCompany) != o.company.String() {
		t.Errorf("the change's form: got %v, want company 2000 from its day", v)
	}
	ask := url.Values{ui.FieldPriceAsked: {"1"}, ui.FieldCompany: {o.company.String()}, ui.FieldOrderEntryFrom: {"2027-01-01"},
		ui.FieldOrderEntryTo: {"2027-12-31"}, ui.FieldPriceItemKeys: {"M-1\r\nM-2, , M-3"}, ui.FieldOrderEntryCustomer: {"BP1"}, ui.FieldPriceGroup: {"02"},
		ui.FieldPriceCondition: {"ZFIX"}, ui.FieldPricePercent: {"3.5"}, ui.FieldCurrency: {"eur"}, ui.FieldPriceReason: {"Price increase"}}
	r := b.get(ui.SalesPriceChangePath + "?" + ask.Encode())
	holds(t, "the preview", r.page(t).mainText(), "What would be recorded", "M-1 Northwind BP1", "12.94 EUR", "12.50 EUR from 2026-11-01",
		"Fixed discount ZFIX 5.00 EUR", "Price group 02", "Record the change")
	sent := o.sentJSON(t, "POST /v1/sales-price-changes/preview")
	for path, want := range map[string]any{"legal_entity_id": o.company.String(), "valid_from": "2027-01-01", "valid_to": "2027-12-31",
		"customer_id": o.customer.String(), "price_group": "02", "condition_type": "ZFIX", "percent": "3.5", "currency": "EUR", "reason": "Price increase"} {
		if got := jsonAt(sent, path); got != want {
			t.Errorf("the change previewed, %s: got %v, want %v", path, got, want)
		}
	}
	if got := fmt.Sprint(sent["item_keys"]); got != "[M-1 M-2 M-3]" {
		t.Errorf("the change previewed, item keys: got %s, want [M-1 M-2 M-3]", got)
	}
	record := formValues(formByID(t, r.page(t), "price-batch-record"))
	if got := record.Get(ui.FieldOrderEntryCustomer); got != o.customer.String() {
		t.Errorf("the record's customer: got %q, want the id the preview resolved %s", got, o.customer)
	}
	record.Set("csrf_token", token)
	r = b.do(http.MethodPost, ui.SalesPriceChangePath, record)
	if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "batch_id="+batch.String()) || !strings.Contains(r.location(), "done=changed") {
		t.Fatalf("the change: got %d to %q, want the batch's records", r.status, r.location())
	}
	if got, want := o.sent["POST /v1/sales-price-changes"], o.sent["POST /v1/sales-price-changes/preview"]; got != want {
		t.Errorf("the change recorded: got %s, want what was previewed %s", got, want)
	}
	holds(t, "the batch's records", b.follow(r.location()).page(t).mainText(), "Prices changed")

	wrong := url.Values{ui.FieldPriceAsked: {"1"}, ui.FieldCompany: {"x"}, ui.FieldOrderEntryFrom: {"soon"}, ui.FieldOrderEntryTo: {"later"},
		ui.FieldPriceItemKeys: {strings.Repeat("k", 41)}, ui.FieldPricePercent: {"lots"}, ui.FieldCurrency: {"EURO"}, ui.FieldPriceReason: {strings.Repeat("r", 201)}}
	r = b.get(ui.SalesPriceChangePath + "?" + wrong.Encode())
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("a change of wrong shapes: got %d, want 422", r.status)
	}
	holds(t, "a change of wrong shapes", r.page(t).mainText(), "Enter a percentage such as 3.5", "Keep the reason to 200", "An item key has at most 40",
		"three capital letters")
	for name, tc := range map[string]struct {
		set  url.Values
		want string
	}{
		"both rates":    {url.Values{ui.FieldPriceAmount: {"1.00"}}, "Enter a percentage or an amount, not both."},
		"no rate":       {url.Values{ui.FieldPricePercent: {""}}, "Enter a percentage or an amount, not both."},
		"no reason":     {url.Values{ui.FieldPriceReason: {""}}, "Say why the prices change."},
		"amount":        {url.Values{ui.FieldPricePercent: {""}, ui.FieldPriceAmount: {"x"}, ui.FieldCurrency: {""}}, "Give the amount's currency."},
		"too many keys": {url.Values{ui.FieldPriceItemKeys: {strings.Repeat("K,", 1001)}}, "Name at most 1,000 item keys."},
	} {
		q := url.Values{}
		for k, v := range ask {
			q[k] = v
		}
		for k, v := range tc.set {
			q[k] = v
		}
		holds(t, name, b.get(ui.SalesPriceChangePath+"?"+q.Encode()).page(t).mainText(), tc.want)
	}
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(uuid.New(), "BP2", "North")+`,`+partnerJSON(uuid.New(), "BP3", "Northe")+`]}`)
	holds(t, "a customer several names begin so", b.get(ui.SalesPriceChangePath+"?"+ask.Encode()).page(t).mainText(), "Several customers' names begin so")
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(o.customer, "BP1", "Northwind")+`]}`)
	var many []string
	for i := range 101 {
		many = append(many, fmt.Sprintf(`{"item_key":"K-%d","kind":"discount_percent","percent":"2","valid_from":"2027-01-01","scale":[]}`, i))
	}
	o.routes["POST /v1/sales-price-changes/preview"] = answer(200, `{"legal_entity_id":"`+o.company.String()+
		`","company_code":"2000","company_name":"Acme GmbH","count":300,"records":[`+strings.Join(many, ",")+`]}`)
	r = b.get(ui.SalesPriceChangePath + "?" + ask.Encode())
	holds(t, "a preview of more than shown", r.page(t).mainText(), "The first 100 of 300 records are shown", "K-99")
	if strings.Contains(r.body, "K-100") {
		t.Error("a preview of more than shown: got the 101st record shown")
	}
	o.routes["POST /v1/sales-price-changes/preview"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.price_change_empty",
		"errors":[{"field":"valid_from","code":"sales.price_change_empty","message":"x"}]}`)
	r = b.get(ui.SalesPriceChangePath + "?" + ask.Encode())
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("an empty change: got %d, want 422", r.status)
	}
	holds(t, "an empty change", r.page(t).mainText(), "No record of the company is valid on that day")
	o.routes["POST /v1/sales-price-changes/preview"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(ui.SalesPriceChangePath + "?" + ask.Encode()); r.status != http.StatusServiceUnavailable {
		t.Errorf("the preview with the API down: got %d, want 503", r.status)
	}
}

// TestPriceChangeRecordRefused: a record the API refuses says why with
// the preview read again; one the form did not send whole is said and
// not sent; the API down is said; a record without its key is refused.
func TestPriceChangeRecordRefused(t *testing.T) {
	t.Parallel()
	o, _ := newPriceBatchStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	sent := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldCompany: {o.company.String()},
		ui.FieldOrderEntryFrom: {"2027-01-01"}, ui.FieldPricePercent: {"3.5"}, ui.FieldPriceReason: {"Price increase"}}
	o.routes["POST /v1/sales-price-changes"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.price_change_invalid",
		"errors":[{"field":"prices[x].unit_price","code":"sales.amount_not_positive","message":"x"}]}`)
	r := b.do(http.MethodPost, ui.SalesPriceChangePath, sent)
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("a refused change: got %d, want 422", r.status)
	}
	holds(t, "a refused change", r.page(t).mainText(), "The change could not be recorded", "Some changed records would be wrong", "What would be recorded")
	o.routes["POST /v1/sales-price-changes"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.do(http.MethodPost, ui.SalesPriceChangePath, sent); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
	delete(o.sent, "POST /v1/sales-price-changes")
	broken := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldCompany: {o.company.String()}}
	if r := b.do(http.MethodPost, ui.SalesPriceChangePath, broken); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a change not sent whole: got %d, want 422", r.status)
	}
	if _, ok := o.sent["POST /v1/sales-price-changes"]; ok {
		t.Errorf("a change not sent whole: sent to the API")
	}
	if r := b.do(http.MethodPost, ui.SalesPriceChangePath, url.Values{"csrf_token": {token}}); r.status != http.StatusBadRequest {
		t.Errorf("a change without its key: got %d, want 400", r.status)
	}
}

// TestPriceUploadStubbed: the file is previewed with its company and
// reason as sent, the preview listing each record by its file line; the
// preview's form sends the same file again with its key, and the person
// goes on to the batch's records; a wrong file is said by its rows; no
// file, no company or no reason is said and nothing sent; a record whose
// file is lost asks for it again.
func TestPriceUploadStubbed(t *testing.T) {
	t.Parallel()
	o, batch := newPriceBatchStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	holds(t, "the upload's form", b.get(ui.SalesPriceUploadPath).page(t).mainText(), "CSV file", "Preview")
	file := []byte("item_key,unit,unit_price,currency,valid_from\nM-1,EA,12.94,EUR,2027-01-01\n")
	fields := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldPriceReason: "Price list 2027"}
	r := priceUploadOf(b, ui.SalesPriceUploadPreviewPath, token, fields, file)
	if r.status != http.StatusOK {
		t.Fatalf("the preview: got %d, want 200", r.status)
	}
	holds(t, "the preview", r.page(t).mainText(), "What would be recorded", "3 M-3", "Record the prices")
	if got := o.sent["POST /v1/sales-price-uploads/preview"]; !strings.Contains(got, "Price list 2027") || !strings.Contains(got, "M-1,EA,12.94") {
		t.Errorf("the file previewed: got %s, want the company, reason and file", got)
	}
	record := formValues(formByID(t, r.page(t), "price-batch-record"))
	values := map[string]string{}
	for k := range record {
		values[k] = record.Get(k)
	}
	r = priceUploadOf(b, ui.SalesPriceUploadPath, token, values, nil)
	if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "batch_id="+batch.String()) || !strings.Contains(r.location(), "done=uploaded") {
		t.Fatalf("the upload: got %d to %q, want the batch's records", r.status, r.location())
	}
	if got := o.sent["POST /v1/sales-price-uploads"]; !strings.Contains(got, "M-1,EA,12.94,EUR,2027-01-01") {
		t.Errorf("the file recorded: got %s, want the file previewed", got)
	}
	holds(t, "the batch's records", b.follow(r.location()).page(t).mainText(), "Prices uploaded")

	o.routes["POST /v1/sales-price-uploads/preview"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.price_upload_invalid",
		"errors":[{"field":"rows[2].unit_price","code":"sales.amount_not_positive","message":"x"},{"field":"other","code":"x","message":"x"}]}`)
	r = priceUploadOf(b, ui.SalesPriceUploadPreviewPath, token, fields, file)
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("a wrong file: got %d, want 422", r.status)
	}
	holds(t, "a wrong file", r.page(t).mainText(), "Rows to correct", "2 unit_price", "Some rows of the file are wrong: correct them")
	o.routes["POST /v1/sales-price-uploads/preview"] = answer(500, problemJSON(500, "platform.internal"))
	if r := priceUploadOf(b, ui.SalesPriceUploadPreviewPath, token, fields, file); r.status != http.StatusServiceUnavailable {
		t.Errorf("the preview with the API down: got %d, want 503", r.status)
	}
	r = priceUploadOf(b, ui.SalesPriceUploadPreviewPath, token, map[string]string{ui.FieldCompany: "x"}, nil)
	holds(t, "nothing typed", r.page(t).mainText(), "Choose a CSV file.", "Say why the prices change.")
	r = priceUploadOf(b, ui.SalesPriceUploadPreviewPath, token, fields, bytes.Repeat([]byte("x"), priceFileMax+1))
	holds(t, "a file too large", r.page(t).mainText(), "The file is larger than 1 MB.")
	r = priceUploadOf(b, ui.SalesPriceUploadPath, token, fields, nil)
	holds(t, "a record without its file", r.page(t).mainText(), "Choose the file again and preview it.")

	values[ui.FieldIdempotency] = uuid.NewString()
	o.routes["POST /v1/sales-price-uploads"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.price_upload_invalid",
		"errors":[{"field":"rows[2].unit_price","code":"sales.amount_not_positive","message":"x"}]}`)
	holds(t, "a refused upload", priceUploadOf(b, ui.SalesPriceUploadPath, token, values, nil).page(t).mainText(), "The file could not be recorded")
	o.routes["POST /v1/sales-price-uploads"] = answer(500, problemJSON(500, "platform.internal"))
	if r := priceUploadOf(b, ui.SalesPriceUploadPath, token, values, nil); r.status != http.StatusServiceUnavailable {
		t.Errorf("the upload with the API down: got %d, want 503", r.status)
	}
}

// TestPriceBatchBarred: a person who may read prices but not record them
// is told so with 403 on every page and sent nothing, and the list
// offers them neither way.
func TestPriceBatchBarred(t *testing.T) {
	t.Parallel()
	o, _ := newPriceBatchStub(t, permOrderEntryPrices, permReadCompanies)
	_, b, token := stubStack(t, o.stubbed)
	for _, path := range []string{ui.SalesPriceChangePath, ui.SalesPriceUploadPath} {
		if r := b.get(path); r.status != http.StatusForbidden || !strings.Contains(r.page(t).mainText(), "needs the permission to record prices") {
			t.Errorf("%s for a reader: got %d, want 403 saying why", path, r.status)
		}
	}
	if r := b.do(http.MethodPost, ui.SalesPriceChangePath, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}); r.status != http.StatusForbidden {
		t.Errorf("a change by a reader: got %d, want 403", r.status)
	}
	for _, path := range []string{ui.SalesPriceUploadPreviewPath, ui.SalesPriceUploadPath} {
		if r := priceUploadOf(b, path, token, nil, nil); r.status != http.StatusForbidden {
			t.Errorf("%s by a reader: got %d, want 403", path, r.status)
		}
	}
	if len(o.sent) != 0 {
		t.Errorf("a reader's pages: sent %v", o.sent)
	}
	if body := b.get(ui.SalesPricesPath).body; strings.Contains(body, `href="/sales-prices/change"`) || strings.Contains(body, `href="/sales-prices/upload"`) {
		t.Errorf("the list for a reader: offers a change or an upload")
	}
	o.routes["GET /v1/legal-entities"] = answer(500, problemJSON(500, "platform.internal"))
}

// TestPriceListOfABatch: the list of a batch's records asks for the
// batch, shows a fixed amount without a quantity, says when it was just
// recorded, and refuses a batch that is no id.
func TestPriceListOfABatch(t *testing.T) {
	t.Parallel()
	o, batch := newPriceBatchStub(t, orderEntryPermissions...)
	o.routes["GET /v1/sales-prices"] = o.records(answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z",
		"created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","item_key":"M-2",
		"kind":"surcharge_amount","condition_type":"ZSUR","amount":{"amount":"7.50","currency":"EUR"},"valid_from":"2027-01-01","scale":[]}]}`,
		uuid.New(), uuid.New(), o.company)), 0)
	_, b, _ := stubStack(t, o.stubbed)
	p := b.get(ui.SalesPricesPath + "?batch_id=" + batch.String()).page(t)
	holds(t, "a batch's records", p.mainText(), "The records of one batch are shown.", "Fixed surcharge ZSUR 7.50 EUR –", "Change prices", "Upload prices")
	if r := b.get(ui.SalesPricesPath + "?batch_id=x"); r.status != http.StatusBadRequest {
		t.Errorf("a batch that is no id: got %d, want 400", r.status)
	}
}
