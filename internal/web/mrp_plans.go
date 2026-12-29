package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The material plans' list and a plan's page (lane mrp; ADR-0084 §4): a
// material's planning data at a plant, as SAP's MRP view of the material
// master shows it. The list filters by a plant chosen from those listed
// and by a material typed by its number, as the delivery performance's
// does; a plan's page shows the material's stock at the plant and the
// plant's latest runs beside it.

// mrpQuantity is a quantity as the page shows it.
func mrpQuantity(q gen.Quantity) ui.MrpQuantity { return ui.MrpQuantity{Value: q.Value, Unit: q.Unit} }

// mrpOptQuantity is a quantity the API may leave out, empty when it does.
func mrpOptQuantity(q gen.OptQuantity) ui.MrpQuantity {
	if v, ok := q.Get(); ok {
		return mrpQuantity(v)
	}
	return ui.MrpQuantity{}
}

// mrpPlanList is the material plans' list: every plan the person may
// see, a plant's (by its id in the address) or a material's (by its
// number, which is found among the materials suggested, else by itself).
// A plant that is no id is said in the table's place; a material no list
// holds on its field, and nothing more is read.
func (s *Server) mrpPlanList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MrpPlanList{Plants: s.plantOptions(ctx, m, q.Get(ui.FieldPlant)), Material: strings.TrimSpace(q.Get(ui.FieldMaterial))}
	if m.may(permMrpPlanWrite) {
		l.New = ui.NewMaterialPlanPath
	}
	l.MaterialList = s.lookupOf(m, ui.LookupMaterial)
	var materials []gen.Material // suggested to a person who does not search the materials' pick list
	if !searches(l.MaterialList) {
		materials = s.materials(ctx, m)
		l.Materials = mrpMaterialOptions(materials)
	}
	params := gen.ListMaterialPlansParams{PageSize: gen.NewOptInt32(mrpPageSize)}
	status, valid := http.StatusOK, false
	if params.PlantID, valid = idParam(q.Get(ui.FieldPlant)); !valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.MrpPlans(s.page(i18n.MrpPlansTitle, ui.MaterialPlansPath, p, m), l))
		return
	}
	if l.Material != "" {
		var id uuid.UUID
		if id, l.MaterialError = s.mrpMaterial(ctx, m, materials, l.Material, true); l.MaterialError != "" {
			s.render(w, r, http.StatusUnprocessableEntity, ui.MrpPlans(s.page(i18n.MrpPlansTitle, ui.MaterialPlansPath, p, m), l))
			return
		}
		params.MaterialID = gen.NewOptUUID(id)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListMaterialPlans(ctx, params)
	page, isPage := res.(*gen.MaterialPlanPage)
	if !isPage {
		prob, show := s.refusal(w, r, p, "listMaterialPlans", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.MrpProblems, i18n.MrpPlansRefusedTitle, prob, m), int(prob.Status)
	} else {
		for _, it := range page.Items {
			l.Rows = append(l.Rows, mrpPlanRow(it))
		}
		l.More = nextList(ui.MaterialPlansFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.MrpPlans(s.page(i18n.MrpPlansTitle, ui.MaterialPlansPath, p, m), l))
}

// mrpMaterialOptions are the materials a field suggests, by number with
// their descriptions.
func mrpMaterialOptions(materials []gen.Material) []ui.Option {
	out := make([]ui.Option, 0, len(materials))
	for _, mt := range materials {
		out = append(out, ui.Option{Value: mt.Number, Text: mt.Number + " " + mt.Description})
	}
	return out
}

// mrpMaterial is the material of the number: the one picked from the
// materials' list by a person who reads it (pickedEntry; a filter finds
// a material no longer chosen anew, a form refuses it); for anyone else
// one of those suggested, else found by the number itself
// (materialFinder). Else why there is none: no material has it, or the
// materials could not be read.
func (s *Server) mrpMaterial(ctx context.Context, m me, suggested []gen.Material, number string, filter bool) (uuid.UUID, i18n.Key) {
	if find, picks := s.pickedBy(ctx, m, ui.LookupMaterial, uuid.Nil, filter); picks {
		id, _, why := find(number)
		return id, why
	}
	for _, mt := range suggested {
		if mt.Number == number {
			return mt.ID, ""
		}
	}
	id, found, why := s.materialFinder(ctx, map[uuid.UUID]gen.Material{})(number)
	switch {
	case why != "":
		return uuid.Nil, why
	case !found:
		return uuid.Nil, i18n.MrpMaterialUnknown
	}
	return id, ""
}

// mrpPlanRow is a plan in the list.
func mrpPlanRow(it gen.MaterialPlan) ui.MrpPlanRow {
	row := ui.MrpPlanRow{Path: mrpPlanPath(it.ID), Material: it.MaterialNumber, Description: it.MaterialDescription,
		Plant: it.PlantCode + " " + it.PlantName, Company: it.CompanyCode, Type: labelOf(mrpTypes, it.MrpType), LotSize: labelOf(mrpLots, it.LotSize),
		Reorder: mrpQuantity(it.ReorderPoint)}
	if days, ok := it.ReplenishmentLeadTimeDays.Get(); ok {
		row.LeadTime = &days
	}
	return row
}

// readMrpPlan reads the plan (getMaterialPlan) and its ETag. ok is false
// when the answer is already written: not found, or the refusal on a
// page of its own, under the list's row of the navigation, with the way
// back.
func (s *Server) readMrpPlan(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.MaterialPlan, string, bool) {
	res, err := s.API.GetMaterialPlan(r.Context(), gen.GetMaterialPlanParams{ID: id})
	if got, ok := res.(*gen.GetMaterialPlanOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	if prob, show := s.refusal(w, r, p, "getMaterialPlan", res, err); show {
		s.mrpPlanRefused(w, r, p, m, prob)
	}
	return gen.MaterialPlan{}, "", false
}

// mrpPlanRefused answers a plan the API refused: not found, or the
// refusal on a page of its own, under the list's row of the navigation,
// with the way back.
func (s *Server) mrpPlanRefused(w http.ResponseWriter, r *http.Request, p *person, m me, prob gen.Problem) {
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.MrpPlanTitle, ui.MaterialPlansPath, p, m), i18n.MrpPlanRefusedTitle,
		ui.MaterialPlansPath, i18n.MrpPlansTitle, *explainIn(i18n.MrpProblems, i18n.MrpPlanRefusedTitle, prob, m)))
}

