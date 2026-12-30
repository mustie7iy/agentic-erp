package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// sourcePerms are the permissions the pages of the reads ask for.
var sourcePerms = []string{permReadWorklist, permReadReceivables, permReadDunning, permReadDisputes, permReadSuppliers}

// TestAgentAdminSource: a read with a page leads to it with what the call
// asked for; a read of a partner the session said nothing of on, an input
// that names nothing, a failed call, a write and a page the person may not
// open lead nowhere.
func TestAgentAdminSource(t *testing.T) {
	t.Parallel()
	company, customer, other := uuid.New(), uuid.New(), uuid.New()
	id := func(v uuid.UUID) jx.Raw { return jx.Raw(`"` + v.String() + `"`) }
	inCompany := gen.AgentToolCallInput{"legal_entity_id": id(company)}
	dated := gen.AgentToolCallInput{"legal_entity_id": id(company), "key_date": jx.Raw(`"2026-12-30"`)}
	cases := []struct {
		name, tool string
		input      gen.AgentToolCallInput
		perms      []string
		failed     bool
		label      i18n.Key
		path       string // "": no source
	}{
		{"the worklist", "getCollectionWorklist", dated, sourcePerms, false, i18n.CollectionTitle, "/collections?key_date=2026-12-30&legal_entity_id=" + company.String()},
		{"the aging", "getReceivablesAging", dated, sourcePerms, false, i18n.ReceivableAgingTitle, "/receivables/aging?key_date=2026-12-30&legal_entity_id=" + company.String()},
		{"a customer's open items", "listOpenItems", gen.AgentToolCallInput{"legal_entity_id": id(company), "partner_id": id(customer)}, sourcePerms, false,
			i18n.ReceivableStatementTitle, "/receivables/statement?customer=" + customer.String() + "&legal_entity_id=" + company.String() + "&from=2026-01-01"},
		{"open items of a partner it said nothing on", "listOpenItems", gen.AgentToolCallInput{"partner_id": id(other)}, sourcePerms, false, "", ""},
		{"open items of no partner", "listOpenItems", inCompany, sourcePerms, false, "", ""},
		{"the dunning runs", "listDunningRuns", inCompany, sourcePerms, false, i18n.CollectionDunningTitle, "/dunning?legal_entity_id=" + company.String()},
		{"a run's notices", "listDunningNotices", gen.AgentToolCallInput{"id": id(other)}, sourcePerms, false, i18n.CollectionRunTitle, "/dunning/" + other.String()},
		{"the payments received", "listIncomingPayments", inCompany, sourcePerms, false, i18n.ArReceiptTitle, "/receipts?legal_entity_id=" + company.String()},
		{"a customer's invoices", "listCustomerInvoices", gen.AgentToolCallInput{"legal_entity_id": id(company), "customer_id": id(customer)}, sourcePerms, false,
			i18n.ArInvoiceNav, "/customer-invoices?customer_id=" + customer.String() + "&legal_entity_id=" + company.String()},
		{"the dispute cases", "listDisputeCases", inCompany, sourcePerms, false, i18n.CollectionDisputesTitle, "/disputes?legal_entity_id=" + company.String()},
		{"a customer's open cases", "listDisputeCases", gen.AgentToolCallInput{"legal_entity_id": id(company), "customer_id": id(customer), "status": jx.Raw(`"open"`)},
			sourcePerms, false, i18n.CollectionDisputesTitle, "/disputes?legal_entity_id=" + company.String() + "&status=open"},
		{"a dispute case", "getDisputeCase", gen.AgentToolCallInput{"id": id(other)}, sourcePerms, false, i18n.CollectionCaseTitle, "/disputes/" + other.String()},
		{"a case by no id", "getDisputeCase", gen.AgentToolCallInput{"id": jx.Raw(`"../x"`)}, sourcePerms, false, "", ""},
		{"a case by a number", "getDisputeCase", gen.AgentToolCallInput{"id": jx.Raw(`7`)}, sourcePerms, false, "", ""},
		{"the customer", "getBusinessPartner", gen.AgentToolCallInput{"id": id(customer)}, sourcePerms, false, i18n.ReceivableCustomer, "/customers/" + customer.String()},
		{"a call that failed", "getCollectionWorklist", dated, sourcePerms, true, "", ""},
		{"a write", "createRecommendation", dated, sourcePerms, false, "", ""},
		{"a page the person may not open", "getCollectionWorklist", dated, []string{permReadDisputes}, false, "", ""},
	}
	recs := []gen.Recommendation{{ObjectType: "business_partner", ObjectID: customer, Kind: "send_reminder"},
		{ObjectType: "business_partner", ObjectID: other, Kind: "use_contract_price"}, {ObjectType: "risk", ObjectID: other, Kind: "keep"}}
	for _, c := range cases {
		m := me{permissions: map[string]bool{}}
		for _, p := range c.perms {
			m.permissions[p] = true
		}
		t.Run(c.name, func(t *testing.T) {
			got := agentAdminSource(m, gen.AgentToolCall{Tool: c.tool, Input: c.input, IsError: c.failed, CalledAt: time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)}, agentAdminCustomers(recs))
			switch {
			case c.path == "" && got != nil:
				t.Errorf("got %+v, want no source", *got)
			case c.path != "" && got == nil:
				t.Errorf("got no source, want %s", c.path)
			case got != nil && (got.Path != c.path || got.Label != c.label):
				t.Errorf("got %s %s, want %s %s", got.Label, got.Path, c.label, c.path)
			}
		})
	}
}

