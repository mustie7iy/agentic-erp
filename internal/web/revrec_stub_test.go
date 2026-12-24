package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// revRecPermissions are those of a revenue accountant who reads orders
// and entries, changes and activates contracts and runs recognition.
var revRecPermissions = []string{permRevRecRead, permWriteRevenue, permRevRecActivate, permRevRecRun, permReadSalesOrders, permReadEntries,
	permReadCompanies}

// revRecStub are the ids the stubbed tenant's contracts and run name: a
// draft of order SO1, an active contract of SO2, an ended draft, and an
// order with no contract yet.
type revRecStub struct {
	company, order, bare, draft, active, ended, run, by uuid.UUID
}

func newRevRecStub() revRecStub {
	u := uuid.New
	return revRecStub{company: u(), order: u(), bare: u(), draft: u(), active: u(), ended: u(), run: u(), by: u()}
}

var revRecAt = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

// revRecStubContract is a contract in the status: a bracket at a point in
// time and support over time, and an item cancelled (its obligation
// ended); an active one's amounts allocated.
func revRecStubContract(x revRecStub, id uuid.UUID, status string) gen.RevenueContract {
	day := gen.NewOptDate(revRecAt)
	c := gen.RevenueContract{ID: id, Version: 2, CreatedAt: revRecAt, CreatedBy: x.by, UpdatedAt: revRecAt, LegalEntityID: x.company, CompanyCode: "2000",
		CompanyName: "Acme GmbH", CustomerID: uuid.New(), CustomerNumber: "BP7", CustomerName: "Northwind", SalesOrderID: x.order, SalesOrderNumber: "SO1",
		Currency: "EUR", TransactionPrice: eur("2700.00"), Status: status, Obligations: []gen.PerformanceObligation{
			{ObligationNo: 1, OrderItemNo: 1, ItemKey: gen.NewOptString("BRACKET"), Description: "Bracket", NetAmount: eur("1500.00"), Timing: "point_in_time",
				SatisfiedOn: day, StandaloneSellingPrice: eur("1500.00")},
			{ObligationNo: 2, OrderItemNo: 2, Description: "Support", NetAmount: eur("1200.00"), Timing: "over_time", ServiceFrom: day, ServiceTo: day,
				StandaloneSellingPrice: eur("1300.00")},
			{ObligationNo: 3, OrderItemNo: 3, Description: "Cancelled", NetAmount: eur("0.00"), Timing: "point_in_time",
				StandaloneSellingPrice: eur("1.00"), EndedAt: gen.NewOptDateTime(revRecAt)}}}
	if status == "active" {
		c.Obligations[0].AllocatedAmount = gen.NewOptMoney(eur("1446.43"))
	}
	return c
}

// revRecStubRun is company 2000's run of period 11 that posted for n
// contracts.
func revRecStubRun(x revRecStub, n int) gen.RevenueRecognitionRun {
	r := gen.RevenueRecognitionRun{ID: x.run, LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 11,
		PostingDate: revRecAt, Currency: "EUR", ContractCount: int32(n), PostingCount: int32(n), RecognizedAmount: eur("1500.00"), BilledAmount: eur("0.00"),
		ContractAssetAmount: eur("1500.00"), ContractLiabilityAmount: eur("0.00"), RevenueAmount: eur("1500.00"), CreatedAt: revRecAt, CreatedBy: x.by,
		Postings: []gen.RevenueRecognitionPosting{}}
	for i := range n {
		r.Postings = append(r.Postings, gen.RevenueRecognitionPosting{RevenueContractID: x.active, SalesOrderID: x.order, SalesOrderNumber: fmt.Sprintf("SO%d", i+1),
			CustomerID: uuid.New(), CustomerNumber: "BP7", CustomerName: "Northwind", RecognizedAmount: eur("1500.00"), BilledAmount: eur("0.00"),
			ContractAssetAmount: eur("1500.00"), ContractLiabilityAmount: eur("0.00"), RevenueAmount: eur("1500.00"), JournalEntryID: uuid.New(),
			JournalEntryYear: 2026, JournalEntryNumber: fmt.Sprintf("1000%04d", i), Obligations: []gen.RevenueRecognitionObligation{}})
	}
	return r
}

