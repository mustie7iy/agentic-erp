package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Ask an agent (ADR-0086; product owner 2026-12-16 and 2026-12-17; batch
// 129, lane askscreen): the runs people asked for, the form that asks an
// agent for one, and a run's page with its cancellation by the person who
// asked. This file is the lane's: its routes, its inventory and the
// agents a person may ask for with their parameters; the list and the
// run's page are in agentruns_pages.go, the form in agentruns_form.go.
// agents.go's agentRoutes and operations.go's Screens take them in.
//
// The workspace runs no agent (ADR-0052): asking queues the run, which
// waits for the agents' runner, an operators' process that runs the agent
// with the agent's own token. Until a runner takes it a run stays queued,
// and the page says so. Every status the API gives is shown, the ones the
// workspace knows in their words and any other as the API wrote it.
//
// Runs are read by agents.session.read (permReadRecommendations); asking
// and cancelling need agents.run.request, both people's alone (x-agent:
// false), and asking needs every permission the agent's tools read with,
// which only the API knows and names when it refuses.

// permAgentRunRequest is the x-permission of asking for a run and of
// cancelling one.
const permAgentRunRequest = "agents.run.request"

// The lane's operations.
var (
	opAgentRun       = Operation{ID: "getAgentRun", HiddenBy: permReadRecommendations}
	opAgentRuns      = Operation{ID: "listAgentRuns", HiddenBy: permReadRecommendations}
	opAgentRunAsk    = Operation{ID: "requestAgentRun", HiddenBy: permAgentRunRequest, HumanOnly: true}
	opAgentRunCancel = Operation{ID: "cancelAgentRun", HiddenBy: permAgentRunRequest, HumanOnly: true}
)

// agentRunRoutes routes the lane's pages; agents.go's agentRoutes calls it.
func (s *Server) agentRunRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.AgentRunsPath, s.signedIn(s.agentRunList))
	route("GET "+ui.NewAgentRunPath, s.signedIn(s.agentRunNew))
	route("POST "+ui.NewAgentRunPath, s.signedIn(s.csrf(s.agentRunAsk)))
	route("GET "+ui.AgentRunsPath+"/{id}", s.signedIn(s.agentRunDocument))
	route("POST "+ui.AgentRunsPath+"/{id}/"+ui.AgentRunCancel, s.signedIn(s.csrf(s.agentRunCancel)))
}

// agentRunScreens are the operations each of the lane's routes calls, by
// its pattern; operations.go's Screens takes them in. A refused request
// whose agent already has a run queued looks that run up, to link it. A
// run's page reads the recommendations of the run's session (ADR-0086
// S2) when it has one.
var agentRunScreens = map[string][]Operation{
	"GET /agent-runs":              {opMe, opAgentRuns},
	"GET /agent-runs/new":          {opMe, opPickList},
	"POST /agent-runs/new":         {opAgentRunAsk, opMe, opAgentRuns, opPickList},
	"GET /agent-runs/{id}":         {opMe, opAgentRun, opAgentAdminRecs},
	"POST /agent-runs/{id}/cancel": {opAgentRunCancel, opMe, opAgentRun, opAgentAdminRecs},
}

// agentRunPageSize is how many runs a page of the list shows.
const agentRunPageSize = 25

// The runs' status tabs in order, every status first (the list's
// default), then a run's life as ADR-0086 S2 gives it; the statuses the
// workspace has words for, and the notices of what was just done.
var (
	agentRunViews    = []string{"", "queued", "claimed", "running", "completed", "failed", "refused", "cancelled"}
	agentRunStatuses = map[string]i18n.Key{"queued": i18n.AgentRunStatusQueued, "claimed": i18n.AgentRunStatusClaimed,
		"running": i18n.AgentRunStatusRunning, "completed": i18n.AgentRunStatusCompleted, "failed": i18n.AgentRunStatusFailed,
		"refused": i18n.AgentRunStatusRefused, "cancelled": i18n.AgentRunStatusCancelled}
	agentRunDone = map[string]i18n.Key{"asked": i18n.AgentRunDoneAsked, "cancelled": i18n.AgentRunDoneCancelled}
)

// agentRunReasons are the words of why a run failed or was refused, by
// the API's reason_code (an open enumeration): a code without words here
// is said by the API's own reason alone.
var agentRunReasons = map[string]i18n.Key{
	"agents.runner_lost":          i18n.AgentRunReasonLost,
	"agents.runner_failed":        i18n.AgentRunReasonRunnerFailed,
	"agents.session_failed":       i18n.AgentRunReasonSessionFailed,
	"agents.session_refused":      i18n.AgentRunReasonSessionRefused,
	"identity.principal_blocked":  i18n.AgentRunReasonBlocked,
	"identity.permission_missing": i18n.AgentRunReasonMissing,
	"agents.invalid_parameters":   i18n.AgentRunReasonInvalid,
}

