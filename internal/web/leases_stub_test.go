package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// leaseAll are the permissions of a person who may do everything the
// lease screens offer, read companies, ledgers, entries and cost centers.
var leaseAll = []string{permLeaseRead, permLeaseWrite, permLeaseActivate, permLeaseRunPost, permReadCompanies, permReadAccounts, permReadEntries,
	permReadCenters}

// leaseStub are the ids the stubbed tenant's company, contract, lessor,
// cost center, run, ledger and runner are.
type leaseStub struct {
	company, contract, lessor, center, run, ledger, by uuid.UUID
}

var leaseAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// leaseContractJSON is LC000001 of company 2000 in the status, with n
// payments, paid every period in a way the workspace does not know when
// odd.
func leaseContractJSON(t *testing.T, x leaseStub, status string, n int) string {
	t.Helper()
	c := gen.LeaseContract{ID: x.contract, Version: 2, CreatedAt: leaseAt, CreatedBy: x.by, UpdatedAt: leaseAt, DocumentNumber: "LC000001",
		LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", LessorID: x.lessor, LessorNumber: "BP1", LessorName: "Tyrell",
		CommencementDate: leaseAt, EndDate: leaseAt.AddDate(0, n, -1), TermMonths: int32(n), PaymentAmount: eur("1000.00"), PaymentFrequency: "monthly",
		PaymentTiming: "advance", AnnualDiscountRatePercent: "4.5", CostCenterID: x.center, CostCenterCode: "CC-1", Currency: "EUR",
		PaymentCount: int32(n), TotalPayments: eur("30000.00"), Status: status, PaymentPosting: "invoice"}
	if status == "odd" {
		c.PaymentFrequency, c.PaymentTiming = "weekly", "midway"
	}
	if status == "active" {
		c.LeaseLiability, c.RightOfUseAsset = gen.NewOptMoney(eur("28000.00")), gen.NewOptMoney(eur("28000.00"))
		c.JournalEntryID, c.JournalEntryYear, c.JournalEntryNumber = gen.NewOptUUID(uuid.New()), gen.NewOptInt32(2026), gen.NewOptString("100000001")
	}
	for i := range n {
		c.Payments = append(c.Payments, gen.LeasePayment{PaymentNo: int32(i + 1), DueDate: leaseAt.AddDate(0, i, 0), Amount: eur("1000.00")})
	}
	return mrpBody(t, &c)
}

// leaseScheduleJSON is the contract's schedule of n lines.
func leaseScheduleJSON(t *testing.T, x leaseStub, n int) string {
	t.Helper()
	sc := gen.LeaseSchedule{LeaseContractID: x.contract, DocumentNumber: "LC000001", LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH",
		Status: "draft", Currency: "EUR", CommencementDate: leaseAt, PaymentTiming: "advance", PaymentsPerYear: 12, AnnualDiscountRatePercent: "4.5",
		LeaseLiability: eur("27000.00"), CommencementPayment: eur("1000.00"), RightOfUseAsset: eur("28000.00"),
		Totals: gen.LeaseScheduleTotals{Payments: eur("30000.00"), Interest: eur("2000.00"), Depreciation: eur("28000.00")}}
	for i := range n {
		sc.Lines = append(sc.Lines, gen.LeaseScheduleLine{LineNo: int32(i + 1), PeriodStart: leaseAt, PeriodEnd: leaseAt, PaymentDate: leaseAt,
			OpeningLiability: eur("1.00"), Payment: eur("1.00"), Interest: eur("1.00"), ClosingLiability: eur("1.00"), Depreciation: eur("1.00"),
			RightOfUseClosing: eur(fmt.Sprintf("%d.77", 9000+i))})
	}
	return mrpBody(t, &sc)
}

