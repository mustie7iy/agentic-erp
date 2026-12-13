package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The allocation cycles' list and a cycle's page with its runs (ADR-0064
// §5; SAP KSU5/KSV5's cycle). A cycle is not changed in this version of the
// API: its page shows it and leads to its run.

// allocCycleDone are the notices of what was just done to a cycle.
var allocCycleDone = map[string]i18n.Key{"created": i18n.AllocDoneCreated}

// allocCycleList is the cycles' list, by code: a company's (with the choice
// of its cost centers as senders) or every one the person may read, of a
// kind or a code.
func (s *Server) allocCycleList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.AllocCycleList{Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldAllocCode))), Kind: q.Get(ui.FieldAllocKind)}
	companies, options := s.allocCompanies(r, m, q.Get(ui.FieldCompany))
	l.Companies = options
	if m.may(permAllocWrite) {
		l.New = ui.NewAllocationCyclePath
	}
	params := gen.ListAllocationCyclesParams{PageSize: gen.NewOptInt32(allocPageSize), OrderBy: gen.NewOptString("code")}
	company, validCompany := idParam(q.Get(ui.FieldCompany))
	sender, validSender := idParam(q.Get(ui.FieldAllocSenderID))
	params.LegalEntityID, params.SenderCostCenterID = company, sender
	if l.Code != "" {
		params.Code = gen.NewOptString(l.Code)
	}
	if l.Kind != "" {
		params.Kind = gen.NewOptString(l.Kind)
	}
	if id, ok := company.Get(); ok {
		l.Senders = s.allocCenterOptions(r, id, q.Get(ui.FieldAllocSenderID))
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	status := http.StatusOK
	if !validCompany || !validSender || (l.Code != "" && !allocCode.MatchString(l.Code)) {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.AllocCycles(s.page(i18n.AllocCyclesTitle, ui.AllocationCyclesPath, p, m), l))
		return
	}
	res, err := s.API.ListAllocationCycles(ctx, params)
	if page, ok := res.(*gen.AllocationCyclePage); ok {
		l.Rows, l.More = allocCycleRows(page.Items, companies), nextList(ui.AllocationCyclesFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listAllocationCycles", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AllocProblems, i18n.AllocCyclesRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AllocCycles(s.page(i18n.AllocCyclesTitle, ui.AllocationCyclesPath, p, m), l))
}

// allocCenterOptions are the company's cost centers by code, by id as a
// filter or a form chooses them; nil when they could not be read (logged).
func (s *Server) allocCenterOptions(r *http.Request, company uuid.UUID, chosen string) []ui.Option {
	res, err := s.API.ListCostCenters(r.Context(), gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxCenters)})
	page, ok := res.(*gen.CostCenterPage)
	if !ok {
		s.lookupUnread(r.Context(), "listCostCenters", res, err)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, ui.Option{Value: c.ID.String(), Text: codeName(c.Code, c.Name), Selected: c.ID.String() == chosen})
	}
	return out
}

// allocCycleRows are a page of cycles as the list shows them.
func allocCycleRows(items []gen.AllocationCycle, companies map[string]string) []ui.AllocCycleRow {
	out := make([]ui.AllocCycleRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.AllocCycleRow{Path: ui.AllocationCyclePath(c.ID.String()), Code: c.Code, Name: c.Name,
			Company: allocNamed(companies, c.LegalEntityID.String()), Kind: labelOf(allocKinds, c.Kind), Basis: labelOf(allocBases, c.ShareBasis),
			Sender: c.SenderCostCenterCode, Receivers: len(c.Receivers)})
	}
	return out
}

// allocCycleDocument is a cycle's page.
func (s *Server) allocCycleDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	c, _, ok := s.readAllocCycle(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	cp := allocCyclePage(c, m)
	cp.Done = allocCycleDone[q.Get("done")]
	if period := allocPeriodOf(q.Get(ui.FieldYear), q.Get(ui.FieldPeriod)); q.Get("done") == "nothing" && period.yearErr == "" && period.periodErr == "" {
		cp.Nothing = strconv.Itoa(int(period.year)) + "/" + strconv.Itoa(int(period.period))
	}
	if !s.allocCycleRuns(w, r, p, m, c, &cp) {
		return
	}
	companies, _ := s.allocCompanies(r, m, "")
	cp.Company = allocNamed(companies, c.LegalEntityID.String())
	s.render(w, r, http.StatusOK, ui.AllocCycleDocument(s.page(i18n.AllocCycleOne, ui.AllocationCyclesPath, p, m), cp))
}

// readAllocCycle reads the cycle and its ETag. ok is false when the answer
// is already written: not found, or the refusal on a page of its own.
func (s *Server) readAllocCycle(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.AllocationCycle, string, bool) {
	res, err := s.API.GetAllocationCycle(r.Context(), gen.GetAllocationCycleParams{ID: id})
	got, ok := res.(*gen.GetAllocationCycleOKHeaders)
	if !ok {
		s.allocUnread(w, r, p, m, "getAllocationCycle", res, err, i18n.AllocCycleOne, ui.AllocationCyclesPath, i18n.AllocBackCycles)
		return gen.AllocationCycle{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// allocUnread answers a document's read that was refused: not found, or
// the refusal on a page of its own with the way back to the list.
func (s *Server) allocUnread(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, title i18n.Key,
	back string, backText i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, back, p, m), i18n.AllocDocRefused, back, backText,
			*explainIn(i18n.AllocProblems, i18n.AllocDocRefused, prob, m)))
	}
}

