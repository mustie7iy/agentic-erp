package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// coReportStub is the API of a controller who reads company 2000's plans,
// centers, ledger, margin and profitability: versions PLAN and FORECAST,
// a cost center and a profit center, a hierarchy of each kind, account
// 520000, customer BP100042, and a page of each report with a next one.
type coReportStub struct {
	company, plan, forecast, cost, profit, costNode, profitNode, account, customer uuid.UUID
}

func newCoReportStub() coReportStub {
	u := uuid.New
	return coReportStub{company: u(), plan: u(), forecast: u(), cost: u(), profit: u(), costNode: u(), profitNode: u(), account: u(), customer: u()}
}

// coReportPerms are every permission the lane's pages read with.
var coReportPerms = []string{permReadPlans, permReadCenters, permReadEntries, permReadAccounts, permReadCompanies, permCoReportMargin,
	permCoReportProfitability, permReadSuppliers}

// coAudit are a master record's audit fields.
func coAudit() (time.Time, uuid.UUID) {
	return time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC), uuid.New()
}

// coHierarchies are a hierarchy of each kind, the profit centers' when
// profit.
func (x coReportStub) coHierarchies(r *http.Request) *gen.HierarchyPage {
	at, by := coAudit()
	h := gen.Hierarchy{ID: uuid.New(), Version: 1, CreatedAt: at, CreatedBy: by, UpdatedAt: at, Kind: "cost_center", Code: "STANDARD", Name: "Standard",
		IsStandard: true, RootNodeID: x.costNode}
	if r.URL.Query().Get("kind") == "profit_center" {
		h.Kind, h.Code, h.RootNodeID = "profit_center", "REGIONS", x.profitNode
	}
	return &gen.HierarchyPage{Items: []gen.Hierarchy{h}}
}

// stub is the API's answers.
func (x coReportStub) stub(t *testing.T) *stubbed {
	t.Helper()
	at, by := coAudit()
	cat := func(id uuid.UUID, code string) gen.PlanCategory {
		return gen.PlanCategory{ID: id, Version: 1, CreatedAt: at, CreatedBy: by, UpdatedAt: at, Code: code, Name: "Category " + code}
	}
	profit := gen.ProfitCenter{ID: x.profit, Version: 1, CreatedAt: at, CreatedBy: by, UpdatedAt: at, Code: "PC1", Name: "North", Responsible: "J",
		Status: "active", LegalEntityIds: []uuid.UUID{x.company}, Periods: []gen.ProfitCenterPeriod{}}
	account := gen.Account{ID: x.account, Version: 1, CreatedAt: at, CreatedBy: by, UpdatedAt: at, ChartID: uuid.New(), Number: "520000",
		Name: "Office supplies", AccountType: "expense", ReconciliationKind: "none", Status: "active", CompanySettings: []gen.CompanyAccountSettings{}}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                            answer(200, meJSON(coReportPerms...)),
		"GET /v1/legal-entities":                answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/":               answer(200, `{"legal_entity_id":"`+x.company.String()+`","date":"2025-12-10","time_zone":"Europe/Berlin"}`),
		"GET /v1/plan-categories":               answerOf(t, &gen.PlanCategoryPage{Items: []gen.PlanCategory{cat(x.forecast, "FORECAST"), cat(x.plan, "PLAN")}}),
		"GET /v1/hierarchies":                   func(w http.ResponseWriter, r *http.Request) { answerOf(t, x.coHierarchies(r))(w, r) },
		"GET /v1/cost-centers":                  answer(200, `{"items":[`+centerJSON(x.cost, x.company, "1000")+`]}`),
		"GET /v1/profit-centers":                answerOf(t, &gen.ProfitCenterPage{Items: []gen.ProfitCenter{profit}}),
		"GET /v1/accounts":                      answerOf(t, &gen.AccountPage{Items: []gen.Account{account}}),
		"GET /v1/business-partners":             answer(200, `{"items":[`+partnerJSON(x.customer, "BP100042", "Northwind Traders")+`]}`),
		"GET /v1/cost-center-plan-actual":       answerOf(t, x.costPlanActual()),
		"GET /v1/profit-center-plan-actual":     answerOf(t, x.profitPlanActual()),
		"GET /v1/cost-center-plan-comparison":   answerOf(t, x.costComparison()),
		"GET /v1/profit-center-plan-comparison": answerOf(t, x.profitComparison()),
		"GET /v1/account-plan-comparison":       answerOf(t, x.accountComparison()),
		"GET /v1/cost-center-balances":          answerOf(t, x.costBalances()),
		"GET /v1/profit-center-balances":        answerOf(t, x.profitBalances()),
		"GET /v1/margin-report":                 answerOf(t, x.margin()),
		"GET /v1/profitability-report":          answerOf(t, x.profitability()),
	}}
}

