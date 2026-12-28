package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The liquidity forecast's variance (getLiquidityForecastVariance) and
// the documents behind its attribution (listForecastVarianceDocuments),
// ADR-0051 §11; lane scrcash, PO 2026-12-22. The API needs a range:
// without one in the address the page compares the last varianceDays days
// up to the company's date today, by day, with the snapshot taken seven
// days before (the API's default lag), a default the person changes in
// the filters.

// varianceDays is how many days the variance compares until the address
// says.
const varianceDays = 7

// varianceQuery are the variance's parameters as the address names them,
// the range defaulted to the last varianceDays days up to the company's
// date and the lag and grain to the API's defaults.
func (s *Server) varianceQuery(ctx context.Context, m me, company uuid.UUID, q url.Values, f *ui.VarianceFilters) {
	f.From, f.To = strings.TrimSpace(q.Get(ui.FieldFrom)), strings.TrimSpace(q.Get(ui.FieldTo))
	f.Lag, f.Grain = cmp.Or(q.Get(ui.FieldLag), "7"), cmp.Or(q.Get(ui.FieldGrain), "day")
	if f.From != "" || f.To != "" {
		return
	}
	if day, ok := s.companyDay(ctx, m, company.String()); ok {
		f.From, f.To = day.AddDate(0, 0, 1-varianceDays).Format("2006-01-02"), day.Format("2006-01-02")
	}
}

// varianceParams are the variance's parameters as the API takes them; ok
// is false when a date is wrong (said in f) or missing.
func lvParams(company uuid.UUID, f *ui.VarianceFilters) (gen.GetLiquidityForecastVarianceParams, bool) {
	from, fromErr := dateParam(f.From)
	to, toErr := dateParam(f.To)
	f.FromError, f.ToError = fromErr, toErr
	p := gen.GetLiquidityForecastVarianceParams{LegalEntityID: company, From: from.Value, To: to.Value, Grain: optional(f.Grain)}
	if lag, err := strconv.ParseInt(f.Lag, 10, 32); err == nil {
		p.Lag = gen.NewOptInt32(int32(lag))
	}
	return p, from.Set && to.Set
}

// varianceLink is the variance's query: the company and its parameters.
func varianceLink(company uuid.UUID, f ui.VarianceFilters) url.Values {
	return url.Values{ui.FieldCompany: {company.String()}, ui.FieldFrom: {f.From}, ui.FieldTo: {f.To}, ui.FieldLag: {f.Lag}, ui.FieldGrain: {f.Grain}}
}

// noSnapshot is the API's code for a variance whose snapshot was not
// taken.
const noSnapshot = "cash.snapshot_not_taken"

// cashVariance is a company's forecast variance over the range the
// address names, or the default one.
func (s *Server) cashVariance(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	vp := ui.LiquidityVariancePage{Tabs: cashTabs(m, company, ui.CashVariancePath), CashState: st, Filters: ui.VarianceFilters{Companies: options}}
	if company != uuid.Nil {
		vp.Comments = ui.CashCommentsFor(url.Values{ui.FieldCompany: {company.String()}})
	}
	status := cashStatus(st)
	if st.NoCompany || st.Invalid {
		s.render(w, r, status, ui.CashVariance(s.page(i18n.CashVarianceTitle, ui.CashPath, p, m), vp))
		return
	}
	s.varianceQuery(ctx, m, company, q, &vp.Filters)
	params, complete := lvParams(company, &vp.Filters)
	switch {
	case vp.Filters.FromError != "" || vp.Filters.ToError != "":
		status = http.StatusUnprocessableEntity
	case !complete:
	default:
		res, err := s.API.GetLiquidityForecastVariance(ctx, params)
		v, isVariance := res.(*gen.LiquidityForecastVariance)
		if !isVariance {
			prob, show := s.refusal(w, r, p, "getLiquidityForecastVariance", res, err)
			if !show {
				return
			}
			vp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashVarianceRefusedTitle, prob, m), int(prob.Status)
			if prob.Code == noSnapshot {
				// Days no snapshot was taken for are no wrong request but
				// a variance with nothing to compare: the page says so.
				status = http.StatusOK
			}
		} else {
			vp.Variance = varianceOf(*v, varianceLink(company, vp.Filters), m)
		}
	}
	s.render(w, r, status, ui.CashVariance(s.page(i18n.CashVarianceTitle, ui.CashPath, p, m), vp))
}

