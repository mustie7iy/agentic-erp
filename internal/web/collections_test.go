package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// collectionData is what collectionStack's tenant holds.
type collectionData struct {
	f         fixture.Env
	customer  uuid.UUID
	dispute   uuid.UUID    // Southwind's dispute of its April invoice, open
	collector pgtest.Actor // works the worklist, runs dunning and decides disputes
	viewer    pgtest.Actor // may read collections alone
	outsider  pgtest.Actor // may read nothing
}

// withDunning gives company 2000 the customer reconciliation account
// 120000, the number range of the entries customer invoices post, and the
// dunning levels 1 from 5 days overdue and 2 from 30; no dunning account,
// so a confirmation posts nothing.
func withDunning(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true})
	de.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}, {Level: 2, DaysOverdue: 30}}
	for _, y := range fixture.Years() {
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000,
			Last: 999999})
	}
}

// collectionInvoice enters and posts a customer invoice of company 2000 in
// EUR of one item on revenue, dated and posted on the day, and returns its
// journal entry's id.
func collectionInvoice(t *testing.T, f fixture.Env, customer uuid.UUID, day, net string) string {
	t.Helper()
	inv, tag := f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q,
		"currency": "EUR", "items": [{"account_id": %q, "net_amount": {"amount": %q, "currency": "EUR"}}]}`,
		f.DE, customer, day, f.Account(t, "2000", "400000"), net), "")
	posted, _ := f.Must(200, "POST", "/v1/customer-invoices/"+inv["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
	return posted["journal_entry_id"].(string)
}

// collectionStack is the workspace in front of a configured tenant whose
// company 2000 duns: its customer Southwind (BP70000001), set up on 120000
// with NT30, owes an invoice of EUR 100.00 of 1 March 2026 (due 31 March)
// and one of EUR 40.00 of 1 April (due 1 May), whose whole amount it
// disputes in a case opened through the API. A collector holds every
// permission, a viewer may only read, an outsider nothing.
func collectionStack(t *testing.T) (*stack, *collectionData) {
	t.Helper()
	d := &collectionData{}
	perms := []string{permReadWorklist, permReadDunning, permRunDunning, permReadDisputes, permResolveDisputes, permWriteDisputes,
		"receivables.invoice.read", "receivables.invoice.write", "receivables.invoice.post", "ledger.entry.read"}
	s := newStack(t, stackOptions{permissions: perms, extend: withDunning, seed: func(f fixture.Env) {
		d.f = f
		d.customer = f.Customer(t, "BP70000001", "Southwind")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
				created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, d.customer, f.DE, f.Account(t, "2000", "120000"),
			f.Tenant.Human.ID)
		collectionInvoice(t, f, d.customer, "2026-03-01", "100.00")
		april := collectionInvoice(t, f, d.customer, "2026-04-01", "40.00")
		c, _ := f.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "journal_entry_id": %q,
			"line_no": 1, "disputed_amount": {"amount": "40.00", "currency": "EUR"}, "reason": "Delivered two weeks late"}`, f.DE, april), "")
		d.dispute = uuid.MustParse(c["id"].(string))
		d.collector = f.Person(t, "collector")
		d.viewer = roleHolder(t, f, "viewer", permReadWorklist, permReadDunning, permReadDisputes, permReadCompanies)
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// TestCollectionsJob is the collector's job in the workspace, against the
// API: the worklist on 30 June shows Southwind's overdue and disputed
// amounts; a dunning run started from the list proposes its March
// invoice at level 1 and leaves the disputed one out; it is confirmed,
// then cancelled with a reason; the dispute case is closed as rejected
// with a reason. Each page calls only the operations its inventory lists.
func TestCollectionsJob(t *testing.T) {
	t.Parallel()
	s, d := collectionStack(t)
	b := s.as(d.collector)
	rec := recordCalls(t, s)
	company := d.f.DE.String()

	w := b.get("/collections?key_date=2026-06-30&legal_entity_id=" + company)
	status(t, "the worklist", w, http.StatusOK)
	inventoried(t, "GET /collections", rec.take())
	holds(t, "the worklist", w.page(t).mainText(), "Customers 1", "Overdue 140.00 EUR", "Disputed 40.00 EUR 1 cases",
		"BP70000001 Southwind 140.00 EUR 140.00 EUR 2026-03-31 0 – 40.00 EUR 1 cases")

	lf := b.get("/dunning?legal_entity_id=" + company).page(t).form("/dunning/new")
	inventoried(t, "GET /dunning", rec.take())
	started := b.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {field(lf, "csrf_token")}, "idempotency_key": {field(lf, "idempotency_key")},
		"legal_entity_id": {company}, "key_date": {"2026-06-30"}})
	inventoried(t, "POST /dunning/new", rec.take())
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=started") {
		t.Fatalf("started: got %d to %q, want the run's page: %s", started.status, started.location(), started.body)
	}
	path := strings.TrimSuffix(started.location(), "?done=started")
	run := b.get(started.location()).page(t)
	inventoried(t, "GET /dunning/{id}", rec.take())
	holds(t, "the proposed run", run.mainText(), "Dunning run 2000 Proposed", "The run is started.", "Notices 1", "Items 1", "Overdue 100.00 EUR",
		"Disputed items 1 items 40.00 EUR", "BP70000001 Southwind 1 1 100.00 EUR 0.00 EUR 0.00 EUR 100.00 EUR –",
		"BP70000001 100000 CI100000 2026-03-31 91 100.00 EUR 100.00 EUR 0 to 1 0.00 EUR", "2026-05-01 60 40.00 EUR 40.00 EUR")
	decide := func(verb, reason string) response {
		f := b.get(path).page(t).form(path + "/" + verb)
		rec.take()
		return b.do(http.MethodPost, path+"/"+verb, url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")},
			"idempotency_key": {field(f, "idempotency_key")}, "comment": {reason}})
	}
	confirmed := decide("confirm", "")
	inventoried(t, "POST /dunning/{id}/confirm", rec.take())
	if confirmed.status != http.StatusSeeOther || confirmed.location() != path+"?done=confirmed" {
		t.Fatalf("confirmed: got %d to %q: %s", confirmed.status, confirmed.location(), confirmed.body)
	}
	holds(t, "the confirmed run", b.get(confirmed.location()).page(t).mainText(), "Confirmed", "The run is confirmed.", "Cancel the run")
	holds(t, "the worklist after", b.get("/collections?key_date=2026-06-30&legal_entity_id="+company).page(t).mainText(),
		"BP70000001 Southwind 140.00 EUR 140.00 EUR 2026-03-31 1 2026-06-30")
	cancelled := decide("cancel", "Run at the wrong key date")
	inventoried(t, "POST /dunning/{id}/cancel", rec.take())
	if cancelled.status != http.StatusSeeOther || cancelled.location() != path+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q: %s", cancelled.status, cancelled.location(), cancelled.body)
	}
	holds(t, "the cancelled run", b.get(cancelled.location()).page(t).mainText(), "Cancelled", "The run is cancelled Run at the wrong key date")
	holds(t, "the runs", b.get("/dunning?status=cancelled").page(t).mainText(), "2026-06-30 2000", "Cancelled 1 100.00 EUR 100.00 EUR")
	rec.take()

	cases := b.get("/disputes?status=open")
	inventoried(t, "GET /disputes", rec.take())
	holds(t, "the cases", cases.page(t).mainText(), "BP70000001 Southwind 40.00 EUR Delivered two weeks late – Open")
	dp := "/disputes/" + d.dispute.String()
	holds(t, "the case", b.get(dp).page(t).mainText(), "Dispute case", "Open", "Disputed amount 40.00 EUR", "Reason Delivered two weeks late",
		"Resolve the case", "Close the case")
	inventoried(t, "GET /disputes/{id}", rec.take())
	cf := b.get(dp).page(t).form(dp + "/close")
	rec.take()
	closed := b.do(http.MethodPost, dp+"/close", url.Values{"csrf_token": {field(cf, "csrf_token")}, "if_match": {field(cf, "if_match")},
		"idempotency_key": {field(cf, "idempotency_key")}, "outcome": {"rejected"}, "comment": {"Delivered on the agreed date"}})
	inventoried(t, "POST /disputes/{id}/close", rec.take())
	if closed.status != http.StatusSeeOther || closed.location() != dp+"?done=closed" {
		t.Fatalf("closed: got %d to %q: %s", closed.status, closed.location(), closed.body)
	}
	holds(t, "the closed case", b.get(closed.location()).page(t).mainText(), "Rejected", "The case is closed.", "Closed by collector",
		"Reason Delivered on the agreed date")
	rf := b.get(dp).page(t)
	if len(rf.all("form", "erp-action-form")) != 0 {
		t.Error("a closed case: offers a decision")
	}
	token := b.csrf()
	rec.take()
	resolve := b.do(http.MethodPost, dp+"/resolve", url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
		"resolution": {"write_off"}, "comment": {"Late"}})
	inventoried(t, "POST /disputes/{id}/resolve", rec.take())
	status(t, "resolving a closed case", resolve, http.StatusPreconditionFailed)
	holds(t, "French", b.get("/disputes", "Accept-Language", "fr-CA").page(t).mainText(), "Dossiers de litige", "Rejeté")
}