func (x coReportStub) costPlanActual() *gen.CostCenterPlanActualPage {
	return &gen.CostCenterPlanActualPage{NextPageToken: gen.NewOptString("t2"), Items: []gen.CostCenterPlanActual{
		{PlanCategoryID: x.forecast, LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 16, CostCenterID: x.cost,
			CostCenterCode: "1000", CostCenterName: "Administration", AccountID: x.account, AccountNumber: "520000", AccountName: "Office supplies",
			Plan: eur("1000.00"), Actual: eur("1250.50"), Variance: eur("250.50"), VariancePercent: gen.NewOptDecimal("25.05")},
		{PlanCategoryID: x.forecast, LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 16, CostCenterID: x.cost,
			CostCenterCode: "1000", CostCenterName: "Administration", AccountID: uuid.New(), AccountNumber: "530000", AccountName: "Travel",
			Plan: eur("0.00"), Actual: eur("80.00"), Variance: eur("80.00")},
	}}
}

func (x coReportStub) profitPlanActual() *gen.ProfitCenterPlanActualPage {
	return &gen.ProfitCenterPlanActualPage{Items: []gen.ProfitCenterPlanActual{
		{PlanCategoryID: x.forecast, LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 16, ProfitCenterID: x.profit,
			ProfitCenterCode: "PC1", ProfitCenterName: "North", AccountID: x.account, AccountNumber: "400000", AccountName: "Revenue",
			Plan: eur("-5000.00"), Actual: eur("-4200.00"), Variance: eur("800.00"), VariancePercent: gen.NewOptDecimal("-16.00")},
	}}
}

// comparisonTotals are a comparison's totals of account 520000.
func comparisonTotals() gen.OptPlanComparisonTotals {
	return gen.NewOptPlanComparisonTotals(gen.PlanComparisonTotals{Amount: eur("300.00"), CompareAmount: eur("450.00"), Difference: eur("150.00"),
		Accounts: []gen.PlanComparisonAccountTotal{{AccountID: uuid.New(), AccountNumber: "520000", AccountName: "Office supplies", Amount: eur("300.00"),
			CompareAmount: eur("450.00"), Difference: eur("150.00")}}})
}

func (x coReportStub) costComparison() *gen.CostCenterPlanComparisonPage {
	row := func(period int32, amount, compare, diff string, missing string) gen.CostCenterPlanComparison {
		r := gen.CostCenterPlanComparison{PlanCategoryID: x.forecast, ComparePlanCategoryID: x.plan, LegalEntityID: x.company, FiscalYear: 2026,
			FiscalPeriod: period, CostCenterID: x.cost, CostCenterCode: "1000", CostCenterName: "Administration", AccountID: x.account,
			AccountNumber: "520000", AccountName: "Office supplies", Amount: eur(amount), CompareAmount: eur(compare), Difference: eur(diff)}
		if missing != "" {
			r.MissingIn = gen.NewOptString(missing)
		} else {
			r.DifferencePercent = gen.NewOptDecimal("50.00")
		}
		return r
	}
	return &gen.CostCenterPlanComparisonPage{Totals: comparisonTotals(), NextPageToken: gen.NewOptString("t2"), Items: []gen.CostCenterPlanComparison{
		row(1, "300.00", "450.00", "150.00", ""), row(2, "0.00", "75.00", "75.00", "plan_category"), row(3, "20.00", "0.00", "-20.00", "elsewhere")}}
}

func (x coReportStub) profitComparison() *gen.ProfitCenterPlanComparisonPage {
	return &gen.ProfitCenterPlanComparisonPage{Items: []gen.ProfitCenterPlanComparison{{PlanCategoryID: x.forecast, ComparePlanCategoryID: x.plan,
		LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriod: 4, ProfitCenterID: x.profit, ProfitCenterCode: "PC1", ProfitCenterName: "North",
		AccountID: x.account, AccountNumber: "400000", AccountName: "Revenue", Amount: eur("-100.00"), CompareAmount: eur("0.00"), Difference: eur("100.00"),
		MissingIn: gen.NewOptString("compare_plan_category")}}}
}

