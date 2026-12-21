package controlling_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Contribution margin by profitability segment (V157, ADR-0075 As built
// V157): the margin report's accounts and amounts, by the segment each
// line was posted with (V158).

// segmentedMargin is the margined tenant (setupMargined, whose lines carry
// no segment) whose company 2000 lines on revenue 400000, cost of sales
// 510000 and 530000 and office 520000 carry a profitability segment, with
// two customers and its one sales organization, S100, which every segment
// derives (V159). Its May has a segment of Northwind and BRACKET-M8, the
// projector has reached it; its June, which it has not, segments of
// Contoso alone and of BRACKET-M10 alone.
type segmentedMargin struct {
	margined
	northwind, contoso, salesOrg uuid.UUID
}

func setupSegmentedMargin(t *testing.T) segmentedMargin {
	t.Helper()
	p := setupWith(t, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
		doc.Controlling.ProfitabilitySegments = []config.SegmentChart{{Chart: "2000",
			SegmentAccounts: []config.AccountRange{{From: "400000"}, {From: "510000", To: "530000"}}}}
	}, "controlling.profitability.read")
	m := segmentedMargin{margined: marginedFrom(t, p)}
	m.northwind, m.contoso = customerOf(t, m.Env, "BP70000001", "Northwind Traders"), customerOf(t, m.Env, "BP70000002", "Contoso Ltd")
	m.salesOrg = uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.org_unit (tenant_id, id, legal_entity_id, kind, code, name, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'sales_org', 'S100', 'Sales', 'active', $4, $4)`, m.Tenant.ID, m.salesOrg, m.DE, m.Tenant.Human.ID)
	m.post(t, "2026-05-20", m.segment(on(m.revenue, -3000, &m.c.Sales), &m.northwind, "BRACKET-M8"),
		m.segment(on(m.materials, 1200, &m.c.Sales), &m.northwind, "BRACKET-M8"),
		m.segment(on(m.office, 300, &m.c.Admin), &m.northwind, "BRACKET-M8"), on(m.bank, 1500, nil))
	fixture.Project(t)
	m.post(t, "2026-06-20", m.segment(on(m.revenue, -2000, &m.c.Sales), &m.contoso, ""), m.segment(on(m.services, 500, &m.c.Sales), &m.contoso, ""),
		m.segment(on(m.revenue, -1000, &m.c.Sales), nil, "BRACKET-M10"), on(m.bank, 2500, nil))
	return m
}

// segment is the line with the characteristics its document gives ("":
// no item key).
func (segmentedMargin) segment(l ledger.PostingLine, customer *uuid.UUID, itemKey string) ledger.PostingLine {
	c := ledger.Characteristics{CustomerID: customer}
	if itemKey != "" {
		c.ItemKey = &itemKey
	}
	l.Profitability = &c
	return l
}

// segmentReport reads a company's 2026 segment margin report as lines,
// as report reads the margin report: the selection, each row as
// "customer_number customer_name item_key" ("-" for a missing part), the
// totals, and the next page's token last as "next:...".
func (p plan) segmentReport(t *testing.T, le uuid.UUID, query string) []string {
	t.Helper()
	r, _ := p.Must(200, "GET", "/v1/segment-margin-report?legal_entity_id="+le.String()+"&fiscal_year=2026"+query, "", "")
	var numbers []string
	for _, n := range r["cost_of_sales_accounts"].([]any) {
		numbers = append(numbers, n.(string))
	}
	out := []string{fmt.Sprintf("periods %v-%v in %v, cost of sales [%s] named %v", r["fiscal_period_from"], r["fiscal_period_to"], r["currency"],
		strings.Join(numbers, " "), r["cost_of_sales_named"])}
	for _, it := range r["items"].([]any) {
		row := it.(map[string]any)
		out = append(out, segmentName(t, row)+": "+marginAmounts(row))
	}
	out = append(out, "totals: "+marginAmounts(r["totals"].(map[string]any)))
	if tok, ok := r["next_page_token"].(string); ok {
		out = append(out, "next:"+tok)
	}
	return out
}

// segmentName is a row's segment as "customer_number customer_name
// item_key", or "unassigned".
func segmentName(t *testing.T, row map[string]any) string {
	t.Helper()
	if row["unassigned"] == true {
		return "unassigned"
	}
	if _, err := uuid.Parse(fmt.Sprint(row["profitability_segment_id"])); err != nil {
		t.Errorf("profitability_segment_id %v is no id", row["profitability_segment_id"])
	}
	part := func(k string) string {
		if v, ok := row[k].(string); ok {
			return v
		}
		return "-"
	}
	customer := "-"
	if _, ok := row["customer_id"]; ok {
		customer = part("customer_number") + " " + part("customer_name")
	}
	return customer + " " + part("item_key")
}

// marginAmounts are a row's or the totals' amounts.
func marginAmounts(a map[string]any) string {
	part := func(k string) string {
		m := a[k].(map[string]any)
		return fmt.Sprint(m["amount"], " ", m["currency"])
	}
	return fmt.Sprintf("revenue %s cost %s margin %s", part("revenue"), part("cost_of_sales"), part("margin"))
}

// TestSegmentMarginReport: per segment the margin report's revenue, cost
// of sales and margin of the lines that carry it, exact from the projected
// balances and the entries still queued; a segment on an account the
// margin report does not read (office 520000) adds nothing; the lines
// without a segment are one last row; the totals are the margin report's.
func TestSegmentMarginReport(t *testing.T) {
	m := setupSegmentedMargin(t)
	head := "periods 1-16 in EUR, cost of sales [510000 530000 540000] named true"
	year := []string{head,
		"BP70000001 Northwind Traders BRACKET-M8: revenue 30.00 EUR cost 12.00 EUR margin 18.00 EUR",
		"- BRACKET-M10: revenue 10.00 EUR cost 0.00 EUR margin 10.00 EUR",
		"BP70000002 Contoso Ltd -: revenue 20.00 EUR cost 5.00 EUR margin 15.00 EUR",
		"unassigned: revenue 200.00 EUR cost 90.00 EUR margin 110.00 EUR",
		"totals: revenue 260.00 EUR cost 107.00 EUR margin 153.00 EUR"}
	wantList(t, "the year, June's entries queued", m.segmentReport(t, m.DE, ""), year)
	margin := m.report(t, m.DE, "")
	want(t, "the totals beside the margin report's", year[len(year)-1], margin[len(margin)-1])
	fixture.Project(t)
	wantList(t, "the year, every entry projected", m.segmentReport(t, m.DE, ""), year)
	wantList(t, "May alone", m.segmentReport(t, m.DE, "&fiscal_period_from=5&fiscal_period_to=5"), []string{
		"periods 5-5 in EUR, cost of sales [510000 530000 540000] named true", year[1],
		"unassigned: revenue 100.00 EUR cost 60.00 EUR margin 40.00 EUR", "totals: revenue 130.00 EUR cost 72.00 EUR margin 58.00 EUR"})
	t.Run("a segment whose revenue and cost of sales are zero has no row", func(t *testing.T) {
		m.post(t, "2026-06-25", m.segment(on(m.revenue, 1000, &m.c.Sales), nil, "BRACKET-M10"), on(m.bank, -1000, nil))
		wantList(t, "the year after BRACKET-M10's revenue was credited", m.segmentReport(t, m.DE, ""), []string{head, year[1], year[3], year[4],
			"totals: revenue 250.00 EUR cost 107.00 EUR margin 143.00 EUR"})
	})
}

// TestSegmentMarginReportSelections: a customer's or an item key's
// segments, their sum the totals and no unassigned row; a customer the
// tenant does not have selects nothing.
func TestSegmentMarginReportSelections(t *testing.T) {
	m := setupSegmentedMargin(t)
	head := "periods 1-16 in EUR, cost of sales [510000 530000 540000] named true"
	northwind := "BP70000001 Northwind Traders BRACKET-M8: revenue 30.00 EUR cost 12.00 EUR margin 18.00 EUR"
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"Northwind's": {"&customer_id=" + m.northwind.String(), []string{head, northwind,
			"totals: revenue 30.00 EUR cost 12.00 EUR margin 18.00 EUR"}},
		"Contoso's in May": {"&fiscal_period_to=5&customer_id=" + m.contoso.String(), []string{"periods 1-5 in EUR, cost of sales [510000 530000 540000] named true",
			"totals: revenue 0.00 EUR cost 0.00 EUR margin 0.00 EUR"}},
		"BRACKET-M10's": {"&item_key=BRACKET-M10", []string{head, "- BRACKET-M10: revenue 10.00 EUR cost 0.00 EUR margin 10.00 EUR",
			"totals: revenue 10.00 EUR cost 0.00 EUR margin 10.00 EUR"}},
		"Northwind's BRACKET-M10": {"&item_key=BRACKET-M10&customer_id=" + m.northwind.String(), []string{head,
			"totals: revenue 0.00 EUR cost 0.00 EUR margin 0.00 EUR"}},
		"a customer the tenant does not have": {"&customer_id=" + uuid.NewString(), []string{head,
			"totals: revenue 0.00 EUR cost 0.00 EUR margin 0.00 EUR"}},
	} {
		t.Run(name, func(t *testing.T) { wantList(t, name, m.segmentReport(t, m.DE, c.query), c.want) })
	}
	t.Run("a page token holds its selection", func(t *testing.T) {
		first := m.segmentReport(t, m.DE, "&page_size=1")
		token := strings.TrimPrefix(first[len(first)-1], "next:")
		m.Problem(400, "request.invalid_page_token", "GET", "/v1/segment-margin-report?fiscal_year=2026&page_size=1&legal_entity_id="+m.DE.String()+
			"&customer_id="+m.northwind.String()+"&page_token="+token, "", "")
		m.Problem(400, "request.invalid_page_token", "GET", "/v1/segment-margin-report?fiscal_year=2026&page_size=1&legal_entity_id="+m.DE.String()+
			"&item_key=BRACKET-M8&page_token="+token, "", "")
	})
}

// TestSegmentMarginReportPages: segments by id, then the unassigned row,
// never more rows than asked for, with the totals on every page.
func TestSegmentMarginReportPages(t *testing.T) {
	m := setupSegmentedMargin(t)
	all := m.segmentReport(t, m.DE, "")
	head, totals := all[0], all[5]
	for size, want := range map[int][][]string{
		1: {{all[1]}, {all[2]}, {all[3]}, {all[4]}},
		3: {{all[1], all[2], all[3]}, {all[4]}},
		4: {{all[1], all[2], all[3], all[4]}},
	} {
		t.Run(fmt.Sprintf("pages of %d", size), func(t *testing.T) {
			token := ""
			for i, rows := range want {
				got := m.segmentReport(t, m.DE, fmt.Sprintf("&page_size=%d%s", size, token))
				next := ""
				if last := got[len(got)-1]; strings.HasPrefix(last, "next:") {
					got, next = got[:len(got)-1], last[len("next:"):]
				}
				wantList(t, fmt.Sprintf("page %d", i+1), got, append(append([]string{head}, rows...), totals))
				if (next != "") != (i < len(want)-1) {
					t.Fatalf("page %d: next page token %q, want one only before the last page", i+1, next)
				}
				token = "&page_token=" + next
			}
		})
	}
}

// TestSegmentMarginReportWithoutSegments: a chart whose lines carry no
// segment and for which no cost of sales is named shows its revenue as
// the unassigned row, and says so.
func TestSegmentMarginReportWithoutSegments(t *testing.T) {
	m := setupSegmentedMargin(t)
	revenue, bank := m.Account(t, "1000", "400000"), m.Account(t, "1000", "100000")
	day := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-01-01', 0.9, 'test', $2)`, m.Tenant.ID, m.Tenant.Human.ID)
	if err := apitest.Committed(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := postings().Post(ctx, ledger.Posting{LegalEntityID: m.US, DocumentType: "SA", DocumentDate: day,
			PostingDate: day, Currency: "USD", SourceContext: "payables", SourceDocumentID: uuid.New(),
			Lines: []ledger.PostingLine{m.segment(on(revenue, -5000, nil), &m.northwind, "BRACKET-M8"), on(bank, 5000, nil)}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantList(t, "company 1000", m.segmentReport(t, m.US, ""), []string{"periods 1-16 in USD, cost of sales [] named false",
		"unassigned: revenue 50.00 USD cost 0.00 USD margin 50.00 USD", "totals: revenue 50.00 USD cost 0.00 USD margin 50.00 USD"})
}

// TestSegmentMarginReportRefusals: a wrong selection, a company the
// caller may not act in, and a caller without either permission.
func TestSegmentMarginReportRefusals(t *testing.T) {
	m := setupSegmentedMargin(t)
	path := "/v1/segment-margin-report?fiscal_year=2026&legal_entity_id="
	m.Problem(400, "request.invalid_parameter", "GET", path+m.DE.String()+"&fiscal_period_from=6&fiscal_period_to=5", "", "")
	m.Problem(400, "request.invalid_page_token", "GET", path+m.DE.String()+"&page_token=x", "", "")
	first := m.segmentReport(t, m.DE, "&page_size=1")
	m.Problem(400, "request.invalid_page_token", "GET", path+m.DE.String()+"&fiscal_period_to=6&page_token="+strings.TrimPrefix(first[len(first)-1], "next:"), "", "")
	margin, _ := m.Must(200, "GET", "/v1/margin-report?fiscal_year=2026&page_size=1&legal_entity_id="+m.DE.String(), "", "")
	m.Problem(400, "request.invalid_page_token", "GET", path+m.DE.String()+"&page_size=1&page_token="+margin["next_page_token"].(string), "", "")
	m.Problem(422, "request.reference_not_found", "GET", path+uuid.NewString(), "", "")
	m.as(m.Reader(t, "us-only", m.US)).Problem(422, "request.reference_not_found", "GET", path+m.DE.String(), "", "")
	for _, perm := range []string{"controlling.profitability.read", "ledger.entry.read"} {
		t.Run("without "+perm, func(t *testing.T) {
			p := setupWith(t, nil, "controlling.profitability.read")
			pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, p.Tenant.ID, perm)
			p.Problem(403, "identity.permission_missing", "GET", path+p.DE.String(), "", "")
		})
	}
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetSegmentMarginReport(ctx, gen.GetSegmentMarginReportParams{LegalEntityID: m.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(0)})
		return err
	})
	want(t, "page size 0, which only a direct call can send", problem.From(err).Code, "request.invalid_page_size")
}