// TestCollectionsAsOthers: a person who may only read sees the worklist,
// the runs and the cases, and is offered no new run and no decision; a
// start they send is refused without a form. A person who may read
// nothing is told why on every page, and collections are not in their
// navigation.
func TestCollectionsAsOthers(t *testing.T) {
	t.Parallel()
	s, d := collectionStack(t)
	viewer := s.as(d.viewer)
	company := d.f.DE.String()
	holds(t, "the viewer's worklist", viewer.get("/collections?key_date=2026-06-30&legal_entity_id="+company).page(t).mainText(),
		"BP70000001 Southwind 140.00 EUR")
	runs := viewer.get("/dunning")
	status(t, "the viewer's runs", runs, http.StatusOK)
	if strings.Contains(runs.body, "/dunning/new") {
		t.Error("the viewer is offered a new run")
	}
	barred := viewer.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {viewer.csrf()}, "idempotency_key": {uuid.NewString()},
		"legal_entity_id": {company}, "key_date": {"2026-06-30"}})
	status(t, "the viewer's start", barred, http.StatusForbidden)
	c := viewer.get("/disputes/" + d.dispute.String()).page(t)
	holds(t, "the viewer's case", c.mainText(), "You do not have the permission to resolve or close dispute cases.")
	close := viewer.do(http.MethodPost, "/disputes/"+d.dispute.String()+"/close", url.Values{"csrf_token": {viewer.csrf()}, "if_match": {`"1"`},
		"idempotency_key": {uuid.NewString()}, "outcome": {"rejected"}, "comment": {"x"}})
	status(t, "the viewer's closing", close, http.StatusForbidden)
	holds(t, "the viewer's closing", close.page(t).mainText(), "You do not have the permission this needs.")

	outsider := s.as(d.outsider)
	for _, p := range []string{"/dunning", "/disputes", "/disputes/" + d.dispute.String()} {
		got := outsider.get(p)
		status(t, p, got, http.StatusForbidden)
		holds(t, p, got.page(t).mainText(), "You do not have the permission this needs.")
		for _, a := range got.page(t).all("a", "erp-sidenav-item") {
			if h := attrOf(a, "href"); h == "/collections" || h == "/dunning" || h == "/disputes" {
				t.Errorf("the outsider's navigation offers %s", h)
			}
		}
	}
}