func (x coReportStub) accountComparison() *gen.AccountPlanComparisonPage {
	return &gen.AccountPlanComparisonPage{Items: []gen.AccountPlanComparison{{PlanCategoryID: x.forecast, ComparePlanCategoryID: x.plan,
		LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriod: 5, AccountID: x.account, AccountNumber: "690000", AccountName: "Other",
		Amount: eur("10.00"), CompareAmount: eur("12.00"), Difference: eur("2.00"), DifferencePercent: gen.NewOptDecimal("20.00")}}}
}

func (x coReportStub) costBalances() *gen.CostCenterBalancePage {
	at, _ := coAudit()
	return &gen.CostCenterBalancePage{NextPageToken: gen.NewOptString("t2"), Items: []gen.CostCenterBalance{
		{LedgerID: uuid.New(), LegalEntityID: x.company, CostCenterID: x.cost, CostCenterCode: "1000", AccountID: x.account, FiscalYear: 2026,
			FiscalPeriod: 3, Currency: "EUR", Debit: eur("250.00"), Credit: eur("0.00"), DebitLc: eur("250.00"), CreditLc: eur("0.00"), DebitGc: eur("250.00"),
			CreditGc: eur("0.00"), UpdatedAt: at},
		{LedgerID: uuid.New(), LegalEntityID: x.company, CostCenterID: x.cost, CostCenterCode: "1000", AccountID: uuid.MustParse("01920000-0000-7000-8000-000000000999"),
			FiscalYear: 2026, FiscalPeriod: 3, Currency: "USD", Debit: gen.Money{Amount: "10.00", Currency: "USD"}, Credit: gen.Money{Amount: "0.00", Currency: "USD"},
			DebitLc: eur("9.00"), CreditLc: eur("0.00"), DebitGc: eur("9.00"), CreditGc: eur("0.00"), UpdatedAt: at},
	}}
}

func (x coReportStub) profitBalances() *gen.ProfitCenterBalancePage {
	at, _ := coAudit()
	return &gen.ProfitCenterBalancePage{Items: []gen.ProfitCenterBalance{{LedgerID: uuid.New(), LegalEntityID: x.company, ProfitCenterID: x.profit,
		ProfitCenterCode: "PC1", SegmentID: gen.NewOptUUID(uuid.New()), SegmentCode: gen.NewOptString("SEG1"), AccountID: x.account, FiscalYear: 2026,
		FiscalPeriod: 4, Currency: "EUR", Debit: eur("0.00"), Credit: eur("-500.00"), DebitLc: eur("0.00"), CreditLc: eur("-500.00"), DebitGc: eur("0.00"),
		CreditGc: eur("-500.00"), UpdatedAt: at}}}
}

func (x coReportStub) margin() *gen.MarginReport {
	return &gen.MarginReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, Currency: "EUR",
		CostOfSalesAccounts: []string{}, NextPageToken: gen.NewOptString("t2"),
		Totals: gen.MarginReportTotals{Revenue: eur("500.00"), CostOfSales: eur("0.00"), Margin: eur("500.00")},
		Items: []gen.MarginReportRow{{ProfitCenterID: gen.NewOptUUID(x.profit), ProfitCenterCode: gen.NewOptString("PC1"),
			ProfitCenterName: gen.NewOptString("North"), Revenue: eur("600.00"), CostOfSales: eur("0.00"), Margin: eur("600.00")},
			{Unassigned: true, Revenue: eur("-100.00"), CostOfSales: eur("0.00"), Margin: eur("-100.00")}}}
}

func (x coReportStub) profitability() *gen.ProfitabilityReport {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return &gen.ProfitabilityReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, DateFrom: day,
		DateTo: day.AddDate(1, 0, -1), Currency: "EUR", IncludesCost: true, ForeignCurrencyDocuments: 1,
		Totals: gen.ProfitabilityTotals{GrossValue: eur("1000.00"), Discounts: eur("50.00"), CreditMemos: eur("20.00"), NetRevenue: eur("930.00"),
			CostOfSales: eur("400.00"), Margin: eur("530.00")},
		Items: []gen.ProfitabilityRow{{CustomerID: x.customer, CustomerNumber: "BP100042", CustomerName: "Northwind Traders",
			ItemKey: gen.NewOptString("K-1"), GrossValue: eur("1000.00"), Discounts: eur("50.00"), CreditMemos: eur("20.00"), NetRevenue: eur("930.00"),
			CostOfSales: eur("400.00"), Margin: eur("530.00")}}}
}

