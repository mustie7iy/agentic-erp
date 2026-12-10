package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A run's intercompany differences read the run, for its header and
// whether a difference may still be accepted, and a page of its
// differences with the API's totals: with getCurrentPrincipal three
// calls (ADR-0052 §10: six). The acceptance of a difference is offered on
// the page that lists it (?accept=<its id>), so its form carries the
// version the list gave as If-Match; the API has no read of one
// difference. The form is posted under the differences' path with the
// difference as a field, so a sign-in again comes back to the list (its
// path's parent).

// acceptance is what the person sent in the acceptance's form that the
// API refused or that was not valid: the difference, the reason and its
// error.
type acceptance struct {
	difference uuid.UUID
	text       string
	textErr    i18n.Key
}

// consolidationDifferences is a run's intercompany differences.
func (s *Server) consolidationDifferences(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	a := acceptance{}
	if v := r.URL.Query().Get(ui.AcceptParam); v != "" {
		// An id that is none names no difference of the page: no form.
		a.difference, _ = uuid.Parse(v)
	}
	s.showDifferences(w, r, p, m, id, http.StatusOK, a, nil)
}

// differencesPath is the run's differences with the query, "" values
// left out.
func differencesPath(run uuid.UUID, q url.Values) string {
	return ui.ConsolDifferencesList(run.String(), q)
}

// showDifferences reads the run and a page of its differences and renders
// them with status: the acceptance's form of the difference asked for,
// fresh and holding what the person typed, and the API's refusal.
func (s *Server) showDifferences(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, a acceptance, refused *ui.Refusal) {
	run, _, ok := s.readConsolidationRun(w, r, p, m, id)
	if !ok {
		return
	}
	// The page's own query: its status and its page, without what was
	// just done and the difference chosen.
	q := url.Values{}
	for k, v := range r.URL.Query() {
		if k != "done" && k != ui.AcceptParam {
			q[k] = v
		}
	}
	dp := ui.ConsolDifferencesPage{Header: consolHeader(run, ui.ConsolDifferences), Done: consolDone[r.URL.Query().Get("done")], Refusal: refused}
	dp.Tabs = differenceTabs(id, q)
	params := gen.ListIntercompanyDifferencesParams{ID: id, PageSize: gen.NewOptInt32(consolidationPageSize)}
	setString(&params.Status, q.Get(ui.FieldStatus))
	setString(&params.PageToken, q.Get("page"))
	res, err := s.API.ListIntercompanyDifferences(r.Context(), params)
	page, listed := res.(*gen.IntercompanyDifferencePage)
	if !listed {
		if dp.ListError, ok = s.inPlace(w, r, p, m, i18n.ConsolProblems, "listIntercompanyDifferences", res, err, i18n.ConsolRefusedTitle,
			"differences-refusal"); !ok {
			return
		}
		s.render(w, r, status, ui.ConsolidationDifferences(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), dp))
		return
	}
	// A difference is accepted while it is open and its run is a draft
	// (advisory: the API decides the call).
	may := run.Status == "computed" && m.may(permAcceptDifferences)
	for _, d := range page.Items {
		v := differenceView(d)
		if may && d.Status == "open" {
			// On this page of this status: the form's difference is listed here.
			chosen := url.Values{ui.AcceptParam: {d.ID.String()}, ui.FieldStatus: {q.Get(ui.FieldStatus)}, "page": {q.Get("page")}}
			v.Accept = differencesPath(id, chosen) + "#accept-difference"
		}
		if v.Accept != "" && d.ID == a.difference {
			// The form posts to the page it is on, its status and its page
			// in the address: refused, the same page of differences is read
			// again and the form is drawn with what was typed (the review:
			// without them the first page of every status was read, and a
			// difference further on lost its form and its reason).
			on := url.Values{ui.FieldStatus: {q.Get(ui.FieldStatus)}, "page": {q.Get("page")}}
			dp.Accept = &ui.ConsolAcceptForm{Action: ui.ListPath(ui.ConsolAcceptPath(id.String()), on), ID: d.ID.String(), CSRF: p.CSRF,
				ETag: etag.Format(d.Version), Key: uuid.NewString(), Difference: v, Text: a.text, TextError: a.textErr,
				Cancel: differencesPath(id, q)}
		}
		dp.Rows = append(dp.Rows, v)
	}
	for _, t := range page.Totals {
		dp.Totals = append(dp.Totals, ui.ConsolDifferenceTotal{Status: labelOf(consolDiffs, t.Status), Count: t.Count, Amount: moneyOf(t.Amount),
			PartnerAmount: optionalAmount(t.PartnerAmount), Difference: optionalAmount(t.Difference)})
	}
	if next := page.NextPageToken.Or(""); next != "" {
		dp.More = differencesPath(id, with(q, "page", next))
	}
	s.render(w, r, status, ui.ConsolidationDifferences(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), dp))
}

// differenceTabs are the differences' statuses as tabs, the query's own
// marked; a tab starts at the status' first page.
func differenceTabs(id uuid.UUID, q url.Values) []ui.StatusTab {
	var tabs []ui.StatusTab
	for _, st := range consolDiffTabs {
		k := consolDiffs[st]
		if st == "" {
			k = i18n.ConsolStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: differencesPath(id, with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// differenceView is a difference as the page shows it.
func differenceView(d gen.IntercompanyDifference) ui.ConsolDifference {
	return ui.ConsolDifference{Elimination: spaced(d.Elimination.Code, d.Elimination.Name), Company: d.CompanyCode, CompanyName: d.CompanyName,
		Partner: tradingPartner(d.Partner), Status: labelOf(consolDiffs, d.Status), Amount: moneyOf(d.Amount), PartnerAmount: optionalAmount(d.PartnerAmount),
		Difference: optionalAmount(d.Difference), Tolerance: optionalAmount(d.Tolerance), AcceptedBy: d.AcceptedByName.Or(""),
		AcceptedAt: instantOf(d.AcceptedAt), Reason: d.Reason.Or("")}
}

// acceptDifference accepts an open difference with a reason
// (acceptIntercompanyDifference, human-only): the difference's ETag as
// If-Match and the form's idempotency key. Done, the differences say so;
// refused or without a reason, they are rendered again, fresh from the
// API, with the form holding what was typed.
func (s *Server) acceptDifference(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.ConsolDifferencesPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.ConsolBack)
	if !ok {
		return
	}
	difference, err := uuid.Parse(r.PostForm.Get(ui.FieldDifference))
	if err != nil {
		// Not the page's form: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, back, i18n.ConsolBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	a := acceptance{difference: difference, text: r.PostForm.Get(ui.FieldComment)}
	if a.textErr = reasonError(a.text, true); a.textErr != "" {
		s.showDifferences(w, r, p, m, id, http.StatusUnprocessableEntity, a, nil)
		return
	}
	res, err := s.API.AcceptIntercompanyDifference(r.Context(), &gen.ReasonInput{Reason: a.text},
		gen.AcceptIntercompanyDifferenceParams{ID: id, DifferenceID: difference, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.IntercompanyDifferenceHeaders); ok {
		http.Redirect(w, r, back+"?done=accepted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "acceptIntercompanyDifference", res, err); show {
		s.showDifferences(w, r, p, m, id, int(prob.Status), a, explainIn(i18n.ConsolProblems, i18n.ConsolAcceptRefusedTitle, prob, m))
	}
}
