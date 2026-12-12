package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// requisitionData is what requisitionStack's tenant holds.
type requisitionData struct {
	f                 fixture.Env
	pending, approved uuid.UUID    // the tenant's human's requisitions: ten laptops waiting for approval, two monitors approved
	request           uuid.UUID    // the pending one's approval request
	supplier          string       // the supplier's number
	viewer            pgtest.Actor // may read requisitions alone
	outsider          pgtest.Actor // may read nothing
}

// requisitionStack is the workspace in front of a configured tenant
// whose approver raises requisitions in company 2000: the tenant's human
// has one waiting for approval (ten laptops at EUR 1,200.00) and one
// approved (two monitors at EUR 150.00), both made through the API; a
// person who may only read requisitions and one who may read nothing.
func requisitionStack(t *testing.T) (*stack, *requisitionData) {
	t.Helper()
	d := &requisitionData{}
	permissions := []string{permReadAccounts, permReadCenters, permCreateOrders}
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		d.f = f
		d.request = f.Requisition(t)
		open, _ := f.Must(200, "GET", "/v1/requisitions", "", "")
		d.pending = uuid.MustParse(open["items"].([]any)[0].(map[string]any)["id"].(string))
		req, _ := f.Must(201, "POST", "/v1/requisitions", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "supplier_id": %q,
			"items": [{"description": "Monitor", "quantity": {"value": "2", "unit": "EA"}, "unit_price": {"amount": "150.00", "currency": "EUR"}, "account_id": %q}]}`,
			f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
		d.approved = uuid.MustParse(req["id"].(string))
		_, tag := f.Must(200, "GET", "/v1/requisitions/"+d.approved.String(), "", "")
		if got, _ := f.Must(200, "POST", "/v1/requisitions/"+d.approved.String()+":submit", "", tag); got["status"] != "approved" {
			f.Approve(t, d.approved.String())
		}
		bp, _ := f.Must(200, "GET", "/v1/business-partners/"+f.Supplier.String(), "", "")
		d.supplier = bp["number"].(string)
		d.viewer = roleHolder(t, f, "viewer", permReadRequisitions)
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// requisitionValues are the new requisition's form with one item, as the
// page's form carries its hidden fields, changed by change.
func requisitionValues(t *testing.T, p page, action string, change url.Values) url.Values {
	t.Helper()
	form := formTo(p, action)
	if form == nil {
		t.Fatalf("the form to %s: not on the page", action)
	}
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")}, "op": {"send"}}
	for _, name := range []string{"if_match", "legal_entity_id", "currency", "needed_by", "supplier"} {
		if got := field(form, name); got != "" {
			v.Set(name, got)
		}
	}
	walk(form, func(n *html.Node) {
		if name := attrOf(n, "name"); n.Data == "input" && strings.HasPrefix(name, "pr_") {
			v.Add(name, attrOf(n, "value"))
		}
	})
	for k, vs := range change {
		v[k] = vs
	}
	return v
}

// TestRequisitions: against the real API, the list shows the tenant's
// requisitions; another person's page offers its approval request and
// says who decides on it; the approver raises a requisition on the form,
// told on its lines what no list holds, changes the draft, adding a line,
// submits it and cancels it, each said on its page; an approved
// requisition leads to the new purchase order's form with the requisition
// in its address. Each route calls only what its inventory lists.
func TestRequisitions(t *testing.T) {
	t.Parallel()
	s, d := requisitionStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/purchasing/requisitions")
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /purchasing/requisitions", rec.take())
	holds(t, "the list", list.page(t).mainText(), "Requisitions", "Waiting for approval", "12,000.00 EUR", "Approved", "300.00 EUR", d.supplier, "New requisition")
	holds(t, "the drafts, none yet", b.get("/purchasing/requisitions?status=draft&legal_entity_id="+d.f.DE.String()).page(t).mainText(), "No requisitions here yet.")
	rec.take()

	theirs := b.get(requisitionPath(d.pending))
	status(t, "another person's requisition", theirs, http.StatusOK)
	inventoried(t, "GET /purchasing/requisitions/{id}", rec.take())
	tp := theirs.page(t)
	holds(t, "another person's requisition", tp.mainText(), "Purchase requisition", "Waiting for approval", "Laptop", "1,200.00 EUR", "12,000.00 EUR", "520000",
		"Only the person who raised a requisition changes, submits or cancels it.", "Show its approval request")
	if !strings.Contains(theirs.body, `href="/approvals/`+d.request.String()+`"`) {
		t.Error("a requisition waiting for approval: got no link to its request")
	}
	if formTo(tp, requisitionPath(d.pending)+"/cancel") != nil {
		t.Error("another person's requisition: got its cancellation offered")
	}
	approved := b.get(requisitionPath(d.approved))
	holds(t, "an approved requisition", approved.page(t).mainText(), "Approved", "Monitor", "Create purchase order", d.supplier)
	if want := `href="/purchasing/orders/new?requisition=` + d.approved.String() + `"`; !strings.Contains(approved.body, want) {
		t.Errorf("an approved requisition: got no %s", want)
	}
	if edit := b.get(requisitionPath(d.approved) + "/edit"); edit.status != http.StatusSeeOther || edit.location() != requisitionPath(d.approved) {
		t.Errorf("the change of another person's approved requisition: got %d to %q, want its page", edit.status, edit.location())
	}
	rec.take()

	form := b.get("/purchasing/requisitions/new?legal_entity_id=" + d.f.DE.String())
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /purchasing/requisitions/new", rec.take())
	fp := form.page(t)
	if got := field(formTo(fp, "/purchasing/requisitions/new"), "currency"); got != "EUR" {
		t.Errorf("the form's currency: got %q, want the company's", got)
	}
	item := url.Values{"pr_description": {"Chairs"}, "pr_quantity": {"12"}, "pr_unit": {"ea"}, "pr_price": {"80.00"}, "pr_account": {"999999"},
		"pr_cost_center": {"CC-UNKNOWN"}, "supplier": {d.supplier}, "needed_by": {"2026-12-01"}, "legal_entity_id": {d.f.DE.String()}}
	unknown := b.do(http.MethodPost, "/purchasing/requisitions/new", requisitionValues(t, fp, "/purchasing/requisitions/new", item))
	status(t, "codes no list holds", unknown, http.StatusUnprocessableEntity)
	inventoried(t, "POST /purchasing/requisitions/new", rec.take())
	up := unknown.page(t)
	holds(t, "codes no list holds", up.mainText(), "No account of the company's chart has this number.", "The company has no cost center with this code.")
	item["pr_account"], item["pr_cost_center"] = []string{"520000"}, []string{""}
	made := b.do(http.MethodPost, "/purchasing/requisitions/new", requisitionValues(t, up, "/purchasing/requisitions/new", item))
	if made.status != http.StatusSeeOther || !strings.HasPrefix(made.location(), "/purchasing/requisitions/") || !strings.HasSuffix(made.location(), "?done=created") {
		t.Fatalf("saved: got %d to %q (%s), want the requisition's page", made.status, made.location(), made.body)
	}
	rec.take()
	mine := strings.TrimSuffix(made.location(), "?done=created")
	draft := b.get(made.location())
	status(t, "the draft", draft, http.StatusOK)
	dp := draft.page(t)
	holds(t, "the draft", dp.mainText(), "saved as a draft", "Draft", "Chairs", "12", "EA", "80.00 EUR", "960.00 EUR", d.supplier, "2026-12-01",
		"Submit for approval", "Cancel the requisition")
	rec.take()

	edit := b.get(mine + "/edit")
	status(t, "the change's form", edit, http.StatusOK)
	inventoried(t, "GET /purchasing/requisitions/{id}/edit", rec.take())
	ep := edit.page(t)
	ef := formTo(ep, mine+"/edit")
	for name, want := range map[string]string{"pr_description": "Chairs", "pr_unit": "EA", "pr_account": "520000", "supplier": d.supplier, "needed_by": "2026-12-01"} {
		if got := field(ef, name); got != want {
			t.Errorf("the change's %s: got %q, want %q", name, got, want)
		}
	}
	added := b.do(http.MethodPost, mine+"/edit", requisitionValues(t, ep, mine+"/edit", url.Values{"op": {"add"}}))
	status(t, "another line", added, http.StatusOK)
	inventoried(t, "POST /purchasing/requisitions/{id}/edit", rec.take())
	ap := added.page(t)
	second := requisitionValues(t, ap, mine+"/edit", nil)
	if n := len(second["pr_description"]); n != 2 {
		t.Fatalf("the lines after another was asked for: got %d, want 2", n)
	}
	second["pr_description"][1], second["pr_quantity"][1], second["pr_unit"][1], second["pr_price"][1], second["pr_account"][1] = "Desk", "1", "EA", "200.00", "520000"
	second["pr_quantity"][0], second["supplier"] = "10", []string{""}
	changed := b.do(http.MethodPost, mine+"/edit", second)
	if changed.status != http.StatusSeeOther || changed.location() != mine+"?done=changed" {
		t.Fatalf("changed: got %d to %q (%s), want the requisition's page", changed.status, changed.location(), changed.body)
	}
	rec.take()
	cp := b.get(changed.location()).page(t)
	holds(t, "the changed draft", cp.mainText(), "The requisition is changed.", "Desk", "200.00 EUR", "1,000.00 EUR", "None suggested")

	send := func(p page, verb string) response {
		f := formTo(p, mine+"/"+verb)
		if f == nil {
			t.Fatalf("the %s form: not on the page", verb)
		}
		return b.do(http.MethodPost, mine+"/"+verb, url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")},
			"idempotency_key": {field(f, "idempotency_key")}})
	}
	rec.take()
	submitted := send(cp, "submit")
	if submitted.status != http.StatusSeeOther || !strings.HasPrefix(submitted.location(), mine+"?done=") {
		t.Fatalf("submitted: got %d to %q, want the requisition's page", submitted.status, submitted.location())
	}
	inventoried(t, "POST /purchasing/requisitions/{id}/submit", rec.take())
	sp := b.get(submitted.location()).page(t)
	holds(t, "the submitted requisition", sp.mainText(), "The requisition is submitted")
	if formTo(sp, mine+"/submit") != nil || strings.Contains(sp.mainText(), "Change") && formTo(sp, mine+"/edit") != nil {
		t.Error("a submitted requisition: got its submission offered again")
	}
	rec.take()
	stale := send(cp, "cancel")
	status(t, "a cancellation at the draft's version", stale, http.StatusPreconditionFailed)
	inventoried(t, "POST /purchasing/requisitions/{id}/cancel", rec.take())
	holds(t, "a cancellation at the draft's version", stale.page(t).mainText(), "The requisition was left as it is", "changed since you opened it")
	cancelled := send(sp, "cancel")
	if cancelled.status != http.StatusSeeOther || cancelled.location() != mine+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q, want the requisition's page", cancelled.status, cancelled.location())
	}
	last := b.get(cancelled.location()).page(t)
	holds(t, "the cancelled requisition", last.mainText(), "The requisition is cancelled.", "Cancelled")
	if formTo(last, mine+"/cancel") != nil {
		t.Error("a cancelled requisition: got a decision offered, want none")
	}
	holds(t, "the cancelled tab", b.get("/purchasing/requisitions?status=cancelled").page(t).mainText(), "1,000.00 EUR", "Cancelled")
}

// TestRequisitionsAsOthers: a person who may only read sees the list and
// a requisition without anything to do, and is told on the forms that
// they may not request; a person who may read nothing is told why on
// each page, and the row is not in their navigation.
func TestRequisitionsAsOthers(t *testing.T) {
	t.Parallel()
	s, d := requisitionStack(t)
	viewer := s.as(d.viewer)
	list := viewer.get("/purchasing/requisitions")
	status(t, "the viewer's list", list, http.StatusOK)
	if strings.Contains(list.body, `href="/purchasing/requisitions/new"`) {
		t.Error("the viewer is offered a new requisition")
	}
	doc := viewer.get(requisitionPath(d.approved))
	status(t, "the viewer's requisition", doc, http.StatusOK)
	holds(t, "the viewer's requisition", doc.page(t).mainText(), "Monitor", d.f.Supplier.String())
	for _, not := range []string{"/purchasing/orders/new", "/approvals/", "<form method=\"post\" action=\"/purchasing"} {
		if strings.Contains(doc.body, not) {
			t.Errorf("the viewer's requisition: got %q on it, want nothing to do", not)
		}
	}
	for _, path := range []string{"/purchasing/requisitions/new", requisitionPath(d.approved) + "/edit"} {
		r := viewer.get(path)
		status(t, "the viewer's "+path, r, http.StatusForbidden)
		holds(t, "the viewer's "+path, r.page(t).mainText(), "You cannot raise requisitions")
	}
	outsider := s.as(d.outsider)
	for path, says := range map[string]string{"/purchasing/requisitions": "The requisitions could not be shown",
		requisitionPath(d.pending): "The requisition could not be shown", "/purchasing/requisitions/new": "You cannot raise requisitions"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), says)
		for _, a := range r.page(t).all("a", "erp-sidenav-item") {
			if attrOf(a, "href") == "/purchasing/requisitions" {
				t.Error("the outsider's navigation offers the requisitions")
			}
		}
	}
}
