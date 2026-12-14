package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The lease liability's split into current and non-current at a key date
// (getLeaseLiabilitySplit; ADR-0073 §11; IAS 1.60, 1.69, IFRS 16.47(b)):
// a company's active contracts, each with its liability, the part due
// within twelve months and the rest, the totals and the reconciliation to
// the ledger's lease liability account, every figure the API's. It posts
// nothing. The company is the one the address names, else the only one;
// the key date the company's today until another is asked; the ledger
// the leading one unless chosen.

// leaseSplit is the split's page.
func (s *Server) leaseSplit(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	f := ui.LeaseSplit{Company: datedCompany(q.Get(ui.FieldCompany), companyOptions(companies, "")), KeyDate: q.Get(ui.FieldLeaseKeyDate),
		Ledger: q.Get(ui.FieldLedger)}
	f.Companies = companyOptions(companies, f.Company)
	f.Ledgers = ledgerOptions(s.ledgers(ctx, m), f.Ledger)
	if f.Company == "" {
		s.render(w, r, http.StatusOK, ui.LeaseSplitPage(s.page(i18n.LeaseSplitTitle, ui.LeasesPath, p, m), f))
		return
	}
	if f.KeyDate == "" {
		f.KeyDate = s.today(ctx, m, f.Company)
	}
	company, err := uuid.Parse(f.Company)
	if err != nil {
		f.CompanyError = i18n.LeaseCompanyUnknown
	}
	params := gen.GetLeaseLiabilitySplitParams{LegalEntityID: company}
	date, k := requiredDate(f.KeyDate)
	if k != "" {
		f.DateError = i18n.LeaseKeyDateInvalid
	}
	params.KeyDate = date
	ledger, valid := idParam(f.Ledger)
	if !valid {
		f.Ledger = ""
	}
	params.LedgerID = ledger
	if f.CompanyError != "" || f.DateError != "" {
		s.render(w, r, http.StatusBadRequest, ui.LeaseSplitPage(s.page(i18n.LeaseSplitTitle, ui.LeasesPath, p, m), f))
		return
	}
	status := http.StatusOK
	res, err := s.API.GetLeaseLiabilitySplit(ctx, params)
	if got, isSplit := res.(*gen.LeaseLiabilitySplit); isSplit {
		f.Report = leaseSplitOf(*got, q)
	} else {
		prob, show := s.refusal(w, r, p, "getLeaseLiabilitySplit", res, err)
		if !show {
			return
		}
		f.Refusal, status = explainIn(i18n.LeaseProblems, i18n.LeaseSplitRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.LeaseSplitPage(s.page(i18n.LeaseSplitTitle, ui.LeasesPath, p, m), f))
}

// leaseSplitOf is the split as the page shows it, with the page of its
// contracts the address asks for.
func leaseSplitOf(v gen.LeaseLiabilitySplit, q url.Values) *ui.LeaseSplitReport {
	rec := v.Reconciliation
	out := &ui.LeaseSplitReport{Company: v.CompanyCode + " " + v.CompanyName, Ledger: v.LedgerCode + " " + v.LedgerName, KeyDate: v.KeyDate,
		Until: v.CurrentUntil, Liability: moneyOf(v.Totals.Liability), Current: moneyOf(v.Totals.Current), NonCurrent: moneyOf(v.Totals.NonCurrent),
		NotPosted: moneyOf(v.Totals.InterestNotPosted), Account: rec.AccountNumber + " " + rec.AccountName, Balance: moneyOf(rec.AccountBalance),
		Posted: moneyOf(rec.PostedLiability), Difference: moneyOf(rec.Difference)}
	var start, end int
	start, end, out.Prev, out.More = leaseWindow(len(v.Items), q, ui.LeaseSplitFor)
	for _, it := range v.Items[start:end] {
		out.Items = append(out.Items, ui.LeaseSplitItem{Number: it.DocumentNumber, Path: ui.LeasePath(it.LeaseContractID.String()),
			Lessor: ui.PartyName{Number: it.LessorNumber, Name: it.LessorName}, Center: it.CostCenterCode, End: it.EndDate,
			Liability: moneyOf(it.Liability), Current: moneyOf(it.Current), NonCurrent: moneyOf(it.NonCurrent), NotPosted: moneyOf(it.InterestNotPosted)})
	}
	return out
}
