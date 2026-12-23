package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// The stubbed API of lane scrcash's cash screens (PO 2026-12-22): every
// page and form against an API that answers what the real one reaches
// only from much more of the product (snapshots, statements, exports,
// the agent's proposals).

// aedOf is an amount in dirhams.
func aedOf(amount string) gen.Money { return gen.Money{Amount: amount, Currency: "AED"} }

// jsonOf is a generated schema's JSON.
func jsonOf(t *testing.T, v json.Marshaler) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// liqTagged answers status with the schema's JSON and the ETag.
func liqTagged(t *testing.T, status int, v json.Marshaler, etag string) http.HandlerFunc {
	t.Helper()
	body := jsonOf(t, v)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body)) // a test's own stub
	}
}

// liqStub is the stubbed API with the ids its answers name and the bodies
// its writes were sent.
type liqStub struct {
	t                        *testing.T
	st                       *stubbed
	company, bank, snapshot  uuid.UUID
	export, comment, memo    uuid.UUID
	statement, series, cited uuid.UUID
	mu                       sync.Mutex
	bodies                   map[string]string
	headers                  map[string]http.Header
}

// day26 is the stub's date.
var day26 = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

// newLiqStub is the API of a person with the permissions, and its
// browser and CSRF token.
func newLiqStub(t *testing.T, perms ...string) (*liqStub, *browser, string) {
	t.Helper()
	ls := &liqStub{t: t, company: uuid.New(), bank: uuid.New(), snapshot: uuid.New(), export: uuid.New(), comment: uuid.New(), memo: uuid.New(),
		statement: uuid.New(), series: uuid.New(), cited: uuid.New(), bodies: map[string]string{}, headers: map[string]http.Header{}}
	ls.st = &stubbed{routes: ls.routes(perms)}
	_, b, token := stubStack(t, ls.st)
	return ls, b, token
}

// set answers the route with h.
func (ls *liqStub) set(route string, h http.HandlerFunc) {
	ls.st.mu.Lock()
	defer ls.st.mu.Unlock()
	ls.st.routes[route] = h
}

// keep records the request's body and headers under route, then answers
// with h.
func (ls *liqStub) keep(route string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body) // a test's own request
		ls.mu.Lock()
		ls.bodies[route], ls.headers[route] = string(data), r.Header.Clone()
		ls.mu.Unlock()
		h(w, r)
	}
}

// sent is the body the route was last sent.
func (ls *liqStub) sent(route string) string {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.bodies[route]
}

// header is a header the route was last sent.
func (ls *liqStub) header(route, name string) string {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.headers[route].Get(name)
}

// The stub's routes of the writes.
const (
	rTake     = "POST /v1/cash-snapshots"
	rExport   = "POST /v1/cash-snapshots/"
	rComment  = "POST /v1/liquidity-forecast-variance/comments"
	rDecide   = "POST /v1/liquidity-forecast-variance/comments/"
	rMemo     = "POST /v1/memo-records"
	rMemoDo   = "POST /v1/memo-records/"
	rMemoEdit = "PATCH /v1/memo-records/"
	rUpload   = "POST /v1/memo-record-uploads"
)