// leaseRunJSON is the run of January 2026 with n postings.
func leaseRunJSON(t *testing.T, x leaseStub, n int) string {
	t.Helper()
	r := gen.LeaseRun{ID: x.run, LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 1,
		PostingDate: leaseAt, Currency: "EUR", ContractCount: int32(n), PostingCount: int32(n), InterestAmount: eur("10.00"),
		DepreciationAmount: eur("20.00"), PaymentAmount: eur("0.00"), CreatedAt: leaseAt, CreatedBy: x.by}
	for i := range n {
		r.Postings = append(r.Postings, gen.LeaseRunPosting{LeaseContractID: x.contract, DocumentNumber: fmt.Sprintf("LC%06d", i+1), LessorID: x.lessor,
			LessorNumber: "BP1", LessorName: "Tyrell", CostCenterID: x.center, CostCenterCode: "CC-1", FirstLineNo: 1, LastLineNo: 1,
			InterestAmount: eur("1.00"), DepreciationAmount: eur("2.00"), JournalEntryID: uuid.New(), JournalEntryYear: 2026, JournalEntryNumber: "100000002"})
	}
	return mrpBody(t, &r)
}

// leaseSplitJSON is the split at 31 January 2026 of n contracts.
func leaseSplitJSON(t *testing.T, x leaseStub, n int) string {
	t.Helper()
	v := gen.LeaseLiabilitySplit{LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", LedgerID: x.ledger, LedgerCode: "0L",
		LedgerName: "Leading", KeyDate: leaseAt, CurrentUntil: leaseAt, Currency: "EUR",
		Totals: gen.LeaseLiabilitySplitTotals{Liability: eur("27000.00"), Current: eur("11000.00"), NonCurrent: eur("16000.00"),
			InterestNotPosted: eur("0.00")},
		Reconciliation: gen.LeaseLiabilityReconciliation{AccountID: uuid.New(), AccountNumber: "260000", AccountName: "Lease liabilities",
			AccountBalance: eur("27000.00"), PostedLiability: eur("27000.00"), Difference: eur("0.00")}}
	for i := range n {
		v.Items = append(v.Items, gen.LeaseLiabilitySplitItem{LeaseContractID: x.contract, DocumentNumber: fmt.Sprintf("LS%06d", i+1), LessorID: x.lessor,
			LessorNumber: "BP1", LessorName: "Tyrell", CostCenterID: x.center, CostCenterCode: "CC-1", CommencementDate: leaseAt, EndDate: leaseAt,
			Liability: eur("1.00"), Current: eur("1.00"), NonCurrent: eur("0.00"), InterestNotPosted: eur("0.00")})
	}
	return mrpBody(t, &v)
}

// byQuery answers by the query's value of name: answers[value], else
// the empty page.
func byQuery(name string, answers map[string]http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h, ok := answers[r.URL.Query().Get(name)]; ok {
			h(w, r)
			return
		}
		answer(200, `{"items":[]}`)(w, r)
	}
}