// wantAsked checks a call's parameters.
func wantAsked(t *testing.T, what string, got url.Values, want map[string]string) {
	t.Helper()
	for param, v := range want {
		if got.Get(param) != v {
			t.Errorf("%s, %s: got %q, want %q", what, param, got.Get(param), v)
		}
	}
}

// TestCoReportsStubbed: each report shows what the API returns, each
// figure as it wrote it, a center linked to its page; the company is the
// first, the year the clock's (or the company's today's), the version the
// first by code and the one compared with it the next; a report's next
// page keeps the filters, and its tabs lead to its other views.
func TestCoReportsStubbed(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	st := x.stub(t)
	s, b, _ := stubStack(t, st)
	c, year := x.company.String(), strconv.Itoa(s.clock.Now().Year())

	p := b.get("/plan-actual").page(t)
	holds(t, "plan/actual", p.mainText(), "Plan/actual", "Variance by center and account in EUR",
		"1000 Administration 520000 Office supplies 1,000.00 EUR 1,250.50 EUR 250.50 EUR 25.05", "530000 Travel 0.00 EUR 80.00 EUR 80.00 EUR –",
		"Plan version FORECAST Category FORECAST")
	wantAsked(t, "plan/actual", st.asked("plan_category_id"), map[string]string{"legal_entity_id": c, "fiscal_year": year,
		"plan_category_id": x.forecast.String(), "page_size": "25", "fiscal_period_from": "", "cost_center_id": "", "hierarchy_node_id": ""})
	next := nextPageOf(p, 0)
	if !strings.Contains(next, "page=t2") || !strings.Contains(next, "plan_category_id=") {
		t.Errorf("plan/actual's next page: got %q, want the API's token with the filters", next)
	}
	links := map[string]bool{}
	for _, a := range p.all("a", "") {
		links[attrOf(a, "href")] = true
	}
	for _, want := range []string{"/cost-centers/" + x.cost.String(), "/plan-actual/profit-centers?fiscal_year=" + year + "&legal_entity_id=" + c +
		"&plan_category_id=" + x.forecast.String()} {
		if !links[want] {
			t.Errorf("plan/actual: no link to %s among %v", want, links)
		}
	}

	b.get(next)
	wantAsked(t, "plan/actual's next page", st.asked("page_token"), map[string]string{"page_token": "t2", "plan_category_id": x.forecast.String()})

	holds(t, "plan/actual by profit center", b.get("/plan-actual/profit-centers").page(t).mainText(), "PC1 North 400000 Revenue (5,000.00) EUR")
	wantAsked(t, "by profit center", st.asked("plan_category_id"), map[string]string{"plan_category_id": x.forecast.String(), "profit_center_id": ""})

	cmp := b.get("/plan-comparison").page(t).mainText()
	holds(t, "the comparison", cmp, "Totals by account", "520000 Office supplies 300.00 EUR 450.00 EUR 150.00 EUR Company",
		"1000 Administration 520000 Office supplies 1 300.00 EUR 450.00 EUR 150.00 EUR 50.00", "Only in the compared version", "elsewhere",
		"Total – – – – 300.00 EUR 450.00 EUR 150.00 EUR – –", "Compared with PLAN Category PLAN")
	wantAsked(t, "the comparison", st.asked("compare_plan_category_id"), map[string]string{"plan_category_id": x.forecast.String(),
		"compare_plan_category_id": x.plan.String(), "fiscal_year": year})
	holds(t, "by profit center", b.get("/plan-comparison/profit-centers").page(t).mainText(), "PC1 North 400000 Revenue 4", "Only in the version")
	holds(t, "on accounts", b.get("/plan-comparison/accounts").page(t).mainText(), "690000 Other 5 10.00 EUR 12.00 EUR 2.00 EUR 20.00")
	wantAsked(t, "on accounts", st.asked("compare_plan_category_id"), map[string]string{"fiscal_year": "2025", "account_id": ""})

	holds(t, "balances", b.get("/center-balances").page(t).mainText(), "3 1000 520000 Office supplies EUR 250.00 EUR 0.00 EUR 250.00 EUR",
		"01920000-0000-7000-8000-000000000999 USD 10.00 USD 0.00 USD 9.00 EUR")
	wantAsked(t, "balances", st.asked("fiscal_year"), map[string]string{"legal_entity_id": c, "fiscal_year": year, "page_size": "25"})
	holds(t, "balances by profit center", b.get("/center-balances/profit-centers").page(t).mainText(), "4 PC1 SEG1 520000 Office supplies")

	holds(t, "the margin", b.get("/margin-report").page(t).mainText(), "No cost of sales accounts", "Margin by profit center in EUR",
		"PC1 North 600.00 EUR 0.00 EUR 600.00 EUR", "Without a profit center – (100.00) EUR", "Total – 500.00 EUR 0.00 EUR 500.00 EUR")
	wantAsked(t, "the margin", st.asked("fiscal_year"), map[string]string{"fiscal_year": "2025", "legal_entity_id": c})

	pr := b.get("/profitability").page(t)
	holds(t, "the profitability", pr.mainText(), "1 documents in another currency left out", "Northwind Traders BP100042 K-1 1,000.00 EUR 50.00 EUR",
		"Dates 2026-01-01 to 2026-12-31")
	found := false
	for _, a := range pr.all("a", "") {
		found = found || attrOf(a, "href") == "/customers/"+x.customer.String()
	}
	if !found {
		t.Errorf("the profitability: no link to the customer's page")
	}
}

