package web

import (
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An asset's page (getAsset; batch 122, lane fixedassets; ADR-0057 §5,
// §7; SAP AS03, AW01N-light) in three views: the overview, with its
// values and depreciation terms per ledger and its changes in estimate;
// its schedule in a ledger and fiscal year (getAssetSchedule, planned
// against booked depreciation); and its movements (listAssetMovements),
// each with its journal entry and the document it belongs to. At most
// three reads with who the person is, the view's own refused in its
// place. By its status and the person's permissions it offers the
// change form, the cancellation of a planned asset (cancelAsset, at the
// version read with the form's own idempotency key), and the postings'
// forms of the lanes assetpostings and assetretire.

// fixedAssetDone is the notice of what was just done, by the address's
// word.
var fixedAssetDone = map[string]i18n.Key{"created": i18n.FixedAssetDoneCreated, "changed": i18n.FixedAssetDoneChanged,
	"cancelled": i18n.FixedAssetDoneCancelled}

// The open enumerations the page names: a depreciation method, and a
// movement's kind (in the order the movements' filter offers them).
var (
	fixedAssetMethods = map[string]i18n.Key{ui.FixedAssetStraightLine: i18n.FixedAssetStraightLine,
		ui.FixedAssetDeclining: i18n.FixedAssetDeclining}
	fixedAssetKindOrder = []string{"acquisition", "depreciation", "impairment", "impairment_reversal", "transfer_in", "transfer_out", "retirement"}
	fixedAssetKinds     = map[string]i18n.Key{"acquisition": i18n.FixedAssetKindAcquisition, "depreciation": i18n.FixedAssetKindDepreciation,
		"impairment": i18n.FixedAssetKindImpairment, "impairment_reversal": i18n.FixedAssetKindImpairmentReversal,
		"transfer_in": i18n.FixedAssetKindTransferIn, "transfer_out": i18n.FixedAssetKindTransferOut, "retirement": i18n.FixedAssetKindRetirement}
)

// fixedAssetDocuments are the pages of the documents a movement belongs
// to, by the API's kind of document (the postings', retirements' and
// depreciation runs' lanes).
var fixedAssetDocuments = map[string]func(string) string{"acquisition": ui.AcquisitionPath, "impairment": ui.ImpairmentPath,
	"retirement": ui.RetirementPath, "transfer": ui.TransferPath, "depreciation_run": ui.DepreciationRunPath}

// fixedAssetMovesSize is how many movements the page shows at a time.
const fixedAssetMovesSize = 25

// fixedAssetDoc is an asset's page.
func (s *Server) fixedAssetDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showFixedAsset(w, r, p, m, id, http.StatusOK, nil)
}

