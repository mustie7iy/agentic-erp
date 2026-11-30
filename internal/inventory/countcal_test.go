package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

const calendar = "/v1/cycle-count-calendar"

// calendarSetup is cycleSetup with the API's clock stopped at the moment
// it starts, so every call of a count calendar test, the postings and
// counts included, takes one company day, a run across midnight UTC too.
func calendarSetup(t *testing.T) env {
	t.Helper()
	return stopped(t, cycleSetup(t))
}

// stopped is the env with the API's clock stopped now (calendarSetup).
func stopped(t *testing.T, e env) env {
	t.Helper()
	e.now = time.Now().UTC()
	e.API = apitest.NewWith(t, func(c *app.Config) { c.Now = func() time.Time { return e.now } })
	return e
}

// today is the test companies' date on the stopped clock: they set no
// time zone, so their day is UTC's.
func (e env) today() time.Time {
	return time.Date(e.now.Year(), e.now.Month(), e.now.Day(), 0, 0, 0, 0, time.UTC)
}

// offset is a day as "+n", n days after today.
func (e env) offset(d time.Time) string { return fmt.Sprintf("+%d", int(d.Sub(e.today()).Hours()/24)) }

// calendarHandler is the inventory handler on the stopped clock shift
// days on, as the API wires it.
func (e env) calendarHandler(t *testing.T, shift int) *inventory.Endpoints {
	t.Helper()
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	return app.Inventory(app.Config{Pages: pages, Now: func() time.Time { return e.now.AddDate(0, 0, shift) }})
}