// agentRunKind is what a parameter's value is, as the API holds it to
// (agents.ParamKind, ADR-0086 §3).
type agentRunKind int

const (
	runCode agentRunKind = iota
	runID
	runDate
	runPeriod
	runYear
	runCount
	runCodes
	runText
	// runOfCompany is a company's code: a code the API also holds to the
	// companies the person asking may act in (ADR-0086 S2).
	runOfCompany
	// runHeldInvoice is the id of a supplier invoice the API also holds
	// to being on hold with no open recommendation.
	runHeldInvoice
)

// agentRunParam is a parameter an agent takes: its name, its kind,
// whether the agent needs it, and its help where the kind's says too
// little.
type agentRunParam struct {
	name     string
	kind     agentRunKind
	required bool
	help     i18n.Key
}

// askable is an agent a person may ask for: its command's name, its words
// and what it does, and its parameters in the order the form asks them.
type askable struct {
	name        string
	label, lead i18n.Key
	params      []agentRunParam
}

// The parameters several agents share.
var (
	runCompany = agentRunParam{name: "company", kind: runOfCompany, required: true, help: i18n.AgentRunHelpCompany}
	runPeriodP = agentRunParam{name: "period", kind: runPeriod, required: true}
)

// exceptionsAgent is the agent that looks into one held supplier invoice,
// runInvoice its parameter; an invoice's page asks for it by both.
const (
	exceptionsAgent = "invoices"
	runInvoice      = "invoice"
)

// exceptionsReads are the permissions the exceptions agent's tools read
// with, which asking for it needs beside permAgentRunRequest: what an
// invoice's page offers the agent by. The API decides each request;
// TestExceptionsReadsAreTheAPIs holds the list to what it requires.
var exceptionsReads = []string{permReadSuppliers, permReadInvoices, permReadOrders, permReadReceipts}

// mayAskAboutInvoice says whether the person may ask the exceptions agent
// to look into an invoice; its page asks besides that the invoice's
// recommendations were read, which the run's page needs too.
func (m me) mayAskAboutInvoice() bool {
	return m.may(permAgentRunRequest) && !slices.ContainsFunc(exceptionsReads, func(perm string) bool { return !m.may(perm) })
}

// askableAgents are the agents a person may ask for, the API's allow-list
// (app.Askable), which TestAskableAgentsAreTheAPIs holds this list to:
// the same agents with the same parameters, kinds and requirements. The
// workspace may not import the API's packages (ADR-0052 §7) and the API
// lists them for no client yet, so the list is kept here, in the order a
// person looks for them: finance, purchasing, stock, controlling, access,
// controls and risks, support and integration.
var askableAgents = []askable{
	{"credit-score", i18n.AgentRunAgentLimit, i18n.AgentRunLeadLimit, []agentRunParam{runCompany,
		{name: "customer", kind: runID, required: true, help: i18n.AgentRunHelpCustomer}}},
	{exceptionsAgent, i18n.AgentRunAgentInvoices, i18n.AgentRunLeadInvoices, []agentRunParam{{name: runInvoice, kind: runHeldInvoice, required: true,
		help: i18n.AgentRunHelpInvoice}}},
	{"collections", i18n.AgentRunAgentCollections, i18n.AgentRunLeadCollections, []agentRunParam{runCompany,
		{name: "key_date", kind: runDate, help: i18n.AgentRunHelpKeyDate}}},
	{"bid-compare", i18n.AgentRunAgentBids, i18n.AgentRunLeadBids, []agentRunParam{{name: "rfq", kind: runID, required: true, help: i18n.AgentRunHelpRfq}}},
	{"savings", i18n.AgentRunAgentSavings, i18n.AgentRunLeadSavings, []agentRunParam{runCompany, {name: "period", kind: runPeriod},
		{name: "max", kind: runCount}}},
	{"replenish", i18n.AgentRunAgentReplenish, i18n.AgentRunLeadReplenish, []agentRunParam{{name: "run", kind: runID, required: true,
		help: i18n.AgentRunHelpRun}}},
	{"count-plan", i18n.AgentRunAgentCount, i18n.AgentRunLeadCount, []agentRunParam{runCompany, {name: "plant", kind: runCode, required: true,
		help: i18n.AgentRunHelpPlant}}},
	{"demand-forecast", i18n.AgentRunAgentDemand, i18n.AgentRunLeadDemand, []agentRunParam{runCompany, {name: "material", kind: runCode,
		required: true, help: i18n.AgentRunHelpMaterial}}},
	{"plan", i18n.AgentRunAgentPlan, i18n.AgentRunLeadPlan, []agentRunParam{runCompany, {name: "category", kind: runCode, required: true,
		help: i18n.AgentRunHelpCategory}, {name: "year", kind: runYear, required: true}}},
	{"access-roles", i18n.AgentRunAgentRoles, i18n.AgentRunLeadRoles, []agentRunParam{{name: "role", kind: runCode, required: true,
		help: i18n.AgentRunHelpRole}, runPeriodP}},
	{"access-sod", i18n.AgentRunAgentSod, i18n.AgentRunLeadSod, []agentRunParam{{name: "role", kind: runCode, required: true,
		help: i18n.AgentRunHelpRole}, {name: "add", kind: runCodes, help: i18n.AgentRunHelpAdd}}},
	{"access-review", i18n.AgentRunAgentReview, i18n.AgentRunLeadReview, []agentRunParam{runPeriodP}},
	{"control-monitor", i18n.AgentRunAgentControls, i18n.AgentRunLeadControls, []agentRunParam{{name: "process", kind: runText,
		help: i18n.AgentRunHelpControlProcess}}},
	{"risk", i18n.AgentRunAgentRisk, i18n.AgentRunLeadRisk, nil},
	{"support-diagnose", i18n.AgentRunAgentDiagnose, i18n.AgentRunLeadDiagnose, []agentRunParam{{name: "type", kind: runCode, required: true,
		help: i18n.AgentRunHelpType}, {name: "id", kind: runID, required: true, help: i18n.AgentRunHelpDocument}}},
	{"integration-monitor", i18n.AgentRunAgentIntegration, i18n.AgentRunLeadIntegration, nil},
	{"enablement-docs", i18n.AgentRunAgentDocs, i18n.AgentRunLeadDocs, []agentRunParam{{name: "process", kind: runCode, required: true,
		help: i18n.AgentRunHelpDocsProcess}}},
}