// routes are the stub's answers.
func (ls *liqStub) routes(perms []string) map[string]http.HandlerFunc {
	t := ls.t
	today := fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-12-10","time_zone":"Asia/Dubai"}`, ls.company)
	comment, memo := ls.commentOf("proposed"), ls.memoOf("active", true)
	return map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(perms...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(ls.company, "3000", "Acme FZE", "AE", "AED")+`]}`),
		"GET /v1/legal-entities/" + ls.company.String() + "/today": answer(200, today),
		"GET /v1/house-banks": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"legal_entity_id":%q,"code":"MAIN","currency":"AED",
			"account_last4":"4321","bic":"EBILAEAD","status":"active"},{"id":%q,"legal_entity_id":%q,"code":"AUX","currency":"USD",
			"account_last4":"8765","bic":"EBILAEAD","status":"active"}]}`, ls.bank, ls.company, uuid.New(), ls.company)),
		"GET /v1/connectors": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,
			"updated_at":"2026-10-22T10:00:00Z","kind":"treasury_export","name":"Kyriba","settings":{},"status":"active"},
			{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","kind":"treasury_export",
			"name":"Old","settings":{},"status":"inactive"}]}`, uuid.New(), uuid.New(), uuid.New(), uuid.New())),
		"GET /v1/cash-actuals":                                      answerOf(t, ls.actuals()),
		"GET /v1/cash-actual-lines":                                 answerOf(t, ls.lines()),
		"GET /v1/group-liquidity-forecast":                          answerOf(t, ls.group()),
		"GET /v1/cash-snapshots":                                    answerOf(t, &gen.CashSnapshotPage{Items: []gen.CashSnapshot{ls.snapshotOf()}, NextPageToken: gen.NewOptString("p2")}),
		"GET /v1/cash-snapshots/":                                   answerOf(t, ptr(ls.snapshotOf())),
		"GET /v1/cash-snapshots/" + ls.snapshot.String() + "/flows": answerOf(t, ls.flows()),
		rTake:                                 ls.keep(rTake, liqTagged(t, 201, ptr(ls.snapshotOf()), `"1"`)),
		rExport:                               ls.keep(rExport, liqTagged(t, 201, ptr(ls.exportOf()), `"1"`)),
		"GET /v1/cash-exports":                answerOf(t, &gen.CashExportPage{Items: []gen.CashExport{ls.exportOf()}, NextPageToken: gen.NewOptString("p2")}),
		"GET /v1/cash-exports/":               answerOf(t, ptr(ls.exportOf())),
		"GET /v1/liquidity-forecast-variance": answerOf(t, ls.variance()),
		"GET /v1/liquidity-forecast-variance/documents": answerOf(t, ls.documents()),
		"GET /v1/liquidity-forecast-variance/comments":  answerOf(t, &gen.ForecastVarianceCommentPage{Items: []gen.ForecastVarianceComment{comment}, NextPageToken: gen.NewOptString("p2")}),
		"GET /v1/liquidity-forecast-variance/comments/": liqTagged(t, 200, &comment, `"3"`),
		rComment:                ls.keep(rComment, liqTagged(t, 201, &comment, `"1"`)),
		rDecide:                 ls.keep(rDecide, liqTagged(t, 200, &comment, `"4"`)),
		"GET /v1/memo-records":  answerOf(t, &gen.MemoRecordPage{Items: []gen.MemoRecord{memo}, NextPageToken: gen.NewOptString("p2")}),
		"GET /v1/memo-records/": liqTagged(t, 200, &memo, `"2"`),
		rMemo:                   ls.keep(rMemo, liqTagged(t, 201, &memo, `"1"`)),
		rMemoDo:                 ls.keep(rMemoDo, liqTagged(t, 200, &memo, `"3"`)),
		rMemoEdit:               ls.keep(rMemoEdit, liqTagged(t, 200, &memo, `"3"`)),
		rUpload: ls.keep(rUpload, answerOf(t, &gen.MemoRecordUploadResult{LegalEntityID: ls.company, BatchKey: "inv-12", Rows: 3, Created: 2,
			Changed: 1})),
	}
}

// actuals are the company's actuals: a week, a bank, an item and what no
// rule classified.
func (ls *liqStub) actuals() *gen.CashActuals {
	return &gen.CashActuals{LegalEntityID: ls.company, CompanyCode: "3000", ReadDate: day26, TimeZone: "Asia/Dubai", From: day26, To: day26,
		Grain: "week", Buckets: []gen.LiquidityForecastBucket{{Grain: "week", Start: day26, End: day26.AddDate(0, 0, 6)}},
		Currencies: []gen.CashActualsCurrency{{Currency: "AED", Inflow: aedOf("500.00"), Outflow: aedOf("-250.50"), Total: aedOf("249.50"), Count: 3,
			Unclassified: gen.CashActualsUnclassified{Amount: aedOf("-10.00"), Count: 1},
			Buckets: []gen.CashActualsBucket{{Start: day26, Inflow: aedOf("500.00"), Outflow: aedOf("-250.50"), Total: aedOf("249.50"), Count: 3,
				Unclassified: gen.CashActualsUnclassified{Amount: aedOf("-10.00"), Count: 1}}, {Start: day26.AddDate(0, 0, 7), Inflow: aedOf("0.00"),
				Outflow: aedOf("0.00"), Total: aedOf("0.00"), Unclassified: gen.CashActualsUnclassified{Amount: aedOf("0.00")}}},
			Banks: []gen.CashActualsBank{{HouseBankID: ls.bank, HouseBankCode: "MAIN", Active: true, Total: aedOf("249.50"), Count: 3}},
			Items: []gen.CashActualsItem{{LiquidityItem: gen.NewOptString("OPS"), Name: gen.NewOptString("Operating"), Total: aedOf("259.50")},
				{Total: aedOf("-10.00")}}}}}
}

// lines are a page of statement lines: one shown with its statement, a
// share no rule assigns and a supplier, one whose statement is not.
func (ls *liqStub) lines() *gen.CashActualLinePage {
	return &gen.CashActualLinePage{LegalEntityID: ls.company, CompanyCode: "3000", Currency: "AED", From: day26, To: day26, Total: aedOf("238.00"),
		Count: 2, NextPageToken: gen.NewOptString("p2"), Items: []gen.CashActualLine{
			{ValueDate: day26, HouseBankID: ls.bank, HouseBankCode: "MAIN", Status: "matched", Match: "payment", Amount: aedOf("238.00"),
				Share: aedOf("238.00"), Statement: gen.NewOptCashActualStatementLine(gen.CashActualStatementLine{StatementID: ls.statement,
					StatementRef: "STMT-7", LineNo: 3}),
				Shares:    []gen.CashActualShare{{LiquidityItem: gen.NewOptString("OPS"), Amount: aedOf("200.00")}, {Amount: aedOf("38.00")}},
				Suppliers: []gen.PartnerName{{ID: uuid.New(), Number: "100482", Name: "Gulf Star Retail"}}},
			{ValueDate: day26, HouseBankID: ls.bank, HouseBankCode: "MAIN", Status: "unmatched", Match: "unmatched", Unclassified: true,
				Amount: aedOf("0.00"), Share: aedOf("0.00")}}}
}

