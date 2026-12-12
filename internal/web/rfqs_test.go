package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// rfqData is what rfqStack's tenant holds.
type rfqData struct {
	f             fixture.Env
	first, second string       // the two suppliers' numbers
	viewer        pgtest.Actor // may read requests alone
}

// rfqStack is the workspace in front of a configured tenant whose
// approver manages and awards requests for quotation in company 2000
// (EUR): two suppliers set up in it, known by their numbers, and an
// average rate of 0.92 from USD to EUR, all made through the API; and a
// person who may only read requests.
func rfqStack(t *testing.T) (*stack, *rfqData) {
	t.Helper()
	d := &rfqData{}
	permissions := []string{permReadRfqs, permManageRfqs, permAwardRfqs, permCreateOrders, permReadContracts, permReadAccounts, "ledger.rate.maintain"}
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		d.f = f
		number := func(id string) string {
			bp, _ := f.Must(200, "GET", "/v1/business-partners/"+id, "", "")
			return bp["number"].(string)
		}
		d.first, d.second = number(f.Supplier.String()), number(f.Vendor.String())
		f.Must(201, "POST", "/v1/exchange-rates", `{"rate_type":"average","from_currency":"USD","to_currency":"EUR","valid_from":"2026-01-01","rate":"0.92","source":"ECB"}`, "")
		d.viewer = roleHolder(t, f, "viewer", permReadRfqs, permReadCompanies)
	}})
	return s, d
}

// rfqSend posts the form of the page at from that posts to action, with
// its own hidden fields and the fields given.
func rfqSend(b *browser, from, action string, fields url.Values) response {
	b.s.t.Helper()
	form := formTo(b.get(from).page(b.s.t), action)
	if form == nil {
		b.s.t.Fatalf("%s: got no form posting to %s", from, action)
	}
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")}}
	if tag := field(form, "if_match"); tag != "" {
		v.Set("if_match", tag)
	}
	for k, vs := range fields {
		v[k] = vs
	}
	return b.do(http.MethodPost, action, v)
}

