package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// taxStack is the workspace in front of a configured tenant whose
// company 1000 has two registrations, set in the configuration as a
// tenant sets them (companies[].tax_registrations): GST, quarterly with
// the CRA from January 2026, and VAT, a tax group with company 2000,
// monthly with the FTA from 15 January. Neither company adopted a country
// pack, so the API computes no draft: the pages show its refusal. (A
// return prepared from real tax items is TestTaxReturnAgainstTheAPI's, on
// the fixture's tenant with Canada's pack; TestTaxStubbed shows the
// states that tenant does not reach.)
func taxStack(t *testing.T) *stack {
	t.Helper()
	return newStack(t, stackOptions{permissions: []string{permReadRegistrations, permReadReturns, permPrepareReturns, permFileReturns},
		seed: func(fixture.Env) {},
		extend: func(doc *config.Config) {
			doc.Companies[0].TaxRegistrations = []config.TaxRegistration{
				{Code: "GST", Authority: "CRA", Number: "123456782 RT 0001", ReturnType: "GST34", Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"},
				{Code: "VAT", Authority: "FTA", Number: "100200300045678", ReturnType: "VAT201", Frequency: config.TaxMonthly, FirstPeriodStart: "2026-01-15",
					GroupMembers: []string{"2000"}},
			}
		}})
}

// registrationLinks are the registrations a list links, by their code.
func registrationLinks(p page) map[string]string {
	out := map[string]string{}
	walk(p.doc, func(n *html.Node) {
		if href := attrOf(n, "href"); n.Data == "a" && strings.HasPrefix(href, "/tax/registrations/") {
			out[text(n)] = href
		}
	})
	return out
}

// TestTaxAgainstTheAPI: the registrations the configuration set up are
// listed as the API gives them, the number by its last four characters
// alone, and filtered by authority and company; a registration's page
// lists its periods from its first, each linked to its draft, and says
// that no return is prepared; a draft the API does not compute, and its
// preparation, are refused in the person's words; a return the API does
// not know is not found. Every page calls only the operations its
// route's inventory lists.
func TestTaxAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s := taxStack(t)
	b := s.browser()
	b.signIn()
	token := b.csrf()
	rec := recordCalls(t, s)

	l := b.get("/tax").page(t)
	inventoried(t, "GET /tax", rec.take())
	holds(t, "the list", l.mainText(), "GST 1000", "CRA 0001 GST34 Quarterly 2026-01-01 – Active", "VAT 1000", "2000 FTA 5678 VAT201 Monthly 2026-01-15 – Active")
	for _, secret := range []string{"123456782", "1002003000"} {
		if strings.Contains(l.raw, secret) {
			t.Errorf("the list: got the registration number's %q, want its last four characters alone", secret)
		}
	}
	links := registrationLinks(l)
	if len(links) != 2 || links["GST"] == "" {
		t.Fatalf("the list: got the links %v, want the two registrations'", links)
	}
	cra := b.get("/tax?authority=CRA&legal_entity_id=" + s.f.US.String()).page(t)
	if got := registrationLinks(cra); len(got) != 1 || got["GST"] != links["GST"] {
		t.Errorf("the CRA's registrations of company 1000: got %v, want GST alone", got)
	}
	if got := registrationLinks(b.get("/tax?legal_entity_id=" + s.f.DE.String()).page(t)); len(got) != 1 || got["VAT"] == "" {
		t.Errorf("the registrations covering company 2000: got %v, want the group's alone", got)
	}

	reg := links["GST"]
	rec.take()
	rp := b.get(reg).page(t)
	inventoried(t, "GET /tax/registrations/{id}", rec.take())
	holds(t, "the registration", rp.mainText(), "Tax registration GST", "Periods starting on or before", "2026-04-01 2026-06-30 2026-01-01 2026-03-31",
		"No return has been prepared for this registration")
	draft := reg + "/draft?period_start=2026-01-01"
	if !strings.Contains(rp.raw, `href="`+draft+`"`) {
		t.Errorf("the registration: no link to its first period's draft %s", draft)
	}

	d := b.get(draft)
	inventoried(t, "GET /tax/registrations/{id}/draft", rec.take())
	status(t, "a draft without a country pack", d, http.StatusConflict)
	holds(t, "a draft without a country pack", d.page(t).mainText(), "The draft return could not be shown",
		"The company's country pack does not define this return.", "tax.return_undefined")
	status(t, "a day that starts no period", b.get(reg+"/draft?period_start=2026-01-02"), http.StatusUnprocessableEntity)

	rec.take()
	p := b.do(http.MethodPost, reg+"/prepare", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "period_start": {"2026-01-01"}})
	inventoried(t, "POST /tax/registrations/{id}/prepare", rec.take())
	status(t, "a preparation without a country pack", p, http.StatusConflict)
	holds(t, "a preparation without a country pack", p.page(t).mainText(), "The return was not prepared", "The company's country pack does not define this return.")

	unknown := taxReturnPath(uuid.New())
	status(t, "a return the API does not know", b.get(unknown), http.StatusNotFound)
	inventoried(t, "GET /tax/returns/{id}", rec.take())
	for verb, fields := range map[string]url.Values{
		"file":     {"confirmation_number": {"CRA-1"}, "filed_on": {"2026-04-20"}},
		"withdraw": {"comment": {"Prepared too early"}},
	} {
		fields.Set("csrf_token", token)
		fields.Set("if_match", `"1"`)
		fields.Set("idempotency_key", uuid.NewString())
		status(t, verb+" on a return the API does not know", b.do(http.MethodPost, unknown+"/"+verb, fields), http.StatusNotFound)
		inventoried(t, "POST /tax/returns/{id}/"+verb, rec.take())
	}
	status(t, "a registration the API does not know", b.get(registrationPath(uuid.New())), http.StatusNotFound)
}