// revRecStubbed is the API of the tenant: company 2000, the contracts
// with their ETag, the list (one contract per order looked up, none for
// the bare order), the active contract's schedule, the order, a run of
// 27 contracts in a list with a next page, and its runner's name.
func revRecStubbed(t *testing.T, x revRecStub, permissions ...string) *stubbed {
	t.Helper()
	contracts := map[string]gen.RevenueContract{x.draft.String(): revRecStubContract(x, x.draft, "draft"), x.active.String(): revRecStubContract(x, x.active, "active"),
		x.ended.String(): revRecStubContract(x, x.ended, "draft")}
	ended := contracts[x.ended.String()]
	ended.EndedAt = gen.NewOptDateTime(revRecAt)
	contracts[x.ended.String()] = ended
	order := gen.SalesOrder{ID: x.bare, Version: 2, DocumentNumber: "SO9", LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerNumber: "BP7", CustomerName: "Northwind", OrderDate: revRecAt, Currency: "EUR", NetAmount: eur("2700.00"), PaymentTermCode: "NT30",
		Status: "confirmed", CreditBlock: "none", Items: []gen.SalesOrderItem{}}
	schedule := gen.RevenueSchedule{RevenueContractID: x.active, SalesOrderID: x.order, SalesOrderNumber: "SO1", LegalEntityID: x.company, CompanyCode: "2000",
		CompanyName: "Acme GmbH", CustomerID: uuid.New(), CustomerNumber: "BP7", CustomerName: "Northwind", Currency: "EUR", AsOf: revRecAt,
		TransactionPrice: eur("2700.00"), RecognizedAmount: eur("1500.00"), PlannedAmount: eur("1200.00"), UnscheduledAmount: eur("0.00"),
		Obligations: []gen.RevenueScheduleObligation{{ObligationNo: 1, OrderItemNo: 1, Description: "Bracket", Timing: "point_in_time",
			AllocatedAmount: eur("1500.00"), RecognizedAmount: eur("1500.00"), PlannedAmount: eur("0.00"), UnscheduledAmount: eur("0.00"),
			Periods: []gen.RevenueSchedulePeriod{}}},
		Periods: []gen.RevenueSchedulePeriod{{FiscalYear: 2026, FiscalPeriod: 11, PeriodStart: revRecAt, PeriodEnd: revRecAt, Amount: eur("1500.00"),
			RecognizedAmount: eur("1500.00"), PlannedAmount: eur("0.00")}}}
	run := revRecStubRun(x, 27)
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(x.company, "2000", "active")+`]}`),
		"GET /v1/legal-entities/" + x.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Europe/Berlin"}`,
			x.company)),
		"GET /v1/revenue-contracts": func(w http.ResponseWriter, r *http.Request) {
			page := gen.RevenueContractPage{Items: []gen.RevenueContract{contracts[x.draft.String()], contracts[x.ended.String()]}, NextPageToken: gen.NewOptString("c2")}
			if r.URL.Query().Get("sales_order_id") == x.bare.String() {
				page = gen.RevenueContractPage{Items: []gen.RevenueContract{}}
			}
			answerOf(t, &page)(w, r)
		},
		"GET /v1/revenue-contracts/": func(w http.ResponseWriter, r *http.Request) {
			c, ok := contracts[strings.TrimPrefix(r.URL.Path, "/v1/revenue-contracts/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			w.Header().Set("ETag", `"2"`)
			answerOf(t, &c)(w, r)
		},
		"GET /v1/revenue-contracts/" + x.active.String() + "/schedule": answerOf(t, &schedule),
		"GET /v1/sales-orders/":                                       answerOf(t, &order),
		"GET /v1/revenue-recognition-runs":                            answerOf(t, &gen.RevenueRecognitionRunPage{Items: []gen.RevenueRecognitionRun{run}, NextPageToken: gen.NewOptString("r2")}),
		"GET /v1/revenue-recognition-runs/":                           answerOf(t, &run),
		"GET /v1/principal-names":                                     answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, x.by)),
		"POST /v1/revenue-contracts":                                  answer(409, problemJSON(409, "revenue.order_not_confirmed")),
		"POST /v1/revenue-recognition-runs":                           answer(409, problemJSON(409, "revenue.recognition_run_exists")),
		"PATCH /v1/revenue-contracts/":                                answer(409, problemJSON(409, "request.version_mismatch")),
		"POST /v1/revenue-contracts/":                                 answer(409, problemJSON(409, "revenue.invalid_status")),
		"GET /v1/revenue-contracts/" + x.ended.String() + "/schedule": answer(409, problemJSON(409, "revenue.invalid_status")),
	}}
}