// group is the group's forecast in dollars of the one company.
func (ls *liqStub) group() *gen.GroupLiquidityForecast {
	usd := func(a string) gen.Money { return gen.Money{Amount: a, Currency: "USD"} }
	bucket := []gen.LiquidityForecastBucket{{Grain: "week", Start: day26, End: day26.AddDate(0, 0, 6)}}
	return &gen.GroupLiquidityForecast{GroupCurrency: "USD", ReadDate: day26, MinCertainty: "planned", Buckets: bucket,
		Companies: []gen.GroupLiquidityForecastCompany{{LegalEntityID: ls.company, CompanyCode: "3000", Name: "Acme FZE", ReadDate: day26,
			TimeZone: "Asia/Dubai", Rates: []gen.CashPositionRate{{Currency: "AED", RateType: "M", Rate: "0.2723", ValidFrom: day26, Stale: true}},
			IncompleteCurrencies: []string{"EUR"}}},
		Converted: gen.GroupLiquidityForecastConverted{Opening: usd("272.30"), Total: usd("67.94"), Beyond: usd("0.00"), IncompleteCurrencies: []string{"EUR"},
			Buckets: []gen.LiquidityForecastConvertedBucket{{Start: day26, Total: usd("67.94"), Closing: usd("340.24")}}},
		Currencies: []gen.GroupLiquidityForecastCurrency{{Currency: "AED", Total: aedOf("249.50"),
			Opening: gen.LiquidityForecastOpening{Amount: aedOf("1000.00")}, Beyond: gen.LiquidityForecastBeyond{Amount: aedOf("0.00")},
			Blocked: gen.LiquidityForecastBlocked{Amount: aedOf("0.00")}, BlockedReceipts: gen.LiquidityForecastBlockedReceipts{Amount: aedOf("0.00")},
			Buckets: []gen.LiquidityForecastBucketFlows{{Start: day26, Total: aedOf("249.50"), Closing: aedOf("1249.50")}}}}}
}

// snapshotOf is the company's on-demand snapshot.
func (ls *liqStub) snapshotOf() gen.CashSnapshot {
	return gen.CashSnapshot{ID: ls.snapshot, LegalEntityID: ls.company, CompanyCode: "3000", Kind: "on_demand", Name: gen.NewOptString("Board meeting"),
		SnapshotDate: day26, TimeZone: "Asia/Dubai", HorizonEnd: day26.AddDate(0, 3, 0), DocumentLevelUntil: day26.AddDate(0, 0, 31), ConfigVersion: 4,
		TakenAt: day26, Currencies: []gen.CashSnapshotCurrency{{Currency: "AED", Total: aedOf("-350.50"), Blocked: aedOf("12.00"),
			BlockedReceipts: aedOf("0.00"), LineCount: 2}}}
}

// flows are the snapshot's lines: a supplier's journal entry and a
// period's sum.
func (ls *liqStub) flows() *gen.CashSnapshotFlowPage {
	return &gen.CashSnapshotFlowPage{SnapshotID: ls.snapshot, LegalEntityID: ls.company, CompanyCode: "3000", SnapshotDate: day26, Currency: "AED",
		Total: aedOf("-350.50"), Count: 2, NextPageToken: gen.NewOptString("p2"), Items: []gen.CashSnapshotFlow{
			{LineNo: 1, FlowNo: 1, ValueDate: day26, HouseBankCode: gen.NewOptString("MAIN"), Source: "payable", Certainty: "expected",
				LiquidityItem: gen.NewOptString("OPS"), Amount: aedOf("-400.50"), FlowCount: 1, HasDocument: true,
				Supplier: gen.NewOptPartnerName(gen.PartnerName{ID: uuid.New(), Number: "100482", Name: "Gulf Star Retail"}),
				Document: gen.NewOptCashSnapshotDocument(gen.CashSnapshotDocument{Kind: "journal_entry", ID: uuid.New(), Number: gen.NewOptString("1900000001")})},
			{LineNo: 2, FlowNo: 2, ValueDate: day26.AddDate(0, 1, 0), BucketEnd: gen.NewOptDate(day26.AddDate(0, 1, 6)), Source: "receivable", Certainty: "planned",
				Late: true, Amount: aedOf("50.00"), FlowCount: 4,
				Customer: gen.NewOptPartnerName(gen.PartnerName{ID: uuid.New(), Number: "C-7", Name: "Dune Trading"})}}}
}

