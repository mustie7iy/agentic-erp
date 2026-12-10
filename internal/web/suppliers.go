package web

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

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

// suppliers is the suppliers' list: the business partners with the role
// supplier, as the query filters them.
func (s *Server) suppliers(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.SupplierList{Tabs: supplierStatusTabs(q), Filters: ui.SupplierFilters{Status: q.Get(ui.FieldStatus),
		Name: strings.TrimSpace(q.Get(ui.FieldSupplierName)), Number: strings.TrimSpace(q.Get(ui.FieldSupplierNumber))}}
	if m.may(permCreateSuppliers) {
		l.New = ui.NewSupplierPath
	}
	status := http.StatusOK
	if params, valid := supplierParams(q, &l.Filters); !valid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListBusinessPartners(r.Context(), params)
		page, ok := res.(*gen.BusinessPartnerPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listBusinessPartners", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.SupplierProblems, i18n.SupplierRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = supplierRows(page.Items)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.SuppliersListPath(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.Suppliers(s.page(i18n.SupplierTitle, ui.SuppliersPath, p, m), l))
}

// supplierParams are the API's filters the query asks for, and whether
// they are ones it takes: a name's start of 2 to 100 characters, a number
// of at most 20. What is wrong is said on the filter's field.
func supplierParams(q url.Values, f *ui.SupplierFilters) (gen.ListBusinessPartnersParams, bool) {
	params := gen.ListBusinessPartnersParams{Role: gen.NewOptString("supplier"), PageSize: gen.NewOptInt32(supplierPageSize),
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
			f.NumberError = i18n.SupplierFilterNumberInvalid
		}
		params.Number = gen.NewOptString(f.Number)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, f.NameError == "" && f.NumberError == ""
}

// supplierStatusTabs are the suppliers' statuses, each keeping the other
// filters.
func supplierStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(supplierTabs))
	for _, st := range supplierTabs {
		k := supplierStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.SuppliersListPath(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// supplierRows are a page of suppliers, each as the API answers it.
func supplierRows(items []gen.BusinessPartner) []ui.SupplierRow {
	out := make([]ui.SupplierRow, 0, len(items))
	for _, bp := range items {
		out = append(out, ui.SupplierRow{Path: supplierPath(bp.ID), Number: bp.Number, Name: bp.Name, Country: bp.CountryCode,
			Kind: labelOf(supplierKinds, bp.Kind), Status: labelOf(supplierStatuses, bp.Status)})
	}
	return out
}