// calendarOf reads P1's calendar from today plus from to today plus to
// with the clock shift days on (through the handler, as the API wires it)
// and returns its entries as "day location [due day] [open number]" each,
// the days as offsets from today.
func (e env) calendarOf(t *testing.T, shift, from, to int, params gen.ListCycleCountCalendarParams) string {
	t.Helper()
	h := e.calendarHandler(t, shift)
	params.PlantID, params.From, params.To = e.p1, e.today().AddDate(0, 0, from), e.today().AddDate(0, 0, to)
	var out []string
	err := e.inRequest(t, func(ctx context.Context) error {
		res, err := h.ListCycleCountCalendar(ctx, params)
		if err != nil {
			return err
		}
		for _, p := range res.(*gen.CycleCountCalendarPage).Items {
			s := e.offset(p.PlannedOn) + " " + p.StorageLocationCode
			if due, ok := p.DueOn.Get(); ok {
				s += " due" + e.offset(due)
			}
			if p.Status != "planned" {
				s += " " + p.Status + " " + p.OpenCountNumber.Value
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "; ")
}

// TestCountCalendar: a material with an indicator is planned at each
// storage location it has stock at on its next count's day (today when
// never counted or overdue, else its last count plus the interval) and
// every interval after it within the range, by day, then stock row; one
// an open count holds is shown once, on its next count's day, as count
// open, and not planned again; the calendar filters.
func TestCountCalendar(t *testing.T) {
	e := calendarSetup(t)
	e.post(t, "561", e.item("10", "EA", nil), e.item("4", "EA", map[string]any{"storage_location_id": e.s2}))
	a := e.indicator(t, e.p1, "A", 30)
	e.assign(t, e.bracket, a)
	none := gen.ListCycleCountCalendarParams{}
	if got, want := e.calendarOf(t, 0, 0, 91, none), "+0 S1; +0 S2; +30 S1; +30 S2; +60 S1; +60 S2; +90 S1; +90 S2"; got != want {
		t.Errorf("never counted: got %q, want %q", got, want)
	}
	if got, want := e.calendarOf(t, 0, 31, 61, none), "+60 S1; +60 S2"; got != want {
		t.Errorf("a range from day 31: got %q, want %q", got, want)
	}
	doc := e.counted(t, []string{e.bracket}, "10")
	d, _ := e.Must(200, "GET", counts+"/"+doc, "", "")
	open := fmt.Sprintf("+0 S1 count_open %v", d["number"])
	if got, want := e.calendarOf(t, 0, 0, 91, none), open+"; +0 S2; +30 S2; +60 S2; +90 S2"; got != want {
		t.Errorf("while a count holds S1: got %q, want %q", got, want)
	}
	e.postDiffs(t, doc, 200)
	counted := "+0 S2; +30 S1 due+30; +30 S2; +60 S1 due+30; +60 S2; +90 S1 due+30; +90 S2"
	if got := e.calendarOf(t, 0, 0, 91, none); got != counted {
		t.Errorf("counted today: got %q, want %q", got, counted)
	}
	t.Run("overdue", func(t *testing.T) {
		want := "+45 S1 due+30; +45 S2; +75 S1 due+30; +75 S2; +105 S1 due+30; +105 S2; +135 S1 due+30; +135 S2"
		if got := e.calendarOf(t, 45, 45, 136, none); got != want {
			t.Errorf("45 days on: got %q, want %q", got, want)
		}
	})
	t.Run("filters", func(t *testing.T) {
		if got, want := e.calendarOf(t, 0, 0, 40, gen.ListCycleCountCalendarParams{StorageLocationID: gen.NewOptUUID(e.s1)}), "+30 S1 due+30"; got != want {
			t.Errorf("at S1: got %q, want %q", got, want)
		}
		other := e.indicator(t, e.p1, "B", 90)
		if got := e.calendarOf(t, 0, 0, 91, gen.ListCycleCountCalendarParams{IndicatorID: gen.NewOptUUID(uuid.MustParse(other["id"].(string)))}); got != "" {
			t.Errorf("of another indicator: got %q, want none", got)
		}
	})
	t.Run("through the API", func(t *testing.T) {
		page, _ := e.Must(200, "GET", fmt.Sprintf("%s?plant_id=%s&storage_location_id=%s&from=%s&to=%s", calendar, e.p1, e.s1,
			e.today().AddDate(0, 0, 30).Format(time.DateOnly), e.today().AddDate(0, 0, 59).Format(time.DateOnly)), "", "")
		items := rows(t, page, "items")
		if len(items) != 1 {
			t.Fatalf("days 30 to 59 at S1: got %v, want one", items)
		}
		it := items[0]
		got := fmt.Sprintf("%v %v %v/%v %v %v %v %v %v %v %v %v", it["planned_on"], it["status"], it["plant_code"], it["storage_location_code"],
			it["storage_location_name"], it["company_code"], it["material_description"], it["indicator_code"], it["interval_days"], it["due_on"],
			it["last_counted_on"], it["open_count_id"])
		day := e.today().AddDate(0, 0, 30).Format(time.DateOnly)
		if want := fmt.Sprintf("%s planned P1/S1 Unit S1 2000 Machined bracket M10 A 30 %s %s <nil>", day, day, e.today().Format(time.DateOnly)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("an open count beyond the range", func(t *testing.T) {
		e.counted(t, []string{e.bracket}, "10")
		if got, want := e.calendarOf(t, 0, 0, 29, gen.ListCycleCountCalendarParams{StorageLocationID: gen.NewOptUUID(e.s1)}), ""; got != want {
			t.Errorf("days 0 to 29: got %q, want %q", got, want)
		}
		if got, want := e.calendarOf(t, 0, 31, 91, gen.ListCycleCountCalendarParams{StorageLocationID: gen.NewOptUUID(e.s1)}), ""; got != want {
			t.Errorf("days 31 to 91: got %q, want %q: not planned again", got, want)
		}
	})
	t.Run("no stock left", func(t *testing.T) {
		e.post(t, "201", e.item("4", "EA", map[string]any{"storage_location_id": e.s2, "cost_center_id": e.c1}))
		if got := e.calendarOf(t, 0, 0, 91, gen.ListCycleCountCalendarParams{StorageLocationID: gen.NewOptUUID(e.s2)}); got != "" {
			t.Errorf("S2 emptied: got %q, want none", got)
		}
	})
}

// TestCountCalendarRefused: a range before today, ending before it
// starts or longer than 92 days, and a plant that is none, are refused.
func TestCountCalendarRefused(t *testing.T) {
	e := calendarSetup(t)
	day := func(n int) string { return e.today().AddDate(0, 0, n).Format(time.DateOnly) }
	for name, c := range map[string]struct {
		plant       uuid.UUID
		from, to    string
		code, field string
	}{
		"starting yesterday":          {e.p1, day(-1), day(10), "inventory.count_calendar_range_invalid", "from"},
		"ending before it starts":     {e.p1, day(5), day(4), "inventory.count_calendar_range_invalid", "to"},
		"of 93 days":                  {e.p1, day(0), day(92), "inventory.count_calendar_range_invalid", "to"},
		"a storage location as plant": {e.s1, day(0), day(10), "inventory.plant_invalid", "plant_id"},
	} {
		t.Run(name, func(t *testing.T) {
			e.refused(t, "GET", fmt.Sprintf("%s?plant_id=%s&from=%s&to=%s", calendar, c.plant, c.from, c.to), "", "", 422, c.code, c.field)
		})
	}
	page, _ := e.Must(200, "GET", fmt.Sprintf("%s?plant_id=%s&from=%s&to=%s", calendar, e.p1, day(0), day(91)), "", "")
	if items := rows(t, page, "items"); len(items) != 0 {
		t.Errorf("92 days, nothing planned: got %v, want none", items)
	}
}

// TestCountCalendarPages: the calendar pages by day, then stock row,
// across a page boundary within a day and between days.
func TestCountCalendarPages(t *testing.T) {
	e := calendarSetup(t)
	e.post(t, "561", e.item("10", "EA", nil), e.item("4", "EA", map[string]any{"storage_location_id": e.s2}))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 1))
	var seen []string
	path := fmt.Sprintf("%s?plant_id=%s&from=%s&to=%s&page_size=1", calendar, e.p1, e.today().Format(time.DateOnly),
		e.today().AddDate(0, 0, 2).Format(time.DateOnly))
	for token := ""; ; {
		url := path
		if token != "" {
			url += "&page_token=" + token
		}
		page, _ := e.Must(200, "GET", url, "", "")
		for _, it := range rows(t, page, "items") {
			planned, err := time.Parse(time.DateOnly, fmt.Sprint(it["planned_on"]))
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, e.offset(planned)+" "+fmt.Sprint(it["storage_location_code"]))
		}
		next, ok := page["next_page_token"].(string)
		if !ok {
			break
		}
		token = next
	}
	if got, want := strings.Join(seen, ", "), "+0 S1, +0 S2, +1 S1, +1 S2, +2 S1, +2 S2"; got != want {
		t.Errorf("pages: got %q, want %q", got, want)
	}
}

// TestCountCalendarDatabaseFailures: every database error of the calendar
// is answered as an error, none outside a unit of work, and its page size
// is checked.
func TestCountCalendarDatabaseFailures(t *testing.T) {
	e := calendarSetup(t)
	h := e.calendarHandler(t, 0)
	e.post(t, "561", e.item("10", "EA", nil))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 30))
	params := gen.ListCycleCountCalendarParams{PlantID: e.p1, From: e.today(), To: e.today().AddDate(0, 0, 60)}
	call := func(ctx context.Context) error {
		_, err := h.ListCycleCountCalendar(ctx, params)
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "list the count calendar", call)
	params.PageSize = gen.NewOptInt32(0)
	if p := problem.From(e.inRequest(t, call)); p == nil || p.Code != "request.invalid_page_size" {
		t.Errorf("page size 0: got %v, want request.invalid_page_size", p)
	}
}

// TestCountCalendarAfterAReason (batch 104S integration: S2c4 × S2d3): a
// count posted with a difference and its reason moves the material's
// next planned count as any posted count does, to the count's day plus
// the interval.
func TestCountCalendarAfterAReason(t *testing.T) {
	e := stopped(t, setupConfigured(t, withCountReasons, append([]string{"inventory.count_plan.write"}, countPerms...)...))
	e.post(t, "561", e.item("10", "EA", nil))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 30))
	id := apitest.String(t, e.count(t, e.bracket), "id")
	e.enterReasons(t, id, 200, [3]string{"1", "8", "DMG"})
	e.postDiffs(t, id, 200)
	if got, want := e.calendarOf(t, 0, 0, 61, gen.ListCycleCountCalendarParams{}), "+30 S1 due+30; +60 S1 due+30"; got != want {
		t.Errorf("after a loss posted with its reason: got %q, want %q", got, want)
	}
}

