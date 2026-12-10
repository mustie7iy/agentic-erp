package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// clearingData is what clearingStack's tenant holds.
type clearingData struct {
	f                      fixture.Env
	supplier               string       // the supplier's number
	invoice, payment, part string       // open items' values in the form: the invoice's credit of EUR 119.00, a debit of 119.00 and one of 50.00
	mine, theirs           uuid.UUID    // entry templates: the approver's, and the tenant's human's
	viewer                 pgtest.Actor // may read entries and companies alone
	outsider               pgtest.Actor // may read nothing
}

// clearingStack is the workspace in front of a configured tenant whose
// approver clears open items in company 2000 and parks entries from
// templates: the supplier's posted invoice of EUR 119.00 and two debits
// posted to its payables account, of EUR 119.00 and of 50.00, all made
// through the API; a template of EUR 1,000.00 the approver saved and one
// the tenant's human saved; a person who may only read and one who may
// not.
func clearingStack(t *testing.T) (*stack, *clearingData) {
	t.Helper()
	d := &clearingData{}
	// The invoices' permissions hold the ledger's reads: the journal's
	// others besides.
	permissions := append([]string{permPostClearings, "ledger.entry.park", "ledger.entry.post"}, fixture.InvoicePermissions...)
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		d.f = f
		f.Payable(t, f.Supplier, "INV-1", "100.00", "19.00", "119.00")
		open, _ := f.Must(200, "GET", "/v1/open-items?legal_entity_id="+f.DE.String(), "", "")
		item := open["items"].([]any)[0].(map[string]any)
		account, partner := item["account_id"].(string), item["partner_id"].(string)
		d.invoice = itemValue(item)
		bp, _ := f.Must(200, "GET", "/v1/business-partners/"+partner, "", "")
		d.supplier = bp["number"].(string)
		debit := func(amount string) string {
			f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-12", "posting_date": "2026-03-12",
				"currency": "EUR", "header_text": "Paid by hand", "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
				{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, f.DE, account, partner, amount, f.Account(t, "2000", "100000"), amount), "")
			now, _ := f.Must(200, "GET", "/v1/open-items?legal_entity_id="+f.DE.String()+"&order_by=posting_date", "", "")
			for _, it := range now["items"].([]any) {
				if m := it.(map[string]any); m["amount"].(map[string]any)["amount"] == amount {
					return itemValue(m)
				}
			}
			t.Fatalf("the debit of %s: not among the open items %v", amount, now["items"])
			return ""
		}
		d.payment, d.part = debit("119.00"), debit("50.00")
		template := func(c interface {
			Must(int, string, string, string, string) (map[string]any, string)
		}, name string) uuid.UUID {
			tpl, _ := c.Must(201, "POST", "/v1/entry-templates", fmt.Sprintf(`{"legal_entity_id": %q, "name": %q, "currency": "EUR", "reference": "RENT",
				"lines": [{"account_id": %q, "amount": {"amount": "1000.00", "currency": "EUR"}}, {"account_id": %q, "amount": {"amount": "-1000.00", "currency": "EUR"}}]}`,
				f.DE, name, f.Account(t, "2000", "520000"), f.Account(t, "2000", "100000")), "")
			return uuid.MustParse(tpl["id"].(string))
		}
		d.mine, d.theirs = template(f.As(f.Approver), "Monthly rent"), template(f, "Quarterly insurance")
		d.viewer = roleHolder(t, f, "viewer", "ledger.entry.read", "tenancy.org.read")
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// formPath is the new clearing's form for the supplier's items in company
// 2000.
func (d *clearingData) formPath() string {
	return "/clearings/new?" + url.Values{"legal_entity_id": {d.f.DE.String()}, "partner": {d.supplier}}.Encode()
}

// itemValue is an open item's value in the form, from the API's JSON.
func itemValue(item map[string]any) string {
	return fmt.Sprintf("%v:%v:%v", item["fiscal_year"], item["journal_entry_id"], item["line_no"])
}

// clearAs posts the new clearing's form as the browser's person for the
// supplier's items on 20 March with the items given; it returns the
// answer.
func clearAs(b *browser, d *clearingData, items ...string) response {
	b.s.t.Helper()
	form := formTo(b.get(d.formPath()).page(b.s.t), "/clearings/new")
	return b.do(http.MethodPost, "/clearings/new", url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")},
		"legal_entity_id": {field(form, "legal_entity_id")}, "partner": {d.supplier}, "date": {"2026-03-20"}, "item": items})
}