// agentRunParamLabels are the parameters' words, by name.
var agentRunParamLabels = map[string]i18n.Key{
	"company": i18n.AgentRunParamCompany, "customer": i18n.AgentRunParamCustomer, "key_date": i18n.AgentRunParamKeyDate,
	"rfq": i18n.AgentRunParamRfq, "period": i18n.AgentRunParamPeriod, "max": i18n.AgentRunParamMax, "run": i18n.AgentRunParamRun,
	"plant": i18n.AgentRunParamPlant, "material": i18n.AgentRunParamMaterial, "category": i18n.AgentRunParamCategory,
	"year": i18n.AgentRunParamYear, "role": i18n.AgentRunParamRole, "add": i18n.AgentRunParamAdd, "process": i18n.AgentRunParamProcess,
	"type": i18n.AgentRunParamType, "id": i18n.AgentRunParamDocument, runInvoice: i18n.AgentRunParamInvoice,
}

// agentRunKinds are each kind's field, its help (none for a day, which the
// browser's own picker explains) and the words of a value not of it.
var agentRunKinds = map[agentRunKind]struct {
	field         string
	help, invalid i18n.Key
}{
	runCode:      {ui.AgentRunCode, i18n.AgentRunHelpCodeKind, i18n.AgentRunInvalidCode},
	runID:        {ui.AgentRunCode, i18n.AgentRunHelpIDKind, i18n.AgentRunInvalidID},
	runDate:      {ui.AgentRunDate, "", i18n.AgentRunInvalidDate},
	runPeriod:    {ui.AgentRunDate, "", i18n.AgentRunInvalidPeriod},
	runYear:      {ui.AgentRunNumber, i18n.AgentRunHelpYear, i18n.AgentRunInvalidYear},
	runCount:     {ui.AgentRunNumber, i18n.AgentRunHelpCount, i18n.AgentRunInvalidCount},
	runCodes:     {ui.AgentRunCodes, i18n.AgentRunHelpCodesKind, i18n.AgentRunInvalidCodes},
	runText:      {ui.AgentRunText, i18n.AgentRunHelpText, i18n.AgentRunInvalidText},
	runOfCompany: {ui.AgentRunCode, i18n.AgentRunHelpCodeKind, i18n.AgentRunInvalidCode},

	runHeldInvoice: {ui.AgentRunCode, i18n.AgentRunHelpInvoice, i18n.AgentRunInvalidID},
}

