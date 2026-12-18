package web

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The receivables aging (getReceivablesAging, ADR-0063 §10, T75e/l/m): a
// company's customer open items on a key date, per customer or per profit
// center or segment, in the buckets the person chose, with the totals of
// every page; with getCurrentPrincipal, listLegalEntities and the
// company's day, four calls. Its download is the API's own CSV (format
// csv), page after page.

// agingQuery is what the aging is of: the company, the key date, the
// buckets (nil: the API's), which items, the date their days count from and
// what a row is ("": the API's defaults).
type agingQuery struct {
	company                uuid.UUID
	key                    gen.OptDate
	days                   []int32
	openOn, basis, groupBy string
}

// values are the query as the aging's address names it.
func (aq agingQuery) values(f ui.ReceivableAgingFilters) url.Values {
	return url.Values{ui.FieldCompany: {aq.company.String()}, ui.FieldKeyDate: {f.KeyDate}, ui.FieldAgingDays: {f.AgingDays},
		ui.FieldOpenOn: {aq.openOn}, ui.FieldAgingBasis: {aq.basis}, ui.FieldGroupBy: {aq.groupBy}}
}

// params are the API's parameters of a page of the aging in the format.
func (aq agingQuery) params(size int32, token, format string) gen.GetReceivablesAgingParams {
	params := gen.GetReceivablesAgingParams{LegalEntityID: aq.company, KeyDate: aq.key.Value, AgingDays: aq.days, PageSize: gen.NewOptInt32(size)}
	for _, v := range []struct {
		value string
		set   *gen.OptString
	}{{aq.openOn, &params.OpenOn}, {aq.basis, &params.AgingBasis}, {aq.groupBy, &params.GroupBy}, {format, &params.Format}, {token, &params.PageToken}} {
		if v.value != "" {
			*v.set = gen.NewOptString(v.value)
		}
	}
	return params
}

// receivablesAging is the aging: the company's (the default until chosen) on
// the key date (the company's today until chosen), a page of its rows.
func (s *Server) receivablesAging(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	ap := ui.ReceivableAgingPage{}
	aq, valid := s.receivableAgingQuery(ctx, m, q, recentCompany(r), &ap.Filters)
	status := http.StatusOK
	switch {
	case !valid:
		ap.Invalid, status = true, http.StatusBadRequest
	case aq.company == uuid.Nil:
		ap.NoCompany = true
	case ap.Filters.KeyDateError != "" || ap.Filters.AgingError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.GetReceivablesAging(ctx, aq.params(receivablePageSize, q.Get(ui.FieldPage), ""))
		aging, isAging := res.(*gen.ReceivablesAgingHeaders)
		if !isAging {
			refused, st, show := s.receivableRefusal(w, r, p, m, "getReceivablesAging", i18n.ReceivableAgingRefused, res, err)
			if !show {
				return
			}
			ap.Refusal, status = refused, st
			break
		}
		ap.Aging = receivableAgingOf(aging.Response)
		ap.More = nextList(ui.ReceivablesAgingFor, q, aging.Response.NextPageToken)
		ap.CSV = ui.ReceivablesFor(ui.ReceivablesAgingPath+ui.CSVSuffix, aq.values(ap.Filters))
	}
	s.render(w, r, status, ui.ReceivablesAging(s.page(i18n.ReceivableAgingTitle, ui.ReceivablesAgingPath, p, m), ap))
}

// receivableAgingQuery reads the aging's query into the page's filters: the
// companies to choose from, the key date (the company's today until
// chosen), the buckets, and the choices. valid is false when the company is
// no id or a choice none the API offers; a date or buckets that are wrong
// are their field's error. Without a company to show, the query's company
// is uuid.Nil.
func (s *Server) receivableAgingQuery(ctx context.Context, m me, q url.Values, recent string, f *ui.ReceivableAgingFilters) (agingQuery, bool) {
	*f = ui.ReceivableAgingFilters{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), KeyDate: q.Get(ui.FieldKeyDate),
		AgingDays: strings.TrimSpace(q.Get(ui.FieldAgingDays)), OpenOn: q.Get(ui.FieldOpenOn), Basis: q.Get(ui.FieldAgingBasis), GroupBy: q.Get(ui.FieldGroupBy)}
	aq := agingQuery{openOn: f.OpenOn, basis: f.Basis, groupBy: f.GroupBy}
	valid := offered(ui.ReceivableOpenOn, f.OpenOn) && offered(ui.ReceivableBases, f.Basis) && offered(ui.ReceivableGroupBys, f.GroupBy)
	asked := defaultCompany(q.Get(ui.FieldCompany), recent, f.Companies)
	if asked == "" {
		return aq, valid
	}
	id, err := uuid.Parse(asked)
	if err != nil {
		return aq, false
	}
	aq.company = id
	if f.KeyDate == "" && valid {
		f.KeyDate = s.today(ctx, m, asked)
	}
	aq.key, f.KeyDateError = requiredDay(f.KeyDate)
	aq.days, f.AgingError = agingDaysParam(f.AgingDays)
	return aq, valid
}

// offered reports whether v is one of the choices, or none.
func offered(of []ui.EnumValue, v string) bool {
	return v == "" || slices.ContainsFunc(of, func(e ui.EnumValue) bool { return e.Value == v })
}

// requiredDay is a date a page needs, or what is wrong: none, or no date.
func requiredDay(v string) (gen.OptDate, i18n.Key) {
	d, bad := dateParam(v)
	if bad == "" && !d.Set {
		bad = i18n.FilterDateInvalid
	}
	return d, bad
}