// TestRfqs: against the real API, a request for quotation from its form
// to its award: created as a draft with its suppliers and its account
// looked up by their numbers, published, a quotation recorded for each
// supplier, one in euros and a dearer one in dollars; the comparison
// shows the API's ranking with the dollars as the API converted them at
// the average rate; an award to the second rank without a reason is
// refused in the page's words; the award to the first creates a draft
// contract the request's page names. Each route calls only what its
// inventory lists; a person who may only read is offered no write.
func TestRfqs(t *testing.T) {
	t.Parallel()
	s, d := rfqStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get(ui.RfqsPath)
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No requests for quotation here yet.")
	inventoried(t, "GET /purchasing/rfqs", rec.take())

	status(t, "the form", b.get(ui.NewRfqPath), http.StatusOK)
	inventoried(t, "GET /purchasing/rfqs/new", rec.take())
	created := rfqSend(b, ui.NewRfqPath, ui.NewRfqPath, url.Values{"legal_entity_id": {d.f.DE.String()}, "currency": {"EUR"}, "due_date": {"2099-12-31"},
		"suppliers": {d.first + "\n" + d.second}, "item_key": {"CHAIR-01", "DESK-01"}, "item_description": {"Office chairs", "Desks"},
		"item_quantity": {"40", "10"}, "item_unit": {"EA", "EA"}, "item_account": {"520000", "520000"}, "item_delivery": {"", ""}})
	if created.status != http.StatusSeeOther || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want the request's page: %s", created.status, created.location(), created.page(t).mainText())
	}
	rec.take() // the form's read besides its write
	doc := strings.TrimSuffix(created.location(), "?done=created")
	id := strings.TrimPrefix(doc, ui.RfqsPath+"/")
	draft := b.get(created.location())
	status(t, "the draft", draft, http.StatusOK)
	inventoried(t, "GET /purchasing/rfqs/{id}", rec.take())
	holds(t, "the draft", draft.page(t).mainText(), "Draft", "The request is created as a draft.", "CHAIR-01 Office chairs 40 EA 520000", d.first, d.second,
		"No quotation is recorded yet.")

	published := rfqSend(b, doc, ui.RfqActionPath(id, ui.RfqPublish), nil)
	if published.status != http.StatusSeeOther || published.location() != doc+"?done=publish" {
		t.Fatalf("published: got %d to %q, want the request's page: %s", published.status, published.location(), published.page(t).mainText())
	}
	token := b.csrf() // read from the home page, whose calls are not this route's
	rec.take()
	stale := b.do(http.MethodPost, ui.RfqActionPath(id, ui.RfqClose), url.Values{"csrf_token": {token}, "idempotency_key": {"0192f0a0-0000-7000-8000-000000000001"},
		"if_match": {`"1"`}, "comment": {"No longer needed"}})
	status(t, "closing at a version passed", stale, http.StatusPreconditionFailed)
	holds(t, "closing at a version passed", stale.page(t).mainText(), "The request was not closed", "The request was changed meanwhile.", "No longer needed")
	inventoried(t, "POST /purchasing/rfqs/{id}/close", rec.take())

	quote := ui.NewRfqQuotationPath(id)
	form := b.get(quote)
	status(t, "the quotation's form", form, http.StatusOK)
	inventoried(t, "GET /purchasing/rfqs/{id}/quotations/new", rec.take())
	supplier := map[string]string{}
	for _, o := range form.page(t).all("option", "") {
		supplier[strings.Fields(text(o) + " -")[0]] = attrOf(o, "value")
	}
	for number, q := range map[string]struct{ currency, chairs, desks string }{d.first: {"EUR", "100.00", "100.00"}, d.second: {"USD", "110.00", "120.00"}} {
		r := rfqSend(b, quote, quote, url.Values{"supplier_id": {supplier[number]}, "supplier_reference": {"Q-" + number}, "valid_until": {"2099-12-31"},
			"currency": {q.currency}, "item_no": {"1", "2"}, "price": {q.chairs, q.desks}, "price_unit": {"", "1"}})
		if r.status != http.StatusSeeOther || r.location() != doc+"?done=quoted" {
			t.Fatalf("the quotation of %s: got %d to %q, want the request's page: %s", number, r.status, r.location(), r.page(t).mainText())
		}
	}
	rec.take()
	twice := rfqSend(b, quote, quote, url.Values{"supplier_id": {supplier[d.first]}, "supplier_reference": {"Q-again"}, "valid_until": {"2099-12-31"},
		"currency": {"EUR"}, "item_no": {"1", "2"}, "price": {"1.00", ""}, "price_unit": {"", ""}})
	status(t, "a second quotation of a supplier", twice, http.StatusConflict)
	holds(t, "a second quotation of a supplier", twice.page(t).mainText(), "The quotation was not recorded", "This supplier already has a quotation for the request.")
	inventoried(t, "POST /purchasing/rfqs/{id}/quotations/new", rec.take())
	holds(t, "the quotations", b.get(doc).page(t).mainText(), "Q-"+d.first, "Every item", "5,000.00 EUR", "Q-"+d.second, "5,600.00 USD", "Recorded")
	rec.take()

	comparison := ui.RfqComparisonPath(id)
	compared := b.get(comparison)
	status(t, "the comparison", compared, http.StatusOK)
	inventoried(t, "GET /purchasing/rfqs/{id}/comparison", rec.take())
	cp := compared.page(t)
	// 5,600.00 USD at 0.92 is 5,152.00 EUR, and 4,400.00 USD 4,048.00 EUR:
	// the API's figures, which the page shows and does not compute.
	holds(t, "the comparison", cp.mainText(), "average", "Q-"+d.first+" 2099-12-31 Ranked 5,000.00 EUR 5,000.00 EUR", "5,600.00 USD 5,152.00 EUR 1 USD = 0.92",
		"4,400.00 USD 4,048.00 EUR", "4,000.00 EUR Lowest", "1,000.00 EUR Lowest", "Award the request")
	quotation := map[string]string{}
	for _, o := range cp.all("option", "") {
		if f := strings.Fields(text(o)); len(f) > 2 && f[1] == "·" {
			quotation[f[0]] = attrOf(o, "value")
		}
	}
	award := ui.RfqActionPath(id, ui.RfqAward)
	second := rfqSend(b, comparison, award, url.Values{"quotation_id": {quotation["2"]}, "award_to": {ui.RfqToContract}, "valid_from": {"2099-01-01"}, "valid_to": {"2099-12-31"}})
	status(t, "the second rank without a reason", second, http.StatusUnprocessableEntity)
	holds(t, "the second rank without a reason", second.page(t).mainText(), "The request was not awarded", "give the reason it wins", "Comparison of quotations")
	inventoried(t, "POST /purchasing/rfqs/{id}/award", rec.take())
	awarded := rfqSend(b, comparison, award, url.Values{"quotation_id": {quotation["1"]}, "award_to": {ui.RfqToContract}, "valid_from": {"2099-01-01"}, "valid_to": {"2099-12-31"}})
	if awarded.status != http.StatusSeeOther || awarded.location() != doc+"?done=awarded" {
		t.Fatalf("awarded: got %d to %q, want the request's page: %s", awarded.status, awarded.location(), awarded.page(t).mainText())
	}
	rec.take()
	after := b.get(awarded.location()).page(t)
	holds(t, "the awarded request", after.mainText(), "Awarded", "The request is awarded.", "Contract the award created", "Not awarded")
	if !linked(after, ui.ContractsPath+"/") {
		t.Error("the awarded request: got no link to the contract the award created, want one")
	}
	if formTo(after, ui.RfqActionPath(id, ui.RfqCancel)) != nil || formTo(b.get(comparison).page(t), award) != nil {
		t.Error("the awarded request: got a decision or an award offered, want none")
	}
	holds(t, "the list", b.get(ui.RfqsPath+"?status=awarded").page(t).mainText(), "EUR 2 2 Awarded")

	viewer := s.as(d.viewer)
	vp := viewer.get(doc)
	status(t, "the viewer's request", vp, http.StatusOK)
	if len(vp.page(t).all("form", "")) != 1 || strings.Contains(viewer.get(ui.RfqsPath).body, `href="`+ui.NewRfqPath) { // the sign-out alone
		t.Error("the viewer: got a write offered, want none")
	}
	for _, path := range []string{ui.NewRfqPath, quote} {
		status(t, "the viewer's "+path, viewer.get(path), http.StatusForbidden)
	}
	if formTo(viewer.get(comparison).page(t), award) != nil {
		t.Error("the viewer: got the award offered, want none")
	}
}
