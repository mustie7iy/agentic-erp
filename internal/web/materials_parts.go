package web

import (
	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The parts of a material's page read from a list narrowed to it: each
// takes the list's answer and fills its part, returning the next page's
// token, or false when the answer is not the list (a refusal, explained
// in the part's place).

// materialStockRows are a page of the material's stock by storage location, each
// with the way to the material's movements at its plant.
func materialStockRows(res any, mat gen.Material, mp *ui.MaterialPage) (gen.OptString, bool) {
	page, ok := res.(*gen.StockPage)
	if !ok {
		return gen.OptString{}, false
	}
	for _, st := range page.Items {
		mp.Stock = append(mp.Stock, ui.MaterialStockRow{Plant: codeName(st.PlantCode, st.PlantName),
			Location: codeName(st.StorageLocationCode, st.StorageLocationName), Company: st.CompanyCode, Unrestricted: quantityOf(st.Quantity),
			Inspection: quantityOf(st.QualityInspectionQuantity), Blocked: quantityOf(st.BlockedQuantity),
			Movements: ui.MovementsFor(mat.Number, st.PlantID.String())})
	}
	return page.NextPageToken, true
}

// quantityOf is a quantity as the API gives it.
func quantityOf(q gen.Quantity) ui.MaterialQuantity {
	return ui.MaterialQuantity{Value: q.Value, Unit: q.Unit}
}

// materialValuationRows are a page of the material's valuations, one a plant,
// each linked to its page.
func materialValuationRows(res any, mp *ui.MaterialPage) (gen.OptString, bool) {
	page, ok := res.(*gen.MaterialValuationPage)
	if !ok {
		return gen.OptString{}, false
	}
	for _, v := range page.Items {
		mp.Valuations = append(mp.Valuations, ui.MaterialValuationRow{Path: ui.ValuationPath(v.ID.String()), Plant: codeName(v.PlantCode, v.PlantName),
			Company: v.CompanyCode, Class: v.ValuationClass, Control: labelOf(materialControls, v.PriceControl), Price: moneyOf(v.Price),
			PriceUnit: v.PriceUnit, Quantity: quantityOf(v.Quantity), Value: moneyOf(v.Value)})
	}
	return page.NextPageToken, true
}

// planRows are a page of the material's planning data, one a plant, each
// linked to its page.
func planRows(res any, mp *ui.MaterialPage) (gen.OptString, bool) {
	page, ok := res.(*gen.MaterialPlanPage)
	if !ok {
		return gen.OptString{}, false
	}
	for _, v := range page.Items {
		mp.Plans = append(mp.Plans, ui.MaterialPlanRow{Path: ui.MaterialPlanPath(v.ID.String()), Plant: codeName(v.PlantCode, v.PlantName),
			Company: v.CompanyCode, MrpType: v.MrpType, LotSize: v.LotSize, Reorder: quantityOf(v.ReorderPoint)})
	}
	return page.NextPageToken, true
}

// changeRows are a page of the material's changes, each linked to its
// page.
func changeRows(res any, mp *ui.MaterialPage) (gen.OptString, bool) {
	page, ok := res.(*gen.MaterialChangePage)
	if !ok {
		return gen.OptString{}, false
	}
	for _, c := range page.Items {
		mp.Changes = append(mp.Changes, materialChangeRow(c))
	}
	return page.NextPageToken, true
}