// TestCoReportFilters: what the address names is what the API is asked:
// the periods, a center, a hierarchy (its top node), an account by its
// number from the chart, a customer by its number or its id; a node the
// address names that is no hierarchy's top is offered as the link's.
func TestCoReportFilters(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	st := x.stub(t)
	_, b, _ := stubStack(t, st)
	c := "legal_entity_id=" + x.company.String() + "&fiscal_year=2026&period_from=2&period_to=11"

	b.get("/plan-actual?" + c + "&plan_category_id=" + x.plan.String() + "&cost_center_id=" + x.cost.String() + "&hierarchy_node_id=" + x.costNode.String())
	wantAsked(t, "plan/actual", st.asked("plan_category_id"), map[string]string{"plan_category_id": x.plan.String(), "fiscal_period_from": "2",
		"fiscal_period_to": "11", "cost_center_id": x.cost.String(), "hierarchy_node_id": x.costNode.String(), "fiscal_year": "2026"})

	other := uuid.NewString()
	p := b.get("/plan-actual/profit-centers?" + c + "&profit_center_id=" + x.profit.String() + "&hierarchy_node_id=" + other).page(t)
	wantAsked(t, "by profit center", st.asked("plan_category_id"), map[string]string{"profit_center_id": x.profit.String(), "hierarchy_node_id": other})
	holds(t, "a node of a link", p.mainText(), "The node of the link")

	b.get("/plan-comparison?" + c + "&plan_category_id=" + x.plan.String() + "&compare_plan_category_id=" + x.forecast.String())
	wantAsked(t, "the comparison", st.asked("compare_plan_category_id"), map[string]string{"plan_category_id": x.plan.String(),
		"compare_plan_category_id": x.forecast.String()})

	b.get("/plan-comparison/accounts?" + c + "&account=520000")
	wantAsked(t, "on accounts", st.asked("compare_plan_category_id"), map[string]string{"account_id": x.account.String()})
	b.get("/center-balances/profit-centers?" + c + "&account=520000&profit_center_id=" + x.profit.String())
	wantAsked(t, "balances", st.asked("fiscal_year"), map[string]string{"account_id": x.account.String(), "profit_center_id": x.profit.String(),
		"fiscal_period_to": "11"})

	b.get("/profitability?" + c + "&customer=BP100042")
	if got := st.asked("role"); got.Get("number") != "BP100042" || got.Get("role") != "customer" {
		t.Errorf("the customer's lookup: got %v, want the number among customers", got)
	}
	wantAsked(t, "the profitability", st.asked("fiscal_year"), map[string]string{"customer_id": x.customer.String(), "fiscal_period_from": "2"})
	id := uuid.NewString()
	b.get("/profitability?" + c + "&customer=" + id)
	wantAsked(t, "a customer by its id", st.asked("fiscal_year"), map[string]string{"customer_id": id})
	b.get("/margin-report?" + c)
	wantAsked(t, "the margin", st.asked("fiscal_year"), map[string]string{"fiscal_period_from": "2", "fiscal_period_to": "11", "fiscal_year": "2026"})
}

