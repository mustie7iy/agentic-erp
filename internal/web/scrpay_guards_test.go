package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestScrpayGuards: every page of the lane is unavailable while the API
// cannot say who the person is, and every form not the page's (no
// idempotency key) is refused before anything is sent; a form that is the
// page's is unavailable too while the person is unknown.
func TestScrpayGuards(t *testing.T) {
	var patterns []string
	(&Server{}).scrpayRoutes(func(pattern string, _ http.HandlerFunc) { patterns = append(patterns, pattern) })
	st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}}
	_, b, token := stubStack(t, st)
	ids := regexp.MustCompile(`\{[a-z]+\}`)
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		path = ids.ReplaceAllStringFunc(path, func(string) string { return uuid.NewString() })
		t.Run(pattern, func(t *testing.T) {
			if method == http.MethodGet {
				status(t, "me down", b.get(path), http.StatusServiceUnavailable)
				return
			}
			status(t, "no key", b.do(method, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
			// A billing is entered as a new invoice: its form has no version.
			if strings.Contains(pattern, "{") && !strings.HasSuffix(pattern, "/"+ui.ICBillingEnter) {
				status(t, "no if-match", b.do(method, path, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}),
					http.StatusBadRequest)
			}
			status(t, "me down", b.do(method, path, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"1"`}}),
				http.StatusServiceUnavailable)
		})
	}
}

// TestEInvoiceDocLinksTheInvoice: a document entered as an invoice links
// to it for a person who may read invoices, and names it alone for one
// who may not.
func TestEInvoiceDocLinksTheInvoice(t *testing.T) {
	inv := uuid.New()
	e := gen.EInvoice{SupplierInvoiceID: gen.NewOptUUID(inv)}
	if got := einvoiceDoc(e, me{permissions: map[string]bool{permReadInvoices: true}}).InvoicePath; got != invoicePath(inv) {
		t.Errorf("may read: got %q, want %q", got, invoicePath(inv))
	}
	if got := einvoiceDoc(e, me{}).InvoicePath; got != "" {
		t.Errorf("may not read: got %q, want none", got)
	}
}