// revRecForm is a form's fields with the token, a version and a fresh key.
func revRecForm(token string, more ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "if_match": {`"2"`}, "idempotency_key": {uuid.NewString()}}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// TestRevRecContractsStubbed: the list by status with its tabs and a next
// page; a draft's page offering its form and its activation, an active
// one's allocation and schedule, an ended draft that offers neither; an
// activation done, one refused said on the page read again with a fresh
// key; a reader offered nothing.
func TestRevRecContractsStubbed(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	_, b, token := stubStack(t, st)

	list := b.get(ui.RevenueContractsPath + "?status=all")
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), "SO1", "Northwind", "2,700.00", "Ended")
	if !strings.Contains(list.body, "page=c2") || !strings.Contains(list.body, ui.RevenueContractPath(x.draft.String())) {
		t.Error("the list: got no next page or no contract's link")
	}
	status(t, "the active tab", b.get(ui.RevenueContractsPath+"?status=active"), http.StatusOK)
	status(t, "the drafts", b.get(ui.RevenueContractsPath), http.StatusOK)

	draft := b.get(ui.RevenueContractPath(x.draft.String()) + "?done=created")
	status(t, "a draft", draft, http.StatusOK)
	holds(t, "a draft", draft.page(t).mainText(), "is created, as a draft", "Avery", "Bracket", "Support", "BRACKET")
	if !strings.Contains(draft.body, ui.RevenueContractEditPath(x.draft.String())) || !strings.Contains(draft.body, ui.SalesOrderPath(x.order.String())) {
		t.Error("a draft: got no form's link or no order's")
	}
	act := formByID(t, draft.page(t), "revrec-activate")
	if field(act, "if_match") != `"2"` || field(act, "idempotency_key") == "" {
		t.Errorf("a draft: got activation's version %q, want the contract's with a key", field(act, "if_match"))
	}

	active := b.get(ui.RevenueContractPath(x.active.String()))
	holds(t, "an active contract", active.page(t).mainText(), "1,446.43")
	if strings.Contains(active.body, "revrec-activate") || !strings.Contains(active.body, "view=schedule") {
		t.Error("an active contract: got its activation offered or no schedule's tab")
	}
	sched := b.get(ui.RevenueContractSchedulePath(x.active.String()))
	status(t, "a schedule", sched, http.StatusOK)
	holds(t, "a schedule", sched.page(t).mainText(), "Period 11 of 2026", "1,200.00")
	ended := b.get(ui.RevenueContractPath(x.ended.String()))
	if strings.Contains(ended.body, "revrec-activate") || strings.Contains(ended.body, "/edit\"") {
		t.Error("an ended draft: got its form or its activation offered")
	}

	var sent sentCall
	st.routes["POST /v1/revenue-contracts/"] = receive(&sent, 200, mrpBody(t, func() *gen.RevenueContract { c := revRecStubContract(x, x.draft, "active"); return &c }()))
	v := revRecForm(token)
	done := b.do(http.MethodPost, ui.RevenueContractActivatePath(x.draft.String()), v)
	if done.location() != ui.RevenueContractPath(x.draft.String())+"?done=activated" {
		t.Errorf("activated: got to %q, want the contract saying so", done.location())
	}
	if sent.ifMatch != `"2"` || sent.key != v.Get("idempotency_key") {
		t.Errorf("activateRevenueContract: got If-Match %q key %q, want the form's", sent.ifMatch, sent.key)
	}

	st.routes["POST /v1/revenue-contracts/"] = answer(409, problemJSON(409, "request.version_mismatch"))
	refused := b.do(http.MethodPost, ui.RevenueContractActivatePath(x.draft.String()), v)
	status(t, "an activation refused", refused, http.StatusConflict)
	holds(t, "an activation refused", refused.page(t).mainText(), "The contract was not activated", "changed meanwhile")
	if got := field(formByID(t, refused.page(t), "revrec-activate"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("an activation refused: got key %q, want a fresh one", got)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead))
	reader := b.get(ui.RevenueContractPath(x.draft.String()))
	if strings.Contains(reader.body, "revrec-activate") || strings.Contains(reader.body, "/edit\"") || strings.Contains(reader.body, "/sales-orders/") {
		t.Error("a reader: got the ways to change, activate or the order offered")
	}
}

