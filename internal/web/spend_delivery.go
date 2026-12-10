package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The suppliers' delivery performance for a material at a plant (lane
// spend; getSupplierDeliveryPerformance, ADR-0082 As built S2l1). The
// API needs the plant's and the material's ids: the plant is chosen from
// the plants listed, the material typed by its number and found in the
// plant.

// The most plants offered and the most of a plant's materials suggested:
// a page of each.
const (
	deliveryPlants    = 100
	deliveryMaterials = 50
)

// deliveryUnread logs a filter's read that failed without failing the
// page: the operation, the status and the problem's code, never the
// answer nor the call's address.
func (s *Server) deliveryUnread(ctx context.Context, operation string, res any, err error) {
	prob, _ := problemOf(res)
	s.Log.WarnContext(ctx, "web: a filter's choices could not be read", "operation", operation, "status", prob.Status, "code", prob.Code,
		"unreachable", err != nil)
}

// plantOptions are the plants the person may choose, by code
// (listOrgUnits); nil when they could not be listed.
func (s *Server) plantOptions(ctx context.Context, m me, chosen string) []ui.Option {
	if !m.may(permReadCompanies) {
		return nil
	}
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{Kind: gen.NewOptString("plant"), PageSize: gen.NewOptInt32(deliveryPlants),
		OrderBy: gen.NewOptString("code")})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		s.deliveryUnread(ctx, "listOrgUnits", res, err)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, u := range page.Items {
		out = append(out, ui.Option{Value: u.ID.String(), Text: u.Code + " " + u.Name, Selected: u.ID.String() == chosen})
	}
	return out
}

// plantMaterials are a page of the plant's materials (listMaterials),
// the one with the number alone when one is given; ok is false when they
// could not be listed.
func (s *Server) plantMaterials(ctx context.Context, plant uuid.UUID, number string) ([]gen.Material, bool) {
	params := gen.ListMaterialsParams{PlantID: gen.NewOptUUID(plant), PageSize: gen.NewOptInt32(deliveryMaterials), OrderBy: gen.NewOptString("number")}
	if number != "" {
		params.Number = gen.NewOptString(number)
	}
	res, err := s.API.ListMaterials(ctx, params)
	page, ok := res.(*gen.MaterialPage)
	if !ok {
		s.deliveryUnread(ctx, "listMaterials", res, err)
		return nil, false
	}
	return page.Items, true
}

// deliveryMaterial is the material typed, found by its number in the
// plant: among the plant's first materials, which are the field's
// suggestions, else by the number itself. hint says why there is none to
// read by (none typed, or the materials cannot be listed), unknown that
// the plant has no material of that number.
func (s *Server) deliveryMaterial(ctx context.Context, m me, plant uuid.UUID, f *ui.DeliveryFilters) (found *gen.Material, hint i18n.Key, unknown bool) {
	if !m.may(permSpendMaterials) {
		return nil, i18n.SpendDeliveryNoMaterials, false
	}
	first, ok := s.plantMaterials(ctx, plant, "")
	if !ok {
		return nil, i18n.SpendDeliveryNoMaterials, false
	}
	for _, mat := range first {
		f.Materials = append(f.Materials, ui.Option{Value: mat.Number, Text: mat.Number + " " + mat.Description})
	}
	if f.Material == "" {
		return nil, i18n.SpendDeliveryChoose, false
	}
	exact := first
	if !hasMaterial(first, f.Material) {
		if exact, ok = s.plantMaterials(ctx, plant, f.Material); !ok {
			return nil, i18n.SpendDeliveryNoMaterials, false
		}
	}
	for i := range exact {
		if exact[i].Number == f.Material {
			return &exact[i], "", false
		}
	}
	return nil, "", true
}

// hasMaterial reports whether the materials hold the number.
func hasMaterial(materials []gen.Material, number string) bool {
	for _, mat := range materials {
		if mat.Number == number {
			return true
		}
	}
	return false
}