// TestTaxNavigation: the Tax row is a link for a person who may read
// registrations, and the list marks it current.
func TestTaxNavigation(t *testing.T) {
	t.Parallel()
	s := taxStack(t)
	b := s.browser()
	b.signIn()
	current := ""
	walk(b.get("/tax").page(t).doc, func(n *html.Node) {
		if n.Data == "a" && attrOf(n, "href") == "/tax" && attrOf(n, "aria-current") == "page" {
			current = text(n)
		}
	})
	if current != "Tax" {
		t.Errorf("the navigation on /tax: got the current row %q, want Tax", current)
	}
}

// TestTaxReturnAgainstTheAPI: a return the API prepared from real tax
// items, on the fixture's tenant whose company 3000 adopted Canada's pack
// and sold for CAD 2,000.00 with GST of 100.00 in January 2026: the
// registration's page lists the approved return, whose page shows the
// lines the API computed, not zero; its approval request leads back to
// it; the accountant records its filing through the workspace. Every
// page calls only the operations its route's inventory lists.
func TestTaxReturnAgainstTheAPI(t *testing.T) {
	t.Parallel()
	var f fixture.Env
	var accountant pgtest.Actor
	var registration, ret uuid.UUID
	s := newStack(t, stackOptions{permissions: fixture.TaxPermissions, companies: []fixture.Company{fixture.MapleCompany}, extend: fixture.TaxFiling,
		seed: func(env fixture.Env) {
			f, accountant = env, env.Person(t, "accountant")
			f.TaxSale(t)
			registration, ret = f.TaxReturn(t, accountant, true)
		}})
	b := s.as(accountant)
	rec := recordCalls(t, s)
	p := b.get("/tax/registrations/" + registration.String()).page(t)
	inventoried(t, "GET /tax/registrations/{id}", rec.take())
	if !linked(p, taxReturnPath(ret)) {
		t.Fatalf("the registration: no link to the return %s: %s", taxReturnPath(ret), p.mainText())
	}
	p = b.get(taxReturnPath(ret)).page(t)
	inventoried(t, "GET /tax/returns/{id}", rec.take())
	holds(t, "the return", p.mainText(), "Tax return GSTHST Approved", "Return's name GST/HST return (GST34 lines)", "Period starts 2026-01-01",
		"Country pack CA 2026.6", "Tax items 1", "Prepared by accountant", "Approved by approver1",
		"101 Sales and other revenue, zero-rated and exempt supplies included, without the GST/HST Sum of tax items 2,000.00 CAD 0.00 CAD 2,000.00 CAD 1",
		"103 GST/HST collected or collectible Sum of tax items 100.00 CAD 0.00 CAD 100.00 CAD 1",
		"109 Net tax: line 105 less line 108 Computed from other boxes 100.00 CAD", "Record as filed")

	// The return's approval request leads back to the return's page
	// (approval_object.go): the approver, who decided it, reads both.
	var request uuid.UUID
	pgtest.Scan(t, `SELECT id FROM workflow.approval_request WHERE tenant_id = $1 AND object_id = $2`, []any{f.Tenant.ID, ret}, &request)
	approver := s.browser()
	approver.signIn()
	section := approver.get(requestPath(request)).page(t).objects()[0]
	holds(t, "the request's object", text(section), "Title GST/HST return (GST34 lines)", "Tax registration GSTHST", "Items 1", "Open the tax return")
	link := page{t: t, doc: section}.cardLink(section)
	if link == nil || attrOf(link, "href") != taxReturnPath(ret) {
		t.Fatalf("the request's link: got %v, want %s", link, taxReturnPath(ret))
	}
	status(t, "the return from its request", approver.get(attrOf(link, "href")), http.StatusOK)

	rec.take()
	action := taxReturnPath(ret) + "/file"
	r := postForm(b, p.form(action), action, url.Values{ui.FieldConfirmation: {"CRA-2026-0420-00042"}, ui.FieldFiledOn: {"2026-04-20"}})
	inventoried(t, "POST /tax/returns/{id}/file", rec.take())
	if r.status != http.StatusSeeOther || r.location() != taxReturnPath(ret)+"?done=filed" {
		t.Fatalf("the filing: got %d to %q, want 303 to the return: %s", r.status, r.location(), r.body)
	}
	filed := b.get(r.location()).page(t)
	holds(t, "the return filed", filed.mainText(), "The return is recorded as filed.", "Tax return GSTHST Filed",
		"Authority's confirmation number CRA-2026-0420-00042", "2026-04-20")
	if got := formsTo(filed, taxReturnPath(ret)+"/"); len(got) != 0 {
		t.Errorf("the return filed: got the actions %v, want none", got)
	}
}