// leaseRoutes is the API of a person with perms: company 2000 and a
// second one, its ledger, lessor BP1 and cost center CC-1 (BP500 and
// CC-500 fail to be looked up), draft LC000001 with 30 payments and a
// schedule of 30 lines, a run with 30 postings in a list with a next
// page, and a split of 30 contracts; every write answers done. over
// replaces routes.
func leaseRoutes(t *testing.T, x leaseStub, perms []string, over map[string]http.HandlerFunc) map[string]http.HandlerFunc {
	t.Helper()
	down := answer(500, problemJSON(500, "platform.internal"))
	contract := leaseContractJSON(t, x, "draft", 30)
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(perms...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
			companyJSON(uuid.New(), "3000", "Acme Inc", "US", "USD")+`]}`),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-01-31","time_zone":"Europe/Berlin"}`, x.company)),
		"GET /v1/ledgers":         answer(200, `{"items":[`+ledgerJSON(x.ledger, "0L", true, x.company)+`]}`),
		"GET /v1/business-partners": byQuery("number", map[string]http.HandlerFunc{"BP1": answer(200, `{"items":[`+partnerJSON(x.lessor, "BP1", "Tyrell")+`]}`),
			"BP500": down}),
		"GET /v1/cost-centers": byQuery("code", map[string]http.HandlerFunc{"CC-1": answer(200, `{"items":[`+centerJSON(x.center, x.company, "CC-1")+`]}`),
			"CC-500": down}),
		"GET /v1/lease-contracts": answer(200, `{"items":[`+contract+`,`+leaseContractJSON(t, x, "odd", 1)+`],"next_page_token":"c2"}`),
		"GET /v1/lease-contracts/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/schedule") {
				answer(200, leaseScheduleJSON(t, x, 30))(w, r)
				return
			}
			tagged(`"2"`, contract)(w, r)
		},
		"POST /v1/lease-contracts":      answer(201, contract),
		"PATCH /v1/lease-contracts/":    answer(200, contract),
		"POST /v1/lease-contracts/":     answer(200, leaseContractJSON(t, x, "active", 30)),
		"GET /v1/lease-runs":            answer(200, `{"items":[`+leaseRunJSON(t, x, 1)+`],"next_page_token":"r2"}`),
		"GET /v1/lease-runs/":           answer(200, leaseRunJSON(t, x, 30)),
		"POST /v1/lease-runs":           answer(201, leaseRunJSON(t, x, 1)),
		"GET /v1/lease-liability-split": answer(200, leaseSplitJSON(t, x, 30)),
		"GET /v1/principal-names":       answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Lena","kind":"human"}]}`, x.by)),
	}
	for k, h := range over {
		routes[k] = h
	}
	return routes
}

// leaseCase is a request to a lease screen from a stub: the routes over
// the stub's, the permissions (nil: every one), the form posted (nil: a
// GET), the status and what the page holds.
type leaseCase struct {
	path   string
	over   map[string]http.HandlerFunc
	perms  []string
	form   url.Values
	status int
	holds  []string
}

