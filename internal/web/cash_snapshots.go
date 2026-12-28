package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The snapshots of the liquidity forecast (listCashSnapshots,
// takeCashSnapshot, getCashSnapshot, listCashSnapshotFlows, ADR-0051 §6)
// and a snapshot's export to a treasury system (createCashExport, §14);
// lane scrcash, PO 2026-12-22. A snapshot taken and an export queued are
// real forms with their own idempotency keys; a snapshot is never
// changed, so neither carries a version.

// snapshotPageSize is how many snapshots or exports a page lists,
// snapshotMaxName the API's longest snapshot name.
const (
	snapshotPageSize = 25
	snapshotMaxName  = 200
)

// The notices of a snapshot's page.
var snapshotDone = map[string]i18n.Key{"taken": i18n.CashSnapshotTaken, "exported": i18n.CashExportQueued}

// snapshotPath is a snapshot's page.
func snapshotPath(id uuid.UUID) string { return ui.CashSnapshotPath(id.String()) }

// cashSnapshots are a company's snapshots, newest first, of the kind and
// dates the address names.
func (s *Server) cashSnapshots(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	l := ui.SnapshotList{Tabs: cashTabs(m, company, ui.CashSnapshotsPath), CashState: st, Filters: ui.SnapshotFilters{Companies: options,
		Kind: q.Get(ui.FieldSnapshotKind), From: strings.TrimSpace(q.Get(ui.FieldFrom)), To: strings.TrimSpace(q.Get(ui.FieldTo))}}
	mine := url.Values{}
	if company != uuid.Nil {
		mine.Set(ui.FieldCompany, company.String())
	}
	if m.may(permTakeSnapshot) {
		l.New = ui.CashFor(ui.NewCashSnapshotPath, mine)
	}
	if m.may(permReadCashExports) {
		l.Exports = ui.CashExportsFor(mine)
	}
	params := gen.ListCashSnapshotsParams{LegalEntityID: gen.NewOptUUID(company), Kind: optional(l.Filters.Kind),
		PageSize: gen.NewOptInt32(snapshotPageSize), PageToken: optional(q.Get("page"))}
	params.From, l.Filters.FromError = dateParam(l.Filters.From)
	params.To, l.Filters.ToError = dateParam(l.Filters.To)
	status := cashStatus(st)
	switch {
	case st.NoCompany || st.Invalid:
	case l.Filters.FromError != "" || l.Filters.ToError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListCashSnapshots(ctx, params)
		page, isPage := res.(*gen.CashSnapshotPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listCashSnapshots", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CashProblems, i18n.CashSnapshotsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = snapshotRows(page.Items)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.CashSnapshotsFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.CashSnapshots(s.page(i18n.CashSnapshotsTitle, ui.CashPath, p, m), l))
}

// snapshotRows are a page of snapshots as the list shows them.
func snapshotRows(items []gen.CashSnapshot) []ui.SnapshotRow {
	out := make([]ui.SnapshotRow, 0, len(items))
	for _, sn := range items {
		row := ui.SnapshotRow{Path: snapshotPath(sn.ID), Date: sn.SnapshotDate, Kind: labelOf(ui.CashSnapshotKinds, sn.Kind), Name: sn.Name.Or(""),
			Company: sn.CompanyCode, TakenAt: sn.TakenAt, Horizon: sn.HorizonEnd}
		for _, c := range sn.Currencies {
			row.Totals = append(row.Totals, moneyOf(c.Total))
		}
		out = append(out, row)
	}
	return out
}

// snapshotMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not take snapshots,
// the page that says so with 403 and no form.
func (s *Server) snapshotMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permTakeSnapshot) {
		s.render(w, r, http.StatusForbidden, ui.NewCashSnapshot(s.page(i18n.CashSnapshotTake, ui.CashPath, p, m), ui.SnapshotForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// newCashSnapshot is the form of a snapshot taken now, of the company the
// person came from.
func (s *Server) newCashSnapshot(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.snapshotMay(w, r, p)
	if !ok {
		return
	}
	options := companyOptions(s.companies(r.Context(), m), "")
	f := ui.SnapshotForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: options,
		Values: map[string]string{ui.FieldCompany: defaultCompanyIn(r.URL.Query(), recentCompany(r), options)}}
	s.render(w, r, http.StatusOK, ui.NewCashSnapshot(s.page(i18n.CashSnapshotTake, ui.CashPath, p, m), f))
}

// takeCashSnapshot takes the snapshot: done, its page says so; refused,
// the form says why and keeps what was typed.
func (s *Server) takeCashSnapshot(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCashSnapshotPath, i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.snapshotMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.SnapshotForm{CSRF: p.CSRF, Key: key, Values: map[string]string{ui.FieldCompany: r.PostForm.Get(ui.FieldCompany),
		ui.FieldName: strings.TrimSpace(r.PostForm.Get(ui.FieldName))}, Errors: map[string]ui.FormSaid{}}
	company, err := uuid.Parse(f.Values[ui.FieldCompany])
	if err != nil {
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.CashCompanyNeeded}
	}
	if n := utf8.RuneCountInString(f.Values[ui.FieldName]); n == 0 || n > snapshotMaxName {
		f.Errors[ui.FieldName] = ui.FormSaid{Key: i18n.CashSnapshotNameNeeded}
	}
	shell := s.page(i18n.CashSnapshotTake, ui.CashPath, p, m)
	if len(f.Errors) > 0 {
		f.Companies = companyOptions(s.companies(ctx, m), "")
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewCashSnapshot(shell, f))
		return
	}
	res, err := s.API.TakeCashSnapshot(ctx, &gen.CashSnapshotCreate{LegalEntityID: company, Name: f.Values[ui.FieldName]},
		gen.TakeCashSnapshotParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CashSnapshotHeaders); ok {
		http.Redirect(w, r, snapshotPath(got.Response.ID)+"?done=taken", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "takeCashSnapshot", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.CashWriteProblems, i18n.CashSnapshotTakeRefused, prob, m), uuid.NewString()
		fieldErrors(prob, f.Errors, map[string]string{"legal_entity_id": ui.FieldCompany, "name": ui.FieldName})
		f.Companies = companyOptions(s.companies(ctx, m), "")
		s.render(w, r, int(prob.Status), ui.NewCashSnapshot(shell, f))
	}
}

// fieldErrors marks the form's fields the API's refusal names, by the
// body's field each is typed in, with the refusal's code.
func fieldErrors(prob gen.Problem, errs map[string]ui.FormSaid, fields map[string]string) {
	why := ui.FormSaid{Key: i18n.CashWriteProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := fields[fe.Field]; ok {
			errs[name] = why
		}
	}
}

// cashSnapshot is a snapshot's page.
func (s *Server) cashSnapshot(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSnapshot(w, r, p, m, id, http.StatusOK, nil)
}

// showSnapshot reads the snapshot (getCashSnapshot) and renders its page
// with status: its export, for a person who may send one, fresh or as the
// person sent it with the API's refusal.
func (s *Server) showSnapshot(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, ef *ui.ExportForm) {
	ctx := r.Context()
	res, err := s.API.GetCashSnapshot(ctx, gen.GetCashSnapshotParams{ID: id})
	sn, ok := res.(*gen.CashSnapshot)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getCashSnapshot", res: res, err: err, title: i18n.CashSnapshotTitle, nav: ui.CashSnapshotsPath,
			heading: i18n.CashSnapshotRefusedTitle, backText: i18n.CashBack})
		return
	}
	sp := ui.SnapshotPage{Date: sn.SnapshotDate, Kind: labelOf(ui.CashSnapshotKinds, sn.Kind), Name: sn.Name.Or(""), Company: sn.CompanyCode,
		TakenAt: sn.TakenAt, TimeZone: sn.TimeZone, Horizon: sn.HorizonEnd, DocumentLevel: sn.DocumentLevelUntil, ConfigVersion: sn.ConfigVersion,
		Done: snapshotDone[r.URL.Query().Get("done")]}
	for _, c := range sn.Currencies {
		sp.Currencies = append(sp.Currencies, ui.SnapshotCurrency{Currency: c.Currency, Total: moneyOf(c.Total), Blocked: moneyOf(c.Blocked),
			BlockedReceipts: moneyOf(c.BlockedReceipts), Lines: c.LineCount,
			Flows: ui.CashFor(ui.CashSnapshotFlowsPath(id.String()), url.Values{ui.FieldCurrency: {c.Currency}})})
	}
	if m.may(permReadCashExports) {
		sp.Exports = ui.CashExportsFor(url.Values{ui.FieldSnapshot: {id.String()}})
	}
	if m.may(permSendExport) {
		if ef == nil {
			ef = &ui.ExportForm{Key: uuid.NewString()}
		}
		ef.Action, ef.CSRF, ef.Channels = ui.CashSnapshotExportPath(id.String()), p.CSRF, s.treasuryChannels(ctx, m)
		sp.Export = ef
	}
	s.render(w, r, status, ui.CashSnapshot(s.page(i18n.CashSnapshotTitle, ui.CashPath, p, m), sp))
}

