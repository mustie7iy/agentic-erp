package web

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// salesUploadJSON is a sales order upload on the API's signed path, used
// by the order when one is named.
func salesUploadJSON(id uuid.UUID, max int, usedBy string) string {
	used := ""
	if usedBy != "" {
		used = `"used_by":"` + usedBy + `",`
	}
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-11-01T10:00:00Z","created_by":%q,"updated_at":"2026-11-01T10:00:00Z",%s
		"purpose":"sales_order","content_type":"application/pdf","max_bytes":%d,"status":"open","via":"api","url":%q,"method":"PUT",
		"headers":{"Content-Type":"application/pdf"},"expires_at":"2026-11-01T10:15:00Z"}`, id, uuid.New(), used, max, signedPath(id))
}

// stubbedSalesCapture sends the sales capture form with the fields and
// the document, a fresh key and the session's token.
func stubbedSalesCapture(b *browser, fields map[string]string, doc string) response {
	b.s.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("csrf_token", b.csrf())              // into memory
	_ = w.WriteField("idempotency_key", uuid.NewString()) // into memory
	for k, v := range fields {
		_ = w.WriteField(k, v) // into memory
	}
	if doc != "" {
		part, _ := w.CreateFormFile(ui.FieldFile, "order.pdf") // into memory
		_, _ = part.Write([]byte(doc))
	}
	_ = w.Close()
	return b.raw(http.MethodPost, ui.SalesCapturePath, &body, w.FormDataContentType())
}

// TestSalesCaptureStubbed: the sales orders' list leads a person who may
// capture orders to the form; what is wrong is said before the API (no
// company, no account or one the company does not have, a tax code too
// long, a jurisdiction of no shape, a document of a type not taken);
// captured, the person goes to the draft order, or to the operation's
// page when it did not succeed; a form sent again says so with the order
// captured then; the API's refusals are said on the form.
func TestSalesCaptureStubbed(t *testing.T) {
	t.Parallel()
	up, order, op, company, account := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pdf := "%PDF-1.7\n% the customer's purchase order\n"
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                   answer(200, meJSON(permReadSalesOrders, permWriteSalesOrders, permCaptureSalesOrders, permReadCompanies, permReadAccounts)),
		"GET /v1/legal-entities":       answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/sales-orders":         answer(200, `{"items":[]}`),
		"GET /v1/accounts":             answer(200, `{"items":[`+reconciliationJSON(account, "400000", "none")+`]}`),
		"POST /v1/sales-order-uploads": answer(201, salesUploadJSON(up, 1<<20, "")),
		"PUT /v1/uploads/":             answer(204, ""),
		"POST /v1/sales-orders:capture": answer(202, operationJSON(op, "sales.capture", "succeeded",
			fmt.Sprintf("%q", "/v1/sales-orders/"+order.String()), "")),
	}}
	_, b := captureStub(t, st)
	holds(t, "the orders", b.get(ui.SalesOrdersPath).body, `href="`+ui.SalesCapturePath+`"`)
	status(t, "the form", b.get(ui.SalesCapturePath), http.StatusOK)
	right := map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "400000", ui.FieldCaptureTaxCode: "v1", ui.FieldCaptureTaxLocation: ""}
	r := stubbedSalesCapture(b, right, pdf)
	if r.status != http.StatusSeeOther || r.location() != ui.SalesOrderPath(order.String()) {
		t.Errorf("captured: got %d to %q, want the order", r.status, r.location())
	}
	for name, tc := range map[string]struct {
		fields map[string]string
		doc    string
		want   string
	}{
		"nothing":          {map[string]string{}, "", "Enter the revenue account's number."},
		"an account wrong": {map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "4 0"}, pdf, "No account"},
		"a tax code long":  {map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "400000", ui.FieldCaptureTaxCode: strings.Repeat("T", 21)}, pdf, ""},
		"a jurisdiction":   {map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "400000", ui.FieldCaptureTaxLocation: "dubai"}, pdf, ""},
		"an image":         {right, "\x89PNG\r\n\x1a\n0000", "Choose a PDF or a plain text file."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := stubbedSalesCapture(b, tc.fields, tc.doc)
			status(t, name, r, http.StatusUnprocessableEntity)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// TestSalesCaptureAnswersStubbed: the upload's and the capture's rarer
// answers, each from a stub of its own.
func TestSalesCaptureAnswersStubbed(t *testing.T) {
	t.Parallel()
	up, order, op, company, account := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pdf := "%PDF-1.7\n% the customer's purchase order\n"
	created := answer(201, salesUploadJSON(up, 1<<20, ""))
	stored := answer(204, "")
	for name, c := range map[string]struct {
		routes   map[string]http.HandlerFunc
		perms    []string
		status   int
		location string
		want     string
	}{
		"not succeeded": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created, "PUT /v1/uploads/": stored,
			"POST /v1/sales-orders:capture": answer(202, operationJSON(op, "sales.capture", "running", "null", ""))},
			status: http.StatusSeeOther, location: ui.OversightJobPath(op.String())},
		"the capture refused": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created, "PUT /v1/uploads/": stored,
			"POST /v1/sales-orders:capture": answer(422, problemJSON(422, "sales.capture_customer_unknown"))},
			status: http.StatusUnprocessableEntity, want: "prints no customer number"},
		"the upload refused": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": answer(403, problemJSON(403, "auth.forbidden"))},
			status: http.StatusForbidden, want: "The order was not captured"},
		"larger than the upload takes": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": answer(201, salesUploadJSON(up, 4, "")),
			"PUT /v1/uploads/": stored}, status: http.StatusRequestEntityTooLarge},
		"the path's refusal": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created,
			"PUT /v1/uploads/": answer(403, problemJSON(403, "payables.upload_url_expired"))}, status: http.StatusForbidden},
		"the path's 401": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created,
			"PUT /v1/uploads/": answer(401, problemJSON(401, "authn.invalid_token"))}, status: http.StatusSeeOther, location: "/login"},
		"the path fails": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created, "PUT /v1/uploads/": answer(502, "bad gateway")},
			status: http.StatusServiceUnavailable},
		"sent before": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created,
			"PUT /v1/uploads/":             answer(409, problemJSON(409, "payables.upload_closed")),
			"GET /v1/sales-order-uploads/": answer(200, salesUploadJSON(up, 1<<20, order.String()))},
			status: http.StatusConflict, want: "Open the order captured"},
		"sent before, unread": {routes: map[string]http.HandlerFunc{"POST /v1/sales-order-uploads": created,
			"PUT /v1/uploads/":             answer(409, problemJSON(409, "payables.upload_closed")),
			"GET /v1/sales-order-uploads/": answer(404, problemJSON(404, "request.not_found"))}, status: http.StatusNotFound},
		"the accounts unread": {routes: map[string]http.HandlerFunc{"GET /v1/accounts": answer(403, problemJSON(403, "auth.forbidden"))},
			status: http.StatusUnprocessableEntity},
		"no account of the number": {routes: map[string]http.HandlerFunc{"GET /v1/accounts": answer(200, `{"items":[]}`)},
			status: http.StatusUnprocessableEntity, want: "No account"},
		"barred": {perms: []string{permReadSalesOrders}, status: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := c.perms
			if perms == nil {
				perms = []string{permCaptureSalesOrders, permReadCompanies, permReadAccounts}
			}
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(perms...)),
				"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
				"GET /v1/accounts":       answer(200, `{"items":[`+reconciliationJSON(account, "400000", "none")+`]}`)}
			for k, h := range c.routes {
				routes[k] = h
			}
			_, b := captureStub(t, &stubbed{routes: routes})
			r := stubbedSalesCapture(b, map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "400000"}, pdf)
			status(t, name, r, c.status)
			if c.location != "" && !strings.HasPrefix(r.location(), c.location) {
				t.Errorf("%s: got to %q, want %q", name, r.location(), c.location)
			}
			if c.want != "" {
				holds(t, name, r.page(t).mainText(), c.want)
			}
		})
	}
}
