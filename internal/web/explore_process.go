package web

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The process maps of purchase to pay (getProcessMap, ADR-0080 As built
// T103b) and their event log's download (getProcessEventLog as CSV): a
// company's cases in a period, computed on read from the documents' links
// and the audit trail. The log names the kind of actor of each event,
// never who.

// exploreProcessMap is the process map's page: the company the address
// names, else the default (defaultCompany); the period it names, else
// the company's year to its date today.
func (s *Server) exploreProcessMap(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	e := ui.ExploreProcess{From: strings.TrimSpace(q.Get(ui.FieldFrom)), To: strings.TrimSpace(q.Get(ui.FieldTo))}
	if entities := s.entities(ctx, m); entities != nil {
		names := make(map[uuid.UUID]string, len(entities))
		for id, c := range entities {
			names[id] = codeName(c.Code, c.Name)
		}
		e.Companies = companyOptions(names, q.Get(ui.FieldCompany))
	}
	company := defaultCompany(q.Get(ui.FieldCompany), recentCompany(r), e.Companies)
	if e.From == "" && e.To == "" && company != "" {
		day, known := s.companyDay(ctx, m, company)
		if !known {
			day = s.now()
		}
		e.From, e.To = time.Date(day.Year(), 1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), day.Format(time.DateOnly)
	}
	from, fromBad := requiredDay(e.From)
	to, toBad := requiredDay(e.To)
	e.FromError, e.ToError = fromBad, toBad
	id, err := uuid.Parse(company)
	status := http.StatusOK
	switch {
	case company == "":
		e.Hint = i18n.ExploreProcessChoose
	case err != nil:
		e.Invalid, status = true, http.StatusBadRequest
	case fromBad != "" || toBad != "":
		status = http.StatusUnprocessableEntity
	default:
		params := gen.GetProcessMapParams{Process: exploreProcess, LegalEntityID: id, From: from.Value, To: to.Value}
		if status = s.exploreMapRead(w, r, p, m, params, &e); status == 0 {
			return
		}
	}
	s.render(w, r, status, ui.ExploreProcessMaps(s.page(i18n.ExploreProcessTitle, ui.ProcessMapsPath, p, m), e))
}

// exploreMapRead reads the map into the page and gives its status; 0 when
// an answer was written instead (apiFailed).
func (s *Server) exploreMapRead(w http.ResponseWriter, r *http.Request, p *person, m me, params gen.GetProcessMapParams, e *ui.ExploreProcess) int {
	res, err := s.API.GetProcessMap(r.Context(), params)
	got, ok := res.(*gen.ProcessMap)
	if !ok {
		refused, status, show := s.exploreRefused(w, r, p, m, "getProcessMap", res, err, i18n.ExploreProcessProblems, i18n.ExploreProcessRefused)
		if !show {
			return 0
		}
		e.Refusal = refused
		return status
	}
	e.Map = exploreMapOf(got)
	e.EventLog = ui.ExploreFor(ui.ProcessEventLogPath, exploreLogQuery(params))
	return http.StatusOK
}

// exploreLogQuery is the event log's address for the map's company and
// period.
func exploreLogQuery(params gen.GetProcessMapParams) url.Values {
	return url.Values{ui.FieldCompany: {params.LegalEntityID.String()}, ui.FieldFrom: {params.From.Format(time.DateOnly)},
		ui.FieldTo: {params.To.Format(time.DateOnly)}}
}

// exploreActivity is an activity in the person's words.
func exploreActivity(name string) ui.Label { return labelOf(ui.ExploreActivities, name) }

// exploreMapOf is the map as the page shows it, in the API's order.
func exploreMapOf(pm *gen.ProcessMap) *ui.ExploreProcessMap {
	out := &ui.ExploreProcessMap{Company: pm.CompanyCode, From: pm.From, To: pm.To, Cases: pm.CaseCount, OpenCases: pm.OpenCaseCount,
		Variants: pm.VariantCount}
	for _, a := range pm.Activities {
		out.Activities = append(out.Activities, ui.ExploreActivity{Name: exploreActivity(a.Activity), Events: a.EventCount, Cases: a.CaseCount})
	}
	for _, pr := range pm.Pairs {
		out.Pairs = append(out.Pairs, ui.ExplorePair{From: exploreActivity(pr.From), To: exploreActivity(pr.To), Count: pr.Count, Median: pr.MedianSeconds})
	}
	for _, v := range pm.Variants {
		path := ui.ExploreVariant{Cases: v.CaseCount, Open: v.OpenCaseCount, Share: v.SharePercent}
		for _, a := range v.Activities {
			path.Activities = append(path.Activities, exploreActivity(a))
		}
		out.Paths = append(out.Paths, path)
	}
	return out
}

// exploreEventLog is the event log's download: the API's own CSV of every
// page of cases (format csv, exportPageSize cases a page), its header
// once (appendCSVPage), up to maxExportPages pages; read whole before the
// first byte is written, so that a log over the limit is said on a page
// of its own rather than cut short in a file that looks whole.
func (s *Server) exploreEventLog(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	back := ui.ExploreFor(ui.ProcessMapsPath, url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}, ui.FieldFrom: {q.Get(ui.FieldFrom)},
		ui.FieldTo: {q.Get(ui.FieldTo)}})
	shell := s.page(i18n.ExploreProcessTitle, ui.ProcessMapsPath, p, m)
	id, err := uuid.Parse(q.Get(ui.FieldCompany))
	from, fromBad := requiredDay(q.Get(ui.FieldFrom))
	to, toBad := requiredDay(q.Get(ui.FieldTo))
	if err != nil || fromBad != "" || toBad != "" {
		s.render(w, r, http.StatusBadRequest, ui.Problem(shell, i18n.ExploreEventLogRefused, i18n.FilterInvalid, back, i18n.ExploreProcessBack))
		return
	}
	params := gen.GetProcessEventLogParams{Process: exploreProcess, LegalEntityID: id, From: from.Value, To: to.Value, Format: gen.NewOptString("csv"),
		PageSize: gen.NewOptInt32(exportPageSize)}
	var file bytes.Buffer
	for pages := 1; ; pages++ {
		res, err := s.API.GetProcessEventLog(r.Context(), params)
		page, isCSV := res.(*gen.GetProcessEventLogOKTextCsvHeaders)
		if !isCSV {
			if refused, status, show := s.exploreRefused(w, r, p, m, "getProcessEventLog", res, err, i18n.ExploreProcessProblems,
				i18n.ExploreEventLogRefused); show {
				s.render(w, r, status, ui.RefusalPage(shell, i18n.ExploreEventLogRefused, back, i18n.ExploreProcessBack, *refused))
			}
			return
		}
		appendCSVPage(&file, page.Response, pages > 1)
		if params.PageToken = page.NextPageToken; !params.PageToken.Set {
			break
		}
		if pages >= maxExportPages {
			s.render(w, r, http.StatusUnprocessableEntity, ui.Problem(shell, i18n.ReportTooManyTitle, i18n.ExploreEventLogTooMany, back,
				i18n.ExploreProcessBack))
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="event-log-`+params.From.Format(time.DateOnly)+`-`+params.To.Format(time.DateOnly)+`.csv"`)
	h.Set("Cache-Control", "no-store")
	// A person who left mid-download has nothing more to be told: the file
	// was whole when it was sent.
	_, _ = file.WriteTo(w)
}