// deliveryPerformance is the suppliers' delivery performance for a
// material at a plant: the plant the address names, else the first
// listed, and the material typed. Without both, or with a filter that
// is none, nothing is read and the page says what to choose.
func (s *Server) deliveryPerformance(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	dp := ui.DeliveryPage{Filters: ui.DeliveryFilters{Material: strings.TrimSpace(q.Get(ui.FieldMaterial)), From: strings.TrimSpace(q.Get(ui.FieldFrom)),
		To: strings.TrimSpace(q.Get(ui.FieldTo))}}
	f := &dp.Filters
	params := gen.GetSupplierDeliveryPerformanceParams{}
	params.From, f.FromError = dateParam(f.From)
	params.To, f.ToError = dateParam(f.To)
	f.Plants = s.plantOptions(ctx, m, q.Get(ui.FieldPlant))
	plant, err := uuid.Parse(askedOrFirst(q.Get(ui.FieldPlant), f.Plants))
	status := http.StatusOK
	switch {
	case f.Plants == nil:
		dp.Hint = i18n.SpendDeliveryNoPlants
	case len(f.Plants) == 0 && q.Get(ui.FieldPlant) == "":
		dp.Hint = i18n.SpendDeliveryNoPlant
	case err != nil:
		dp.Invalid, status = true, http.StatusBadRequest
	default:
		params.PlantID = plant
		var written bool
		if status, written = s.deliveryRead(w, r, p, m, params, &dp); written {
			return
		}
	}
	s.render(w, r, status, ui.Delivery(s.page(i18n.SpendDeliveryTitle, ui.DeliveryPerformancePath, p, m), dp))
}

// deliveryRead finds the material and reads the performance into the
// page, and gives the page's status; written is true when an answer was
// written instead (apiFailed). A date or a material that is none is the
// field's error, and nothing is read.
func (s *Server) deliveryRead(w http.ResponseWriter, r *http.Request, p *person, m me, params gen.GetSupplierDeliveryPerformanceParams,
	dp *ui.DeliveryPage) (status int, written bool) {
	f := &dp.Filters
	material, hint, unknown := s.deliveryMaterial(r.Context(), m, params.PlantID, f)
	if unknown {
		f.MaterialError = i18n.SpendDeliveryMaterialUnknown
	}
	switch {
	case f.MaterialError != "" || f.FromError != "" || f.ToError != "":
		return http.StatusUnprocessableEntity, false
	case material == nil:
		dp.Hint = hint
		return http.StatusOK, false
	}
	params.MaterialID = material.ID
	res, err := s.API.GetSupplierDeliveryPerformance(r.Context(), params)
	perf, ok := res.(*gen.SupplierDeliveryPerformance)
	if !ok {
		prob, show := s.refusal(w, r, p, "getSupplierDeliveryPerformance", res, err)
		if !show {
			return 0, true
		}
		dp.Refusal = explainIn(i18n.SpendDeliveryProblems, i18n.SpendDeliveryRefusedTitle, prob, m)
		return int(prob.Status), false
	}
	dp.Performance = deliveryOf(*perf, *material, m.may(permReadSuppliers))
	return http.StatusOK, false
}

// optionalInt32 is a figure the API may leave out, nil when it did.
func optionalInt32(v gen.OptInt32) *int32 {
	n, ok := v.Get()
	if !ok {
		return nil
	}
	return &n
}

// deliveryOf is the performance as the page shows it, every figure and
// the totals as the API measured them; a supplier's name leads to its
// page for a person who may read suppliers.
func deliveryOf(perf gen.SupplierDeliveryPerformance, material gen.Material, suppliers bool) *ui.DeliveryPerformance {
	out := &ui.DeliveryPerformance{PlantCode: perf.PlantCode, PlantName: perf.PlantName, Material: material.Number, MaterialDescription: material.Description,
		From: perf.From, To: perf.To, MinReceipts: perf.MinReceipts,
		Totals: ui.DeliveryTotals{Receipts: perf.Totals.Receipts, Dated: perf.Totals.DatedReceipts, OnTime: perf.Totals.OnTimeReceipts,
			Percent: optionalInt32(perf.Totals.OnTimePercent), Planned: optionalInt32(perf.Totals.PlannedLeadDays),
			Observed: optionalInt32(perf.Totals.ObservedLeadDays)}}
	for _, d := range perf.Suppliers {
		row := ui.DeliveryRow{Number: d.SupplierNumber, Name: d.SupplierName, Receipts: d.Receipts, Dated: d.DatedReceipts, OnTime: d.OnTimeReceipts,
			Percent: optionalInt32(d.OnTimePercent), Planned: optionalInt32(d.PlannedLeadDays), Observed: d.ObservedLeadDays, Last: d.LastReceiptDate,
			History: labelOf(ui.DeliveryHistories, d.History)}
		if suppliers {
			row.Path = supplierPath(d.SupplierID)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}