// exportOf is the snapshot's export, delivered.
func (ls *liqStub) exportOf() gen.CashExport {
	return gen.CashExport{ID: ls.export, CashSnapshotID: ls.snapshot, LegalEntityID: ls.company, CompanyCode: "3000", SnapshotDate: day26,
		ConnectorID: uuid.New(), ConnectorName: "Kyriba", Format: "csv", Status: "delivered", Attempts: 1, FileName: gen.NewOptString("cash.csv"),
		SHA256: gen.NewOptString("ab12" + strings.Repeat("0", 60)), Resend: gen.NewOptBool(false), DeliveredAt: gen.NewOptDateTime(day26), NextAttemptAt: gen.NewOptDateTime(day26),
		RequestedBy: uuid.New(), CreatedAt: day26, UpdatedAt: day26}
}

// varCell is a variance's figures with a timing difference.
func varCell(forecast, actual, variance string) gen.LiquidityForecastVarianceCell {
	z := aedOf("0.00")
	return gen.LiquidityForecastVarianceCell{Forecast: aedOf(forecast), Actual: aedOf(actual), Variance: aedOf(variance),
		VariancePercent: gen.NewOptDecimal("20.00"), Attribution: gen.LiquidityForecastVarianceAttribution{Timing: aedOf(variance), Amount: z, New: z,
			Missing: z, Unclassified: z}}
}

// variance is the company's variance over a week against the snapshot.
func (ls *liqStub) variance() *gen.LiquidityForecastVariance {
	return &gen.LiquidityForecastVariance{LegalEntityID: ls.company, CompanyCode: "3000", ReadDate: day26, TimeZone: "Asia/Dubai", From: day26,
		To: day26.AddDate(0, 0, 6), Lag: 7, Grain: "day",
		Snapshot: gen.LiquidityForecastVarianceSnapshot{ID: ls.snapshot, Kind: "daily", SnapshotDate: day26.AddDate(0, 0, -7), TakenAt: day26,
			HorizonEnd: day26, DocumentLevelUntil: day26.AddDate(0, 0, 3), ConfigVersion: 4},
		Buckets: []gen.LiquidityForecastBucket{{Grain: "day", Start: day26, End: day26}, {Grain: "day", Start: day26.AddDate(0, 0, 1), End: day26.AddDate(0, 0, 1)}},
		Beyond:  gen.NewOptLiquidityForecastVariancePeriod(gen.LiquidityForecastVariancePeriod{From: day26.AddDate(0, 0, 4), To: day26.AddDate(0, 0, 6)}),
		Currencies: []gen.LiquidityForecastVarianceCurrency{{Currency: "AED", Buckets: []gen.LiquidityForecastVarianceCell{varCell("100.00", "80.00", "-20.00"),
			varCell("0.00", "0.00", "0.00"), varCell("1.00", "1.00", "0.00")}, Total: varCell("100.00", "80.00", "-20.00"),
			Beyond: gen.NewOptLiquidityForecastVarianceFigures(gen.LiquidityForecastVarianceFigures{Forecast: aedOf("5.00"), Actual: aedOf("6.00"),
				Variance: aedOf("1.00")}),
			Items: []gen.LiquidityForecastVarianceItem{{LiquidityItem: gen.NewOptString("OPS"), Name: gen.NewOptString("Operating"),
				Total: varCell("100.00", "80.00", "-20.00")}, {Total: varCell("0.00", "0.00", "0.00")}}}}}
}

// documents are the documents behind the variance: a memo record, a
// statement and a payment the workspace has no page for.
func (ls *liqStub) documents() *gen.ForecastVarianceDocuments {
	return &gen.ForecastVarianceDocuments{LegalEntityID: ls.company, CompanyCode: "3000", From: day26, To: day26, Lag: 7, Grain: "day",
		SnapshotID: ls.snapshot, SnapshotDate: day26, DocumentLevelUntil: day26, Count: 2, NextPageToken: gen.NewOptString("p2"),
		Items: []gen.ForecastVarianceDocument{{Side: "forecast", Attribution: "timing", Currency: "AED", LiquidityItem: gen.NewOptString("OPS"),
			ValueDate: day26, BucketStart: day26, Amount: aedOf("-20.00"), DocumentCount: 4,
			Supplier: gen.NewOptPartnerName(gen.PartnerName{ID: uuid.New(), Number: "100482", Name: "Gulf Star Retail"}),
			Documents: []gen.ForecastVarianceDocumentRef{{Kind: "memo_record", ID: ls.memo, Number: gen.NewOptString("M-1")},
				{Kind: "bank_statement", ID: ls.statement}, {Kind: "payment", ID: uuid.New(), Number: gen.NewOptString("RUN-1")}}},
			{Side: "actual", Attribution: "new", Currency: "AED", ValueDate: day26, BucketStart: day26, Amount: aedOf("1.00")}}}
}

