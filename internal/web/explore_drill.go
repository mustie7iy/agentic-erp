package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The documents behind a row of the explorer's answer (drillAnalyticsQuery
// as a read, ADR-0044 As built T94b): the API checks and scopes the query
// as runAnalyticsQuery does, and reads each document's number as the
// person, so a figure never lists a document they may not read.

// exploreKinds are the kinds of document a figure is made of, in the
// person's words, and the page of each by its id.
var exploreKinds = map[string]struct {
	label i18n.Key
	path  func(uuid.UUID) string
}{
	"journal_entry":    {i18n.ExploreKindEntry, entryPath},
	"purchase_order":   {i18n.ExploreKindOrder, func(id uuid.UUID) string { return ui.PurchaseOrderPath(id.String()) }},
	"supplier_invoice": {i18n.ExploreKindInvoice, invoicePath},
	"sales_order":      {i18n.ExploreKindSalesOrder, func(id uuid.UUID) string { return ui.SalesOrderPath(id.String()) }},
	"billing_document": {i18n.ExploreKindBilling, func(id uuid.UUID) string { return ui.BillingDocumentPath(id.String()) }},
}

// exploreDocuments is the documents' page, a page of them at a time.
func (s *Server) exploreDocuments(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	a, bad := exploreAskOf(q)
	d := ui.ExploreDrill{Back: ui.ExploreFor(ui.ExplorePath, a.values()), Metric: a.metric}
	row := gen.AnalyticsDrillRow{}
	for _, dim := range a.dims {
		v := q.Get(ui.FieldExploreRow + dim)
		row[dim] = v
		d.Row = append(d.Row, ui.ExploreDimValue{Dim: dim, Value: v})
	}
	status := http.StatusBadRequest
	if a.metric == "" || bad != "" {
		d.Invalid = true
	} else if status = s.exploreDrill(w, r, p, m, a, row, &d); status == 0 {
		return
	}
	s.render(w, r, status, ui.ExploreDocuments(s.page(i18n.ExploreDocumentsTitle, ui.ExplorePath, p, m), d))
}

// exploreDrill reads the page of documents the address names into the
// page and gives its status; 0 when an answer was written instead
// (apiFailed). Its key is new on every read, as the query's is.
func (s *Server) exploreDrill(w http.ResponseWriter, r *http.Request, p *person, m me, a exploreAsk, row gen.AnalyticsDrillRow, d *ui.ExploreDrill) int {
	q := r.URL.Query()
	params := gen.DrillAnalyticsQueryParams{IdempotencyKey: uuid.NewString(), PageSize: gen.NewOptInt32(explorePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.DrillAnalyticsQuery(r.Context(), &gen.AnalyticsDrill{Query: a.query(), Measure: gen.NewOptString(a.metric), Row: row}, params)
	page, ok := res.(*gen.AnalyticsDocumentsHeaders)
	if !ok {
		refused, status, show := s.exploreRefused(w, r, p, m, "drillAnalyticsQuery", res, err, i18n.ExploreDrillProblems, i18n.ExploreDocumentsRefused)
		if !show {
			return 0
		}
		d.Refusal = refused
		return status
	}
	docs := page.Response
	d.Answered = true
	d.Total = exploreFigure(docs.Total, gen.AnalyticsColumn{Type: gen.NewOptString("money")})
	d.Lineage = ui.SpendLineage{Source: labelOf(ui.SpendSources, docs.Source), AsOf: docs.AsOf}
	d.More = nextList(func(v url.Values) string { return ui.ExploreFor(ui.ExploreDocumentsPath, v) }, q, docs.NextPageToken)
	for _, doc := range docs.Documents {
		kind := exploreKinds[doc.Kind]
		out := ui.ExploreDoc{Kind: ui.Label{Key: kind.label, Raw: doc.Kind}, Number: doc.Number, Company: doc.Company, Amount: moneyOf(doc.Amount)}
		if kind.path != nil {
			out.Path = kind.path(doc.ID)
		}
		d.Docs = append(d.Docs, out)
	}
	return http.StatusOK
}
