package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/accessagent"
	"github.com/mustie7iy/agentic-erp/internal/agent"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/bidagent"
	"github.com/mustie7iy/agentic-erp/internal/collectionsagent"
	"github.com/mustie7iy/agentic-erp/internal/controlagent"
	"github.com/mustie7iy/agentic-erp/internal/countagent"
	"github.com/mustie7iy/agentic-erp/internal/creditagent"
	"github.com/mustie7iy/agentic-erp/internal/demandagent"
	"github.com/mustie7iy/agentic-erp/internal/enablementagent"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/integrationagent"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/planningagent"
	"github.com/mustie7iy/agentic-erp/internal/replenishmentagent"
	"github.com/mustie7iy/agentic-erp/internal/riskagent"
	"github.com/mustie7iy/agentic-erp/internal/savingsagent"
	"github.com/mustie7iy/agentic-erp/internal/supportagent"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Askable is the allow-list of agents a person may ask for a run of
// (ADR-0086 §3; product owner, 2026-12-17): the recommending agents of
// ADR-0072 that only read and take plain parameters, by their command's
// name, each with its parameters as its command takes them. Their reads
// are their own packages' declarations, never a second list, and what a
// person asking needs is derived from them and the contract. Left out:
// the configuration, migration and test agents; an agent that writes
// beyond its recommendation (the regulatory and support agents' drafts,
// the controlling agent's repostings, and the agents that propose in
// other contexts: reconcile, close-accruals, close-variances,
// cash-variance, tax-draft); one that reads a file (regulatory-notice);
// and the support and enablement agents' replies, which recommend
// nothing (support-ask, enablement-help). The invoices agent is asked for
// one held invoice (ADR-0086 As built 2026-12-30): a run is settled by its
// one session's end, and the agent starts a session per invoice.
func Askable() (agents.Catalog, error) {
	company := agents.Param{Name: "company", Kind: agents.Company, Required: true}
	return agents.NewCatalog(api.MustOperations(),
		agents.Askable{Name: "invoices", Type: agent.Type, Reads: agent.Reads,
			Params: []agents.Param{{Name: "invoice", Kind: agents.HeldInvoice, Required: true}}},
		agents.Askable{Name: "credit-score", Type: creditagent.Type, Reads: creditagent.Reads,
			Params: []agents.Param{company, {Name: "customer", Kind: agents.ID, Required: true}}},
		agents.Askable{Name: "access-roles", Type: accessagent.Type, Reads: accessagent.Reads,
			Params: []agents.Param{{Name: "role", Kind: agents.Code, Required: true}, {Name: "period", Kind: agents.Period, Required: true}}},
		agents.Askable{Name: "access-sod", Type: accessagent.Type, Reads: accessagent.Reads,
			Params: []agents.Param{{Name: "role", Kind: agents.Code, Required: true}, {Name: "add", Kind: agents.Codes}}},
		agents.Askable{Name: "access-review", Type: accessagent.Type, Reads: accessagent.Reads,
			Params: []agents.Param{{Name: "period", Kind: agents.Period, Required: true}}},
		agents.Askable{Name: "bid-compare", Type: bidagent.Type, Reads: bidagent.Reads,
			Params: []agents.Param{{Name: "rfq", Kind: agents.ID, Required: true}}},
		agents.Askable{Name: "collections", Type: collectionsagent.Type, Reads: collectionsagent.Reads,
			Params: []agents.Param{company, {Name: "key_date", Kind: agents.Date}}},
		agents.Askable{Name: "support-diagnose", Type: supportagent.Type, Reads: supportagent.DiagnoseReads(),
			Params: []agents.Param{{Name: "type", Kind: agents.Code, Required: true}, {Name: "id", Kind: agents.ID, Required: true}}},
		agents.Askable{Name: "integration-monitor", Type: integrationagent.Type, Reads: integrationagent.Reads},
		agents.Askable{Name: "savings", Type: savingsagent.Type, Reads: savingsagent.Reads,
			Params: []agents.Param{company, {Name: "period", Kind: agents.Period}, {Name: "max", Kind: agents.Count}}},
		agents.Askable{Name: "control-monitor", Type: controlagent.Type, Reads: controlagent.Reads,
			Params: []agents.Param{{Name: "process", Kind: agents.Text}}},
		agents.Askable{Name: "risk", Type: riskagent.Type, Reads: riskagent.Reads},
		agents.Askable{Name: "plan", Type: planningagent.Type, Reads: planningagent.Reads,
			Params: []agents.Param{company, {Name: "category", Kind: agents.Code, Required: true}, {Name: "year", Kind: agents.Year, Required: true}}},
		agents.Askable{Name: "replenish", Type: replenishmentagent.Type, Reads: replenishmentagent.Reads,
			Params: []agents.Param{{Name: "run", Kind: agents.ID, Required: true}}},
		agents.Askable{Name: "count-plan", Type: countagent.Type, Reads: countagent.Reads,
			Params: []agents.Param{company, {Name: "plant", Kind: agents.Code, Required: true}}},
		agents.Askable{Name: "demand-forecast", Type: demandagent.Type, Reads: demandagent.Reads,
			Params: []agents.Param{company, {Name: "material", Kind: agents.Code, Required: true}}},
		agents.Askable{Name: "enablement-docs", Type: enablementagent.Type, Reads: enablementagent.Reads,
			Params: []agents.Param{{Name: "process", Kind: agents.Code, Required: true}}},
	)
}

// agentRuns keeps an agent run's Operation (agents.Runs, ADR-0086).
type agentRuns struct{ runOperations }

func (agentRuns) Cancel(ctx context.Context, id uuid.UUID) error {
	_, err := operations.Cancel(ctx, id)
	return err
}

func (agentRuns) Begin(ctx context.Context, id uuid.UUID) error { return operations.Begin(ctx, id) }

// HeldInvoices gives the agents context the supplier invoice a run is
// asked for (agents.HeldInvoices).
type HeldInvoices struct{}

func (HeldInvoices) Invoice(ctx context.Context, id uuid.UUID) (agents.HeldInvoiceState, bool, error) {
	invs, err := payables.Invoices{}.Sources(ctx, []uuid.UUID{id})
	inv, found := invs[id]
	return agents.HeldInvoiceState{Company: inv.LegalEntityID, OnHold: inv.Status == payables.OnHold}, found, err
}

// askableAgents builds the allow-list; a list the contract does not
// match stops the API's construction rather than refusing every request.
var askableAgents = Askable

// agentsEndpoints is the agents context with the allow-list of agents a
// person may ask for.
func agentsEndpoints(cfg Config) (*agents.Endpoints, error) {
	askable, err := askableAgents()
	if err != nil {
		return nil, err
	}
	return &agents.Endpoints{Pages: cfg.Pages, Countries: tenancy.Countries, Certifications: certifications(cfg), Askable: askable,
		RunsPerDay: cfg.AgentRunsPerDay, RunLease: cfg.AgentRunLease, Runs: agentRuns{runOperations{kind: agents.RunKind}}, People: LedgerPeople{}, AgentKind: identity.AgentKind,
		Requesters: identity.Actors{}, Companies: tenancy.Directory{}, HeldInvoices: HeldInvoices{}, Acting: Acting(cfg)}, nil
}

var _ agents.Runs = agentRuns{}