// commentOf is the agent's comment on the item's row in the status.
func (ls *liqStub) commentOf(status string) gen.ForecastVarianceComment {
	c := gen.ForecastVarianceComment{ID: ls.comment, LegalEntityID: ls.company, CompanyCode: "3000", From: day26, To: day26.AddDate(0, 0, 6), Lag: 7,
		LiquidityItem: gen.NewOptString("OPS"), LiquidityItemName: gen.NewOptString("Operating"), SnapshotID: ls.snapshot, SnapshotDate: day26,
		Text: "The run of the 7th was released a week late.", Status: status, CreatedAt: day26, CreatedBy: uuid.New(), SessionID: gen.NewOptUUID(uuid.New()),
		Citations: []gen.ForecastVarianceCitation{{Kind: "memo_record", ID: ls.cited}}}
	if status != "proposed" {
		c.DecidedBy, c.DecidedAt = gen.NewOptUUID(uuid.New()), gen.NewOptDateTime(day26)
		c.DecisionReason, c.ProposedText = gen.NewOptString("Not so"), gen.NewOptString("Late run")
	}
	return c
}

// memoOf is a memo record in the status: a monthly series that overrides
// nothing, or one occurrence of the series.
func (ls *liqStub) memoOf(status string, series bool) gen.MemoRecord {
	mr := gen.MemoRecord{ID: ls.memo, Version: 2, CreatedAt: day26, CreatedBy: uuid.New(), UpdatedAt: day26, LegalEntityID: ls.company,
		HouseBankID: gen.NewOptUUID(ls.bank), HouseBankCode: gen.NewOptString("MAIN"), Amount: aedOf("1500.00"), Direction: "inflow", ValueDate: day26,
		ExpiresOn: day26.AddDate(0, 0, 7), Certainty: "expected", LiquidityItem: "OPS", Description: gen.NewOptString("Rent from the tenant"),
		Reference: gen.NewOptString("R-77"), Status: status, ReadDate: day26, TimeZone: "Asia/Dubai", Origin: "agent", Reason: gen.NewOptString("Paid monthly"),
		Evidence: []gen.StatementLineRef{{StatementID: ls.statement, LineNo: 4}}, BatchKey: gen.NewOptString("inv-12"),
		RealisedBy: gen.NewOptStatementLineRef(gen.StatementLineRef{StatementID: ls.statement, LineNo: 5}), DecidedBy: gen.NewOptUUID(uuid.New()),
		DecidedAt: gen.NewOptDateTime(day26), Comment: gen.NewOptString("Checked")}
	if series {
		mr.Recurrence = gen.NewOptMemoRecurrence(gen.MemoRecurrence{Frequency: "monthly", Until: gen.NewOptDate(day26.AddDate(1, 0, 0)), Count: gen.NewOptInt32(12)})
	} else {
		mr.RecurrenceOf, mr.OccurrenceDate = gen.NewOptUUID(ls.series), gen.NewOptDate(day26)
	}
	return mr
}

