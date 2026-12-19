package web

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The risk register (list by status, category, least score and order;
// new; a risk's page with its controls and ratings; edit; rate again;
// close) (batch 135, lane risks; ADR-0078 §10-§12, §15, ADR-0085). Its
// names begin with Risk. This file is the lane's routes, its inventory
// and the register; a risk's page and its decisions are in
// risks_page.go, its forms in risks_form.go. Every write needs
// grc.risk.write (permRiskWrite) and is offered to it alone (advisory,
// ADR-0052 §7: the API decides each call and its refusal is shown with
// its code); none is x-agent: false, so none is HumanOnly, though only
// people sign in to the web. The forms offer the control library's
// active controls to a person who may read it (grc.control.read) and
// the tenant's active people as owners to one who may read access
// (identity.access.read); without either, the person themselves and
// what the risk names already.

// The risk register's permissions; the controls' read is the controls
// lane's permGrcControlRead (controls.go).
const (
	permRiskRead  = "grc.risk.read"
	permRiskWrite = "grc.risk.write"
)

// riskRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) riskRoutes(route func(string, http.HandlerFunc)) {
	risk := ui.RisksPath + "/{id}"
	route("GET "+ui.RisksPath, s.signedIn(s.riskList))
	route("GET "+ui.NewRiskPath, s.signedIn(s.riskNew))
	route("POST "+ui.NewRiskPath, s.signedIn(s.csrf(s.riskCreate)))
	route("GET "+risk, s.signedIn(s.riskDoc))
	route("GET "+risk+"/"+ui.RiskEdit, s.signedIn(s.riskEdit))
	route("POST "+risk+"/"+ui.RiskEdit, s.signedIn(s.csrf(s.riskSave)))
	route("POST "+risk+"/"+ui.RiskRate, s.signedIn(s.csrf(s.riskRate)))
	route("POST "+risk+"/"+ui.RiskClose, s.signedIn(s.csrf(s.riskClose)))
}

// riskScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A risk's page
// reads the risk and a page of its ratings; a decision draws it again
// when refused. A form reads the control library and the people to
// choose from.
var riskScreens = func() map[string][]Operation {
	write := func(id string) Operation { return Operation{ID: id, HiddenBy: permRiskWrite} }
	get := Operation{ID: "getRisk", HiddenBy: permRiskRead}
	choices := []Operation{{ID: "listControls", HiddenBy: permGrcControlRead}, {ID: "listPrincipals", HiddenBy: permReadAccess}, opNames}
	page := []Operation{opMe, get, {ID: "listRiskRatings", HiddenBy: permRiskRead}}
	edit := append([]Operation{opMe, get}, choices...)
	risk := ui.RisksPath + "/{id}"
	return map[string][]Operation{
		"GET " + ui.RisksPath:               {opMe, {ID: "listRisks", HiddenBy: permRiskRead}},
		"GET " + ui.NewRiskPath:             append([]Operation{opMe}, choices...),
		"POST " + ui.NewRiskPath:            append([]Operation{write("createRisk"), opMe}, choices...),
		"GET " + risk:                       page,
		"GET " + risk + "/" + ui.RiskEdit:   edit,
		"POST " + risk + "/" + ui.RiskEdit:  append([]Operation{write("updateRisk")}, edit...),
		"POST " + risk + "/" + ui.RiskRate:  append([]Operation{write("createRiskRating")}, page...),
		"POST " + risk + "/" + ui.RiskClose: append([]Operation{write("closeRisk")}, page...),
	}
}()

// riskPageSize is how many risks a register's page shows, and how many
// ratings a risk's.
const riskPageSize = 25

// The register's choices in the pages' words: its statuses, the kinds
// of a rating, a control's statuses (open enumerations).
var (
	riskStatuses        = enumKeys(ui.RiskStatuses)
	riskKinds           = enumKeys(ui.RiskKinds)
	riskControlStatuses = enumKeys(ui.RiskControlStatuses)
)

// riskPath is a risk's page.
func riskPath(id uuid.UUID) string { return ui.RiskPath(id.String()) }

// riskList is the register: the risks of a status, a category and a
// least score the address names (every one by default), the highest
// inherent score first unless the address orders by the residual.
func (s *Server) riskList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := ui.RiskFilters{Status: q.Get(ui.FieldStatus), Category: q.Get(ui.FieldRiskCategory), ScoreMin: q.Get(ui.FieldRiskScoreMin),
		Order: q.Get(ui.FieldRiskOrder)}
	l := ui.RiskList{Filters: f}
	if m.may(permRiskWrite) {
		l.New = ui.NewRiskPath
	}
	params, valid := riskListParams(f)
	status := http.StatusBadRequest
	if l.Invalid = !valid; valid {
		params.PageToken = optional(q.Get(ui.FieldPage))
		status = s.riskRows(w, r, p, m, q, params, &l)
	}
	if status != 0 {
		s.render(w, r, status, ui.Risks(s.page(i18n.RiskTitle, ui.RisksPath, p, m), l))
	}
}

// riskListParams are the API's filters the address names; valid is
// false for a least score that is no score (1 to 25) or an order the
// register does not offer.
func riskListParams(f ui.RiskFilters) (gen.ListRisksParams, bool) {
	params := gen.ListRisksParams{Status: optional(f.Status), Category: optional(f.Category), PageSize: gen.NewOptInt32(riskPageSize)}
	if f.ScoreMin != "" {
		n, err := strconv.ParseInt(f.ScoreMin, 10, 32)
		if err != nil || n < 1 || n > 25 {
			return params, false
		}
		params.ScoreMin = gen.NewOptInt32(int32(n))
	}
	switch f.Order {
	case "":
	case "residual_score":
		params.OrderBy = gen.NewOptString("residual_score desc")
	default:
		return params, false
	}
	return params, true
}

// riskRows reads a page of the register into the list, and is the
// page's status: 0 when the answer was written instead.
func (s *Server) riskRows(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, params gen.ListRisksParams, l *ui.RiskList) int {
	res, err := s.API.ListRisks(r.Context(), params)
	page, ok := res.(*gen.RiskPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listRisks", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.RiskProblems, i18n.RiskRefused, prob, m)
		return int(prob.Status)
	}
	for _, k := range page.Items {
		l.Rows = append(l.Rows, ui.RiskRow{Path: riskPath(k.ID), Title: k.Title, Category: k.Category, Owner: k.OwnerName,
			Inherent: riskInherent(k), Residual: riskResidual(k), Controls: len(k.Controls), Status: labelOf(riskStatuses, k.Status)})
	}
	l.More = nextList(ui.RisksFor, q, page.NextPageToken)
	return http.StatusOK
}

// riskInherent is the risk's latest inherent rating.
func riskInherent(k gen.Risk) ui.RiskScore {
	return ui.RiskScore{Likelihood: k.Likelihood, Impact: k.Impact, Score: k.Score, By: k.RatedByName, At: k.RatedAt}
}

// riskResidual is the risk's latest residual rating, nil until it has
// one; its instant is the zero time when the API does not give it, never
// another rating's.
func riskResidual(k gen.Risk) *ui.RiskScore {
	score, ok := k.ResidualScore.Get()
	if !ok {
		return nil
	}
	return &ui.RiskScore{Likelihood: k.ResidualLikelihood.Or(0), Impact: k.ResidualImpact.Or(0), Score: score,
		By: k.ResidualRatedByName.Or(""), At: k.ResidualRatedAt.Or(time.Time{})}
}