// TestSegmentMarginDatabaseFailures: every statement's failure fails the
// report, every page of it, and the ledger's read.
func TestSegmentMarginDatabaseFailures(t *testing.T) {
	m := setupSegmentedMargin(t)
	h := endpoints(t)
	calls := map[string]func(ctx context.Context) error{
		"read the segment margin report, every page": func(ctx context.Context) error {
			page := gen.GetSegmentMarginReportParams{LegalEntityID: m.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(1)}
			for {
				res, err := h.GetSegmentMarginReport(ctx, page)
				if err != nil {
					return err
				}
				next, more := res.(*gen.SegmentMarginReport).NextPageToken.Get()
				if !more {
					return nil
				}
				page.PageToken = gen.NewOptString(next)
			}
		},
		"the ledger's segment margin": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.SegmentMargin(ctx, ledger.SegmentMarginQuery{LegalEntityID: m.DE, FiscalYear: 2026, PeriodFrom: 1,
				PeriodTo: 16, Limit: 1})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, name, call)
		})
	}
}

// TestSegmentMarginReportCharacteristics (V159): a row carries its
// segment's region, sales organization, named by its code, and product
// group, as the line entered them.
func TestSegmentMarginReportCharacteristics(t *testing.T) {
	m := setupSegmentedMargin(t)
	org := m.salesOrg
	region, group, key := "CA-QC", "BRACKETS", "BRACKET-M8"
	line := on(m.revenue, -700, &m.c.Sales)
	line.Profitability = &ledger.Characteristics{CustomerID: &m.northwind, ItemKey: &key, Region: &region, SalesOrganizationID: &org, ProductGroup: &group}
	m.post(t, "2026-07-20", line, on(m.bank, 700, nil))
	r, _ := m.Must(200, "GET", "/v1/segment-margin-report?legal_entity_id="+m.DE.String()+"&fiscal_year=2026&fiscal_period_from=7&fiscal_period_to=7", "", "")
	items := r["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("rows: got %d, want 1", len(items))
	}
	row := items[0].(map[string]any)
	for field, want := range map[string]any{"customer_number": "BP70000001", "item_key": key, "region": region, "sales_organization_id": org.String(),
		"sales_organization_code": "S100", "product_group": group} {
		if row[field] != want {
			t.Errorf("%s: got %v, want %v", field, row[field], want)
		}
	}
}
