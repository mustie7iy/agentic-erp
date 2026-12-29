package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Purchase contracts: the list, a contract with its schedule lines and their call-off, its form, its release and termination (batch 118, lane contracts; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the contracts' list. A
// contract's page and its decisions are in contracts_document.go, the
// form of a new one in contracts_form.go. routes.go and operations.go
// already call both and need no further change.

// contractRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) contractRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ContractsPath, s.signedIn(s.contractList))
	route("GET "+ui.NewContractPath, s.signedIn(s.newContract))
	route("POST "+ui.NewContractPath, s.signedIn(s.csrf(s.createContract)))
	route("GET "+ui.ContractsPath+"/{id}", s.signedIn(s.contractDoc))
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractRelease, s.signedIn(s.csrf(s.contractRelease)))
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractTerminate, s.signedIn(s.csrf(s.contractTerminate)))
	route("POST "+ui.ContractsPath+"/{id}/"+ui.ContractCallOff, s.signedIn(s.csrf(s.contractCallOff)))
}

// The permissions the lane's screens hide by (advisory, ADR-0052 §7),
// each its operation's x-permission: the contracts' reads; their
// creation, release and termination; a schedule line's call-off, which
// creates a purchase order (permCreateOrders, purchaseorders.go); and the requests
// for quotation's read, by which a contract links to the one that
// awarded it.
const (
	permReadContracts   = "procurement.contract.read"
	permManageContracts = "procurement.contract.manage"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the list names
// its companies and its page's suppliers; a contract's page names its
// company, its supplier and its items' accounts and reads a page of its
// schedule; the form offers its pick lists (the suppliers, the accounts,
// the currencies and the units, ADR-0087), and sending it looks the
// supplier and accounts beyond the chart's page up by number.
var (
	opContracts    = []Operation{opMe, opCompanies, {ID: "listContracts", HiddenBy: permReadContracts}, opSupplier}
	opContract     = []Operation{opMe, {ID: "getContract", HiddenBy: permReadContracts}, opCompanies, opSupplier, opAccounts, {ID: "listScheduleLines", HiddenBy: permReadContracts}}
	opContractForm = []Operation{opMe, opCompanies, opPickList}
)

// contractScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var contractScreens = map[string][]Operation{
	"GET /purchasing/contracts":     opContracts,
	"GET /purchasing/contracts/new": opContractForm,
	"POST /purchasing/contracts/new": append(append([]Operation{{ID: "createContract", HiddenBy: permManageContracts}}, opContractForm...),
		Operation{ID: "listBusinessPartners", Lookup: true}, Operation{ID: "listAccounts", Lookup: true}),
	"GET /purchasing/contracts/{id}":            opContract,
	"POST /purchasing/contracts/{id}/release":   append([]Operation{{ID: "releaseContract", HiddenBy: permManageContracts}}, opContract...),
	"POST /purchasing/contracts/{id}/terminate": append([]Operation{{ID: "terminateContract", HiddenBy: permManageContracts}}, opContract...),
	"POST /purchasing/contracts/{id}/call-off":  append([]Operation{{ID: "callOffScheduleLine", HiddenBy: permCreateOrders}}, opContract...),
}

// contractPageSize is how many contracts a list page shows, and how many
// lines a page of a contract's schedule.
const contractPageSize = 25

// The contract statuses and kinds and the schedule lines' statuses the
// catalog names, the list's tabs (every status first) and the notice of
// what was just done to a contract.
var (
	contractStatuses = map[string]i18n.Key{"draft": i18n.ContractStatusDraft, "active": i18n.ContractStatusActive, "expired": i18n.ContractStatusExpired,
		"terminated": i18n.ContractStatusTerminated, "cancelled": i18n.ContractStatusCancelled}
	contractTabs     = []string{"", "draft", "active", "expired", "terminated", "cancelled"}
	contractKinds    = map[string]i18n.Key{kindContract: i18n.ContractKindContract, kindScheduling: i18n.ContractKindScheduling}
	scheduleStatuses = map[string]i18n.Key{lineScheduled: i18n.ContractLineScheduled, "called_off": i18n.ContractLineCalledOff,
		"deleted": i18n.ContractLineDeleted}
	contractDone = map[string]i18n.Key{"created": i18n.ContractDoneCreated, "released": i18n.ContractDoneReleased,
		"terminated": i18n.ContractDoneTerminated, "called_off": i18n.ContractDoneCalledOff,
		"line_changed": i18n.ContractDoneLineChanged, "line_deleted": i18n.ContractDoneLineDeleted,
		"cancelled": i18n.ContractDoneCancelled, "renewed": i18n.ContractDoneRenewed, "line_entered": i18n.ContractDoneLineEntered,
		"changed": i18n.ContractDoneChanged}
)

// The kinds of contract (ADR-0070) and the status of a schedule line
// still to call off.
const (
	kindContract   = "contract"
	kindScheduling = "scheduling_agreement"
	lineScheduled  = "scheduled"
)

// contractPath is a contract's page.
func contractPath(id uuid.UUID) string { return ui.ContractPath(id.String()) }

// supplierText is a supplier by number and name, "" when it could not be
// named.
func supplierText(suppliers map[uuid.UUID]gen.BusinessPartner, id uuid.UUID) string {
	b, ok := suppliers[id]
	if !ok {
		return ""
	}
	return b.Number + " " + b.Name
}

// contractList is the contracts' list: a company's or every company's
// the person may see, in a status and of a kind or of every one, the
// latest validity first.
func (s *Server) contractList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.ContractList{Status: q.Get(ui.FieldStatus), Kinds: choices(contractKinds, q.Get(ui.FieldContractKind)),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	for _, st := range contractTabs {
		k := contractStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.ContractsFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	if m.may(permManageContracts) {
		l.New = ui.NewContractPath
	}
	params := gen.ListContractsParams{PageSize: gen.NewOptInt32(contractPageSize), OrderBy: gen.NewOptString("valid_from desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	if kind := q.Get(ui.FieldContractKind); kind != "" {
		params.Kind = gen.NewOptString(kind)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListContracts(ctx, params)
		if page, isPage := res.(*gen.ContractPage); isPage {
			l.Rows = s.contractRows(r, m, page.Items, companies)
			l.More = nextList(ui.ContractsFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listContracts", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ContractProblems, i18n.ContractRefusedTitle, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.Contracts(s.page(i18n.ContractTitle, ui.ContractsPath, p, m), l))
}

// contractRows are a page of contracts, each with its company and its
// supplier by number and name (the page's suppliers read by their ids).
// The target and the value released to orders are the API's.
func (s *Server) contractRows(r *http.Request, m me, items []gen.Contract, companies map[uuid.UUID]string) []ui.ContractRow {
	ids := make([]gen.OptUUID, len(items))
	for i, c := range items {
		ids[i] = gen.NewOptUUID(c.SupplierID)
	}
	suppliers := s.partnersByID(r.Context(), m, "the contracts' suppliers", ids)
	out := make([]ui.ContractRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.ContractRow{Path: contractPath(c.ID), Number: c.DocumentNumber, Kind: labelOf(contractKinds, c.Kind),
			Supplier: supplierText(suppliers, c.SupplierID), Company: companies[c.LegalEntityID], From: c.ValidFrom, To: c.ValidTo,
			Target: moneyOf(c.TargetValue), Consumed: moneyOf(c.ConsumedValue), Status: labelOf(contractStatuses, c.Status)})
	}
	return out
}