// treasuryChannels are the active treasury export channels, offered to a
// person who may read connectors (listConnectors); nil, the channel is
// typed by its id: the person may not read them, or they could not be
// read (logged).
func (s *Server) treasuryChannels(ctx context.Context, m me) []ui.Option {
	if !m.may(permReadConnectors) {
		return nil
	}
	res, err := s.API.ListConnectors(ctx, gen.ListConnectorsParams{Kind: gen.NewOptString("treasury_export"), PageSize: gen.NewOptInt32(maxChannels)})
	page, ok := res.(*gen.ConnectorPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the treasury channels could not be read", unanswered("listConnectors", res, err)...)
		return nil
	}
	out := []ui.Option{}
	for _, c := range page.Items {
		if c.Status == "active" {
			out = append(out, ui.Option{Value: c.ID.String(), Text: c.Name})
		}
	}
	return out
}

// maxChannels is how many treasury channels the export offers, the API's
// largest page: a tenant has a handful.
const maxChannels = 100

// exportCashSnapshot queues the snapshot's export to the channel chosen
// (createCashExport): done, the export's page says so (the snapshot's for
// a person who may not read exports); refused, the snapshot's page says
// why and keeps the channel.
func (s *Server) exportCashSnapshot(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, snapshotPath(id), i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ef := &ui.ExportForm{Key: key, Channel: strings.TrimSpace(r.PostForm.Get(ui.FieldConnector))}
	channel, err := uuid.Parse(ef.Channel)
	if err != nil {
		ef.Error = i18n.CashExportChannelInvalid
		if ef.Channel == "" {
			ef.Error = i18n.CashExportChannelNeeded
		}
		s.showSnapshot(w, r, p, m, id, http.StatusUnprocessableEntity, ef)
		return
	}
	res, err := s.API.CreateCashExport(r.Context(), &gen.CashExportCreate{ConnectorID: channel}, gen.CreateCashExportParams{ID: id, IdempotencyKey: key})
	if got, ok := res.(*gen.CashExportHeaders); ok {
		to := snapshotPath(id) + "?done=exported"
		if m.may(permReadCashExports) {
			to = ui.CashExportPath(got.Response.ID.String()) + "?done=queued"
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createCashExport", res, err); show {
		ef.Refusal, ef.Key = explainIn(i18n.CashWriteProblems, i18n.CashExportRefusedTitle, prob, m), uuid.NewString()
		if prob.Code == "cash.export_channel_invalid" {
			ef.Error = i18n.CashProblemChannel
		}
		s.showSnapshot(w, r, p, m, id, int(prob.Status), ef)
	}
}

// cashSnapshotFlows are the lines a snapshot kept in one currency, a page
// at a time.
func (s *Server) cashSnapshotFlows(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := ui.SnapshotFlowFilters{CashLists: s.cashLists(r.Context(), m), Currency: strings.TrimSpace(q.Get(ui.FieldCurrency)), Item: strings.TrimSpace(q.Get(ui.FieldItem)),
		Source: q.Get(ui.FieldSource), From: strings.TrimSpace(q.Get(ui.FieldFrom)), To: strings.TrimSpace(q.Get(ui.FieldTo)),
		Unclassified: q.Get(ui.FieldUnclassified) == "true"}
	params := gen.ListCashSnapshotFlowsParams{ID: id, Currency: f.Currency, LiquidityItem: optional(f.Item), Unclassified: flagged(f.Unclassified),
		Source: optional(f.Source), PageSize: gen.NewOptInt32(flowPageSize), PageToken: optional(q.Get("page"))}
	if f.Currency != "" && !currencyCode.MatchString(f.Currency) {
		f.CurrencyError = i18n.CashCurrencyInvalid
	}
	params.From, f.FromError = dateParam(f.From)
	params.To, f.ToError = dateParam(f.To)
	fp := ui.SnapshotFlowsPage{Snapshot: snapshotPath(id), Action: ui.CashSnapshotFlowsPath(id.String())}
	status := http.StatusOK
	switch {
	case f.CurrencyError != "" || f.FromError != "" || f.ToError != "":
		status = http.StatusUnprocessableEntity
	case f.Currency == "":
	default:
		res, err := s.API.ListCashSnapshotFlows(r.Context(), params)
		page, isPage := res.(*gen.CashSnapshotFlowPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listCashSnapshotFlows", res, err)
			if !show {
				return
			}
			fp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashSnapshotFlowsRefusedTitle, prob, m), int(prob.Status)
		} else {
			fp.Date, fp.Flows = page.SnapshotDate, snapshotFlowsOf(*page, fp.Action, q)
		}
	}
	fp.Filters = f
	s.render(w, r, status, ui.CashSnapshotFlows(s.page(i18n.CashSnapshotFlowsTitle, ui.CashPath, p, m), fp))
}