// TestClearings: against the real API, the list is empty until the person
// clears; the form lists the supplier's three open items by its number,
// dated the company's today; items that do not balance are refused by the
// API, said in the form's words with the choice kept; the invoice and its
// payment are cleared, the clearing's page says so and links to its entry
// and lines, the list shows it and the form the item left. Each route
// calls only what its inventory lists.
func TestClearings(t *testing.T) {
	s, d := clearingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get("/clearings")
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No clearings here yet.")
	inventoried(t, "GET /clearings", rec.take())

	form := b.get(d.formPath())
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /clearings/new", rec.take())
	fp := form.page(t)
	holds(t, "the form", fp.mainText(), "INV-1", "(119.00) EUR", "119.00 EUR", "50.00 EUR", d.supplier)
	if offered, _ := itemBoxes(fp); len(offered) != 3 {
		t.Errorf("the supplier's open items: got %v, want the invoice and both debits", offered)
	}
	if got := field(formTo(fp, "/clearings/new"), "date"); len(got) != len("2026-03-20") {
		t.Errorf("the clearing's date: got %q, want the company's today", got)
	}
	status(t, "every partner's items", b.get("/clearings/new?legal_entity_id="+d.f.DE.String()), http.StatusOK)
	inventoried(t, "GET /clearings/new", rec.take())

	refused := clearAs(b, d, d.invoice, d.part)
	status(t, "items that do not balance", refused, http.StatusUnprocessableEntity)
	inventoried(t, "POST /clearings/new", rec.take())
	rp := refused.page(t)
	holds(t, "items that do not balance", rp.mainText(), "The items were not cleared", "The items chosen do not net to zero", "ledger.clearing_not_balanced")
	if _, ticked := itemBoxes(rp); len(ticked) != 2 {
		t.Errorf("the choice after the refusal: got %v ticked, want both kept", ticked)
	}

	done := clearAs(b, d, d.invoice, d.payment)
	if done.status != http.StatusSeeOther || !strings.HasPrefix(done.location(), "/clearings/") || !strings.HasSuffix(done.location(), "?done=cleared") {
		t.Fatalf("cleared: got %d to %q, want the clearing's page", done.status, done.location())
	}
	rec.take()
	page := b.get(done.location())
	status(t, "the clearing", page, http.StatusOK)
	inventoried(t, "GET /clearings/{id}", rec.take())
	holds(t, "the clearing", page.page(t).mainText(), "Clearing of 2026-03-20", "The items are cleared.", "Company Acme GmbH", "Items 2", "Cleared items")
	if n := strings.Count(page.body, `href="/journal/entries/`); n != 3 {
		t.Errorf("links to entries: got %d, want the clearing entry's and each line's", n)
	}
	for _, a := range page.page(t).all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, "/journal/entries/") {
			status(t, "an entry the clearing links to", b.get(href), http.StatusOK)
		}
	}
	holds(t, "the list", b.get("/clearings?legal_entity_id="+d.f.DE.String()).page(t).mainText(), "2026-03-20 Acme GmbH 2", "Cleared")
	if offered, _ := itemBoxes(b.get(d.formPath()).page(t)); len(offered) != 1 || offered[0] != d.part {
		t.Errorf("the items left open: got %v, want the debit of 50.00 alone", offered)
	}
}