// TestCoReportsRefused: what the workspace cannot read is said without
// asking for the report; the API's refusal by its code in the lane's
// words; a person who sees no company, no version or a single one is
// told so.
func TestCoReportsRefused(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	c := "?legal_entity_id=" + x.company.String()
	refuse := func(code string) http.HandlerFunc { return answer(422, problemJSON(422, code)) }
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
		report string
	}{
		"no company id":   {"", nil, "/plan-actual?legal_entity_id=x", 400, "A filter in the address is not valid.", ""},
		"no version id":   {"", nil, "/plan-actual?plan_category_id=x", 400, "A filter in the address is not valid.", ""},
		"no center id":    {"", nil, "/center-balances?cost_center_id=x", 400, "A filter in the address is not valid.", ""},
		"no compare id":   {"", nil, "/plan-comparison?compare_plan_category_id=x", 400, "A filter in the address is not valid.", ""},
		"no company":      {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/margin-report", 200, "No company to show", ""},
		"no version":      {"GET /v1/plan-categories", answer(200, `{"items":[]}`), "/plan-actual", 200, "No plan version to show", ""},
		"versions unread": {"GET /v1/plan-categories", answer(500, problemJSON(500, "platform.internal")), "/plan-comparison", 200, "No plan version", ""},
		"one version": {"GET /v1/plan-categories", answerOf(t, &gen.PlanCategoryPage{Items: []gen.PlanCategory{{ID: x.plan, Version: 1, Code: "PLAN", Name: "Plan",
			CreatedAt: time.Now(), UpdatedAt: time.Now(), CreatedBy: x.plan}}}), "/plan-comparison", 200, "Choose a version to compare with", ""},
		"bad year":      {"", nil, "/plan-actual?fiscal_year=12", 422, "Enter a fiscal year from 1900 to 2999.", ""},
		"bad period":    {"", nil, "/center-balances?period_from=17", 422, "Enter a period from 1 to 16.", ""},
		"bad to":        {"", nil, "/center-balances?period_to=x", 422, "Enter a period from 1 to 16.", ""},
		"period order":  {"", nil, "/margin-report?period_from=5&period_to=2", 422, "The last period must not be before the first.", ""},
		"bad account":   {"", nil, "/center-balances?account=999999", 422, "No account of the company's chart has this number.", ""},
		"bad customer":  {"GET /v1/business-partners", answer(200, `{"items":[]}`), "/profitability?customer=BP9", 422, "No customer has this number", ""},
		"same version":  {"GET /v1/cost-center-plan-comparison", refuse("controlling.plan_comparison_same_version"), "/plan-comparison" + c, 422, "Choose two different versions to compare.", "x"},
		"not regular":   {"GET /v1/profitability-report", refuse("controlling.period_not_regular"), "/profitability" + c, 422, "Choose regular periods", "x"},
		"no periods":    {"GET /v1/profitability-report", refuse("ledger.no_fiscal_period"), "/profitability", 422, "The company has no fiscal periods", "x"},
		"not set up":    {"GET /v1/margin-report", answer(409, problemJSON(409, "config.not_bootstrapped")), "/margin-report", 409, "not set up yet", "x"},
		"refused":       {"GET /v1/cost-center-plan-actual", answer(403, problemJSON(403, "identity.permission_missing")), "/plan-actual", 403, "You do not have the permission this needs.", "x"},
		"refused bal":   {"GET /v1/profit-center-balances", answer(403, problemJSON(403, "identity.permission_missing")), "/center-balances/profit-centers", 403, "permission", "x"},
		"refused acc":   {"GET /v1/account-plan-comparison", answer(403, problemJSON(403, "identity.permission_missing")), "/plan-comparison/accounts", 403, "permission", "x"},
		"refused pac":   {"GET /v1/profit-center-plan-actual", answer(403, problemJSON(403, "identity.permission_missing")), "/plan-actual/profit-centers", 403, "permission", "x"},
		"refused pcmp":  {"GET /v1/profit-center-plan-comparison", answer(403, problemJSON(403, "identity.permission_missing")), "/plan-comparison/profit-centers", 403, "permission", "x"},
		"refused cbal":  {"GET /v1/cost-center-balances", answer(403, problemJSON(403, "identity.permission_missing")), "/center-balances", 403, "permission", "x"},
		"API down":      {"GET /v1/margin-report", answer(500, problemJSON(500, "platform.internal")), "/margin-report", 503, "", "x"},
		"down actual":   {"GET /v1/cost-center-plan-actual", answer(500, problemJSON(500, "platform.internal")), "/plan-actual", 503, "", "x"},
		"down compare":  {"GET /v1/cost-center-plan-comparison", answer(500, problemJSON(500, "platform.internal")), "/plan-comparison", 503, "", "x"},
		"down balances": {"GET /v1/cost-center-balances", answer(500, problemJSON(500, "platform.internal")), "/center-balances", 503, "", "x"},
		"down profit":   {"GET /v1/profitability-report", answer(500, problemJSON(500, "platform.internal")), "/profitability", 503, "", "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := x.stub(t)
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			for _, rep := range []string{"GET /v1/cost-center-plan-actual", "GET /v1/cost-center-plan-comparison", "GET /v1/cost-center-balances",
				"GET /v1/margin-report", "GET /v1/profitability-report", "GET /v1/profit-center-balances", "GET /v1/account-plan-comparison",
				"GET /v1/profit-center-plan-actual", "GET /v1/profit-center-plan-comparison"} {
				h := st.routes[rep]
				st.routes[rep] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != (tc.report != "") {
				t.Errorf("the report asked: got %v, want %v", got, tc.report != "")
			}
		})
	}
}