// snapshotFlowsOf is a page of a snapshot's lines as the page shows it.
func snapshotFlowsOf(page gen.CashSnapshotFlowPage, action string, q url.Values) *ui.SnapshotFlowList {
	out := &ui.SnapshotFlowList{Total: moneyOf(page.Total), Count: page.Count}
	for _, fl := range page.Items {
		row := ui.SnapshotFlowRow{Line: fl.LineNo, Date: fl.ValueDate, Source: labelOf(ui.CashSources, fl.Source), Late: fl.Late,
			Certainty: labelOf(ui.CashCertainties, fl.Certainty), Item: fl.LiquidityItem.Or(""), Bank: fl.HouseBankCode.Or(""), Flows: fl.FlowCount,
			Amount: moneyOf(fl.Amount)}
		if end, ok := fl.BucketEnd.Get(); ok {
			row.End = end
		}
		for _, partner := range []gen.OptPartnerName{fl.Supplier, fl.Customer} {
			if n, ok := partner.Get(); ok {
				row.Partner = strings.TrimSpace(n.Number + " " + n.Name)
			}
		}
		if d, ok := fl.Document.Get(); ok {
			row.Document, row.Number = labelOf(ui.CashDocuments, d.Kind), d.Number.Or("")
		}
		out.Rows = append(out.Rows, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		out.More = ui.CashFor(action, with(q, "page", next))
	}
	return out
}

// exportStatuses are the exports' list's tabs, every status first.
var exportStatuses = []string{"", "pending", "delivered", "failed"}

// cashExports are the exports of snapshots, newest first, of the status,
// company and snapshot the address names.
func (s *Server) cashExports(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ExportList{Tabs: statusTabsOf(ui.CashExportsFor, q, exportStatuses, ui.CashExportStatuses, i18n.CashExportsAll),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Status: q.Get(ui.FieldStatus), Snapshot: q.Get(ui.FieldSnapshot)}
	params := gen.ListCashExportsParams{Status: optional(l.Status), PageSize: gen.NewOptInt32(snapshotPageSize), PageToken: optional(q.Get("page"))}
	var companyOK, snapshotOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.CashSnapshotID, snapshotOK = idParam(l.Snapshot)
	status := http.StatusOK
	if l.Invalid = !companyOK || !snapshotOK; l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListCashExports(ctx, params)
		page, isPage := res.(*gen.CashExportPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listCashExports", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CashProblems, i18n.CashExportsRefusedTitle, prob, m), int(prob.Status)
		} else {
			for _, x := range page.Items {
				l.Rows = append(l.Rows, exportRowOf(x, m))
			}
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.CashExportsFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.CashExports(s.page(i18n.CashExportsTitle, ui.CashPath, p, m), l))
}

// exportRowOf is an export as the list shows it, its snapshot linked for
// a person who may read it.
func exportRowOf(x gen.CashExport, m me) ui.ExportRow {
	row := ui.ExportRow{Path: ui.CashExportPath(x.ID.String()), Requested: x.CreatedAt, Company: x.CompanyCode, SnapshotDate: x.SnapshotDate,
		Channel: x.ConnectorName, Format: x.Format, Status: labelOf(ui.CashExportStatuses, x.Status), Attempts: x.Attempts, Delivered: instantOf(x.DeliveredAt)}
	if m.may(permReadCashForecast) {
		row.Snapshot = snapshotPath(x.CashSnapshotID)
	}
	return row
}

// The notices of an export's page.
var exportDone = map[string]i18n.Key{"queued": i18n.CashExportQueued}

// cashExport is an export's page.
func (s *Server) cashExport(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetCashExport(r.Context(), gen.GetCashExportParams{ID: id})
	x, ok := res.(*gen.CashExport)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getCashExport", res: res, err: err, title: i18n.CashExportTitle, nav: ui.CashExportsPath,
			heading: i18n.CashExportRefusedRead, backText: i18n.CashBack})
		return
	}
	row := exportRowOf(*x, m)
	ep := ui.ExportPage{Requested: x.CreatedAt, Status: row.Status, Company: x.CompanyCode, SnapshotDate: x.SnapshotDate, Snapshot: row.Snapshot,
		Channel: x.ConnectorName, Format: x.Format, Attempts: x.Attempts, NextAttempt: instantOf(x.NextAttemptAt), Delivered: row.Delivered,
		File: x.FileName.Or(""), SHA256: x.SHA256.Or(""), LastError: x.LastErrorCode.Or(""), Done: exportDone[r.URL.Query().Get("done")]}
	if v, ok := x.Resend.Get(); ok {
		ep.Resend = &v
	}
	s.render(w, r, http.StatusOK, ui.CashExport(s.page(i18n.CashExportTitle, ui.CashPath, p, m), ep))
}