// TestTemplates: against the real API, the list shows both templates and
// each status's; the person parks an entry from their own template and
// lands on the parked entry's page, then retires the template, whose page
// says so and offers nothing more; another person's template is parked
// from but not retired. Each route calls only what its inventory lists.
func TestTemplates(t *testing.T) {
	s, d := clearingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/templates")
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /templates", rec.take())
	holds(t, "the list", list.page(t).mainText(), "Monthly rent Active Acme GmbH SA EUR No schedule", "Quarterly insurance Active")
	holds(t, "the retired, none yet", b.get("/templates?status=retired").page(t).mainText(), "No entry templates here yet.")
	rec.take()

	mine := b.get(templatePath(d.mine))
	status(t, "the person's template", mine, http.StatusOK)
	inventoried(t, "GET /templates/{id}", rec.take())
	mp := mine.page(t)
	holds(t, "the person's template", mp.mainText(), "Monthly rent", "Active", "Reference RENT", "520000", "1,000.00", "Park an entry from it", "Retire the template")
	send := func(p page, id uuid.UUID, verb string, more url.Values) response {
		f := formTo(p, templatePath(id)+"/"+verb)
		if f == nil {
			t.Fatalf("the %s form: not on the page", verb)
		}
		v := url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")}, "idempotency_key": {field(f, "idempotency_key")}}
		for k, vs := range more {
			v[k] = vs
		}
		return b.do(http.MethodPost, templatePath(id)+"/"+verb, v)
	}
	rec.take()
	parked := send(mp, d.mine, "park", url.Values{"posting_date": {"2026-03-31"}})
	if parked.status != http.StatusSeeOther || !strings.HasPrefix(parked.location(), "/journal/parked/") {
		t.Fatalf("parked: got %d to %q, want the parked entry's page", parked.status, parked.location())
	}
	inventoried(t, "POST /templates/{id}/park", rec.take())
	entry := b.get(parked.location())
	status(t, "the parked entry", entry, http.StatusOK)
	holds(t, "the parked entry", entry.page(t).mainText(), "2026-03-31", "RENT", "1,000.00")
	rec.take()

	retired := send(mp, d.mine, "retire", nil)
	if retired.status != http.StatusSeeOther || retired.location() != templatePath(d.mine)+"?done=retired" {
		t.Fatalf("retired: got %d to %q, want the template's page", retired.status, retired.location())
	}
	inventoried(t, "POST /templates/{id}/retire", rec.take())
	after := b.get(retired.location()).page(t)
	holds(t, "the retired template", after.mainText(), "The template is retired.", "Retired", "nothing is parked from it")
	if formTo(after, templatePath(d.mine)+"/park") != nil || formTo(after, templatePath(d.mine)+"/retire") != nil {
		t.Error("a retired template: got a decision offered, want none")
	}
	again := send(mp, d.mine, "park", url.Values{"posting_date": {"2026-03-31"}, "idempotency_key": {uuid.NewString()}})
	if again.status != http.StatusConflict && again.status != http.StatusPreconditionFailed {
		t.Errorf("parking from a retired template at the version read before: got %d, want it refused", again.status)
	}
	holds(t, "parking from a retired template", again.page(t).mainText(), "The entry was not parked")
	holds(t, "the retired tab", b.get("/templates?status=retired").page(t).mainText(), "Monthly rent Retired")

	theirs := b.get(templatePath(d.theirs)).page(t)
	holds(t, "another person's template", theirs.mainText(), "Quarterly insurance", "Only the template's owner retires it.")
	if formTo(theirs, templatePath(d.theirs)+"/park") == nil || formTo(theirs, templatePath(d.theirs)+"/retire") != nil {
		t.Error("another person's template: want parking offered and the retirement not")
	}
}

// TestClearingsAsOthers: a person who may only read sees the lists and a
// template without anything to do; a person who may read nothing is told
// why on each page, and neither row is in their navigation.
func TestClearingsAsOthers(t *testing.T) {
	s, d := clearingStack(t)
	viewer := s.as(d.viewer)
	list := viewer.get("/clearings")
	status(t, "the viewer's clearings", list, http.StatusOK)
	if strings.Contains(list.body, `href="/clearings/new`) {
		t.Error("the viewer is offered a new clearing")
	}
	tp := viewer.get(templatePath(d.mine)).page(t)
	holds(t, "the viewer's template", tp.mainText(), "Monthly rent")
	if formTo(tp, templatePath(d.mine)+"/park") != nil || formTo(tp, templatePath(d.mine)+"/retire") != nil {
		t.Error("the viewer is offered a decision on a template")
	}
	outsider := s.as(d.outsider)
	for path, says := range map[string]string{"/clearings": "The clearings could not be shown", "/templates": "The recurring entries could not be shown",
		templatePath(d.mine): "The recurring entry could not be shown", "/clearings/new?legal_entity_id=" + d.f.DE.String(): "The open items could not be shown"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), says)
		for _, a := range r.page(t).all("a", "erp-sidenav-item") {
			if h := attrOf(a, "href"); h == "/clearings" || h == "/templates" {
				t.Errorf("the outsider's navigation offers %s", h)
			}
		}
	}
}