// TestAgentAdminPartnerStubbed: a recommendation on a business partner
// says what it advises in words and leads to the customer, or to the
// supplier for a savings agent's kind, not for a person who may not read
// them; the session it was made in links the page of what the agent read.
func TestAgentAdminPartnerStubbed(t *testing.T) {
	t.Parallel()
	as, b := newAgentAdminStub(t)
	as.perms.Store(append([]string{permReadSuppliers, permReadWorklist}, agentAdminPerms...))
	as.open.ObjectType, as.open.Kind = "business_partner", "send_reminder"
	as.accepted.ObjectType, as.accepted.Kind = "business_partner", "use_contract_price"
	as.st.routes["GET /v1/recommendations"] = answerOf(t, &gen.RecommendationPage{Items: []gen.Recommendation{as.open, as.accepted}})
	sessions := as.st.routes["GET /v1/agent-sessions/"]
	as.st.routes["GET /v1/agent-sessions/"] = func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tool-calls") {
			answerOf(t, &gen.AgentToolCallPage{Items: []gen.AgentToolCall{{SessionID: as.done.ID, Seq: 1, Tool: "getCollectionWorklist",
				Input: gen.AgentToolCallInput{"legal_entity_id": jx.Raw(`"` + as.other.String() + `"`)}, CalledAt: as.done.StartedAt}}})(w, r)
			return
		}
		sessions(w, r)
	}
	open := "/recommendations/" + as.open.ID.String()
	customer := `href="/customers/` + as.open.ObjectID.String() + `"`
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"on a customer": {open, http.StatusOK, []string{"Customer or supplier", "Send a reminder", customer}},
		"on a supplier": {"/recommendations/" + as.accepted.ID.String(), http.StatusOK, []string{`href="/suppliers/` + as.accepted.ObjectID.String() + `"`}},
		"its session": {"/agent-sessions/" + as.done.ID.String(), http.StatusOK, []string{"Collection worklist", "getCollectionWorklist",
			`href="/collections?legal_entity_id=` + as.other.String() + `"`, "as they are now"}},
	})
	as.perms.Store(agentAdminPerms)
	if p := b.get(open).page(t); strings.Contains(p.raw, customer) {
		t.Error("no partners' read: got the customer's link, want none")
	}
}