// lvFigures are a forecast, its actual and the variance as the API wrote
// them.
func lvFigures(f gen.LiquidityForecastVarianceFigures) ui.VarianceFigures {
	return ui.VarianceFigures{Forecast: moneyOf(f.Forecast), Actual: moneyOf(f.Actual), Variance: moneyOf(f.Variance), Percent: string(f.VariancePercent.Or(""))}
}

// cellOf is a cell's figures with its variance's causes.
func cellOf(c gen.LiquidityForecastVarianceCell) ui.VarianceCell {
	a := c.Attribution
	return ui.VarianceCell{VarianceFigures: ui.VarianceFigures{Forecast: moneyOf(c.Forecast), Actual: moneyOf(c.Actual), Variance: moneyOf(c.Variance),
		Percent: string(c.VariancePercent.Or(""))}, Timing: moneyOf(a.Timing), Amount: moneyOf(a.Amount), New: moneyOf(a.New), Missing: moneyOf(a.Missing),
		Unclassified: moneyOf(a.Unclassified)}
}

// varianceOf is the variance as the page shows it: each item's row
// leading to its documents and, for a person who may comment, to its
// comment; link is the variance's query.
func varianceOf(v gen.LiquidityForecastVariance, link url.Values, m me) *ui.Variance {
	out := &ui.Variance{ReadDate: v.ReadDate, SnapshotDate: v.Snapshot.SnapshotDate, Snapshot: snapshotPath(v.Snapshot.ID),
		DocumentLevel: v.Snapshot.DocumentLevelUntil}
	if b, ok := v.Beyond.Get(); ok {
		out.Beyond = &[2]time.Time{b.From, b.To}
	}
	for _, c := range v.Currencies {
		cur := ui.VarianceCurrency{Currency: c.Currency, Total: cellOf(c.Total)}
		for i, cell := range c.Buckets {
			period := ui.VariancePeriod{VarianceCell: cellOf(cell)}
			if i < len(v.Buckets) {
				period.Start, period.End = v.Buckets[i].Start, v.Buckets[i].End
			}
			cur.Periods = append(cur.Periods, period)
		}
		if b, ok := c.Beyond.Get(); ok {
			figures := lvFigures(b)
			cur.Beyond = &figures
		}
		for _, it := range c.Items {
			row := ui.VarianceItem{Code: it.LiquidityItem.Or(""), Name: it.Name.Or(""), Level: it.Level, Total: cellOf(it.Total)}
			mine := with(link, ui.FieldCurrency, c.Currency)
			if row.Code == "" {
				mine.Set(ui.FieldUnclassified, "true")
			} else {
				mine.Set(ui.FieldItem, row.Code)
			}
			row.Documents = ui.CashFor(ui.CashVarianceDocumentsPath, mine)
			if m.may(permCommentVariance) {
				mine.Del(ui.FieldCurrency)
				mine.Del(ui.FieldGrain)
				row.Comment = ui.CashFor(ui.NewCashCommentPath, mine)
			}
			cur.Items = append(cur.Items, row)
		}
		out.Currencies = append(out.Currencies, cur)
	}
	return out
}

// variancePageSize is how many documents a page lists.
const variancePageSize = 50

