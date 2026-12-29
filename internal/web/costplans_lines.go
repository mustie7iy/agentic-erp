package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The plan lines' list (listPlanLines, ADR-0050 §8): a company's fiscal
// year, every version's or one's, narrowed to a cost center or a profit
// center by its code, an account by its number, or the lines one batch
// wrote. The codes become ids before the list is asked (lookups, as a
// form's lines' are); a code the company has none of is said on its
// field and nothing is listed. The list reads the person, the companies,
// the company's year today, the versions and the lines: five calls.

// costPlanLineList is the plan lines' list.
func (s *Server) costPlanLineList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	sc := s.costPlanScope(ctx, m, q, recentCompany(r))
	versions := s.costPlanVersions(ctx, m)
	l := ui.CostPlanLines{Done: costPlanDone[q.Get("done")], Filters: sc.filters}
	l.Filters.Versions = costPlanOptions(versions, q.Get(ui.FieldPlanVersion), "")
	if m.may(permCostPlanWrite) {
		links := costPlanLinks(q.Get(ui.FieldPlanVersion), sc.company)
		l.New, l.Upload = ui.NewPlanLinesFor(links), ui.UploadPlanLinesFor(links)
	}
	params := gen.ListPlanLinesParams{LegalEntityID: sc.id, FiscalYear: sc.year, PageSize: gen.NewOptInt32(costPlanPageSize),
		OrderBy: gen.NewOptString("fiscal_period")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := costPlanNarrow(q, &l.Filters, &params)
	if l.Filters.Batch != "" {
		l.AllLines = ui.PlanLinesFor(without(without(with(q, ui.FieldCostPlanBatch, ""), "done"), ui.FieldPage))
	}
	switch {
	case sc.company == "":
		l.NoCompany = true
	case len(l.Filters.Errors) > 0:
		l.Wrong = true
	case !s.costPlanFind(ctx, m, &l.Filters, &params):
		l.Wrong = true
	default:
		res, err := s.API.ListPlanLines(ctx, params)
		page, ok := res.(*gen.PlanLinePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listPlanLines", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CostPlanProblems, i18n.CostPlanLinesRefused, prob, m), int(prob.Status)
			break
		}
		l.Rows, l.More = costPlanLineRows(page.Items, costPlanCodes(versions)), nextList(ui.PlanLinesFor, without(q, "done"), page.NextPageToken)
	}
	s.render(w, r, status, ui.CostPlanLinesPage(s.page(i18n.CostPlanLinesTitle, ui.PlanLinesPath, p, m), l))
}

// costPlanNarrow reads the filters that narrow the list: the version
// and the batch by id, the codes typed (in capitals, as the API keeps a
// center's). Its status is 400 when the company, the year or an id is
// not one, each said on its field.
func costPlanNarrow(q url.Values, f *ui.CostPlanFilters, params *gen.ListPlanLinesParams) int {
	f.CostCenter = strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldCostPlanCostCenter)))
	f.ProfitCenter = strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldCostPlanProfitCenter)))
	f.Account = strings.TrimSpace(q.Get(ui.FieldCostPlanAccount))
	f.Batch = q.Get(ui.FieldCostPlanBatch)
	var ok bool
	if params.PlanCategoryID, ok = idParam(q.Get(ui.FieldPlanVersion)); !ok {
		f.Errors[ui.FieldPlanVersion] = i18n.CostPlanVersionInvalid
	}
	if params.PlanBatchID, ok = idParam(f.Batch); !ok {
		f.Errors[ui.FieldCostPlanBatch] = i18n.CostPlanVersionInvalid
	}
	if len(f.Errors) > 0 {
		return http.StatusBadRequest
	}
	return http.StatusOK
}

// costPlanFind turns the codes typed into the ids the list is asked by:
// a cost or profit center of the company by its code, an account by its
// number: in the company's pick list by a person who reads it, where a
// filter finds an entry no longer chosen anew too (pickedFilter), else
// by the records' own lists. What cannot be found is said on its field;
// ok is false then.
func (s *Server) costPlanFind(ctx context.Context, m me, f *ui.CostPlanFilters, params *gen.ListPlanLinesParams) bool {
	company := params.LegalEntityID
	lk := &lookups{left: maxCodeLookups}
	picked := func(kind string, own func() (book, finder)) func() (book, finder) {
		return func() (book, finder) { return s.pickedFilter(ctx, m, kind, company, own) }
	}
	kinds := []struct {
		field, code string
		read        func() (book, finder)
		unknown     i18n.Key
		set         *gen.OptUUID
	}{
		{ui.FieldCostPlanCostCenter, f.CostCenter, picked(ui.LookupCostCenter, func() (book, finder) { return s.costCenters(ctx, company) }),
			i18n.EntryCostCenterUnknown, &params.CostCenterID},
		{ui.FieldCostPlanProfitCenter, f.ProfitCenter, picked(ui.LookupProfitCenter, func() (book, finder) { return s.profitCenters(ctx, company) }),
			i18n.EntryProfitCenterUnknown, &params.ProfitCenterID},
		{ui.FieldCostPlanAccount, f.Account, picked(ui.LookupAccount, func() (book, finder) { return book{more: true}, s.accountFinder(ctx, company) }),
			i18n.EntryAccountUnknown, &params.AccountID},
	}
	for _, k := range kinds {
		if k.code == "" {
			continue
		}
		b, find := k.read()
		got := lk.lookUp([]string{k.code}, b, k.unknown, find)[k.code]
		if got.err != "" {
			f.Errors[k.field] = got.err
			continue
		}
		*k.set = gen.NewOptUUID(got.id)
	}
	return len(f.Errors) == 0
}
