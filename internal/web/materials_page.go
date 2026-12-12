package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A material's page (batch 120, lane materials) reads the material and,
// for the part chosen by its tab, one list narrowed to it: its stock, its
// valuations, its planning data or its changes; its plants, descriptions
// and units come with the material. A part the person may not read is not
// offered, and asking for it shows the first. Every quantity and amount
// is the API's, in its unit or currency.

// The values of the material's open enumerations the catalog names.
var (
	materialBlocks = map[string]i18n.Key{"purchasing": i18n.MaterialBlocksPurchasing, "sales": i18n.MaterialBlocksSales,
		"planning": i18n.MaterialBlocksPlanning, "goods_movements": i18n.MaterialBlocksMovements}
	materialControls = map[string]i18n.Key{"standard": i18n.MaterialControlStandard, "moving_average": i18n.MaterialControlMoving}
)

// materialMaster is a material's page.
func (s *Server) materialMaster(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetMaterial(r.Context(), gen.GetMaterialParams{ID: id})
	got, ok := res.(*gen.GetMaterialOKHeaders)
	if !ok {
		if prob, show := s.refusal(w, r, p, "getMaterial", res, err); show && prob.Status == http.StatusNotFound {
			s.notFound(w, r)
		} else if show {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.MaterialOne, ui.MaterialsPath, p, m), i18n.MaterialPageRefused, ui.MaterialsPath,
				i18n.MaterialTitle, *explainIn(i18n.MaterialProblems, i18n.MaterialPageRefused, prob, m)))
		}
		return
	}
	mat := got.Response
	q := r.URL.Query()
	mp := ui.MaterialPage{Header: materialHeader(mat, m, q.Get(ui.FieldMaterialTab)), Plants: materialPlants(mat, m), Texts: materialTexts(mat),
		Units: materialUnits(mat), Done: materialDone[q.Get("done")]}
	if !s.materialPart(w, r, p, m, mat, q, &mp) {
		return
	}
	s.render(w, r, http.StatusOK, ui.MaterialDocument(s.page(i18n.MaterialOne, ui.MaterialsPath, p, m), mp))
}

// materialHeader is the material as the top of its page shows it, with
// the part asked for when the person may read it (else the first).
func materialHeader(mat gen.Material, m me, tab string) ui.MaterialHeader {
	h := ui.MaterialHeader{ID: mat.ID.String(), Number: mat.Number, Description: mat.Description, Group: mat.MaterialGroup, Unit: mat.BaseUnit,
		UnitName: mat.BaseUnitName, Company: mat.CompanyCode, Type: labelOf(materialTypes, mat.MaterialType), Status: labelOf(materialStatuses, mat.Status),
		Batch: mat.BatchManaged, Serial: mat.SerialManaged, Stock: m.may(permReadStock), Valuation: m.may(permValuationRead),
		Planning: m.may(permMrpPlanRead)}
	if c, ok := mat.PendingChangeID.Get(); ok {
		h.Pending, h.PendingPath = mat.PendingChangeNumber.Or(""), ui.MaterialChangePath(c.String())
	}
	if m.may(permMaterialWrite) && mat.Status != "pending" {
		h.Edit = ui.MaterialEditPath(h.ID)
	}
	shown := map[string]bool{ui.MaterialTabUnits: true, ui.MaterialTabChanges: true, ui.MaterialTabStock: h.Stock,
		ui.MaterialTabValuation: h.Valuation, ui.MaterialTabPlanning: h.Planning}
	if shown[tab] {
		h.Tab = tab
	}
	return h
}

// materialPlants are the material's plants with their storage locations
// and its status there, each with the ways to its stock and movements and
// to the form that values it, for a person who may use them.
func materialPlants(mat gen.Material, m me) []ui.MaterialPlantRow {
	out := make([]ui.MaterialPlantRow, 0, len(mat.Plants))
	for _, pl := range mat.Plants {
		row := ui.MaterialPlantRow{Plant: codeName(pl.PlantCode, pl.PlantName), Company: pl.CompanyCode, Locations: storageLocations(pl.StorageLocations),
			Inspection: pl.ReceiptsToQualityInspection}
		if st, ok := pl.Status.Get(); ok {
			row.Status, row.StatusFrom = codeName(st.Code, st.Description), optionalDay(st.ValidFrom)
			for _, b := range st.Blocks {
				row.Blocks = append(row.Blocks, labelOf(materialBlocks, b))
			}
		}
		if d, ok := pl.PlannedDeliveryDays.Get(); ok {
			row.DeliveryDays = &d
		}
		if m.may(permReadStock) {
			row.Stock, row.Movements = ui.StockFor(mat.Number, pl.PlantID.String()), ui.MovementsFor(mat.Number, pl.PlantID.String())
		}
		if m.may(permValuationWrite) {
			row.Value = ui.NewValuationFor(mat.Number, pl.PlantID.String())
		}
		out = append(out, row)
	}
	return out
}

