package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The count calendar (S2c4; ADR-0082 As built S2c4): the counts planned
// at a plant day by day over a range, computed on read by the rule of the
// counts due (dueJoins, dueWhere) and stored nowhere. A material's next
// count is planned on its last posted count's date plus its indicator's
// interval, or on the company's date today when that day has passed or it
// was never counted (an overdue count is planned today), and each
// following one an interval later. A material an open count holds is
// shown once, on its next count's day, as count open, and not planned
// again: its next count follows from the count's posting date, which is
// not known yet. Calendar days only; no factory calendar (SAP's planned
// count date of MICN, from memory, skips non-working days).

// maxCalendarDays bounds the range a calendar is read for: a quarter,
// which with an interval of at least one day bounds a stock row's entries.
const maxCalendarDays = 92

// The statuses of a count on the calendar.
const (
	CalendarPlanned   = "planned"
	CalendarCountOpen = "count_open"
)

// PlannedCount is a count planned on a day: a count due by its rule
// (Due, its last count and the day it fell due), the day, and the open
// count document holding the material there, if one does.
type PlannedCount struct {
	Due
	PlannedOn       time.Time
	OpenCountID     *uuid.UUID
	OpenCountNumber *string
}

// Status is the count's status on the calendar.
func (p PlannedCount) Status() string {
	if p.OpenCountID != nil {
		return CalendarCountOpen
	}
	return CalendarPlanned
}

// calendarSelect reads the counts planned at a plant from day $5 to day
// $6 with the company's date today $4: the rule's rows (dueWhere's $1 to
// $3) with the open count holding each (o: one document, openCount
// refusing a second; its items may be several, one per stock type since
// V356, hence the limit), the day of its next count (n: the day it falls
// due, or today when that has passed or it was never counted; greatest
// ignores the null of the latter) and each count k intervals after it that
// lies in the range, only k = 0 for one an open count holds. The page's
// condition and order name the columns planned_on and id (the stock row:
// one entry a day each, the interval being a day or more).
const calendarSelect = `SELECT ` + dueOutput + `, open_id, open_number, planned_on FROM (
	SELECT ` + dueColumns + `, o.id AS open_id, o.number AS open_number, n.next_on + k.k * i.interval_days AS planned_on` + dueJoins + `
	LEFT JOIN LATERAL (SELECT d.id, d.number FROM inventory.count_item c
			JOIN inventory.count_document d ON d.tenant_id = c.tenant_id AND d.id = c.count_document_id
			WHERE c.tenant_id = s.tenant_id AND c.material_id = s.material_id AND c.plant_id = s.plant_id AND c.storage_location_id = s.storage_location_id
				AND c.open LIMIT 1) o ON true
	CROSS JOIN LATERAL (SELECT greatest(l.document_date + i.interval_days, $4::date) AS next_on) n
	CROSS JOIN LATERAL generate_series(greatest(0, ceil(($5::date - n.next_on)::numeric / i.interval_days))::int,
		CASE WHEN o.id IS NULL THEN floor(($6::date - n.next_on)::numeric / i.interval_days)::int
			ELSE least(0, floor(($6::date - n.next_on)::numeric / i.interval_days))::int END) AS k(k)` + dueWhere + `) x
	WHERE true`

func scanPlanned(row pgx.Row) (PlannedCount, error) {
	var p PlannedCount
	err := row.Scan(append(p.fields(), &p.OpenCountID, &p.OpenCountNumber, &p.PlannedOn)...)
	return p, errs.Wrapf(err, "scan planned count")
}

// calendarRange checks a calendar's range: from on or after the company's
// date today, to on or after from, at most maxCalendarDays (422
// inventory.count_calendar_range_invalid).
func calendarRange(from, to, today time.Time) error {
	switch {
	case from.Before(today):
		return problem.Invalid("inventory.count_calendar_range_invalid", "from", "The calendar starts before the company's date today, "+
			today.Format(time.DateOnly)+": no count is planned on a day gone by, and an overdue one is planned today.")
	case to.Before(from):
		return problem.Invalid("inventory.count_calendar_range_invalid", "to", "The calendar ends before it starts.")
	case to.Sub(from) >= maxCalendarDays*24*time.Hour:
		return problem.Invalid("inventory.count_calendar_range_invalid", "to", fmt.Sprintf("The calendar spans more than %d days.", maxCalendarDays))
	}
	return nil
}

// plantToday reads an active plant of a company the caller may act in
// (422 inventory.plant_invalid) and its company's date today.
func (e *Endpoints) plantToday(ctx context.Context, id uuid.UUID) (tenancy.Unit, time.Time, error) {
	plant, c, err := e.plantCompany(ctx, id)
	return plant, c.day.Date, err
}

