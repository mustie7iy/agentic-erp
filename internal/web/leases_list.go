package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The lease contracts' list (listLeaseContracts; ADR-0073 §3): the
// contracts of the companies the person may act in, the active ones
// first (the list's own tab), then the drafts and every contract, by
// number, filtered by company and by the lessor typed by its business
// partner number, looked up before the list is asked.

// leaseTabs are the list's views, in order: the active contracts (the
// list's own, without a status in the address), the drafts, and every
// contract.
var leaseTabs = []struct {
	status string
	label  i18n.Key
}{{"", i18n.LeaseStatusActive}, {"draft", i18n.LeaseStatusDraft}, {ui.LeaseStatusAll, i18n.LeaseTabAll}}

// leaseStatusParam is the status the API is asked for by the list's tab:
// active for the list's own, none for every contract.
func leaseStatusParam(tab string) gen.OptString {
	switch tab {
	case "":
		return gen.NewOptString("active")
	case ui.LeaseStatusAll:
		return gen.OptString{}
	}
	return gen.NewOptString(tab)
}

// leaseList is the contracts' list.
func (s *Server) leaseList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.LeaseList{Company: q.Get(ui.FieldCompany), Status: q.Get(ui.FieldStatus), Lessor: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldLeaseLessor))),
		Split: ui.LeaseSplitFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})}
	l.Companies, l.Lessors = companyOptions(s.companies(ctx, m), l.Company), s.lookupOf(m, ui.LookupSupplier)
	for _, t := range leaseTabs {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: t.label, Path: ui.LeasesFor(with(q, ui.FieldStatus, t.status)), Current: t.status == l.Status})
	}
	if m.may(permLeaseWrite) {
		l.New = ui.NewLeaseFor(url.Values{ui.FieldCompany: {l.Company}})
	}
	params := gen.ListLeaseContractsParams{Status: leaseStatusParam(l.Status), PageSize: gen.NewOptInt32(leasePageSize),
		PageToken: optional(q.Get(ui.FieldPage)), OrderBy: gen.NewOptString("document_number")}
	var valid bool
	if params.LegalEntityID, valid = idParam(l.Company); !valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.Leases(s.page(i18n.LeaseNav, ui.LeasesPath, p, m), l))
		return
	}
	if l.Lessor != "" {
		lessor, why := s.leaseLessorNamed(ctx, m, params.LegalEntityID.Value, l.Lessor, true) // the zero id without a company: the tenant's suppliers
		if why != "" {
			l.LessorError = why
			s.render(w, r, http.StatusOK, ui.Leases(s.page(i18n.LeaseNav, ui.LeasesPath, p, m), l))
			return
		}
		params.LessorID = gen.NewOptUUID(lessor)
	}
	status := http.StatusOK
	res, err := s.API.ListLeaseContracts(ctx, params)
	if page, isPage := res.(*gen.LeaseContractPage); isPage {
		for _, c := range page.Items {
			l.Rows = append(l.Rows, leaseRowOf(c))
		}
		l.More = nextList(ui.LeasesFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listLeaseContracts", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.LeaseProblems, i18n.LeaseListRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.Leases(s.page(i18n.LeaseNav, ui.LeasesPath, p, m), l))
}

// leaseRowOf is a contract as the list shows it.
func leaseRowOf(c gen.LeaseContract) ui.LeaseRow {
	return ui.LeaseRow{Path: ui.LeasePath(c.ID.String()), Number: c.DocumentNumber, Lessor: ui.PartyName{Number: c.LessorNumber, Name: c.LessorName},
		Company: c.CompanyCode, Start: c.CommencementDate, End: c.EndDate, Payment: moneyOf(c.PaymentAmount),
		Frequency: labelOf(leaseFrequencies, c.PaymentFrequency), Status: labelOf(leaseStatuses, c.Status), State: c.Status}
}