// readFixedAsset reads the asset and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own with the way back to the list.
func (s *Server) readFixedAsset(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, title i18n.Key) (gen.Asset, string, bool) {
	res, err := s.API.GetAsset(r.Context(), gen.GetAssetParams{ID: id})
	got, ok := res.(*gen.GetAssetOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getAsset", res: res, err: err, title: title, nav: ui.FixedAssetsPath, heading: i18n.FixedAssetDocRefused,
			backText: i18n.FixedAssetBack})
		return gen.Asset{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// showFixedAsset reads the asset and renders its page in the address's
// view with status: its actions fresh (the asset's current ETag, a new
// idempotency key), and the API's refusal of what was asked.
func (s *Server) showFixedAsset(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	a, tag, ok := s.readFixedAsset(w, r, p, m, id, i18n.FixedAssetDocTitle)
	if !ok {
		return
	}
	q := r.URL.Query()
	fp := fixedAssetPageOf(a, m, p, tag, q)
	fp.Done, fp.Refusal = fixedAssetDone[q.Get("done")], refused
	switch fp.View {
	case ui.FixedAssetViewSchedule:
		if fp.Year == "" {
			fp.Year = s.year(r.Context(), m, a.LegalEntityID.String())
		}
		fp.Years = s.fiscalYears(r.Context(), m, a.LegalEntityID.String(), nil)
		ok = s.fixedAssetScheduleOf(w, r, p, m, id, q, &fp)
	case ui.FixedAssetViewMovements:
		fp.Years = s.fiscalYears(r.Context(), m, a.LegalEntityID.String(), nil)
		ok = s.fixedAssetMovesOf(w, r, p, m, id, q, &fp)
	}
	if ok {
		s.render(w, r, status, ui.FixedAsset(s.page(i18n.FixedAssetDocTitle, ui.FixedAssetsPath, p, m), fp))
	}
}

// fixedAssetViewOf is the view the address asks for, the overview for
// none or one the page does not have.
func fixedAssetViewOf(q url.Values) string {
	switch v := q.Get(ui.FieldFixedAssetView); v {
	case ui.FixedAssetViewSchedule, ui.FixedAssetViewMovements:
		return v
	}
	return ""
}

// fixedAssetPageOf is the asset as its page shows it in the view, with
// the actions and forms the person may use in its status: change it
// unless it is cancelled, cancel a planned one, acquire onto a planned or
// active one, and impair, retire or transfer an active one.
func fixedAssetPageOf(a gen.Asset, m me, p *person, tag string, q url.Values) ui.FixedAssetPage {
	path, id := fixedAssetPath(a.ID), a.ID.String()
	fp := ui.FixedAssetPage{Number: a.AssetNumber, Description: a.Description, Company: a.CompanyCode, Class: a.ClassCode + " " + a.ClassName,
		Status: labelOf(fixedAssetStatuses, a.Status), State: a.Status, Center: a.CostCenterCode.Or(""), Profit: a.ProfitCenterCode.Or(""),
		Capitalised: a.CapitalisedOn.Or(time.Time{}), Path: path, View: fixedAssetViewOf(q), Year: q.Get(ui.FieldYear)}
	if center, set := a.CostCenterID.Get(); set {
		fp.CenterPath = centerLink(m, center)
	}
	for _, v := range []struct {
		view  string
		label i18n.Key
	}{{"", i18n.FixedAssetViewOverview}, {ui.FixedAssetViewSchedule, i18n.FixedAssetViewSchedule}, {ui.FixedAssetViewMovements, i18n.FixedAssetViewMovements}} {
		tab := ui.StatusTab{Label: v.label, Path: path, Current: v.view == fp.View}
		if v.view != "" {
			tab.Path += "?" + url.Values{ui.FieldFixedAssetView: {v.view}}.Encode()
		}
		fp.Views = append(fp.Views, tab)
	}
	fixedAssetLedgersOf(a, q, &fp)
	byAsset := url.Values{ui.FieldAsset: {id}}
	fp.Documents = ui.FixedAssetDocuments{Acquisitions: ui.AcquisitionsFor(byAsset), Impairments: ui.ImpairmentsFor(byAsset),
		Retirements: ui.RetirementsFor(byAsset), Transfers: ui.TransfersFor(byAsset),
		Runs: ui.DepreciationRunsFor(url.Values{ui.FieldCompany: {a.LegalEntityID.String()}})}
	if m.may(permFixedAssetChange) && a.Status != "cancelled" {
		fp.Edit = ui.FixedAssetPart(id, ui.FixedAssetEdit)
	}
	if m.may(permFixedAssetChange) && a.Status == "planned" {
		fp.Cancel = &ui.FixedAssetAction{Action: ui.FixedAssetPart(id, ui.FixedAssetCancel), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if !m.may(permPostAssets) {
		return fp
	}
	if a.Status == "planned" || a.Status == "active" {
		fp.Acquire = ui.NewAcquisitionForAsset(id)
	}
	if a.Status == "active" {
		fp.Impair, fp.Retire, fp.Transfer = ui.NewImpairmentFor(id), ui.NewRetirementFor(id), ui.NewTransferFor(id)
	}
	return fp
}

// fixedAssetLedgersOf fills the overview's values, terms and changes in
// estimate per ledger, and the ledgers the views' forms offer (the
// asset's, the address's chosen).
func fixedAssetLedgersOf(a gen.Asset, q url.Values, fp *ui.FixedAssetPage) {
	for _, v := range a.Values {
		fp.Values = append(fp.Values, ui.FixedAssetValues{Ledger: v.LedgerCode, Cost: moneyOf(v.Cost), CostGroup: moneyOf(v.CostGc),
			Accumulated: moneyOf(v.Accumulated), AccumulatedGroup: moneyOf(v.AccumulatedGc), Net: moneyOf(v.NetBookValue), NetGroup: moneyOf(v.NetBookValueGc)})
	}
	for _, t := range a.Terms {
		terms := ui.FixedAssetTerms{Ledger: t.LedgerCode, Method: labelOf(fixedAssetMethods, t.Method), Life: t.UsefulLifeMonths,
			Factor: t.DecliningFactor.Or(""), Residual: moneyOf(t.ResidualValue), Start: t.DepreciationStart.Or(time.Time{}), Booked: fixedAssetBooked(t)}
		if held, ok := t.HeldForSale.Get(); ok {
			terms.Held = held.From
		}
		fp.Terms = append(fp.Terms, terms)
		for _, c := range t.EstimateChanges {
			fp.Estimates = append(fp.Estimates, ui.FixedAssetEstimate{Ledger: t.LedgerCode, Year: c.FiscalYear, Period: c.Period,
				Method: labelOf(fixedAssetMethods, c.Method), Life: c.UsefulLifeMonths, Factor: c.DecliningFactor.Or(""), Residual: moneyOf(c.ResidualValue)})
		}
		fp.Ledgers = append(fp.Ledgers, ui.Option{Value: t.LedgerID.String(), Text: t.LedgerCode + " " + t.LedgerName,
			Selected: t.LedgerID.String() == q.Get(ui.FieldLedger)})
	}
}

// fixedAssetBooked is the period a ledger's depreciation is booked
// through, as period/year; "" before the first.
func fixedAssetBooked(t gen.AssetTerms) string {
	year, ok := t.BookedThroughYear.Get()
	period, set := t.BookedThroughPeriod.Get()
	if !ok || !set {
		return ""
	}
	return fmt.Sprintf("%02d/%d", period, year)
}

// fixedAssetLedgerParam is the ledger the address names; none (the
// leading ledger, the API's default) when it names none. ok is false
// for one that is no id.
func fixedAssetLedgerParam(q url.Values) (gen.OptUUID, bool) { return idParam(q.Get(ui.FieldLedger)) }

// fixedAssetScheduleOf reads the asset's schedule in the ledger and
// fiscal year the address names (by default the year of the asset's
// company's date today, set by the caller) into its page; a year or a
// ledger that is not one is said on the year's field, and a refusal takes
// the schedule's place. ok is false when the answer was written instead.
func (s *Server) fixedAssetScheduleOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, fp *ui.FixedAssetPage) bool {
	year, wrong := numberIn(fp.Year, 1900, 2999, i18n.FixedAssetYearInvalid)
	ledger, valid := fixedAssetLedgerParam(q)
	if !valid {
		wrong = i18n.FixedAssetLedgerInvalid
	}
	if fp.YearError = wrong; wrong != "" {
		return true
	}
	res, err := s.API.GetAssetSchedule(r.Context(), gen.GetAssetScheduleParams{ID: id, LedgerID: ledger, FiscalYear: year})
	sc, ok := res.(*gen.AssetSchedule)
	if !ok {
		fp.ScheduleError, ok = s.inPlace(w, r, p, m, i18n.FixedAssetProblems, "getAssetSchedule", res, err, i18n.FixedAssetScheduleRefused,
			"schedule-refusal")
		return ok
	}
	out := &ui.FixedAssetSchedule{Ledger: sc.LedgerCode + " " + sc.LedgerName, Method: labelOf(fixedAssetMethods, sc.Method), Life: sc.UsefulLifeMonths,
		Factor: sc.DecliningFactor.Or(""), Residual: moneyOf(sc.ResidualValue), Start: sc.DepreciationStart.Or(time.Time{}),
		Planned: moneyOf(sc.Totals.Planned), Booked: moneyOf(sc.Totals.Booked)}
	for _, pd := range sc.Periods {
		out.Periods = append(out.Periods, ui.FixedAssetPeriod{Period: pd.Period, Start: pd.StartDate, End: pd.EndDate, Planned: moneyOf(pd.Planned),
			Booked: moneyOf(pd.Booked), Value: moneyOf(pd.NetBookValue)})
	}
	fp.Schedule = out
	return true
}

// fixedAssetMovesOf reads a page of the asset's movements of the ledger,
// fiscal year and kind the address names (every one by default) into
// its page; a year or a ledger that is not one is said on the year's
// field, and a refusal takes the movements' place. ok is false when the
// answer was written instead.
func (s *Server) fixedAssetMovesOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, fp *ui.FixedAssetPage) bool {
	kind := q.Get(ui.FieldFixedAssetKind)
	for _, k := range fixedAssetKindOrder {
		fp.Kinds = append(fp.Kinds, ui.FixedAssetChoice{Value: k, Label: labelOf(fixedAssetKinds, k), Selected: k == kind})
	}
	year, wrong := numberIn(fp.Year, 1900, 2999, i18n.FixedAssetYearInvalid)
	ledger, valid := fixedAssetLedgerParam(q)
	if !valid {
		wrong = i18n.FixedAssetLedgerInvalid
	}
	if fp.YearError = wrong; wrong != "" {
		return true
	}
	params := gen.ListAssetMovementsParams{ID: id, LedgerID: ledger, Kind: optional(kind), PageSize: gen.NewOptInt32(fixedAssetMovesSize),
		PageToken: optional(q.Get(ui.FieldFixedAssetMoves))}
	if year != 0 {
		params.FiscalYear = gen.NewOptInt32(year)
	}
	res, err := s.API.ListAssetMovements(r.Context(), params)
	page, ok := res.(*gen.AssetMovementPage)
	if !ok {
		fp.MovementsError, ok = s.inPlace(w, r, p, m, i18n.FixedAssetProblems, "listAssetMovements", res, err, i18n.FixedAssetMovementsRefused,
			"movements-refusal")
		return ok
	}
	for _, mv := range page.Items {
		row := ui.FixedAssetMovement{Seq: mv.Seq, Ledger: mv.LedgerCode, Kind: labelOf(fixedAssetKinds, mv.Kind), Value: mv.ValueDate,
			Posted: mv.PostingDate, Cost: moneyOf(mv.Cost), Accumulated: moneyOf(mv.Accumulated), Number: mv.DocumentNumber.Or(""),
			Reverses: mv.ReversesID.Set, Reversed: mv.ReversedByID.Set}
		if m.may(permReadEntries) {
			row.Entry = entryLink(mv.JournalEntryID)
		}
		if doc, known := fixedAssetDocuments[mv.DocumentKind]; known {
			row.Document = doc(mv.DocumentID.String())
		}
		fp.Movements = append(fp.Movements, row)
	}
	if next, more := page.NextPageToken.Get(); more {
		fp.MovementsMore = fp.Path + "?" + with(without(q, "done"), ui.FieldFixedAssetMoves, next).Encode()
	}
	return true
}

// fixedAssetCancel cancels a planned asset created in error, at the
// version the page read with the form's own key: done, the asset's page
// says so; refused, it is drawn again fresh with the refusal.
func (s *Server) fixedAssetCancel(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, fixedAssetPath(id), i18n.FixedAssetBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.CancelAsset(r.Context(), gen.CancelAssetParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateAssetOKHeaders); done {
		http.Redirect(w, r, fixedAssetPath(id)+"?done=cancelled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "cancelAsset", res, err); show {
		s.showFixedAsset(w, r, p, m, id, int(prob.Status), explainIn(i18n.FixedAssetProblems, i18n.FixedAssetCancelRefused, prob, m))
	}
}