// TestLeasesStubbed: every lease screen from a stub, one stack for all:
// the pages with a next page, values the workspace does not know, every
// field the screen checks itself, the API's refusals and the API down.
func TestLeasesStubbed(t *testing.T) {
	x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
	st := &stubbed{}
	_, b, token := stubStack(t, st)
	lease, run, co := ui.LeasePath(x.contract.String()), ui.LeaseRunPath(x.run.String()), x.company.String()
	refused := func(status int, code string) map[string]http.HandlerFunc {
		h := answer(status, problemJSON(status, code))
		return map[string]http.HandlerFunc{"GET /v1/lease-contracts": h, "GET /v1/lease-runs": h, "GET /v1/lease-liability-split": h,
			"POST /v1/lease-contracts": h, "PATCH /v1/lease-contracts/": h, "POST /v1/lease-contracts/": h, "POST /v1/lease-runs": h}
	}
	down, conflict, barred := refused(500, "platform.internal"), refused(409, "leases.run_exists"), refused(403, "identity.permission_missing")
	meDown := map[string]http.HandlerFunc{"GET /v1/me": answer(503, problemJSON(503, "platform.unavailable"))}
	gone := map[string]http.HandlerFunc{"GET /v1/lease-contracts/": answer(404, problemJSON(404, "platform.not_found")),
		"GET /v1/lease-runs/": answer(404, problemJSON(404, "platform.not_found"))}
	terms := url.Values{"legal_entity_id": {co}, "lessor": {"bp1"}, "commencement_date": {"2026-01-01"}, "term_months": {"30"},
		"payment_amount": {"1000.00"}, "payment_frequency": {"monthly"}, "payment_timing": {"advance"}, "annual_discount_rate_percent": {"4.5"},
		"cost_center": {"cc-1"}}
	typed := func(change ...string) url.Values {
		v := url.Values{}
		for k, vs := range terms {
			v[k] = vs
		}
		for i := 0; i+1 < len(change); i += 2 {
			v.Set(change[i], change[i+1])
		}
		return v
	}
	reader := []string{permLeaseRead, permReadCompanies}
	for name, tc := range map[string]leaseCase{
		"list: every contract, a next page": {path: ui.LeasesPath + "?status=all&legal_entity_id=" + co + "&lessor=bp1", status: 200,
			holds: []string{"LC000001", "Tyrell", "weekly", "odd", "Draft"}},
		"list: the drafts":           {path: ui.LeasesPath + "?status=draft", status: 200, holds: []string{"LC000001"}},
		"list: a company no id":      {path: ui.LeasesPath + "?legal_entity_id=x", status: 400},
		"list: a lessor unknown":     {path: ui.LeasesPath + "?lessor=bp9", status: 200},
		"list: refused":              {path: ui.LeasesPath, over: barred, status: 403, holds: []string{"The lease contracts could not be shown"}},
		"list: the API down":         {path: ui.LeasesPath, over: down, status: 503},
		"list: who it is down":       {path: ui.LeasesPath, over: meDown, status: 503},
		"contract: payments, page 2": {path: lease + "?from=26&done=activated", status: 200, holds: []string{"26", "30", "Activate the contract"}},
		"contract: schedule, page 2": {path: lease + "?tab=schedule&from=26", status: 200, holds: []string{"9,029.77"}},
		"contract: schedule refused": {path: lease + "?tab=schedule", over: map[string]http.HandlerFunc{"GET /v1/lease-contracts/": leaseSchedRefused(t, x, 403)}, status: 200, holds: []string{"The schedule could not be shown"}},
		"contract: schedule down":    {path: lease, over: map[string]http.HandlerFunc{"GET /v1/lease-contracts/": leaseSchedRefused(t, x, 500)}, status: 503},
		"contract: none":             {path: lease, over: gone, status: 404},
		"contract: no id":            {path: ui.LeasesPath + "/x", status: 404},
		"contract: who it is down":   {path: lease, over: meDown, status: 503},
		"contract: read only":        {path: lease, perms: reader, status: 200, holds: []string{"LC000001"}},
		"new: a company chosen":      {path: ui.NewLeasePath + "?legal_entity_id=" + co, status: 200},
		"new: the companies down":    {path: ui.NewLeasePath, over: map[string]http.HandlerFunc{"GET /v1/legal-entities": answer(503, problemJSON(503, "platform.unavailable"))}, status: 200},
		"new: barred":                {path: ui.NewLeasePath, perms: reader, status: 403, holds: []string{"needs a permission you do not have"}},
		"new: who it is down":        {path: ui.NewLeasePath, over: meDown, status: 503},
		"create: no key":             {path: ui.NewLeasePath, form: url.Values{}, status: 400},
		"create: barred":             {path: ui.NewLeasePath, perms: reader, form: typed(), status: 403},
		"create: who it is down":     {path: ui.NewLeasePath, over: meDown, form: typed(), status: 503},
		"create: done":               {path: ui.NewLeasePath, form: typed(), status: 303},
		"create: everything missing": {path: ui.NewLeasePath, form: url.Values{"payment_frequency": {"weekly"}}, status: 422,
			holds: []string{"Choose the company.", "Enter the lessor", "Enter the commencement date", "Enter the term in months.",
				"Choose how often", "Choose when in its interval", "Enter the annual discount rate.", "Enter the cost center"}},
		"create: everything wrong": {path: ui.NewLeasePath, form: typed("legal_entity_id", "x", "commencement_date", "1.1.", "term_months", "601",
			"payment_amount", "a lot", "annual_discount_rate_percent", "-4", "lessor", "bp9", "cost_center", "cc-9"), status: 422,
			holds: []string{"This is no company you may act in.", "Enter a whole number of months from 1 to 600.", "Enter the rate as a number"}},
		"create: an unknown company, no cost center": {path: ui.NewLeasePath, form: typed("legal_entity_id", uuid.NewString(), "cost_center", ""), status: 422},
		"create: no cost center":                     {path: ui.NewLeasePath, form: typed("cost_center", ""), status: 422, holds: []string{"Enter the cost center"}},
		"create: lookups down":                       {path: ui.NewLeasePath, form: typed("lessor", "bp500", "cost_center", "cc-500"), status: 422},
		"create: a cost center unknown":              {path: ui.NewLeasePath, form: typed("cost_center", "cc-9"), status: 422},
		"create: refused on a field": {path: ui.NewLeasePath, form: typed(), over: map[string]http.HandlerFunc{"POST /v1/lease-contracts": answer(422,
			`{"type":"about:blank","title":"Stubbed","status":422,"code":"leases.cost_center_invalid","errors":[{"field":"cost_center_id","code":"x","message":"m"},`+
				`{"field":"else","code":"x","message":"m"}]}`)}, status: 422, holds: []string{"The lease contract was not entered",
			"The cost center is not an active cost center"}},
		"create: the API down":    {path: ui.NewLeasePath, form: typed(), over: down, status: 503},
		"edit: the draft":         {path: lease + "/edit", status: 200, holds: []string{"LC000001"}},
		"edit: no id":             {path: ui.LeasesPath + "/x/edit", status: 404},
		"edit: barred":            {path: lease + "/edit", perms: reader, status: 403},
		"edit: who it is down":    {path: lease + "/edit", over: meDown, status: 503},
		"edit: none":              {path: lease + "/edit", over: gone, status: 404},
		"correct: done":           {path: lease + "/edit", form: typed("if_match", `"2"`), status: 303},
		"correct: no id":          {path: ui.LeasesPath + "/x/edit", form: typed("if_match", `"2"`), status: 404},
		"correct: no version":     {path: lease + "/edit", form: typed(), status: 400},
		"correct: barred":         {path: lease + "/edit", perms: reader, form: typed("if_match", `"2"`), status: 403},
		"correct: who it is down": {path: lease + "/edit", over: meDown, form: typed("if_match", `"2"`), status: 503},
		"correct: none":           {path: lease + "/edit", over: gone, form: typed("if_match", `"2"`), status: 404},
		"correct: a term missing": {path: lease + "/edit", form: typed("if_match", `"2"`, "term_months", ""), status: 422},
		"correct: active, no reason": {path: lease + "/edit", form: typed("if_match", `"2"`), status: 422, over: map[string]http.HandlerFunc{
			"GET /v1/lease-contracts/": tagged(`"3"`, leaseContractJSON(t, x, "active", 1))}, holds: []string{"Say why the active contract is corrected."}},
		"correct: refused": {path: lease + "/edit", form: typed("if_match", `"1"`), over: refused(412, "platform.version_mismatch"), status: 412,
			holds: []string{"The contract was not corrected"}},
		"correct: the API down":    {path: lease + "/edit", form: typed("if_match", `"2"`), over: down, status: 503},
		"activate: done":           {path: lease + "/activate", form: url.Values{"if_match": {`"2"`}}, status: 303},
		"activate: no id":          {path: ui.LeasesPath + "/x/activate", form: url.Values{"if_match": {`"2"`}}, status: 404},
		"activate: no version":     {path: lease + "/activate", form: url.Values{}, status: 400},
		"activate: who it is down": {path: lease + "/activate", over: meDown, form: url.Values{"if_match": {`"2"`}}, status: 503},
		"activate: refused": {path: lease + "/activate", form: url.Values{"if_match": {`"2"`}}, over: refused(409, "leases.invalid_status"), status: 409,
			holds: []string{"The contract was not activated", "it was activated already"}},
		"activate: the API down": {path: lease + "/activate", form: url.Values{"if_match": {`"2"`}}, over: down, status: 503},
		"runs: a next page":      {path: ui.LeaseRunsPath + "?legal_entity_id=" + co, status: 200, holds: []string{"Lena", "Period 1 of 2026"}},
		"runs: a company no id":  {path: ui.LeaseRunsPath + "?legal_entity_id=x", status: 400},
		"runs: refused":          {path: ui.LeaseRunsPath, over: barred, status: 403, holds: []string{"The lease runs could not be shown"}},
		"runs: the API down":     {path: ui.LeaseRunsPath, over: down, status: 503},
		"runs: who it is down":   {path: ui.LeaseRunsPath, over: meDown, status: 503},
		"runs: read only":        {path: ui.LeaseRunsPath, perms: reader, status: 200},
		"run new: a company":     {path: ui.NewLeaseRunPath + "?legal_entity_id=" + co, status: 200, holds: []string{"What the run posts"}},
		"run new: none chosen":   {path: ui.NewLeaseRunPath, status: 200},
		"run new: barred":        {path: ui.NewLeaseRunPath, perms: reader, status: 403},
		"run: posted":            {path: ui.NewLeaseRunPath, form: url.Values{"legal_entity_id": {co}, "fiscal_year": {"2026"}, "period": {"1"}}, status: 303},
		"run: no key":            {path: ui.NewLeaseRunPath, form: url.Values{}, status: 400},
		"run: barred":            {path: ui.NewLeaseRunPath, perms: reader, form: url.Values{}, status: 403},
		"run: who it is down":    {path: ui.NewLeaseRunPath, over: meDown, form: url.Values{}, status: 503},
		"run: nothing typed": {path: ui.NewLeaseRunPath, form: url.Values{}, status: 422,
			holds: []string{"Choose the company.", "Enter the fiscal year.", "Enter the period."}},
		"run: a year no year": {path: ui.NewLeaseRunPath, form: url.Values{"legal_entity_id": {co}, "fiscal_year": {"26"}, "period": {"x"}}, status: 422,
			holds: []string{"Enter a year of four digits.", "Enter the period's number."}},
		"run: refused": {path: ui.NewLeaseRunPath, form: url.Values{"legal_entity_id": {co}, "fiscal_year": {"2026"}, "period": {"1"}}, over: conflict,
			status: 409, holds: []string{"The period was not run", "This period was run for the company already."}},
		"run: the API down": {path: ui.NewLeaseRunPath, form: url.Values{"legal_entity_id": {co}, "fiscal_year": {"2026"}, "period": {"1"}}, over: down,
			status: 503},
		"run page: postings, page 2": {path: run + "?from=26&done=posted", status: 200, holds: []string{"LC000030", "The lease run is posted."}},
		"run page: no id":            {path: ui.LeaseRunsPath + "/x", status: 404},
		"run page: none":             {path: run, over: gone, status: 404},
		"run page: who it is down":   {path: run, over: meDown, status: 503},
		"split: read, page 2": {path: ui.LeaseSplitPath + "?legal_entity_id=" + co + "&ledger_id=" + x.ledger.String() + "&from=26", status: 200,
			holds: []string{"LS000030", "260000 Lease liabilities", "0L Leading"}},
		"split: no company chosen": {path: ui.LeaseSplitPath, status: 200},
		"split: a company no id":   {path: ui.LeaseSplitPath + "?legal_entity_id=x&key_date=2026-01-31", status: 400},
		"split: a date no date": {path: ui.LeaseSplitPath + "?legal_entity_id=" + co + "&key_date=31.1.&ledger_id=x", status: 400,
			holds: []string{"Enter the key date as a date."}},
		"split: refused":        {path: ui.LeaseSplitPath + "?legal_entity_id=" + co, over: conflict, status: 409, holds: []string{"The split could not be shown"}},
		"split: the API down":   {path: ui.LeaseSplitPath + "?legal_entity_id=" + co, over: down, status: 503},
		"split: who it is down": {path: ui.LeaseSplitPath, over: meDown, status: 503},
	} {
		t.Run(name, func(t *testing.T) {
			perms := tc.perms
			if perms == nil {
				perms = leaseAll
			}
			st.routes = leaseRoutes(t, x, perms, tc.over)
			var r response
			if tc.form == nil {
				r = b.get(tc.path)
			} else {
				v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}
				for k, vs := range tc.form {
					v[k] = vs
				}
				if len(tc.form) == 0 && strings.Contains(name, "no key") {
					v.Del("idempotency_key")
				}
				r = b.do(http.MethodPost, tc.path, v)
			}
			status(t, name, r, tc.status)
			if len(tc.holds) > 0 {
				holds(t, name, r.page(t).mainText(), tc.holds...)
			}
		})
	}
}