// allocCyclePage is a cycle as its page shows it: its segments, the
// cycle's own first, and the ways on.
func allocCyclePage(c gen.AllocationCycle, m me) ui.AllocCyclePage {
	cp := ui.AllocCyclePage{Code: c.Code, Name: c.Name, Kind: labelOf(allocKinds, c.Kind), Account: c.AssessmentAccountNumber.Or(""),
		Audit: auditLink(m, c.ID)}
	senders := c.Senders
	if len(senders) == 0 {
		senders = []gen.AllocationSender{{CostCenterID: c.SenderCostCenterID, CostCenterCode: c.SenderCostCenterCode}}
	}
	cp.Segments = append(cp.Segments, allocSegment(m, gen.AllocationSegment{Segment: 1, ShareBasis: c.ShareBasis,
		StatisticalKeyFigureID: c.StatisticalKeyFigureID, StatisticalKeyFigureCode: c.StatisticalKeyFigureCode, BasisAccounts: c.BasisAccounts,
		Senders: senders, Receivers: c.Receivers}))
	for _, seg := range c.Segments {
		cp.Segments = append(cp.Segments, allocSegment(m, seg))
	}
	if m.may(permAllocRun) {
		cp.Run = ui.AllocationCycleRunPath(c.ID.String())
	}
	return cp
}

// allocSegment is a segment as the cycle's page shows it.
func allocSegment(m me, seg gen.AllocationSegment) ui.AllocSegmentView {
	v := ui.AllocSegmentView{No: seg.Segment, Basis: labelOf(allocBases, seg.ShareBasis), KeyFigure: seg.StatisticalKeyFigureCode.Or("")}
	if id, ok := seg.StatisticalKeyFigureID.Get(); ok && m.may(permAllocKeyRead) {
		v.KeyPath = ui.KeyFigurePath(id.String())
	}
	for _, s := range seg.Senders {
		v.Senders = append(v.Senders, s.CostCenterCode)
	}
	for _, a := range seg.BasisAccounts {
		v.BasisAccounts = append(v.BasisAccounts, a.AccountNumber)
	}
	v.Receivers = allocReceivers(m, seg.Receivers)
	return v
}

// allocReceivers are a segment's receivers with their shares as the API
// wrote them, each linked to its cost center's page for a person who may
// open it.
func allocReceivers(m me, in []gen.AllocationReceiver) []ui.AllocReceiverView {
	out := make([]ui.AllocReceiverView, 0, len(in))
	for _, rc := range in {
		v := ui.AllocReceiverView{Center: rc.CostCenterCode, Path: centerLink(m, rc.CostCenterID), Percentage: rc.Percentage.Or("")}
		if a, ok := rc.Amount.Get(); ok {
			amount := moneyOf(a)
			v.Amount = &amount
		}
		out = append(out, v)
	}
	return out
}

// allocCycleRuns reads a page of the cycle's runs, the latest first. ok is
// false when the answer is already written; a refusal is shown in their
// place.
func (s *Server) allocCycleRuns(w http.ResponseWriter, r *http.Request, p *person, m me, c gen.AllocationCycle, cp *ui.AllocCyclePage) bool {
	q := r.URL.Query()
	params := gen.ListAllocationRunsParams{AllocationCycleID: gen.NewOptUUID(c.ID), PageSize: gen.NewOptInt32(allocPageSize)}
	if token := q.Get(ui.FieldPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	cp.RunsAll = ui.AllocationRunsFor(url.Values{ui.FieldAllocCycle: {c.ID.String()}})
	res, err := s.API.ListAllocationRuns(r.Context(), params)
	page, ok := res.(*gen.AllocationRunPage)
	if !ok {
		cp.RunsError, ok = s.inPlace(w, r, p, m, i18n.AllocProblems, "listAllocationRuns", res, err, i18n.AllocRunsRefused, "runs-refusal")
		return ok
	}
	cp.Runs = allocRunRows(page.Items, m)
	if next := page.NextPageToken.Or(""); next != "" {
		cp.RunsMore = ui.AllocationCyclePath(c.ID.String()) + "?" + url.Values{ui.FieldPage: {next}}.Encode()
	}
	return true
}

// allocRunRows are a page of runs as a list shows them, each entry linked
// for a person who may open it.
func allocRunRows(items []gen.AllocationRun, m me) []ui.AllocRunRow {
	out := make([]ui.AllocRunRow, 0, len(items))
	for _, run := range items {
		row := ui.AllocRunRow{Path: ui.AllocationRunPath(run.ID.String()), Cycle: run.AllocationCycleCode, CycleName: run.AllocationCycleName,
			Kind: labelOf(allocKinds, run.Kind), Year: run.FiscalYear, Period: run.FiscalPeriod, Posting: run.PostingDate,
			Sender: run.SenderCostCenterCode, Amount: moneyOf(run.Amount), Entry: run.JournalEntryNumber, Reversed: run.ReversalJournalEntryID.Set}
		if m.may(permReadEntries) {
			row.EntryPath = entryPath(run.JournalEntryID)
		}
		out = append(out, row)
	}
	return out
}