// TestCoReportsLookupsUnread: a filter whose list cannot be read is not
// offered and the report still shows; a person who may not read accounts
// or customers is told so rather than looked up for; without the
// permission to read centers a center is not linked.
func TestCoReportsLookupsUnread(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	st := x.stub(t)
	down := answer(500, problemJSON(500, "platform.internal"))
	for _, r := range []string{"GET /v1/hierarchies", "GET /v1/cost-centers", "GET /v1/profit-centers", "GET /v1/accounts"} {
		st.routes[r] = down
	}
	_, b, _ := stubStack(t, st)
	p := b.get("/plan-actual?hierarchy_node_id=" + x.costNode.String())
	status(t, "plan/actual without its lists", p, http.StatusOK)
	holds(t, "plan/actual without its lists", p.page(t).mainText(), "The node of the link", "1000 Administration")
	for _, path := range []string{"/plan-actual/profit-centers", "/center-balances"} {
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		if strings.Contains(r.page(t).mainText(), "Every cost center") || strings.Contains(r.page(t).mainText(), "Every profit center") {
			t.Errorf("%s: got a center filter, want none when the centers cannot be read", path)
		}
	}
	r := b.get("/center-balances?account=520000")
	status(t, "an account the chart could not tell", r, http.StatusUnprocessableEntity)

	st = x.stub(t)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadPlans, permReadCompanies, permCoReportProfitability, permReadEntries))
	_, b, _ = stubStack(t, st)
	for path, want := range map[string]string{"/plan-comparison/accounts?account=520000": "You may not look this up",
		"/profitability?customer=BP1": "You may not look this up"} {
		r := b.get(path)
		status(t, path, r, http.StatusUnprocessableEntity)
		holds(t, path, r.page(t).mainText(), want)
	}
	p2 := b.get("/plan-actual").page(t)
	for _, a := range p2.all("a", "") {
		if strings.HasPrefix(attrOf(a, "href"), "/cost-centers/") {
			t.Errorf("plan/actual for a person who may not read centers: got a link to %s", attrOf(a, "href"))
		}
	}
	p3 := b.get("/profitability?customer=" + x.customer.String()).page(t)
	for _, a := range p3.all("a", "") {
		if strings.HasPrefix(attrOf(a, "href"), "/customers/") {
			t.Errorf("the profitability for a person who may not read customers: got a link to %s", attrOf(a, "href"))
		}
	}
}

// TestCoReportsWithoutMe: when the person cannot be read, each of the
// lane's pages says the workspace is unavailable and asks nothing more.
func TestCoReportsWithoutMe(t *testing.T) {
	t.Parallel()
	st := newCoReportStub().stub(t)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/plan-actual", "/plan-actual/profit-centers", "/plan-comparison", "/plan-comparison/profit-centers",
		"/plan-comparison/accounts", "/center-balances", "/center-balances/profit-centers", "/margin-report", "/profitability"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
}