// leaseSchedRefused answers the contract, its schedule with the status.
func leaseSchedRefused(t *testing.T, x leaseStub, status int) http.HandlerFunc {
	t.Helper()
	contract := leaseContractJSON(t, x, "draft", 1)
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/schedule") {
			answer(status, problemJSON(status, "identity.permission_missing"))(w, r)
			return
		}
		tagged(`"2"`, contract)(w, r)
	}
}

// TestLeaseFormKeys: a lease form the screen refuses itself is drawn
// again with the key it was sent with, so a resubmit stays the one
// request; one the API refused, with a fresh key, since the API keeps
// its refusal under the key it was sent.
func TestLeaseFormKeys(t *testing.T) {
	x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
	st := &stubbed{}
	_, b, token := stubStack(t, st)
	co, lease := x.company.String(), ui.LeasePath(x.contract.String())
	refusedAll := answer(409, problemJSON(409, "leases.run_exists"))
	contract := url.Values{"legal_entity_id": {co}, "lessor": {"bp1"}, "commencement_date": {"2026-01-01"}, "term_months": {"30"},
		"payment_amount": {"1000.00"}, "payment_frequency": {"monthly"}, "payment_timing": {"advance"}, "annual_discount_rate_percent": {"4.5"},
		"cost_center": {"cc-1"}}
	runForm := url.Values{"legal_entity_id": {co}, "fiscal_year": {"2026"}, "period": {"1"}}
	for name, tc := range map[string]struct {
		path, wrong string
		form        url.Values
		over        map[string]http.HandlerFunc
		kept        bool
	}{
		"a new contract, the screen's refusal": {ui.NewLeasePath, "term_months", contract, nil, true},
		"a new contract, the API's":            {ui.NewLeasePath, "", contract, map[string]http.HandlerFunc{"POST /v1/lease-contracts": refusedAll}, false},
		"a correction, the screen's refusal":   {lease + "/edit", "term_months", contract, nil, true},
		"a correction, the API's":              {lease + "/edit", "", contract, map[string]http.HandlerFunc{"PATCH /v1/lease-contracts/": refusedAll}, false},
		"a run, the screen's refusal":          {ui.NewLeaseRunPath, "period", runForm, nil, true},
		"a run, the API's":                     {ui.NewLeaseRunPath, "", runForm, map[string]http.HandlerFunc{"POST /v1/lease-runs": refusedAll}, false},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes = leaseRoutes(t, x, leaseAll, tc.over)
			key := uuid.NewString()
			v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"2"`}}
			for k, vs := range tc.form {
				v[k] = vs
			}
			if tc.wrong != "" {
				v.Set(tc.wrong, "")
			}
			r := b.do(http.MethodPost, tc.path, v)
			got := field(formTo(r.page(t), tc.path), "idempotency_key")
			if kept := got == key; kept != tc.kept || got == "" {
				t.Errorf("%s: got key %q (sent %q), want it kept %v", name, got, key, tc.kept)
			}
		})
	}
}