// TestRevRecNewStubbed: an order that has its contract leads to it; one
// that has none offers it with the order read; a creation done, sent
// again or found meanwhile, refused with a fresh key; a person without
// the order's read sees the form alone; a refused lookup or order said in
// its place; a person who may not create is barred.
func TestRevRecNewStubbed(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	_, b, token := stubStack(t, st)

	has := b.get(ui.NewRevenueContractFor(x.order.String()))
	if has.location() != ui.RevenueContractPath(x.draft.String()) {
		t.Errorf("an order with its contract: got to %q, want its contract", has.location())
	}
	listed := st.routes["GET /v1/revenue-contracts"]
	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead))
	if read := b.get(ui.NewRevenueContractFor(x.order.String())); read.location() != ui.RevenueContractPath(x.draft.String()) {
		t.Errorf("a reader at an order with its contract: got to %q, want its contract", read.location())
	}
	st.routes["GET /v1/revenue-contracts"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "a reader, the lookup down", b.get(ui.NewRevenueContractFor(x.order.String())), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(200, meJSON())
	status(t, "neither read nor write", b.get(ui.NewRevenueContractFor(x.order.String())), http.StatusForbidden)
	st.routes["GET /v1/me"], st.routes["GET /v1/revenue-contracts"] = answer(200, meJSON(revRecPermissions...)), listed
	bare := b.get(ui.NewRevenueContractFor(x.bare.String()))
	status(t, "an order without", bare, http.StatusOK)
	holds(t, "an order without", bare.page(t).mainText(), "SO9", "Northwind", "2,700.00")
	status(t, "no order", b.get(ui.NewRevenueContractPath), http.StatusBadRequest)

	var sent sentCall
	created := revRecStubContract(x, x.draft, "draft")
	st.routes["POST /v1/revenue-contracts"] = receive(&sent, 201, mrpBody(t, &created))
	v := revRecForm(token, ui.RevRecOrder, x.bare.String())
	done := b.do(http.MethodPost, ui.NewRevenueContractPath, v)
	if done.location() != ui.RevenueContractPath(x.draft.String())+"?done=created" {
		t.Errorf("created: got to %q, want the contract", done.location())
	}
	if sent.key != v.Get("idempotency_key") || !strings.Contains(sent.body, x.bare.String()) {
		t.Errorf("createRevenueContract: got key %q body %s, want the form's key and the order", sent.key, sent.body)
	}
	again := b.do(http.MethodPost, ui.NewRevenueContractPath, v)
	if again.location() != done.location() || sent.key != v.Get("idempotency_key") {
		t.Errorf("sent again: got to %q under key %q, want the same contract under the same key", again.location(), sent.key)
	}

	st.routes["POST /v1/revenue-contracts"] = answer(409, problemJSON(409, "revenue.contract_exists"))
	exists := b.do(http.MethodPost, ui.NewRevenueContractPath, revRecForm(token, ui.RevRecOrder, x.order.String()))
	if exists.location() != ui.RevenueContractPath(x.draft.String())+"?done=exists" {
		t.Errorf("found meanwhile: got to %q, want the order's contract", exists.location())
	}
	odd := b.do(http.MethodPost, ui.NewRevenueContractPath, revRecForm(token, ui.RevRecOrder, x.bare.String()))
	status(t, "exists but not found", odd, http.StatusConflict)

	st.routes["POST /v1/revenue-contracts"] = answer(422, problemJSON(422, "revenue.order_not_confirmed"))
	refused := b.do(http.MethodPost, ui.NewRevenueContractPath, v)
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "The revenue contract was not created", "is not confirmed")
	if got := field(formByID(t, refused.page(t), "revrec-new"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}
	status(t, "no order sent", b.do(http.MethodPost, ui.NewRevenueContractPath, revRecForm(token, ui.RevRecOrder, "x")), http.StatusBadRequest)

	st.routes["GET /v1/sales-orders/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "the order refused", b.get(ui.NewRevenueContractFor(x.bare.String())).page(t).mainText(), "The sales order could not be read")
	st.routes["GET /v1/revenue-contracts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	lookup := b.get(ui.NewRevenueContractFor(x.bare.String()))
	status(t, "the lookup refused", lookup, http.StatusForbidden)
	holds(t, "the lookup refused", lookup.page(t).mainText(), "The revenue contracts could not be listed")
	both := b.do(http.MethodPost, ui.NewRevenueContractPath, v)
	status(t, "refused, the lookup too", both, http.StatusUnprocessableEntity)

	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead, permWriteRevenue))
	st.routes["GET /v1/revenue-contracts"] = answer(200, `{"items":[]}`)
	if alone := b.get(ui.NewRevenueContractFor(x.bare.String())); strings.Contains(alone.body, "SO9") {
		t.Error("without the order's read: got the order read")
	}
	// A reader at an order with no contract yet: a state of the order, said
	// with the way back to it, not a refusal (the crawl's refused-link).
	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead))
	pending := b.get(ui.NewRevenueContractFor(x.bare.String()))
	status(t, "a reader, no contract yet", pending, http.StatusOK)
	holds(t, "a reader, no contract yet", pending.page(t).mainText(), "No revenue contract yet", "This order has no revenue contract.", "once it is, open the order again")
	if !links(pending.page(t))[ui.SalesOrderPath(x.bare.String())] {
		t.Errorf("a reader, no contract yet: got the links %v, want the order's page", links(pending.page(t)))
	}
	st.routes["GET /v1/revenue-contracts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	barred := b.get(ui.NewRevenueContractFor(x.bare.String()))
	status(t, "barred", barred, http.StatusForbidden)
	holds(t, "barred", barred.page(t).mainText(), "You may not create or change revenue contracts.")
	status(t, "barred's post", b.do(http.MethodPost, ui.NewRevenueContractPath, v), http.StatusForbidden)
}

