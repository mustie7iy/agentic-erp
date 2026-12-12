package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The serial numbers and a serial number's page with its history
// (ADR-0082 As built S2g): read only. A serial number is created by the
// first receipt that names it; the workspace only reads them.

// serialNumberLength is the longest serial number (the contract's
// maxLength): a longer one is the filter's error, and the API is not
// asked.
const serialNumberLength = 18

// serialDirections are the words for a movement's direction (an open
// enumeration).
var serialDirections = map[string]i18n.Key{"received": i18n.StockSerialDirReceived, "issued": i18n.StockSerialDirIssued}

// serialWhere sets the API's filters for where a serial number is, as
// the query names it; false when it names no place the list knows.
func serialWhere(where string, params *gen.ListSerialNumbersParams) bool {
	switch where {
	case "":
	case ui.StockInStock:
		params.InStock = gen.NewOptBool(true)
	case ui.StockInTransit:
		params.InTransit = gen.NewOptBool(true)
	case ui.StockInNone:
		params.InStock, params.InTransit = gen.NewOptBool(false), gen.NewOptBool(false)
	default:
		return false
	}
	return true
}

// stockSerials is the serial numbers' list (listSerialNumbers),
// filtered by the query: a filter that is no id or no place is refused
// before the API is asked, and a material not found or a number too long
// is its field's error, with nothing read.
func (s *Server) stockSerials(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.SerialList{Filters: ui.SerialFilters{Serial: strings.TrimSpace(q.Get(ui.FieldStockSerial)), Where: q.Get(ui.FieldStockWhere)}}
	f := &l.Filters
	where, valid := s.stockFilters(ctx, m, q, &f.StockWhere)
	params := gen.ListSerialNumbersParams{PlantID: where.plant, StorageLocationID: where.location, MaterialID: where.material,
		PageSize: gen.NewOptInt32(stockPageSize), PageToken: stockPage(q)}
	valid = serialWhere(f.Where, &params) && valid
	switch {
	case len(f.Serial) > serialNumberLength:
		f.SerialError = i18n.StockSerialTooLong
	case f.Serial != "":
		params.Number = gen.NewOptString(f.Serial)
	}
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case f.MaterialError != "" || f.SerialError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListSerialNumbers(ctx, params)
		page, ok := res.(*gen.SerialNumberPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listSerialNumbers", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.StockSerialRefusedTitle, prob, m), int(prob.Status)
		} else {
			for _, sn := range page.Items {
				l.Rows = append(l.Rows, serialRow(sn, m))
			}
			l.More = nextList(ui.SerialNumbersFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.SerialNumbers(s.page(i18n.StockSerialTitle, ui.StockPath, p, m), l))
}

// serialRow is a serial number as the list and its page show it: where
// it is in words, the location it is in stock at (none when it is in no
// stock), and its material's page for a person who may read materials.
func serialRow(sn gen.SerialNumber, m me) ui.SerialRow {
	row := ui.SerialRow{Number: sn.Number, Path: ui.SerialNumberPath(sn.ID.String()), Material: sn.MaterialNumber, Description: sn.MaterialDescription,
		Owner: stockMaterialPath(sn.MaterialID, m), Where: ui.StockInNone, Company: sn.CompanyCode, Moved: sn.UpdatedAt,
		Plant:    ui.StockPlace{Code: sn.PlantCode.Or(""), Name: sn.PlantName.Or("")},
		Location: ui.StockPlace{Code: sn.StorageLocationCode.Or(""), Name: sn.StorageLocationName.Or("")}}
	switch {
	case sn.InStock:
		row.Where = ui.StockInStock
	case sn.InTransit:
		row.Where = ui.StockInTransit
	}
	return row
}

// stockSerial is a serial number's page (getSerialNumber): where it is,
// and its history, each movement leading to its material document.
func (s *Server) stockSerial(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetSerialNumber(r.Context(), gen.GetSerialNumberParams{ID: id})
	got, ok := res.(*gen.SerialNumberHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getSerialNumber", res, err, ui.StockPath, i18n.StockSerialPageTitle, i18n.StockSerialDocRefused, i18n.StockSerialBack)
		return
	}
	sn := got.Response
	sp := ui.SerialPage{SerialRow: serialRow(sn, m), Created: sn.CreatedAt}
	for _, mv := range sn.History {
		sp.History = append(sp.History, ui.SerialMove{Document: mv.MaterialDocumentNumber, Path: ui.MovementPath(mv.MaterialDocumentID.String()),
			Type: mv.MovementType, TypeName: mv.MovementTypeName, Year: mv.FiscalYear, Line: mv.LineNo, Posted: mv.PostingDate,
			Direction: labelOf(serialDirections, mv.Direction), Transit: mv.InTransit, Plant: mv.PlantCode, Location: mv.StorageLocationCode,
			By: mv.PostedByName})
	}
	s.render(w, r, http.StatusOK, ui.SerialNumber(s.page(i18n.StockSerialPageTitle, ui.StockPath, p, m), sp))
}