// multipartOf is a multipart form of the fields and, unless data is nil,
// the file.
func multipartOf(t *testing.T, fields url.Values, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, vs := range fields {
		for _, v := range vs {
			if err := w.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data != nil {
		part, err := w.CreateFormFile("file", "memos.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, w.FormDataContentType()
}

// allCash are every permission the lane's screens read or need.
var allCash = []string{permReadCashForecast, permReadCashPosition, permReadCompanies, permReadStatements, permTakeSnapshot, permReadCashExports,
	permSendExport, permReadConnectors, permCommentVariance, permReadMemos, permWriteMemos}

// TestLiquidityPagesStubbed: each page shows what the API answers, each
// amount as it wrote it and each currency alone, asks the API for what
// its address says (a range defaulted to the company's date), and links
// on to the next page with the API's token.
func TestLiquidityPagesStubbed(t *testing.T) {
	ls, b, _ := newLiqStub(t, allCash...)
	c, sn := ls.company.String(), ls.snapshot.String()
	for _, tc := range []struct {
		path  string
		wants []string
		asked string // a parameter the page's call names
		value string
	}{
		{"/cash/actuals", []string{"Cash actuals", "500.00 AED", "(250.50) AED", "MAIN", "Operating"}, "from", "2026-11-11"},
		{"/cash/actuals/lines?house_bank_id=" + ls.bank.String(), []string{"STMT-7 / 3", "100482 Gulf Star Retail", "238.00 AED"}, "currency", "AED"},
		{"/cash/group", []string{"USD", "Acme FZE", "0.2723", "EUR"}, "", ""},
		{"/cash/snapshots?kind=on_demand&from=2026-12-01&to=2026-12-31", []string{"Board meeting", "(350.50) AED"}, "kind", "on_demand"},
		{"/cash/snapshots/" + sn, []string{"Board meeting", "Kyriba", "(350.50) AED", "12.00 AED"}, "", ""},
		{"/cash/snapshots/" + sn + "/flows?currency=AED&unclassified=true&from=2026-12-01&to=2026-12-31", []string{"1900000001", "Gulf Star Retail",
			"Dune Trading", "(400.50) AED"}, "currency", "AED"},
		{"/cash/exports?cash_snapshot_id=" + sn, []string{"Kyriba", "Delivered"}, "cash_snapshot_id", sn},
		{"/cash/exports/" + ls.export.String() + "?done=queued", []string{"cash.csv", "ab12", "Kyriba"}, "", ""},
		{"/cash/variance", []string{"Forecast variance", "(20.00) AED", "20.00 %", "Operating"}, "lag", "7"},
		{"/cash/variance/documents?legal_entity_id=" + c + "&from=2026-12-10&to=2026-12-16&currency=AED", []string{"M-1", "RUN-1",
			"Gulf Star Retail"}, "currency", "AED"},
		{"/cash/variance/comments?legal_entity_id=" + c, []string{"The run of the 7th", "Proposed"}, "legal_entity_id", c},
		{"/cash/variance/comments/" + ls.comment.String(), []string{"The forecast agent", "Accept the proposal", "Reject the proposal"}, "", ""},
		{"/cash/variance/comments/new?legal_entity_id=" + c + "&from=2026-12-10&to=2026-12-16&lag=7&liquidity_item=OPS", []string{"Acme FZE",
			"OPS"}, "", ""},
		{"/cash/memo-records?legal_entity_id=" + c + "&value_from=2026-12-01&value_to=2026-12-31", []string{"Rent from the tenant", "1,500.00 AED"},
			"value_from", "2026-12-01"},
		{"/cash/memo-records/" + ls.memo.String() + "?done=saved", []string{"R-77", "Realise", "Cancel the memo record", "Paid monthly"}, "", ""},
		{"/cash/memo-records/" + ls.memo.String() + "/edit", []string{"Change the memo record", "Rent from the tenant"}, "", ""},
		{"/cash/memo-records/new", []string{"New memo record", "MAIN · AED"}, "", ""},
		{"/cash/memo-records/upload", []string{"Upload memo records"}, "", ""},
		{"/cash/snapshots/new", []string{"Take a snapshot", "Acme FZE"}, "", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, tc.path, r, http.StatusOK)
			holds(t, tc.path, r.page(t).mainText(), tc.wants...)
			if tc.asked != "" {
				if got := ls.st.asked(tc.asked).Get(tc.asked); got != tc.value {
					t.Errorf("%s: asked %s=%q, want %q", tc.path, tc.asked, got, tc.value)
				}
			}
		})
	}
}

// noNotFound are the lists whose operation never answers 404.
var noNotFound = map[string]bool{"/cash/group": true, "/cash/snapshots": true, "/cash/exports": true, "/cash/variance/comments": true,
	"/cash/memo-records": true}

// TestLiquidityRefusedStubbed: a read the API refuses is said on the
// page with the API's status; one it cannot answer is the page of an API
// that failed; a document it does not have is not found.
func TestLiquidityRefusedStubbed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ route, path string }{
		{"GET /v1/cash-actuals", "/cash/actuals"},
		{"GET /v1/cash-actual-lines", "/cash/actuals/lines"},
		{"GET /v1/group-liquidity-forecast", "/cash/group"},
		{"GET /v1/cash-snapshots", "/cash/snapshots"},
		{"GET /v1/cash-snapshots/", "/cash/snapshots/%s"},
		{"GET /v1/cash-snapshots/%s/flows", "/cash/snapshots/%s/flows?currency=AED"},
		{"GET /v1/cash-exports", "/cash/exports"},
		{"GET /v1/cash-exports/", "/cash/exports/%s"},
		{"GET /v1/liquidity-forecast-variance", "/cash/variance"},
		{"GET /v1/liquidity-forecast-variance/documents", "/cash/variance/documents"},
		{"GET /v1/liquidity-forecast-variance/comments", "/cash/variance/comments"},
		{"GET /v1/liquidity-forecast-variance/comments/", "/cash/variance/comments/%s"},
		{"GET /v1/memo-records", "/cash/memo-records"},
		{"GET /v1/memo-records/", "/cash/memo-records/%s"},
		{"GET /v1/memo-records/", "/cash/memo-records/%s/edit"},
	} {
		for _, code := range []int{http.StatusForbidden, http.StatusServiceUnavailable, http.StatusNotFound} {
			if code == http.StatusNotFound && noNotFound[tc.path] {
				continue // the contract's lists answer no 404
			}
			t.Run(fmt.Sprintf("%s %d", tc.path, code), func(t *testing.T) {
				t.Parallel()
				ls, b, _ := newLiqStub(t, allCash...)
				ls.set(strings.ReplaceAll(tc.route, "%s", ls.snapshot.String()), answer(code, problemJSON(code, "request.refused")))
				id := ls.snapshot
				switch {
				case strings.Contains(tc.path, "exports"):
					id = ls.export
				case strings.Contains(tc.path, "comments"):
					id = ls.comment
				case strings.Contains(tc.path, "memo"):
					id = ls.memo
				}
				path := strings.ReplaceAll(tc.path, "%s", id.String())
				r := b.get(path)
				status(t, path, r, code)
			})
		}
	}
}

