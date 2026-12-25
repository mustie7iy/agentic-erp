package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
)

// dunningMail is collections with its run confirmed, Southwind's dunning
// address (ap@southwind.example) and a second customer, Eastwind, without
// one (lane scrdun): the letters, the e-mails and the addresses.
type dunningMail struct {
	collections
	notice   string // Southwind's notice of the run
	eastwind uuid.UUID
}

func newDunningMail(t *testing.T) dunningMail {
	t.Helper()
	// partner.supplier.read: the business partners' read, by which the new
	// address's form looks up the customer typed.
	s := dunningMail{collections: newCollections(t, "partner.supplier.read")}
	f := s.f
	s.eastwind = f.Customer(t, "BP70000002", "Eastwind")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
			created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, s.eastwind, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	// Through the API as the stack's own provider signs its people in: the
	// fixture's no longer does once the stack is built.
	api := "/v1/dunning-runs/" + s.run.String()
	apiSend(t, s.stack, s.ten.Human, http.StatusOK, api+":confirm", "", versionOf(t, s.stack, s.ten.Human, api))
	apiSend(t, s.stack, s.ten.Human, http.StatusCreated, "/v1/dunning-recipients", fmt.Sprintf(
		`{"legal_entity_id": %q, "customer_id": %q, "email": "ap@southwind.example"}`, f.DE, s.customer), "")
	notices := apiItems(t, s.stack, s.ten.Human, "/v1/dunning-runs/"+s.run.String()+"/notices")
	if len(notices) != 1 {
		t.Fatalf("the run's notices: got %d, want Southwind's", len(notices))
	}
	s.notice = fmt.Sprint(notices[0]["id"])
	return s
}

// mailServer gives the tenant an active e-mail connector, as an
// administrator's connector form does: a send then queues, and nothing
// here dials it.
func (s dunningMail) mailServer(t *testing.T) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'email', 'Acme mail', jsonb_build_object('host', 'smtp.acme.example', 'port', 587, 'security', 'starttls',
			'username', 'dunning@acme.example', 'from_address', 'dunning@acme.example', 'from_name', 'Acme GmbH'), $3, 'active', $4, $4)`,
		s.f.Tenant.ID, uuid.Must(uuid.NewV7()), vaulttest.TenantRef(s.f.Tenant.ID, "smtp"), s.f.Tenant.Human.ID)
}

// recipientChange is the change's form of the customer's address, as the
// addresses' list links it.
func (s dunningMail) recipientChange(t *testing.T, customer uuid.UUID) string {
	t.Helper()
	named := "customer_id=" + customer.String() + "&legal_entity_id=" + s.f.DE.String()
	held := apiItems(t, s.stack, s.ten.Human, "/v1/dunning-recipients?"+named)
	if len(held) != 1 {
		t.Fatalf("the customer's dunning address: got %d, want one", len(held))
	}
	return fmt.Sprintf("/dunning-recipients/%v/change?%s", held[0]["id"], named)
}

// checkDunningMailPages checks the confirmed run with its send, a
// notice's letter, the run's e-mails, the addresses, the new address's
// form and an address's change, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkDunningMailPages(t *testing.T, s dunningMail, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	run := "/dunning/" + s.run.String()
	paths := []string{run, run + "/notices/" + s.notice + "/letter", run + "/emails", run + "/emails?status=no_address", "/dunning-recipients",
		"/dunning-recipients?legal_entity_id=" + s.f.DE.String(), "/dunning-recipients/new", s.recipientChange(t, s.customer)}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestDunningMailInTheBrowser: the letters', e-mails' and addresses'
// pages in English and French.
func TestDunningMailInTheBrowser(t *testing.T) {
	checkDunningMailPages(t, newDunningMail(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestDunningMailInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestDunningMailInPseudoLocalesInTheBrowser(t *testing.T) {
	checkDunningMailPages(t, newDunningMail(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRoundTripsOfDunningMail: an address added for Eastwind (refused
// first without one), Southwind's changed (refused first for one too
// short), and the confirmed run sent: refused first while the tenant has
// no mail server, said on the run's page with nothing queued, then
// answered with what the API counts of it, Southwind's notice waiting to
// go to its changed address. The letter reads as the API writes it.
func TestRoundTripsOfDunningMail(t *testing.T) {
	endToEnd(t)
	s := newDunningMail(t)
	v := visiting(t, s.stack)
	de := s.f.DE.String()
	addresses := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, a := range apiItems(t, s.stack, s.ten.Human, "/v1/dunning-recipients?legal_entity_id="+de) {
			out = append(out, fmt.Sprintf("%v %v v%v", a["customer_number"], a["email"], a["version"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /dunning-recipients/new", page: "/dunning-recipients/new?legal_entity_id=" + de, form: "recipient",
		wrong: map[string]string{"legal_entity_id": de, "customer": "BP70000002", "email": ""}, field: "email",
		right: map[string]string{"email": "pay@eastwind.example"},
		read:  addresses, want: "BP70000001 ap@southwind.example v1,BP70000002 pay@eastwind.example v1", done: "The address is added.",
		shown: []string{"BP70000002", "pay@eastwind.example"}, list: "/dunning-recipients", listed: []string{"pay@eastwind.example"}})
	roundTrip(t, v, trip{route: "POST /dunning-recipients/{id}/change", page: s.recipientChange(t, s.customer), form: "recipient",
		wrong: map[string]string{"email": "a@"}, field: "email", right: map[string]string{"email": "billing@southwind.example"},
		read: addresses, want: "BP70000001 billing@southwind.example v2,BP70000002 pay@eastwind.example v1", done: "The address is changed.",
		shown: []string{"billing@southwind.example"}, list: "/dunning-recipients?legal_entity_id=" + de})

	run := "/dunning/" + s.run.String()
	emails := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, e := range apiItems(t, s.stack, s.ten.Human, "/v1/dunning-runs/"+s.run.String()+"/emails") {
			out = append(out, fmt.Sprintf("%v %v %v", e["customer_number"], e["status"], e["recipient"]))
		}
		return strings.Join(out, ",")
	}
	before := emails(t)
	refused := formOf(t, v.get(run), "run-send").submit(v, nil)
	if refused.status != http.StatusConflict {
		t.Fatalf("a send without a mail server: got %d, want 409 on the run's page (%s)", refused.status, mainText(refused))
	}
	for _, want := range []string{"The e-mails were not sent", "no active e-mail connector", "Send the e-mails"} {
		if !strings.Contains(mainText(refused), want) {
			t.Errorf("a send without a mail server: the run's page does not say %q (%s)", want, mainText(refused))
		}
	}
	if got := emails(t); got != before {
		t.Errorf("a send refused: the API holds %q, want %q as before (nothing queued)", got, before)
	}
	s.mailServer(t)
	roundTrip(t, v, trip{route: "POST /dunning/{id}/send", page: run, form: "run-send", answered: true,
		read: emails, want: "BP70000001 pending billing@southwind.example", done: "The run's notices are queued for e-mail",
		shown: []string{"Queued by this send", "Waiting to go"}, list: run + "/emails?status=pending",
		listed: []string{"BP70000001", "billing@southwind.example", "Waiting to go"}})

	code, letter := apiRead(t, s.stack, s.ten.Human, "/v1/dunning-runs/"+s.run.String()+"/notices/"+s.notice+"/letter")
	if code != http.StatusOK {
		t.Fatalf("the letter through the API: got %d", code)
	}
	shows(t, v.get(run+"/notices/"+s.notice+"/letter"), fmt.Sprint(letter["subject"]), "BP70000001")
}