// TestCountCalendarTokenOfADay: a page token belongs to the company's day
// it was given on; read on the next day it is refused, since the entries'
// days depend on today, rather than skipping or repeating entries.
func TestCountCalendarTokenOfADay(t *testing.T) {
	e := calendarSetup(t)
	e.post(t, "561", e.item("10", "EA", nil), e.item("4", "EA", map[string]any{"storage_location_id": e.s2}))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 30))
	params := gen.ListCycleCountCalendarParams{PlantID: e.p1, From: e.today().AddDate(0, 0, 1), To: e.today().AddDate(0, 0, 40),
		PageSize: gen.NewOptInt32(1)}
	var token string
	if err := e.inRequest(t, func(ctx context.Context) error {
		res, err := e.calendarHandler(t, 0).ListCycleCountCalendar(ctx, params)
		if err != nil {
			return err
		}
		token = res.(*gen.CycleCountCalendarPage).NextPageToken.Value
		return nil
	}); err != nil || token == "" {
		t.Fatalf("the first page: got %v, token %q; want a next page", err, token)
	}
	params.PageToken = gen.NewOptString(token)
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := e.calendarHandler(t, 1).ListCycleCountCalendar(ctx, params)
		return err
	})
	if p := problem.From(err); p == nil || p.Code != "request.invalid_page_token" {
		t.Errorf("the token on the next day: got %v, want request.invalid_page_token", err)
	}
}