// TestLiquidityWhoAmIDownStubbed: every page and form of the lane is the
// page of an API that failed when the person cannot be read.
func TestLiquidityWhoAmIDownStubbed(t *testing.T) {
	ls, b, token := newLiqStub(t)
	ls.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	id := uuid.NewString()
	for _, path := range []string{"/cash/actuals", "/cash/actuals/lines", "/cash/group", "/cash/snapshots", "/cash/snapshots/new", "/cash/snapshots/" + id,
		"/cash/snapshots/" + id + "/flows", "/cash/exports", "/cash/exports/" + id, "/cash/variance", "/cash/variance/documents",
		"/cash/variance/comments", "/cash/variance/comments/new", "/cash/variance/comments/" + id, "/cash/memo-records", "/cash/memo-records/new",
		"/cash/memo-records/upload", "/cash/memo-records/" + id, "/cash/memo-records/" + id + "/edit"} {
		t.Run(path, func(t *testing.T) { status(t, path, b.get(path), http.StatusServiceUnavailable) })
	}
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"1"`}}
	for _, path := range []string{"/cash/snapshots/new", "/cash/snapshots/" + id + "/export", "/cash/variance/comments/new",
		"/cash/variance/comments/" + id + "/accept", "/cash/memo-records/new", "/cash/memo-records/" + id + "/edit", "/cash/memo-records/" + id + "/cancel"} {
		t.Run("POST "+path, func(t *testing.T) { status(t, path, b.do("POST", path, form), http.StatusServiceUnavailable) })
	}
	body, ctype := multipartOf(t, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}, []byte("x"))
	status(t, "upload", b.raw("POST", "/cash/memo-records/upload", body, ctype), http.StatusServiceUnavailable)
}

// TestLiquidityAddressesStubbed: an address the API could not be asked
// with is said, with no call: a date that is none, a currency that is no
// code, an id that is none.
func TestLiquidityAddressesStubbed(t *testing.T) {
	ls, b, _ := newLiqStub(t, allCash...)
	c := ls.company.String()
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/cash/actuals?from=x", http.StatusUnprocessableEntity},
		{"/cash/actuals?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/actuals/lines?house_bank_id=x", http.StatusBadRequest},
		{"/cash/actuals/lines?currency=aed", http.StatusUnprocessableEntity},
		{"/cash/group?to=x", http.StatusUnprocessableEntity},
		{"/cash/snapshots?from=x", http.StatusUnprocessableEntity},
		{"/cash/snapshots?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/snapshots/x", http.StatusNotFound},
		{"/cash/snapshots/x/flows", http.StatusNotFound},
		{"/cash/snapshots/" + ls.snapshot.String() + "/flows", http.StatusOK},
		{"/cash/snapshots/" + ls.snapshot.String() + "/flows?currency=aed&from=x", http.StatusUnprocessableEntity},
		{"/cash/exports?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/exports/x", http.StatusNotFound},
		{"/cash/variance?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/variance?legal_entity_id=" + c + "&from=x", http.StatusUnprocessableEntity},
		{"/cash/variance/documents?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/variance/documents?legal_entity_id=" + c + "&from=2026-12-01&to=2026-12-02&currency=aed", http.StatusUnprocessableEntity},
		{"/cash/variance/comments?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/variance/comments/x", http.StatusNotFound},
		{"/cash/variance/comments/new?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/memo-records?legal_entity_id=x", http.StatusBadRequest},
		{"/cash/memo-records?value_from=x", http.StatusUnprocessableEntity},
		{"/cash/memo-records/x", http.StatusNotFound},
		{"/cash/memo-records/x/edit", http.StatusNotFound},
	} {
		t.Run(tc.path, func(t *testing.T) { status(t, tc.path, b.get(tc.path), tc.want) })
	}
}

// TestLiquidityNoCompanyStubbed: a person who may not read the companies
// is asked to choose one where a page needs it, and the default range is
// left for them to type.
func TestLiquidityNoCompanyStubbed(t *testing.T) {
	ls, b, _ := newLiqStub(t, permReadCashForecast, permReadMemos)
	ls.set("GET /v1/legal-entities", answer(200, `{"items":[]}`))
	for _, path := range []string{"/cash/actuals", "/cash/actuals/lines", "/cash/snapshots", "/cash/variance", "/cash/variance/documents"} {
		t.Run(path, func(t *testing.T) { status(t, path, b.get(path), http.StatusOK) })
	}
	ls2, b2, _ := newLiqStub(t, permReadCashForecast)
	ls2.set("GET /v1/legal-entities/"+ls2.company.String()+"/today", answer(503, problemJSON(503, "platform.unavailable")))
	for _, path := range []string{"/cash/actuals?legal_entity_id=" + ls2.company.String(), "/cash/variance?legal_entity_id=" + ls2.company.String(),
		"/cash/variance/documents?legal_entity_id=" + ls2.company.String()} {
		t.Run("no today "+path, func(t *testing.T) { status(t, path, b2.get(path), http.StatusOK) })
	}
}

// TestLiquidityBarredStubbed: a form a person may not send is a page that
// says so, with 403 and no form; the links to it are not offered.
func TestLiquidityBarredStubbed(t *testing.T) {
	ls, b, token := newLiqStub(t, permReadCashForecast, permReadMemos, permReadCompanies)
	for _, path := range []string{"/cash/snapshots/new", "/cash/variance/comments/new", "/cash/memo-records/new", "/cash/memo-records/upload",
		"/cash/memo-records/" + ls.memo.String() + "/edit"} {
		t.Run(path, func(t *testing.T) {
			r := b.get(path)
			status(t, path, r, http.StatusForbidden)
			for _, id := range []string{"snapshot-form", "comment-form", "memo-form", "memo-upload-form"} {
				if strings.Contains(r.body, `id="`+id+`"`) {
					t.Errorf("%s: got form %s, want none", path, id)
				}
			}
		})
	}
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"1"`}}
	for _, path := range []string{"/cash/snapshots/new", "/cash/variance/comments/new", "/cash/memo-records/new", "/cash/memo-records/" + ls.memo.String() + "/edit"} {
		t.Run("POST "+path, func(t *testing.T) { status(t, path, b.do("POST", path, form), http.StatusForbidden) })
	}
	body, ctype := multipartOf(t, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}, []byte("x"))
	status(t, "upload", b.raw("POST", "/cash/memo-records/upload", body, ctype), http.StatusForbidden)
	for _, path := range []string{"/cash/snapshots/" + ls.snapshot.String(), "/cash/memo-records/" + ls.memo.String(),
		"/cash/variance/comments/" + ls.comment.String(), "/cash/snapshots", "/cash/memo-records", "/cash/variance"} {
		t.Run("no forms "+path, func(t *testing.T) {
			r := b.get(path)
			status(t, path, r, http.StatusOK)
			for _, barred := range []string{"export-form", "memo-cancel", "comment-accept", "snapshot-new", "memo-new", "variance-comments\" href=\"/cash/variance/comments/new"} {
				if strings.Contains(r.body, barred) {
					t.Errorf("%s: got %s, want none", path, barred)
				}
			}
		})
	}
	ls.set("GET /v1/connectors", answer(503, problemJSON(503, "platform.unavailable")))
}

