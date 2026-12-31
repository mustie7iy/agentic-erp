package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The counts due of a plant (listCycleCountsDue; batch 120, lane
// invcounts): the materials with a cycle counting indicator whose count
// at a storage location is due, never counted first. The API reads one
// plant's at a time, so the page shows the plant chosen, or the default
// plant (defaultPlant: the one, or a plant of the company, the page the
// person came from named, else the first the person may choose). Once a
// storage location is chosen, the page's materials there lead to a new count document of them, where the
// person may leave some out before it is created. The page leads to the
// count planning agent's form too (countproposal.go), which finds what is
// due without an indicator as well.

// invCountDue is the counts due of the plant the address names, or of
// the default plant.
func (s *Server) invCountDue(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	units := s.invCountUnitsOf(ctx, m)
	d := ui.InvCountDue{Plant: q.Get(ui.FieldPlant), Location: q.Get(ui.FieldInvCountLocation)}
	if d.Plant == "" {
		d.Plant = defaultPlant(r, units.plants)
	}
	d.Plants, d.Locations = units.plantOptions(d.Plant), units.locationOptions(d.Plant, d.Location)
	shell := s.page(i18n.InvCountDueTitle, ui.CountsDuePath, p, m)
	plant, plantErr := uuid.Parse(d.Plant)
	location, valid := idParam(d.Location)
	switch {
	case d.Plant == "":
		d.NoPlant = true
		s.render(w, r, http.StatusOK, ui.InvCountsDue(shell, d))
		return
	case plantErr != nil || !valid:
		d.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.InvCountsDue(shell, d))
		return
	}
	d.Ask = s.askCountAgent(ctx, m, units.plants, plant)
	params := gen.ListCycleCountsDueParams{PlantID: plant, StorageLocationID: location, PageSize: gen.NewOptInt32(invCountPageSize),
		PageToken: optional(q.Get(ui.FieldPage))}
	res, err := s.API.ListCycleCountsDue(ctx, params)
	page, ok := res.(*gen.CycleCountDuePage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listCycleCountsDue", res, err)
		if !show {
			return
		}
		d.Refusal = explainIn(i18n.InvCountProblems, i18n.InvCountDueRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.InvCountsDue(shell, d))
		return
	}
	numbers := invCountDueRows(&d, page.Items, m)
	if location.Set && len(numbers) > 0 && m.may(permInvCountWrite) {
		d.Count = ui.NewInvCountFor(d.Plant, d.Location, numbers)
	}
	d.More = nextList(ui.InvCountsDueFor, with(q, ui.FieldPlant, d.Plant), page.NextPageToken)
	s.render(w, r, http.StatusOK, ui.InvCountsDue(shell, d))
}

// invCountDueRows fills the page's rows and are the materials' numbers,
// in order: a material links to its page for a person who may read
// materials, a storage location to its own counts due while none is
// chosen, the last count to its document.
func invCountDueRows(d *ui.InvCountDue, items []gen.CycleCountDue, m me) []string {
	numbers := make([]string, 0, len(items))
	for _, c := range items {
		row := ui.InvCountDueRow{Material: c.MaterialNumber, Description: c.MaterialDescription,
			Location: codeName(c.StorageLocationCode, c.StorageLocationName), Indicator: c.IndicatorCode, Interval: c.IntervalDays,
			LastCount: c.LastCountNumber.Or(""), LastCounted: optionalDay(c.LastCountedOn), DueOn: optionalDay(c.DueOn)}
		if m.may(permReadMaterials) {
			row.MaterialPath = ui.MaterialPath(c.MaterialID.String())
		}
		if d.Location == "" {
			row.LocationPath = ui.InvCountsDueFor(url.Values{ui.FieldPlant: {d.Plant}, ui.FieldInvCountLocation: {c.StorageLocationID.String()}})
		}
		if last, ok := c.LastCountID.Get(); ok {
			row.LastCountPath = invCountPath(last)
		}
		d.Rows = append(d.Rows, row)
		numbers = append(numbers, c.MaterialNumber)
	}
	return numbers
}