// storageLocations are a plant's storage locations by code and name.
func storageLocations(ls []gen.MaterialStorageLocation) string {
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		out = append(out, codeName(l.Code, l.Name))
	}
	return strings.Join(out, ", ")
}

// materialTexts are the material's descriptions in every language, the
// default first, as the API orders them.
func materialTexts(mat gen.Material) []ui.MaterialText {
	out := make([]ui.MaterialText, 0, len(mat.Descriptions))
	for _, d := range mat.Descriptions {
		out = append(out, ui.MaterialText{Language: d.Language, Text: d.Description})
	}
	return out
}

// materialUnits are the material's base unit and its alternative units,
// each with its measures.
func materialUnits(mat gen.Material) []ui.MaterialUnitRow {
	out := []ui.MaterialUnitRow{{Unit: mat.BaseUnit, Name: mat.BaseUnitName, Base: true, Measures: unitMeasures(mat.BaseUnitMeasures)}}
	for _, u := range mat.AlternativeUnits {
		out = append(out, ui.MaterialUnitRow{Unit: u.Unit, Name: u.UnitName, Numerator: u.Numerator, Denominator: u.Denominator,
			Measures: unitMeasures(u.Measures)})
	}
	return out
}

// unitMeasures are a unit's measures as the API gives them.
func unitMeasures(ms gen.MaterialUnitMeasures) ui.MaterialMeasures {
	return ui.MaterialMeasures{Gtin: ms.Gtin.Or(""), Gross: ms.GrossWeight.Or(""), Net: ms.NetWeight.Or(""), WeightUnit: ms.WeightUnit.Or(""),
		Volume: ms.Volume.Or(""), VolumeUnit: ms.VolumeUnit.Or(""), Length: ms.Length.Or(""), Width: ms.Width.Or(""), Height: ms.Height.Or(""),
		DimensionUnit: ms.DimensionUnit.Or("")}
}

// materialPart reads the part the tab chose, a page at a time. ok is
// false when the answer is already written; a refusal is shown in the
// part's place.
func (s *Server) materialPart(w http.ResponseWriter, r *http.Request, p *person, m me, mat gen.Material, q url.Values, mp *ui.MaterialPage) bool {
	var (
		res  any
		err  error
		op   string
		read func(any) (gen.OptString, bool)
	)
	ctx, size, token := r.Context(), gen.NewOptInt32(materialPageSize), gen.OptString{}
	setString(&token, q.Get(ui.FieldPage))
	switch mp.Header.Tab {
	case ui.MaterialTabStock:
		op = "listStock"
		res, err = s.API.ListStock(ctx, gen.ListStockParams{MaterialID: gen.NewOptUUID(mat.ID), PageSize: size, PageToken: token})
		read = func(res any) (gen.OptString, bool) { return materialStockRows(res, mat, mp) }
	case ui.MaterialTabValuation:
		op = "listMaterialValuations"
		res, err = s.API.ListMaterialValuations(ctx, gen.ListMaterialValuationsParams{MaterialID: gen.NewOptUUID(mat.ID), PageSize: size, PageToken: token})
		read = func(res any) (gen.OptString, bool) { return materialValuationRows(res, mp) }
	case ui.MaterialTabPlanning:
		op = "listMaterialPlans"
		res, err = s.API.ListMaterialPlans(ctx, gen.ListMaterialPlansParams{MaterialID: gen.NewOptUUID(mat.ID), PageSize: size, PageToken: token})
		read = func(res any) (gen.OptString, bool) { return planRows(res, mp) }
	case ui.MaterialTabChanges:
		op = "listMaterialChanges"
		res, err = s.API.ListMaterialChanges(ctx, gen.ListMaterialChangesParams{MaterialID: gen.NewOptUUID(mat.ID), PageSize: size, PageToken: token})
		read = func(res any) (gen.OptString, bool) { return changeRows(res, mp) }
	default:
		return true
	}
	if next, ok := read(res); ok {
		mp.More = nextList(func(v url.Values) string { return ui.MaterialPartPath(mat.ID.String(), v) }, q, next)
		return true
	}
	var ok bool
	mp.Refusal, ok = s.inPlace(w, r, p, m, i18n.MaterialProblems, op, res, err, i18n.MaterialPartRefused, "part-refusal")
	return ok
}