// receivableAgingOf is the aging as the page shows it: a row per customer,
// linked to its statement in the company up to the key date, or per
// profit center or segment.
func receivableAgingOf(a gen.ReceivablesAging) *ui.ReceivableAging {
	out := &ui.ReceivableAging{CompanyCode: a.CompanyCode, CompanyName: a.CompanyName, Currency: a.Currency, KeyDate: a.KeyDate, GroupBy: a.GroupBy,
		Totals: ui.ReceivableAgingRow{Customers: a.Totals.CustomerCount, Items: a.Totals.ItemCount, Amount: moneyOf(a.Totals.Amount),
			Buckets: receivableBuckets(a.Totals.Buckets)}}
	key := a.KeyDate.Format(time.DateOnly)
	for _, c := range a.Items {
		out.Rows = append(out.Rows, ui.ReceivableAgingRow{Code: c.CustomerNumber, Name: c.CustomerName, Items: c.ItemCount, Amount: moneyOf(c.Amount),
			Buckets: receivableBuckets(c.Buckets), Statement: ui.ReceivablesFor(ui.ReceivablesStatementPath, url.Values{
				ui.ReceivablesCustomer: {c.CustomerID.String()}, ui.FieldCompany: {a.LegalEntityID.String()}, ui.FieldTo: {key}})})
	}
	for _, g := range a.Groups {
		out.Rows = append(out.Rows, ui.ReceivableAgingRow{Code: g.ProfitCenterCode.Or(g.SegmentCode.Or("")), Name: g.ProfitCenterName.Or(g.SegmentName.Or("")),
			Customers: g.CustomerCount, Items: g.ItemCount, Amount: moneyOf(g.Amount), Buckets: receivableBuckets(g.Buckets)})
	}
	return out
}

// receivableBuckets are a row's buckets in the API's order.
func receivableBuckets(in []gen.ReceivablesAgingBucket) []ui.ReceivableBucket {
	out := make([]ui.ReceivableBucket, 0, len(in))
	for _, b := range in {
		out = append(out, ui.ReceivableBucket{Kind: labelOf(agingBuckets, b.Bucket), From: b.DaysFrom.Or(0), To: b.DaysTo.Or(0), Items: b.ItemCount,
			Amount: moneyOf(b.Amount)})
	}
	return out
}

// receivablesAgingCSV is the aging's download: the API's own CSV of every
// page the filters select (format csv), its header once and the totals'
// row, which the API writes on the last page, at the end; up to
// maxExportRows rows, read in pages of exportPageSize.
func (s *Server) receivablesAgingCSV(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	back := ui.ReceivablesFor(ui.ReceivablesAgingPath, q)
	f := ui.ReceivableAgingFilters{KeyDate: q.Get(ui.FieldKeyDate), AgingDays: strings.TrimSpace(q.Get(ui.FieldAgingDays))}
	aq := agingQuery{openOn: q.Get(ui.FieldOpenOn), basis: q.Get(ui.FieldAgingBasis), groupBy: q.Get(ui.FieldGroupBy)}
	company, err := uuid.Parse(q.Get(ui.FieldCompany))
	aq.company = company
	aq.key, f.KeyDateError = requiredDay(f.KeyDate)
	aq.days, f.AgingError = agingDaysParam(f.AgingDays)
	if err != nil || f.KeyDateError != "" || f.AgingError != "" || !offered(ui.ReceivableOpenOn, aq.openOn) || !offered(ui.ReceivableBases, aq.basis) ||
		!offered(ui.ReceivableGroupBys, aq.groupBy) {
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.page(i18n.ReceivableAgingTitle, ui.ReceivablesAgingPath, p, m), i18n.ReportRefusedTitle,
			i18n.FilterInvalid, back, i18n.ReceivableBackToAging))
		return
	}
	var file bytes.Buffer
	token := ""
	for pages := 1; ; pages++ {
		res, err := s.API.GetReceivablesAging(r.Context(), aq.params(exportPageSize, token, "csv"))
		page, isCSV := res.(*gen.GetReceivablesAgingOKTextCsvHeaders)
		if !isCSV {
			if refused, st, show := s.receivableRefusal(w, r, p, m, "getReceivablesAging", i18n.ReceivableAgingRefused, res, err); show {
				s.render(w, r, st, ui.RefusalPage(s.page(i18n.ReceivableAgingTitle, ui.ReceivablesAgingPath, p, m), i18n.ReceivableAgingRefused, back,
					i18n.ReceivableBackToAging, *refused))
			}
			return
		}
		appendCSVPage(&file, page.Response, pages > 1)
		token = page.NextPageToken.Or("")
		if token == "" {
			break
		}
		if pages >= maxExportRows/exportPageSize {
			s.render(w, r, http.StatusUnprocessableEntity, ui.Problem(s.page(i18n.ReceivableAgingTitle, ui.ReceivablesAgingPath, p, m),
				i18n.ReportTooManyTitle, i18n.ReceivableTooMany, back, i18n.ReceivableBackToAging))
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="receivables-aging-`+f.KeyDate+`.csv"`)
	h.Set("Cache-Control", "no-store")
	// A person who left mid-download has nothing more to be told: the file
	// was whole when it was sent.
	_, _ = file.WriteTo(w)
}

// appendCSVPage appends a page of the API's CSV to the file: the first
// whole, each later one without its first line (the byte order mark and
// the header the first page wrote). The header holds no line break, so
// the first line ends at the first one.
func appendCSVPage(file *bytes.Buffer, page io.Reader, later bool) {
	// The client read the answer whole before returning it (a bytes.Reader),
	// so reading it again cannot fail.
	b, _ := io.ReadAll(page)
	if later {
		_, b, _ = bytes.Cut(b, []byte("\n"))
	}
	file.Write(b)
}