// TestRevRecEditStubbed: the form holding the obligations that stand;
// saved; a date, a timing and prices that are not ones said on their
// fields with the key kept; refused with the API's fields on the form's,
// a fresh key and the version read again; an active contract fixed; a
// person who may not change barred.
func TestRevRecEditStubbed(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	_, b, token := stubStack(t, st)
	edit := ui.RevenueContractEditPath(x.draft.String())

	form := b.get(edit)
	status(t, "the form", form, http.StatusOK)
	f := formByID(t, form.page(t), "revrec-edit-form")
	if got := formValues(f); got.Get("timing_2") != "over_time" || got.Get("satisfied_on_1") != "2026-11-03" || got.Get("price_2") != "1300.00" {
		t.Errorf("the form: got %v, want what the contract says", got)
	}
	if strings.Contains(form.body, "timing_3") {
		t.Error("the form: got the ended obligation offered")
	}

	typed := func(more ...string) url.Values {
		return revRecForm(token, append([]string{"timing_1", "point_in_time", "satisfied_on_1", "", "price_1", "1500.00", "timing_2", "over_time",
			"service_from_2", "2026-11-01", "service_to_2", "2027-10-31", "price_2", "1300.00"}, more...)...)
	}
	var sent sentCall
	st.routes["PATCH /v1/revenue-contracts/"] = receive(&sent, 200, mrpBody(t, func() *gen.RevenueContract { c := revRecStubContract(x, x.draft, "draft"); return &c }()))
	v := typed()
	saved := b.do(http.MethodPost, edit, v)
	if saved.location() != ui.RevenueContractPath(x.draft.String())+"?done=changed" {
		t.Errorf("saved: got to %q, want the contract", saved.location())
	}
	for _, want := range []string{`"obligation_no":1,"timing":"point_in_time","service_from":null,"service_to":null,"satisfied_on":null`,
		`"timing":"over_time","service_from":"2026-11-01","service_to":"2027-10-31","satisfied_on":null`} {
		if !strings.Contains(sent.body, want) {
			t.Errorf("updateRevenueContract: got %s, want %s in it", sent.body, want)
		}
	}
	if sent.ifMatch != `"2"` || sent.key != v.Get("idempotency_key") || strings.Contains(sent.body, `"obligation_no":3`) {
		t.Errorf("updateRevenueContract: got If-Match %q key %q, want the form's, the ended obligation left out", sent.ifMatch, sent.key)
	}

	v = typed("timing_1", "", "service_from_2", "1 Nov", "price_1", "", "price_2", "-3")
	wrong := b.do(http.MethodPost, edit, v)
	status(t, "wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "wrong", wrong.page(t).mainText(), "Choose the timing.", "Enter the stand-alone selling price.", "Enter an amount without a sign")
	if got := field(formByID(t, wrong.page(t), "revrec-edit-form"), "idempotency_key"); got != v.Get("idempotency_key") {
		t.Errorf("wrong: got key %q, want the form's kept", got)
	}

	st.routes["PATCH /v1/revenue-contracts/"] = answer(422, `{"type":"about:blank","title":"x","status":422,"code":"revenue.service_period_required",`+
		`"errors":[{"field":"obligations[1].service_to","code":"x","message":"x"},{"field":"obligations[1].price","code":"x","message":"x"},`+
		`{"field":"obligations[9].timing","code":"x","message":"x"},{"field":"currency","code":"x","message":"x"},{"field":"obligations[x].timing","code":"x","message":"x"}]}`)
	v = typed()
	refused := b.do(http.MethodPost, edit, v)
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "The obligations were not saved", "needs both days of its service period")
	rf := formByID(t, refused.page(t), "revrec-edit-form")
	if got := field(rf, "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}
	if !strings.Contains(refused.body, `href="#revrec-to-2"`) || field(rf, "service_from_2") != "2026-11-01" {
		t.Error("refused: got no error on the service period's end or lost what was typed")
	}

	fixed := b.get(ui.RevenueContractEditPath(x.active.String()))
	status(t, "an active contract's form", fixed, http.StatusConflict)
	holds(t, "an active contract's form", fixed.page(t).mainText(), "The contract is fixed")
	status(t, "a form of no id", b.get("/revenue-contracts/x/edit"), http.StatusNotFound)
	status(t, "a save of no id", b.do(http.MethodPost, "/revenue-contracts/x/edit", revRecForm(token)), http.StatusNotFound)
	status(t, "a save without its key", b.do(http.MethodPost, edit, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "a contract unknown", b.get(ui.RevenueContractEditPath(uuid.NewString())), http.StatusNotFound)
	status(t, "a save of a contract unknown", b.do(http.MethodPost, ui.RevenueContractEditPath(uuid.NewString()), revRecForm(token)), http.StatusNotFound)

	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead))
	barred := b.get(edit)
	status(t, "barred", barred, http.StatusForbidden)
	holds(t, "barred", barred.page(t).mainText(), "You may not create or change revenue contracts.")
	status(t, "barred's save", b.do(http.MethodPost, edit, typed()), http.StatusForbidden)
}

