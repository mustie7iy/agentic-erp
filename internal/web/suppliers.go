package web

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Suppliers: the list, a supplier with its bank accounts and changes, and a new supplier (batch 117, lane suppliers; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the list; a supplier's page
// and the decisions on it are in suppliers_document.go, the new
// supplier's form in suppliers_form.go. routes.go and operations.go
// already call both and need no further change.
//
// Bank accounts, tax identifiers and legal registrations are shown as the
// API answers them to the person (their last characters), and what a
// person types of them is sent to the API and nowhere else: never logged,
// never in an address, never written back into a page.

// The permissions the lane's screens hide by (advisory, ADR-0052 §7):
// each the x-permission of the operation it stands for.
const (
	permCreateSuppliers = "partner.supplier.create"
	permChangeSuppliers = "partner.supplier.change"
)

// supplierOps are the operations of the decisions on a supplier, by verb,
// each hidden by its x-permission.
var supplierOps = map[string]Operation{
	ui.SupplierBlock:   {ID: "blockBusinessPartner", HiddenBy: permChangeSuppliers},
	ui.SupplierUnblock: {ID: "unblockBusinessPartner", HiddenBy: permChangeSuppliers},
}

// supplierRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) supplierRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SuppliersPath, s.signedIn(s.suppliers))
	route("GET "+ui.NewSupplierPath, s.signedIn(s.newSupplier))
	route("POST "+ui.NewSupplierPath, s.signedIn(s.csrf(s.createSupplier)))
	route("GET "+ui.SuppliersPath+"/{id}", s.signedIn(s.supplier))
	for verb := range supplierOps {
		route("POST "+ui.SuppliersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideSupplier(verb))))
	}
}

// supplierScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A supplier's
// page makes six calls (ADR-0052 §10), so it does not name a company's
// reconciliation account, which would take a seventh for each chart.
var supplierScreens = func() map[string][]Operation {
	form := []Operation{opMe, opCompanies}
	page := []Operation{opMe, {ID: "getBusinessPartner", HiddenBy: permReadSuppliers}, {ID: "listBankAccounts", HiddenBy: permReadSuppliers},
		{ID: "listPartnerChanges", HiddenBy: permReadSuppliers}, opCompanies, opNames}
	screens := map[string][]Operation{
		"GET /suppliers":     {opMe, opSupplier},
		"GET /suppliers/new": form,
		"POST /suppliers/new": append([]Operation{{ID: "createBusinessPartner", HiddenBy: permCreateSuppliers}, {ID: "listAccounts", Lookup: true}},
			form...),
		"GET /suppliers/{id}": page,
	}
	for verb, op := range supplierOps {
		screens["POST /suppliers/{id}/"+verb] = append([]Operation{op}, page...)
	}
	return screens
}()

// A list page shows supplierPageSize suppliers; with getCurrentPrincipal
// it makes two calls.
const supplierPageSize = 25

// The lengths listBusinessPartners takes its filters in.
const (
	minNamePrefix     = 2
	maxNamePrefix     = 100
	maxSupplierNumber = 20
)

// The values of the suppliers' open enumerations the catalog names, and
// the list's tabs (every status first).
var (
	supplierStatuses = map[string]i18n.Key{"pending": i18n.SupplierStatusPending, "active": i18n.SupplierStatusActive,
		"blocked": i18n.SupplierStatusBlocked, "inactive": i18n.SupplierStatusInactive}
	supplierKinds = map[string]i18n.Key{"organization": i18n.SupplierKindOrganization, "person": i18n.SupplierKindPerson}
	supplierTabs  = []string{"", "pending", "active", "blocked", "inactive"}
)

// supplierPath is a supplier's page.
func supplierPath(id uuid.UUID) string { return ui.SuppliersPath + "/" + id.String() }

// partnerListing is what tells one role's list of business partners
// from another's (the suppliers', the customers' in customers.go): the
// role, its pages' addresses, its texts and problems, and its view.
type partnerListing struct {
	role                    string
	title, refused, tooLong i18n.Key
	path, newPath           string
	list                    func(url.Values) string
	page                    func(uuid.UUID) string
	problems                map[string]i18n.Key
	view                    func(ui.Shell, ui.SupplierList) templ.Component
}

