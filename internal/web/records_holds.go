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

// The legal holds (ADR-0079 §13, V494): their list (listLegalHolds,
// active first, newest first, by scope, company and year) and a hold's
// page (getLegalHold) with its release (releaseLegalHold, the dangerous
// kind: deletion and archiving runs asked for from then on treat what it
// covered as any other), sent with the reason at the hold's ETag under
// the form's own key. Every call is human-only (x-agent: false): a
// hold's reason is about an audit, a dispute or litigation. Which holds
// a person sees is the API's (a partner's hold only to one with access
// to every company): the page shows what it answers.

// recordsHoldTabs are the list's statuses: active first, then released,
// then all.
var recordsHoldTabs = []accessRoleTab{{"", i18n.RecordsHoldActive}, {"released", i18n.RecordsHoldReleased}, {ui.AccessRoleAll, i18n.RecordsTabAll}}

// recordsHoldList is the holds' list.
func (s *Server) recordsHoldList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := ui.LegalHoldFilters{Scope: q.Get(ui.FieldRecordsScope), Company: q.Get(ui.FieldCompany), Year: q.Get(ui.FieldYear),
		Status: q.Get(ui.FieldStatus)}
	companies := s.companies(r.Context(), m)
	l := ui.LegalHoldList{Filters: f, Companies: companyOptions(companies, f.Company), Tabs: recordsTabs(ui.LegalHoldsFor, q, recordsHoldTabs)}
	l.Years = s.fiscalYears(r.Context(), m, f.Company, l.Companies)
	if m.may(permRecordsHold) {
		l.New = ui.NewLegalHoldPath
	}
	company, validCompany := idParam(f.Company)
	year, wrongYear := fiscalYear(f.Year)
	params := gen.ListLegalHoldsParams{Scope: optional(f.Scope), LegalEntityID: company, PageSize: gen.NewOptInt32(recordsPageSize),
		PageToken: optional(q.Get(ui.FieldPage))}
	switch f.Status {
	case "":
		params.Status = gen.NewOptString("active")
	case ui.AccessRoleAll:
	default:
		params.Status = gen.NewOptString(f.Status)
	}
	if year != 0 {
		params.FiscalYear = gen.NewOptInt32(year)
	}
	if !validCompany || wrongYear != "" {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.LegalHolds(s.page(i18n.RecordsHoldsTitle, ui.LegalHoldsPath, p, m), l))
		return
	}
	res, err := s.API.ListLegalHolds(r.Context(), params)
	status := http.StatusOK
	if page, ok := res.(*gen.LegalHoldPage); ok {
		for _, h := range page.Items {
			l.Rows = append(l.Rows, ui.LegalHoldRow{Path: ui.LegalHoldPath(h.ID.String()), Cover: recordsCover(h), Reason: h.Reason, Status: h.Status,
				Placed: h.CreatedAt, PlacedBy: h.CreatedByName})
		}
		l.More = nextList(ui.LegalHoldsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listLegalHolds", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.RecordsProblems, i18n.RecordsHoldsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.LegalHolds(s.page(i18n.RecordsHoldsTitle, ui.LegalHoldsPath, p, m), l))
}

// recordsCover is what a hold covers, as the API named it.
func recordsCover(h gen.LegalHold) ui.LegalHoldCover {
	return ui.LegalHoldCover{Scope: labelOf(recordsScopes, h.Scope), PartnerNumber: h.PartnerNumber.Or(""), PartnerName: h.PartnerName.Or(""),
		CompanyCode: h.CompanyCode.Or(""), CompanyName: h.CompanyName.Or(""), Year: h.FiscalYear.Or(0)}
}

// recordsHoldDoc is a hold's page.
func (s *Server) recordsHoldDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRecordsHold(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showRecordsHold reads the hold and renders its page with status: its
// release for a person who may manage holds while it is active, fresh
// at the hold's ETag (holding what was typed when the screen refused it,
// with the key under which nothing was sent), and the API's refusal.
func (s *Server) showRecordsHold(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed *ui.LegalHoldRelease,
	refused *ui.Refusal) {
	res, err := s.API.GetLegalHold(r.Context(), gen.GetLegalHoldParams{ID: id})
	d := docRead{op: "getLegalHold", list: ui.LegalHoldsPath, title: i18n.RecordsHoldOne, heading: i18n.RecordsHoldRefused, back: i18n.RecordsHoldBack}
	h, tag, ok := readTagged(s, w, r, p, m, d, res, err, func(got *gen.GetLegalHoldOKHeaders) (gen.LegalHold, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
	if !ok {
		return
	}
	hp := ui.LegalHoldPage{ID: id.String(), Cover: recordsCover(h), Reason: h.Reason, Status: h.Status, Placed: h.CreatedAt, PlacedBy: h.CreatedByName,
		Released: instantOf(h.ReleasedAt), ReleasedBy: h.ReleasedByName.Or(""), ReleaseReason: h.ReleaseReason.Or(""), Audit: auditLink(m, id),
		Done: recordsDone[r.URL.Query().Get("done")], Refusal: refused}
	if le, ok := h.LegalEntityID.Get(); ok {
		hp.CompanyPath, hp.RetentionPath = recordsCompanyPath(m, le), recordsRetentionOf(m, le)
	}
	if m.may(permRecordsHold) && h.Status == "active" {
		release := ui.LegalHoldRelease{Key: uuid.NewString()}
		if typed != nil {
			release = *typed
		}
		release.Action, release.CSRF, release.ETag = ui.LegalHoldReleasePath(id.String()), p.CSRF, tag
		hp.Release = &release
	}
	s.render(w, r, status, ui.LegalHold(s.page(i18n.RecordsHoldOne, ui.LegalHoldsPath, p, m), hp))
}

// recordsHoldRelease releases the hold with the reason typed, at the
// ETag the page was drawn with: done, the page says so; without a
// reason, the page says so with the key kept (nothing was sent);
// refused, the page is drawn again fresh with the refusal and what was
// typed, under a new key.
func (s *Server) recordsHoldRelease(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.LegalHoldPath(id.String()), i18n.RecordsHoldBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	text := r.PostForm.Get(ui.FieldComment)
	if why := reasonError(text, true); why != "" {
		s.showRecordsHold(w, r, p, m, id, http.StatusUnprocessableEntity, &ui.LegalHoldRelease{Key: key, Text: text, TextError: why}, nil)
		return
	}
	res, err := s.API.ReleaseLegalHold(r.Context(), &gen.ReasonInput{Reason: text}, gen.ReleaseLegalHoldParams{ID: id, IfMatch: ifMatch,
		IdempotencyKey: key})
	if _, done := res.(*gen.ReleaseLegalHoldOKHeaders); done {
		http.Redirect(w, r, ui.LegalHoldPath(id.String())+"?"+url.Values{"done": {"released"}}.Encode(), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "releaseLegalHold", res, err); show {
		s.showRecordsHold(w, r, p, m, id, int(prob.Status), &ui.LegalHoldRelease{Key: keptOrNew(""), Text: text},
			explainIn(i18n.RecordsProblems, i18n.RecordsReleaseRefused, prob, m))
	}
}