// TestRevRecRunsStubbed: the runs' list with a next page and the way to a
// new run for the company; a run's postings a page at a time with their
// contracts and entries; the form with its company's year; a run posted,
// sent again, refused with a fresh key, its fields wrong with the key
// kept; a reader offered no new run and barred from the form.
func TestRevRecRunsStubbed(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	_, b, token := stubStack(t, st)
	company := x.company.String()

	runs := b.get(ui.RevenueRunsPath + "?legal_entity_id=" + company)
	status(t, "the runs", runs, http.StatusOK)
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Period 11 of 2026", "Avery", "In force")
	if !strings.Contains(runs.body, "page=r2") || !strings.Contains(runs.body, ui.NewRevenueRunPath+"?legal_entity_id="+company) {
		t.Error("the runs: got no next page or no new run for the company")
	}
	status(t, "a company not one", b.get(ui.RevenueRunsPath+"?legal_entity_id=x"), http.StatusBadRequest)

	run := b.get(ui.RevenueRunPath(x.run.String()) + "?done=posted")
	status(t, "a run", run, http.StatusOK)
	holds(t, "a run", run.page(t).mainText(), "The run is posted.", "SO25", "Northwind", "Acme GmbH", "In force")
	if strings.Contains(run.body, ">SO26<") || !strings.Contains(run.body, "from=25") || !strings.Contains(run.body, "/journal/entries/") {
		t.Error("a run: got more than a page, no next page or no entry's link")
	}
	rest := b.get(ui.RevenueRunFrom(x.run.String(), 25))
	holds(t, "a run's next page", rest.page(t).mainText(), "SO27")
	if strings.Contains(rest.body, "from=50") {
		t.Error("a run's last page: got a next page")
	}
	holds(t, "a start not one", b.get(ui.RevenueRunFrom(x.run.String(), 99)).page(t).mainText(), "SO1")

	// A run reversed through the API (V047) is shown reversed, never in
	// force: when, by whom and why on its page.
	reversed := revRecStubRun(x, 1)
	reversed.ReversedAt, reversed.ReversedBy, reversed.ReversalReason = gen.NewOptDateTime(revRecAt), gen.NewOptUUID(x.by), gen.NewOptString("Wrong figures")
	reversal := uuid.New()
	reversed.Postings[0].ReversalEntryID, reversed.Postings[0].ReversalEntryYear = gen.NewOptUUID(reversal), gen.NewOptInt32(2026)
	reversed.Postings[0].ReversalEntryNumber = gen.NewOptString("19000077")
	inForce := st.routes["GET /v1/revenue-recognition-runs/"]
	st.routes["GET /v1/revenue-recognition-runs"] = answerOf(t, &gen.RevenueRecognitionRunPage{Items: []gen.RevenueRecognitionRun{reversed}})
	st.routes["GET /v1/revenue-recognition-runs/"] = answerOf(t, &reversed)
	listed := b.get(ui.RevenueRunsPath).page(t).mainText()
	holds(t, "a reversed run listed", listed, "Reversed")
	page := b.get(ui.RevenueRunPath(x.run.String())).page(t).mainText()
	holds(t, "a reversed run", page, "Reversed at", "Reversed by", "Avery", "Wrong figures", "Reversal entry", "19000077")
	if strings.Contains(listed, "In force") || strings.Contains(page, "In force") {
		t.Error("a reversed run: got it shown in force")
	}
	st.routes["GET /v1/revenue-recognition-runs/"] = inForce

	form := b.get(ui.NewRevenueRunPath + "?legal_entity_id=" + company)
	status(t, "the form", form, http.StatusOK)
	if got := field(formByID(t, form.page(t), "revrec-run-form"), ui.FieldYear); got != "2026" {
		t.Errorf("the form: got year %q, want the company's", got)
	}
	status(t, "the form of no company", b.get(ui.NewRevenueRunPath), http.StatusOK)

	var sent sentCall
	posted := revRecStubRun(x, 1)
	st.routes["POST /v1/revenue-recognition-runs"] = receive(&sent, 201, mrpBody(t, &posted))
	v := revRecForm(token, ui.FieldCompany, company, ui.FieldYear, "2026", ui.FieldPeriod, "11")
	done := b.do(http.MethodPost, ui.NewRevenueRunPath, v)
	if done.location() != ui.RevenueRunPath(x.run.String())+"?done=posted" {
		t.Errorf("posted: got to %q, want the run", done.location())
	}
	if sent.key != v.Get("idempotency_key") || !strings.Contains(sent.body, `"fiscal_year":2026,"fiscal_period":11`) {
		t.Errorf("createRevenueRecognitionRun: got key %q body %s, want the form's key and period", sent.key, sent.body)
	}

	wrong := revRecForm(token, ui.FieldCompany, "x", ui.FieldYear, "26", ui.FieldPeriod, "")
	invalid := b.do(http.MethodPost, ui.NewRevenueRunPath, wrong)
	status(t, "invalid", invalid, http.StatusUnprocessableEntity)
	holds(t, "invalid", invalid.page(t).mainText(), "Choose the company.", "Enter a fiscal year from 1900 to 9999.", "Enter the period.")
	if got := field(formByID(t, invalid.page(t), "revrec-run-form"), "idempotency_key"); got != wrong.Get("idempotency_key") {
		t.Errorf("invalid: got key %q, want the form's kept", got)
	}
	wrong = revRecForm(token, ui.FieldCompany, company, ui.FieldYear, "", ui.FieldPeriod, "x")
	holds(t, "invalid again", b.do(http.MethodPost, ui.NewRevenueRunPath, wrong).page(t).mainText(), "Enter the fiscal year.", "Enter the period as a number")

	st.routes["POST /v1/revenue-recognition-runs"] = answer(409, problemJSON(409, "revenue.recognition_period_not_later"))
	refused := b.do(http.MethodPost, ui.NewRevenueRunPath, v)
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The run was not posted", "a later period than the last")
	if got := field(formByID(t, refused.page(t), "revrec-run-form"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permRevRecRead))
	if r := b.get(ui.RevenueRunsPath); strings.Contains(r.body, ui.NewRevenueRunPath) {
		t.Error("a reader: got a new run offered")
	}
	if r := b.get(ui.RevenueRunPath(x.run.String())); strings.Contains(r.body, "/journal/entries/") {
		t.Error("a reader of no entries: got an entry's link")
	}
	status(t, "a reader at the form", b.get(ui.NewRevenueRunPath), http.StatusForbidden)
	status(t, "a reader's run", b.do(http.MethodPost, ui.NewRevenueRunPath, v), http.StatusForbidden)
}