// cashVarianceDocuments are the documents behind the variance's
// attribution, a page at a time, of the row, side, cause and currency the
// address names.
func (s *Server) cashVarianceDocuments(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	f := ui.VarianceDocFilters{CashLists: s.cashLists(ctx, m), Variance: ui.VarianceFilters{Companies: options}, Item: strings.TrimSpace(q.Get(ui.FieldItem)),
		Unclassified: q.Get(ui.FieldUnclassified) == "true", Side: q.Get(ui.FieldSide), Attribution: q.Get(ui.FieldAttribution),
		Currency: strings.TrimSpace(q.Get(ui.FieldCurrency))}
	dp := ui.VarianceDocsPage{CashState: st, Variance: ui.CashVariancePath}
	status := cashStatus(st)
	if !st.NoCompany && !st.Invalid {
		s.varianceQuery(ctx, m, company, q, &f.Variance)
		dp.Variance = ui.CashFor(ui.CashVariancePath, varianceLink(company, f.Variance))
		status = s.readVarianceDocuments(w, r, p, m, company, q, &f, &dp)
	}
	if status == 0 {
		return
	}
	dp.Filters = f
	s.render(w, r, status, ui.CashVarianceDocuments(s.page(i18n.CashVarianceDocsTitle, ui.CashPath, p, m), dp))
}

// readVarianceDocuments reads the documents into dp and is the page's
// status; 0 when the answer is written.
func (s *Server) readVarianceDocuments(w http.ResponseWriter, r *http.Request, p *person, m me, company uuid.UUID, q url.Values,
	f *ui.VarianceDocFilters, dp *ui.VarianceDocsPage) int {
	v, complete := lvParams(company, &f.Variance)
	if f.Currency != "" && !currencyCode.MatchString(f.Currency) {
		f.CurrencyError = i18n.CashCurrencyInvalid
	}
	if f.Variance.FromError != "" || f.Variance.ToError != "" || f.CurrencyError != "" {
		return http.StatusUnprocessableEntity
	}
	if !complete {
		return http.StatusOK
	}
	res, err := s.API.ListForecastVarianceDocuments(r.Context(), gen.ListForecastVarianceDocumentsParams{LegalEntityID: company, From: v.From, To: v.To,
		Lag: v.Lag, Grain: v.Grain, LiquidityItem: optional(f.Item), Unclassified: flagged(f.Unclassified), Side: optional(f.Side),
		Attribution: optional(f.Attribution), Currency: optional(f.Currency), PageSize: gen.NewOptInt32(variancePageSize),
		PageToken: optional(q.Get("page"))})
	page, ok := res.(*gen.ForecastVarianceDocuments)
	if !ok {
		prob, show := s.refusal(w, r, p, "listForecastVarianceDocuments", res, err)
		if !show {
			return 0
		}
		dp.Refusal = explainIn(i18n.CashProblems, i18n.CashVarianceDocsRefusedTitle, prob, m)
		return int(prob.Status)
	}
	l := &ui.VarianceDocList{SnapshotDate: page.SnapshotDate, DocumentLevel: page.DocumentLevelUntil, Count: page.Count}
	for _, d := range page.Items {
		row := ui.VarianceDocRow{Side: labelOf(ui.CashSides, d.Side), Attribution: labelOf(ui.CashAttributions, d.Attribution), Currency: d.Currency,
			Item: d.LiquidityItem.Or(""), Date: d.ValueDate, Bucket: d.BucketStart, Amount: moneyOf(d.Amount), Count: d.DocumentCount}
		for _, ref := range d.Documents {
			row.Documents = append(row.Documents, docRefOf(string(ref.Kind), ref.ID, ref.Number.Or(""), m))
		}
		if sup, ok := d.Supplier.Get(); ok {
			row.Supplier = strings.TrimSpace(sup.Number + " " + sup.Name)
		}
		l.Rows = append(l.Rows, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		l.More = ui.CashFor(ui.CashVarianceDocumentsPath, with(q, "page", next))
	}
	dp.Docs = l
	return http.StatusOK
}

// docRefOf is a document behind the variance: its kind, its number (its
// id where it has none) and its page where the workspace has one the
// person may read.
func docRefOf(kind string, id uuid.UUID, number string, m me) ui.VarianceDocRef {
	ref := ui.VarianceDocRef{Kind: labelOf(ui.CashDocuments, kind), Number: cmp.Or(number, id.String())}
	switch {
	case kind == "memo_record" && m.may(permReadMemos):
		ref.Path = ui.CashMemoPath(id.String())
	case kind == "bank_statement" && m.may(permReadStatements):
		ref.Path = statementPath(id)
	}
	return ref
}
