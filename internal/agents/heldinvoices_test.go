package agents_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// invoiceDesk is a configured tenant whose person may ask the exceptions
// agent about a held invoice, hold and release invoices, and whose agent
// is of the exceptions agent's type.
func invoiceDesk(t *testing.T) (fixture.Env, apitest.Client) {
	t.Helper()
	perms := slices.Concat(base, runner, askable(t)["invoices"].Requires(), []string{"payables.invoice.capture", "payables.invoice.hold"})
	slices.Sort(perms)
	f := fixture.New(t, slices.Compact(perms)...)
	machine := f.As(f.Tenant.Agent)
	typed(t, machine, "ap_exceptions")
	return f, machine
}

// heldInvoice is an invoice of company 2000 a person put on hold.
func heldInvoice(t *testing.T, f fixture.Env, ref string) string {
	t.Helper()
	id := f.SupplierInvoice(t, f.Vendor, ref, "119.00", "19.00", f.AccountItem(t, "Fees", "100.00")).String()
	f.Must(200, "POST", "/v1/supplier-invoices/"+id+":hold", `{"reason": "The price differs"}`, `"1"`)
	return id
}

func about(invoice string) string {
	return fmt.Sprintf(`{"agent": "invoices", "parameters": {"invoice": %q}}`, invoice)
}

// notOf leaves the person access to a company other than the invoices'.
func notOf(t *testing.T, f fixture.Env) {
	t.Helper()
	pgtest.Exec(t, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, f.Tenant.Human.ID)
}

// TestAgentRunAboutAnInvoice: a person asks the exceptions agent about
// one held supplier invoice; its run is one session, which settles it. An
// invoice that does not exist or is of a company they may not act in, the
// two alike, one not on hold and one a recommendation is open on are
// refused, each with its code, and queue nothing; the recommendation
// decided, the agent may be asked again.
func TestAgentRunAboutAnInvoice(t *testing.T) {
	f, machine := invoiceDesk(t)
	invoice := heldInvoice(t, f, "H-1")
	path, op := requested(t, f.Client, about(invoice))
	run, _ := machine.Must(200, "POST", path+":claim", "", `"1"`)
	s, _ := machine.Must(201, "POST", "/v1/agent-sessions", fmt.Sprintf(`{"purpose": "Investigate", "model": "m", "run_id": %q}`, run["id"]), "")
	session := apitest.String(t, s, "id")
	rec, _ := machine.Must(201, "POST", "/v1/recommendations", fmt.Sprintf(`{"session_id": %q, "object_type": "supplier_invoice", "object_id": %q,
		"kind": "other", "content": "Look at the price."}`, session, invoice), "")
	machine.Must(200, "POST", "/v1/agent-sessions/"+session+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, "*")
	status(t, f.Client, path, agents.Completed)
	status(t, f.Client, "/v1/operations/"+apitest.String(t, op, "id"), "succeeded")

	parked := f.SupplierInvoice(t, f.Vendor, "P-1", "119.00", "19.00", f.AccountItem(t, "Fees", "100.00")).String()
	refused := func(name, id, code string) {
		t.Run(name, func(t *testing.T) {
			p := f.In(t).Problem(422, "agents.invalid_parameters", "POST", runs, about(id), "")
			if got := fieldsOf(p); got != "parameters.invoice:"+code {
				t.Errorf("field errors: got %s, want parameters.invoice:%s", got, code)
			}
		})
	}
	refused("a recommendation open", invoice, "recommendation_open")
	refused("not on hold", parked, "not_on_hold")
	refused("no invoice", uuid.NewString(), "unknown")
	refused("no id", "5100000001", "invalid")
	f.Must(200, "POST", "/v1/recommendations/"+apitest.String(t, rec, "id")+":decide", `{"outcome": "accepted"}`, `"1"`)
	again, _ := requested(t, f.Client, about(invoice))
	f.Must(200, "POST", again+":cancel", "", `"1"`)
	notOf(t, f)
	refused("another company's", invoice, "unknown")
	if n := count(t, f.Tenant, `SELECT count(*) FROM agents.run WHERE tenant_id = $1`); n != 2 {
		t.Errorf("runs: got %d, want the two asked for", n)
	}
}

// TestAgentRunAboutAnInvoiceRefusedAtClaim: the claim checks the invoice
// again, and refuses a run queued without one, which the agent would
// take as every held invoice.
func TestAgentRunAboutAnInvoiceRefusedAtClaim(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, f fixture.Env, invoice string){
		"no longer on hold": func(t *testing.T, f fixture.Env, invoice string) {
			t.Helper()
			f.In(t).Must(200, "POST", "/v1/supplier-invoices/"+invoice+":cancel", `{"reason": "Entered twice"}`, "*")
		},
		"a recommendation made meanwhile": func(t *testing.T, f fixture.Env, invoice string) {
			t.Helper()
			f.Recommend(t, uuid.MustParse(invoice), "other", "Look at the price.")
		},
		"the company's access ended": func(t *testing.T, f fixture.Env, _ string) {
			t.Helper()
			notOf(t, f)
		},
		"queued without an invoice": func(t *testing.T, f fixture.Env, _ string) {
			t.Helper()
			pgtest.Exec(t, `UPDATE agents.run SET parameters = '{}', version = version + 1 WHERE tenant_id = $1`, f.Tenant.ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, machine := invoiceDesk(t)
			invoice := heldInvoice(t, f, "H-1")
			path, _ := requested(t, f.In(t), about(invoice))
			change(t, f, invoice)
			got, _ := machine.In(t).Must(200, "POST", path+":claim", "", "*")
			if got["status"] != agents.Refused || got["reason_code"] != "agents.invalid_parameters" {
				t.Errorf("claimed: got %v (%v: %v), want refused with agents.invalid_parameters", got["status"], got["reason_code"], got["reason"])
			}
		})
	}
}

// TestAgentRunAboutAnInvoiceDatabaseFailures: every statement of asking
// about an invoice and of claiming the run failing in turn fails the
// request.
func TestAgentRunAboutAnInvoiceDatabaseFailures(t *testing.T) {
	f, machine := invoiceDesk(t)
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Askable: askable(t), RunsPerDay: 1000, Runs: runOperations{}, People: app.LedgerPeople{},
		AgentKind: identity.AgentKind, Requesters: identity.Actors{}, Companies: tenancy.Directory{}, HeldInvoices: app.HeldInvoices{}, RunLease: time.Minute}
	invoice := heldInvoice(t, f, "H-1")
	apitest.EveryFailure(t, f.Tenant, f.Tenant.Human, "request", func(ctx context.Context) error {
		_, err := h.RequestAgentRun(ctx, &gen.AgentRunRequest{Agent: "invoices", Parameters: gen.NewOptAgentRunParameters(gen.AgentRunParameters{"invoice": invoice})},
			gen.RequestAgentRunParams{})
		return err
	})
	path, _ := requested(t, f.Client, about(invoice))
	id := uuid.MustParse(strings.TrimPrefix(path, runs+"/"))
	apitest.EveryFailure(t, f.Tenant, machine.As, "claim", func(ctx context.Context) error {
		_, err := h.ClaimAgentRun(ctx, gen.ClaimAgentRunParams{ID: id, IfMatch: "*"})
		return err
	})
}