// TestRevRecUnavailable: an API that cannot answer makes each page
// unavailable, never a half page; its 401 signs the person in again; a
// contract or a run refused or not found is said on a page of its own, a
// list or a schedule refused in its place; an address or a form that is
// not the page's is refused. One stack, its routes set case by case.
func TestRevRecUnavailable(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	_, b, token := stubStack(t, st)
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	challenge := answer(401, problemJSON(401, "identity.unauthenticated"))
	draft, active, run := ui.RevenueContractPath(x.draft.String()), x.active.String(), ui.RevenueRunPath(x.run.String())
	newFor, activate, edit := ui.NewRevenueContractFor(x.bare.String()), ui.RevenueContractActivatePath(x.draft.String()), ui.RevenueContractEditPath(x.draft.String())
	contract, contracts := "GET /v1/revenue-contracts/", "GET /v1/revenue-contracts"
	cases := []struct {
		name, route, method, path string
		status                    int
	}{
		{"list: who am I", "GET /v1/me", http.MethodGet, ui.RevenueContractsPath, http.StatusSeeOther},
		{"list", contracts, http.MethodGet, ui.RevenueContractsPath, http.StatusServiceUnavailable},
		{"contract: who am I", "GET /v1/me", http.MethodGet, draft, http.StatusSeeOther},
		{"contract", contract, http.MethodGet, draft, http.StatusServiceUnavailable},
		{"schedule", contract + active + "/schedule", http.MethodGet, ui.RevenueContractSchedulePath(active), http.StatusServiceUnavailable},
		{"activate: who am I", "GET /v1/me", http.MethodPost, activate, http.StatusSeeOther},
		{"activate", "POST /v1/revenue-contracts/", http.MethodPost, activate, http.StatusServiceUnavailable},
		{"activate refused: contract", contract, http.MethodPost, activate, http.StatusServiceUnavailable},
		{"new: who am I", "GET /v1/me", http.MethodGet, newFor, http.StatusSeeOther},
		{"new: lookup", contracts, http.MethodGet, newFor, http.StatusServiceUnavailable},
		{"new: order", "GET /v1/sales-orders/", http.MethodGet, newFor, http.StatusServiceUnavailable},
		{"create: who am I", "GET /v1/me", http.MethodPost, ui.NewRevenueContractPath, http.StatusSeeOther},
		{"create", "POST /v1/revenue-contracts", http.MethodPost, ui.NewRevenueContractPath, http.StatusServiceUnavailable},
		{"create exists: lookup", contracts, http.MethodPost, ui.NewRevenueContractPath + "#exists", http.StatusServiceUnavailable},
		{"edit: who am I", "GET /v1/me", http.MethodGet, edit, http.StatusSeeOther},
		{"edit", contract, http.MethodGet, edit, http.StatusServiceUnavailable},
		{"save: who am I", "GET /v1/me", http.MethodPost, edit, http.StatusSeeOther},
		{"save: contract", contract, http.MethodPost, edit, http.StatusServiceUnavailable},
		{"save", "PATCH /v1/revenue-contracts/", http.MethodPost, edit, http.StatusServiceUnavailable},
		{"save refused: contract", contract, http.MethodPost, edit + "#refused", http.StatusServiceUnavailable},
		{"runs: who am I", "GET /v1/me", http.MethodGet, ui.RevenueRunsPath, http.StatusSeeOther},
		{"runs", "GET /v1/revenue-recognition-runs", http.MethodGet, ui.RevenueRunsPath, http.StatusServiceUnavailable},
		{"run: who am I", "GET /v1/me", http.MethodGet, run, http.StatusSeeOther},
		{"run", "GET /v1/revenue-recognition-runs/", http.MethodGet, run, http.StatusServiceUnavailable},
		{"new run: who am I", "GET /v1/me", http.MethodGet, ui.NewRevenueRunPath, http.StatusSeeOther},
		{"post run: who am I", "GET /v1/me", http.MethodPost, ui.NewRevenueRunPath, http.StatusSeeOther},
		{"post run", "POST /v1/revenue-recognition-runs", http.MethodPost, ui.NewRevenueRunPath, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		revRecReset(t, st, x)
		if strings.HasSuffix(tc.name, "who am I") {
			st.routes[tc.route] = challenge
		} else {
			st.routes[tc.route] = unavailable
		}
		path, fields := tc.path, []string{ui.RevRecOrder, x.bare.String(), ui.FieldCompany, x.company.String(), ui.FieldYear, "2026", ui.FieldPeriod, "11",
			"timing_1", "point_in_time", "price_1", "1", "timing_2", "point_in_time", "price_2", "1"}
		if p, ok := strings.CutSuffix(path, "#exists"); ok {
			path, fields = p, append(fields, ui.RevRecOrder, x.order.String())
			st.routes["POST /v1/revenue-contracts"] = answer(409, problemJSON(409, "revenue.contract_exists"))
		}
		if p, ok := strings.CutSuffix(path, "#refused"); ok {
			read, reads := revRecStubbed(t, x).routes[contract], new(atomic.Int32)
			path = p
			st.routes[contract] = func(w http.ResponseWriter, r *http.Request) {
				if reads.Add(1) > 1 {
					unavailable(w, r)
					return
				}
				read(w, r)
			}
			st.routes["PATCH /v1/revenue-contracts/"] = answer(409, problemJSON(409, "request.version_mismatch"))
		}
		if tc.name == "activate refused: contract" {
			st.routes["POST /v1/revenue-contracts/"] = answer(409, problemJSON(409, "revenue.invalid_status"))
		}
		var r response
		if tc.method == http.MethodGet {
			r = b.get(path)
		} else {
			r = b.do(tc.method, path, revRecForm(token, fields...))
		}
		status(t, tc.name, r, tc.status)
		if tc.status == http.StatusSeeOther {
			revRecReset(t, st, x)
			b.signIn() // the API's 401 ended the session
			token = b.csrf()
		}
	}
	revRecRefusedPages(t, x, st, b, token)
}

// revRecReset sets the stub's routes back to the tenant's.
func revRecReset(t *testing.T, st *stubbed, x revRecStub) {
	t.Helper()
	for k, h := range revRecStubbed(t, x, revRecPermissions...).routes {
		st.routes[k] = h
	}
}

// revRecRefusedPages: a contract or a run refused or not found, a list or
// a schedule refused, an address or a form that is not the page's.
func revRecRefusedPages(t *testing.T, x revRecStub, st *stubbed, b *browser, token string) {
	t.Helper()
	contract, run := "GET /v1/revenue-contracts/", "GET /v1/revenue-recognition-runs/"
	cases := []struct {
		name, route, path string
		status            int
	}{
		{"contract refused", contract, ui.RevenueContractPath(x.draft.String()), http.StatusForbidden},
		{"contract not found", contract, ui.RevenueContractPath(x.draft.String()), http.StatusNotFound},
		{"list refused", "GET /v1/revenue-contracts", ui.RevenueContractsPath, http.StatusForbidden},
		{"schedule refused", contract + x.ended.String() + "/schedule", ui.RevenueContractSchedulePath(x.active.String()), http.StatusForbidden},
		{"run refused", run, ui.RevenueRunPath(x.run.String()), http.StatusForbidden},
		{"run not found", run, ui.RevenueRunPath(x.run.String()), http.StatusNotFound},
		{"runs refused", "GET /v1/revenue-recognition-runs", ui.RevenueRunsPath, http.StatusForbidden},
		{"list company", "", ui.RevenueContractsPath + "?legal_entity_id=x", http.StatusBadRequest},
		{"contract id", "", "/revenue-contracts/x", http.StatusNotFound},
		{"run id", "", "/revenue-runs/x", http.StatusNotFound},
	}
	for _, tc := range cases {
		revRecReset(t, st, x)
		if tc.name == "schedule refused" {
			tc.route = contract + x.active.String() + "/schedule"
		}
		if tc.route != "" {
			st.routes[tc.route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
		}
		status(t, tc.name, b.get(tc.path), tc.status)
	}
	revRecReset(t, st, x)
	for _, path := range []string{ui.RevenueContractActivatePath(x.draft.String()), ui.NewRevenueContractPath, ui.NewRevenueRunPath} {
		status(t, "a form without its key at "+path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}
	status(t, "an activation of no id", b.do(http.MethodPost, "/revenue-contracts/x/activate", revRecForm(token)), http.StatusNotFound)
}