// supplierListing is the suppliers' list's.
var supplierListing = partnerListing{role: "supplier", title: i18n.SupplierTitle, refused: i18n.SupplierRefusedTitle,
	tooLong: i18n.SupplierFilterNumberInvalid, path: ui.SuppliersPath, newPath: ui.NewSupplierPath, list: ui.SuppliersListPath, page: supplierPath,
	problems: i18n.SupplierProblems, view: ui.Suppliers}

// suppliers is the suppliers' list: the business partners with the role
// supplier, as the query filters them.
func (s *Server) suppliers(w http.ResponseWriter, r *http.Request, p *person) {
	s.partners(w, r, p, supplierListing)
}

// partners is a list of the business partners with the listing's role,
// as the query filters them; a person who may request one is offered the
// way to.
func (s *Server) partners(w http.ResponseWriter, r *http.Request, p *person, pl partnerListing) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.SupplierList{Tabs: partnerStatusTabs(q, pl.list), Filters: ui.SupplierFilters{Status: q.Get(ui.FieldStatus),
		Name: strings.TrimSpace(q.Get(ui.FieldSupplierName)), Number: strings.TrimSpace(q.Get(ui.FieldSupplierNumber))}}
	if m.may(permCreateSuppliers) {
		l.New = pl.newPath
	}
	status := http.StatusOK
	if params, valid := partnerParams(pl.role, pl.tooLong, q, &l.Filters); !valid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListBusinessPartners(r.Context(), params)
		page, ok := res.(*gen.BusinessPartnerPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listBusinessPartners", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(pl.problems, pl.refused, prob, m), int(prob.Status)
		} else {
			l.Rows = partnerRows(page.Items, pl.page)
			l.More = nextList(pl.list, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, pl.view(s.page(pl.title, pl.path, p, m), l))
}

// partnerParams are the API's filters of the partners of the role the
// query asks for, and whether they are ones it takes: a name's start of 2
// to 100 characters, a number of at most 20 (tooLong says so otherwise).
// What is wrong is said on the filter's field. The suppliers' list and
// the customers' (customers.go) share it.
func partnerParams(role string, tooLong i18n.Key, q url.Values, f *ui.SupplierFilters) (gen.ListBusinessPartnersParams, bool) {
	params := gen.ListBusinessPartnersParams{Role: gen.NewOptString(role), PageSize: gen.NewOptInt32(supplierPageSize),
		OrderBy: gen.NewOptString("number")}
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if f.Name != "" {
		if n := utf8.RuneCountInString(f.Name); n < minNamePrefix || n > maxNamePrefix {
			f.NameError = i18n.SupplierFilterNameInvalid
		}
		params.NamePrefix = gen.NewOptString(f.Name)
	}
	if f.Number != "" {
		if utf8.RuneCountInString(f.Number) > maxSupplierNumber {
			f.NumberError = tooLong
		}
		params.Number = gen.NewOptString(f.Number)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, f.NameError == "" && f.NumberError == ""
}

// partnerStatusTabs are the partners' statuses, each keeping the other
// filters, on the list's address.
func partnerStatusTabs(q url.Values, list func(url.Values) string) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(supplierTabs))
	for _, st := range supplierTabs {
		k := supplierStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: list(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// partnerRows are a page of partners, each as the API answers it, linked
// to its page.
func partnerRows(items []gen.BusinessPartner, path func(uuid.UUID) string) []ui.SupplierRow {
	out := make([]ui.SupplierRow, 0, len(items))
	for _, bp := range items {
		out = append(out, ui.SupplierRow{Path: path(bp.ID), Number: bp.Number, Name: bp.Name, Country: bp.CountryCode,
			Kind: labelOf(supplierKinds, bp.Kind), Status: labelOf(supplierStatuses, bp.Status)})
	}
	return out
}