// plantCompany reads an active plant of a company the caller may act in
// (422 inventory.plant_invalid) and its company (companyOf).
func (e *Endpoints) plantCompany(ctx context.Context, id uuid.UUID) (tenancy.Unit, companyOf, error) {
	r, err := e.read(ctx, nil, []uuid.UUID{id}, nil, nil)
	if err != nil {
		return tenancy.Unit{}, companyOf{}, err
	}
	plant, err := r.plant(id)
	if err != nil {
		return tenancy.Unit{}, companyOf{}, err
	}
	c, err := e.companyOf(ctx, plant.LegalEntityID)
	return plant, c, err
}

// plannedAPI is a planned count as the API gives it.
func plannedAPI(p PlannedCount, r refs) gen.CycleCountPlanned {
	d := dueAPI(p.Due, r)
	return gen.CycleCountPlanned{PlannedOn: p.PlannedOn, Status: p.Status(), OpenCountID: apitypes.OptUUID(p.OpenCountID),
		OpenCountNumber: apitypes.OptString(p.OpenCountNumber), LegalEntityID: d.LegalEntityID, CompanyCode: d.CompanyCode, PlantID: d.PlantID,
		PlantCode: d.PlantCode, StorageLocationID: d.StorageLocationID, StorageLocationCode: d.StorageLocationCode,
		StorageLocationName: d.StorageLocationName, MaterialID: d.MaterialID, MaterialNumber: d.MaterialNumber,
		MaterialDescription: d.MaterialDescription, IndicatorID: d.IndicatorID, IndicatorCode: d.IndicatorCode, IntervalDays: d.IntervalDays,
		LastCountID: d.LastCountID, LastCountNumber: d.LastCountNumber, LastCountedOn: d.LastCountedOn, DueOn: d.DueOn}
}

// plannedRefs reads what planned counts name: what their counts due do.
func (e *Endpoints) plannedRefs(ctx context.Context, ps []PlannedCount) (refs, error) {
	ds := make([]Due, len(ps))
	for i, p := range ps {
		ds[i] = p.Due
	}
	return e.dueRefs(ctx, ds)
}

// calendarSort pages the calendar by day, then stock row.
var calendarSort = pagination.Sort{Default: "planned_on", Fields: []pagination.Field{{Name: "planned_on", Column: "planned_on", Type: "date"}}}

// ListCycleCountCalendar implements GET /v1/cycle-count-calendar: the
// counts planned at an active plant of a company the caller may act in,
// by day over a range from its company's date today, filtered by storage
// location and indicator.
func (e *Endpoints) ListCycleCountCalendar(ctx context.Context, params gen.ListCycleCountCalendarParams) (gen.ListCycleCountCalendarRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	loc, indicator := apitypes.Ptr[uuid.UUID](params.StorageLocationID), apitypes.Ptr[uuid.UUID](params.IndicatorID)
	from, to := dayOf(params.From), dayOf(params.To)
	plant, today, err := e.plantToday(ctx, params.PlantID)
	if err != nil {
		return nil, err
	}
	// The entries' days depend on the company's date today (an overdue
	// count is planned today), so a page token belongs to that day and is
	// refused on another rather than skipping or repeating entries.
	ks, err := e.Pages.Keyset(calendarSort, fmt.Sprintf("listCycleCountCalendar|%s|%s|%s|%s|%s|%s", params.PlantID, loc, indicator,
		from.Format(time.DateOnly), to.Format(time.DateOnly), today.Format(time.DateOnly)), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of the count calendar: %w", err)
	}
	if err := calendarRange(from, to, today); err != nil {
		return nil, err
	}
	query, args := ks.SQL(calendarSelect, []any{plant.ID, loc, indicator, today, from, to})
	rows, _ := tx.Query(ctx, query, args...)
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PlannedCount, error) { return scanPlanned(r) })
	if err != nil {
		return nil, fmt.Errorf("inventory: count calendar of plant %s: %w", plant.Code, err)
	}
	items, next, err := apitypes.PageWith(ks, ps, func(p PlannedCount) (string, uuid.UUID) { return p.PlannedOn.Format(time.DateOnly), p.StockID },
		func(page []PlannedCount) (refs, error) { return e.plannedRefs(ctx, page) }, plannedAPI)
	if err != nil {
		return nil, err
	}
	return &gen.CycleCountCalendarPage{Items: items, NextPageToken: next}, nil
}