// agentRunInvoiceSaid are the words of why the agent does not look into
// an invoice, by the code of the API's field error.
var agentRunInvoiceSaid = map[string]i18n.Key{"unknown": i18n.AgentRunInvoiceUnknown, "not_on_hold": i18n.AgentRunInvoiceNotHeld,
	"recommendation_open": i18n.AgentRunInvoiceOpenRec}

// askableNamed is the agent of the list by its command's name.
func askableNamed(name string) (askable, bool) {
	i := slices.IndexFunc(askableAgents, func(a askable) bool { return a.name == name })
	if i < 0 {
		return askable{}, false
	}
	return askableAgents[i], true
}

// agentRunAgent is an agent as the views name it: its words where the
// workspace knows it, its command's name as it is otherwise.
func agentRunAgent(name string) ui.Label {
	a, _ := askableNamed(name) // an agent the list does not hold has no words: its name is shown
	return ui.Label{Key: a.label, Raw: name}
}

// fieldName is a parameter's field in the form: a period's two days have
// one each.
func fieldName(p agentRunParam, suffix string) string { return ui.FieldAgentRunParam + p.name + suffix }

// fields are the agent's parameters as the form's fields.
func (a askable) fields() []ui.AgentRunField {
	out := make([]ui.AgentRunField, 0, len(a.params)+1)
	for _, p := range a.params {
		k := agentRunKinds[p.kind]
		help := p.help
		if help == "" {
			help = k.help
		}
		if p.kind == runPeriod {
			out = append(out, ui.AgentRunField{Name: fieldName(p, ui.AgentRunFrom), Kind: k.field, Label: i18n.AgentRunParamPeriodFrom,
				Required: p.required},
				ui.AgentRunField{Name: fieldName(p, ui.AgentRunTo), Kind: k.field, Label: i18n.AgentRunParamPeriodTo, Required: p.required})
			continue
		}
		out = append(out, ui.AgentRunField{Name: fieldName(p, ""), Kind: k.field, Label: agentRunParamLabels[p.name], Help: help,
			Required: p.required})
	}
	return out
}

// typed is what the form holds, each field without the space around it,
// and the parameters it asks the agent with: those given, a period's two
// days as FROM..TO when either is given, a list of codes without the
// space around each code ("A, B" is A,B, as the help's "separated by
// commas" reads), the API judging the rest.
func (a askable) typed(form url.Values) (map[string]string, map[string]string) {
	values, params := map[string]string{}, map[string]string{}
	for _, f := range a.fields() {
		values[f.Name] = strings.TrimSpace(form.Get(f.Name))
	}
	for _, p := range a.params {
		v := values[fieldName(p, "")]
		switch p.kind {
		case runPeriod:
			from, to := values[fieldName(p, ui.AgentRunFrom)], values[fieldName(p, ui.AgentRunTo)]
			if v = ""; from != "" || to != "" {
				v = from + ".." + to
			}
		case runCodes:
			codes := strings.Split(v, ",")
			for i := range codes {
				codes[i] = strings.TrimSpace(codes[i])
			}
			v = strings.Join(codes, ",")
		case runCode, runID, runDate, runYear, runCount, runText, runOfCompany, runHeldInvoice:
			// sent as typed, the space around it taken away
		}
		if v != "" {
			params[p.name] = v
		}
	}
	return values, params
}

// errorsOf are the API's field errors (parameters.<name>) at the form's
// fields: a period's at its first day. One the form has no field for is
// said by the refusal alone.
func (a askable) errorsOf(errs []gen.FieldError) map[string]ui.FormSaid {
	out := map[string]ui.FormSaid{}
	for _, fe := range errs {
		name, ok := strings.CutPrefix(fe.Field, ui.FieldAgentRunParam)
		i := slices.IndexFunc(a.params, func(p agentRunParam) bool { return p.name == name })
		if !ok || i < 0 {
			continue
		}
		p, said := a.params[i], ui.FormSaid{Key: i18n.AgentRunRequired}
		if fe.Code != "required" {
			said.Key = agentRunKinds[p.kind].invalid
			if why, ok := agentRunInvoiceSaid[fe.Code]; ok && p.kind == runHeldInvoice {
				said.Key = why
			}
		}
		field := fieldName(p, "")
		if p.kind == runPeriod {
			field = fieldName(p, ui.AgentRunFrom)
		}
		out[field] = said
	}
	return out
}

// agentRunOptions are the list's agent filter's choices, the one asked
// marked.
func agentRunOptions(asked string) []ui.LabelOption {
	out := make([]ui.LabelOption, 0, len(askableAgents))
	for _, a := range askableAgents {
		out = append(out, ui.LabelOption{Value: a.name, Label: ui.Label{Key: a.label, Raw: a.name}, Selected: a.name == asked})
	}
	return out
}