// TestLiquidityVarianceNoSnapshotStubbed: days no snapshot was taken for
// are a variance page that says so, not a refusal.
func TestLiquidityVarianceNoSnapshotStubbed(t *testing.T) {
	t.Parallel()
	ls, b, _ := newLiqStub(t, allCash...)
	ls.set("GET /v1/liquidity-forecast-variance", answer(409, problemJSON(409, noSnapshot)))
	r := b.get("/cash/variance")
	status(t, "no snapshot", r, http.StatusOK)
	holds(t, "no snapshot", r.page(t).mainText(), "No snapshot was taken on the day the lag names.")
}

// TestLiquidityFormKeysStubbed: a form sent with a key that is none is
// refused before anything is read; a person who may not read the house
// banks types the memo record's bank.
func TestLiquidityFormKeysStubbed(t *testing.T) {
	t.Parallel()
	ls, b, token := newLiqStub(t, allCash...)
	id := ls.memo.String()
	bad := url.Values{"csrf_token": {token}, "idempotency_key": {"x"}, "if_match": {`"1"`}}
	for _, path := range []string{"/cash/snapshots/new", "/cash/snapshots/" + id + "/export", "/cash/variance/comments/new",
		"/cash/variance/comments/" + id + "/accept", "/cash/memo-records/new", "/cash/memo-records/" + id + "/edit", "/cash/memo-records/" + id + "/cancel"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			status(t, path, b.do("POST", path, bad), http.StatusBadRequest)
		})
	}
	body, ctype := multipartOf(t, url.Values{"csrf_token": {token}, "idempotency_key": {"x"}}, []byte("x"))
	status(t, "upload", b.raw("POST", "/cash/memo-records/upload", body, ctype), http.StatusBadRequest)
	_, b2, _ := newLiqStub(t, permReadCashForecast, permReadMemos, permWriteMemos, permReadCompanies)
	holds(t, "typed bank", b2.get("/cash/memo-records/new").page(t).mainText(), "New memo record")
}