// mrpPlanDoc is a material plan's page: the plan, its material's stock
// at the plant and the plant's latest runs, and the ways to change it and
// to plan the plant, each for a person who may.
func (s *Server) mrpPlanDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	plan, _, ok := s.readMrpPlan(w, r, p, m, id)
	if !ok {
		return
	}
	d := ui.MrpPlanDoc{Material: plan.MaterialNumber, Description: plan.MaterialDescription, Plant: plan.PlantCode + " " + plan.PlantName,
		Company: plan.CompanyCode, Type: labelOf(mrpTypes, plan.MrpType), LotSize: labelOf(mrpLots, plan.LotSize), Reorder: mrpQuantity(plan.ReorderPoint),
		FixedLot: mrpOptQuantity(plan.FixedLotSize), MaxStock: mrpOptQuantity(plan.MaximumStockLevel), MinLot: mrpOptQuantity(plan.MinimumLotSize),
		MaxLot: mrpOptQuantity(plan.MaximumLotSize), Rounding: mrpOptQuantity(plan.RoundingValue), LotDate: labelOf(mrpLotDates, plan.PeriodLotDate),
		Period: mrpPeriodLots[plan.LotSize], Account: plan.AccountNumber, Created: plan.CreatedAt, Updated: plan.UpdatedAt,
		RunsPath: ui.PlanningRunsFor(url.Values{ui.FieldPlant: {plan.PlantID.String()}}), Done: mrpDone[r.URL.Query().Get("done")]}
	d.LeadTime, d.PushOut = optionalInt32(plan.ReplenishmentLeadTimeDays), optionalInt32(plan.PushOutToleranceDays)
	if m.may(permMrpPlanWrite) {
		d.Edit = ui.MaterialPlanEditPath(id.String())
	}
	if m.may(permMrpRunStart) {
		d.Run = ui.NewPlanningRunFor(plan.PlantID.String())
	}
	if !s.mrpPlanStock(w, r, p, m, plan, &d) || !s.mrpPlanRuns(w, r, p, m, plan, &d) {
		return
	}
	s.render(w, r, http.StatusOK, ui.MrpPlan(s.page(i18n.MrpPlanTitle, ui.MaterialPlansPath, p, m), d))
}

// mrpPlanStock reads the material's stock at the plant into the page, by
// storage location, with the way to the stock's page; nothing for a
// person who may not read stock. A refusal is shown in its place; ok is
// false when the answer is already written (apiFailed).
func (s *Server) mrpPlanStock(w http.ResponseWriter, r *http.Request, p *person, m me, plan gen.MaterialPlan, d *ui.MrpPlanDoc) bool {
	if !m.may(permReadStock) {
		d.StockHidden = true
		return true
	}
	if m.may(permReadMaterials) { // the stock's list finds the material by its number
		d.StockPath = ui.StockFor(plan.MaterialNumber, plan.PlantID.String())
	}
	res, err := s.API.ListStock(r.Context(), gen.ListStockParams{MaterialID: gen.NewOptUUID(plan.MaterialID), PlantID: gen.NewOptUUID(plan.PlantID),
		PageSize: gen.NewOptInt32(mrpPageSize)})
	page, isPage := res.(*gen.StockPage)
	if !isPage {
		var ok bool
		d.StockRefusal, ok = s.inPlace(w, r, p, m, i18n.MrpProblems, "listStock", res, err, i18n.MrpPlanStockRefused, "mrp-stock-refusal")
		return ok
	}
	for _, st := range page.Items {
		d.Stock = append(d.Stock, ui.MrpStockRow{Location: st.StorageLocationCode + " " + st.StorageLocationName, Unrestricted: mrpQuantity(st.Quantity),
			QI: mrpQuantity(st.QualityInspectionQuantity), Blocked: mrpQuantity(st.BlockedQuantity)})
	}
	return true
}

// mrpPlanRuns reads the plant's latest runs into the page, with who
// started each. A refusal is shown in their place; ok is false when the
// answer is already written (apiFailed).
func (s *Server) mrpPlanRuns(w http.ResponseWriter, r *http.Request, p *person, m me, plan gen.MaterialPlan, d *ui.MrpPlanDoc) bool {
	res, err := s.API.ListMrpRuns(r.Context(), gen.ListMrpRunsParams{PlantID: gen.NewOptUUID(plan.PlantID), PageSize: gen.NewOptInt32(mrpLatestRuns),
		OrderBy: gen.NewOptString("created_at desc")})
	page, isPage := res.(*gen.MrpRunPage)
	if !isPage {
		var ok bool
		d.RunsRefusal, ok = s.inPlace(w, r, p, m, i18n.MrpProblems, "listMrpRuns", res, err, i18n.MrpRunsRefusedTitle, "mrp-runs-refusal")
		return ok
	}
	d.Runs = s.mrpRunRows(r.Context(), p, page.Items)
	return true
}
