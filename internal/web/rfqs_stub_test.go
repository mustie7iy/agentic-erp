package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// rfqStub are the ids a stubbed request is made of.
type rfqStub struct {
	id, company, first, second, third, account, quotation uuid.UUID
}

func newRfqStub() rfqStub {
	u := uuid.New
	return rfqStub{id: u(), company: u(), first: u(), second: u(), third: u(), account: u(), quotation: u()}
}

// rfqDay is a stubbed request's date.
var rfqDay = time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)

// marshalled is the JSON of an answer built from the contract's own types.
func marshalled(t *testing.T, v interface{ MarshalJSON() ([]byte, error) }) string {
	t.Helper()
	b, err := v.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// rfq is a request of two items, the first wanted by a date, that
// invites two suppliers, in the status; change alters it.
func (x rfqStub) rfq(t *testing.T, status string, change func(*gen.Rfq)) string {
	t.Helper()
	r := gen.Rfq{ID: x.id, Version: 3, CreatedAt: rfqDay, CreatedBy: uuid.New(), UpdatedAt: rfqDay, DocumentNumber: "RQ100000", LegalEntityID: x.company,
		CompanyCode: "2000", CompanyName: "Acme GmbH", Currency: "EUR", DueDate: rfqDay, Status: status, WithdrawnAwards: []gen.RfqWithdrawnAward{},
		Items: []gen.RfqItem{
			{ItemNo: gen.NewOptInt32(1), MaterialKey: "CHAIR-01", Description: "Office chairs", Quantity: gen.Quantity{Value: "40", Unit: "EA"}, AccountID: x.account,
				AccountNumber: "520000", AccountName: "Office equipment", DeliveryDate: gen.NewOptDate(rfqDay)},
			{ItemNo: gen.NewOptInt32(2), MaterialKey: "DESK-01", Description: "Desks", Quantity: gen.Quantity{Value: "12.5", Unit: "EA"}, AccountID: x.account,
				AccountNumber: "520000", AccountName: "Office equipment"}},
		Suppliers: []gen.RfqSupplier{{SupplierID: x.first, SupplierNumber: "BP1", SupplierName: "Tyrell"}, {SupplierID: x.second, SupplierNumber: "BP2", SupplierName: "Cabot"}}}
	if change != nil {
		change(&r)
	}
	return marshalled(t, &r)
}

// quotation1 is a quotation of the supplier for the request, of its first
// item, without the items unquoted.
func (x rfqStub) quotation1(supplier uuid.UUID, number, name, status, currency, total string, unquoted []int32) gen.SupplierQuotation {
	return gen.SupplierQuotation{ID: uuid.New(), Version: 1, CreatedAt: rfqDay, CreatedBy: uuid.New(), UpdatedAt: rfqDay, RfqID: x.id, RfqDocumentNumber: "RQ100000",
		SupplierID: supplier, SupplierNumber: number, SupplierName: name, SupplierReference: "Q-" + number, ValidUntil: rfqDay, Currency: currency, Status: status,
		Complete: len(unquoted) == 0, UnquotedItemNos: unquoted, Total: gen.Money{Amount: total, Currency: currency},
		Items: []gen.SupplierQuotationItem{{RfqItemNo: 1, MaterialKey: "CHAIR-01", Description: "Office chairs", Quantity: gen.Quantity{Value: "40", Unit: "EA"},
			UnitPrice: gen.Money{Amount: "1.00", Currency: currency}, PriceUnit: 1, Amount: gen.Money{Amount: total, Currency: currency}}}}
}

// quotations is a page of the request's two quotations: the first
// supplier's of every item, the second's in dollars without item 2.
func (x rfqStub) quotations(t *testing.T) string {
	t.Helper()
	return marshalled(t, &gen.SupplierQuotationPage{Items: []gen.SupplierQuotation{x.quotation1(x.first, "BP1", "Tyrell", "recorded", "EUR", "16500.00", []int32{}),
		x.quotation1(x.second, "BP2", "Cabot", "not_awarded", "USD", "900.00", []int32{2})}})
}

// comparison is the comparison of the request among six suppliers, one
// for each state the API tells apart: ranked first in the company's
// currency, ranked second in dollars at a rate, incomplete, expired,
// without a rate, unranked for a reason the API does not name, and one
// that has not answered. change alters it.
func (x rfqStub) comparison(t *testing.T, change func(*gen.RfqComparison)) string {
	t.Helper()
	money := func(amount, currency string) gen.Money {
		return gen.Money{Amount: amount, Currency: currency}
	}
	eur := func(amount string) gen.OptMoney { return gen.NewOptMoney(money(amount, "EUR")) }
	sup := func(id uuid.UUID, number string, change func(*gen.RfqComparisonSupplier)) gen.RfqComparisonSupplier {
		s := gen.RfqComparisonSupplier{SupplierID: id, SupplierNumber: number, SupplierName: "Supplier " + number, Answered: true, Complete: true,
			SupplierQuotationID: gen.NewOptUUID(uuid.New()), SupplierReference: gen.NewOptString("Q-" + number), ValidUntil: gen.NewOptDate(rfqDay),
			UnquotedItemNos: []int32{}, Prices: []gen.RfqComparisonPrice{}}
		change(&s)
		return s
	}
	c := gen.RfqComparison{RfqID: x.id, RfqDocumentNumber: "RQ100000", LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", Currency: "EUR",
		ComparisonCurrency: "EUR", RateType: "average", Status: "published", DueDate: rfqDay, AsOf: rfqDay, InvitedCount: 7, AnsweredCount: 6, RankedCount: 2,
		Items: []gen.RfqComparisonItem{
			{RfqItemNo: 1, MaterialKey: "CHAIR-01", Description: "Office chairs", Quantity: gen.Quantity{Value: "40", Unit: "EA"}, LowestAmount: eur("4000.00")},
			{RfqItemNo: 2, MaterialKey: "DESK-01", Description: "Desks", Quantity: gen.Quantity{Value: "12.5", Unit: "EA"}}},
		Suppliers: []gen.RfqComparisonSupplier{
			sup(x.first, "BP1", func(s *gen.RfqComparisonSupplier) {
				s.Rank, s.SupplierQuotationID, s.Total, s.ConvertedTotal = gen.NewOptInt32(1), gen.NewOptUUID(x.quotation), eur("5000.00"), eur("5000.00")
				s.Prices = []gen.RfqComparisonPrice{{RfqItemNo: 1, UnitPrice: money("100.00", "EUR"), PriceUnit: 1, Amount: money("4000.00", "EUR"),
					ConvertedAmount: eur("4000.00"), Lowest: true}, {RfqItemNo: 2, UnitPrice: money("80.00", "EUR"), PriceUnit: 1, Amount: money("1000.00", "EUR")}}
			}),
			sup(x.second, "BP2", func(s *gen.RfqComparisonSupplier) {
				s.Rank, s.Total, s.ConvertedTotal = gen.NewOptInt32(2), gen.NewOptMoney(money("6000.00", "USD")), eur("5520.00")
				s.ExchangeRate = gen.NewOptRfqComparisonRate(gen.RfqComparisonRate{FromCurrency: "USD", ToCurrency: "EUR", Rate: "0.920000000000", ValidFrom: rfqDay})
				s.Prices = []gen.RfqComparisonPrice{{RfqItemNo: 1, UnitPrice: money("112.50", "USD"), PriceUnit: 1, Amount: money("4500.00", "USD"),
					ConvertedAmount: eur("4140.00")}}
			}),
			sup(x.third, "BP3", func(s *gen.RfqComparisonSupplier) { s.Complete, s.UnquotedItemNos = false, []int32{2} }),
			sup(uuid.New(), "BP4", func(s *gen.RfqComparisonSupplier) { s.Expired = true }),
			sup(uuid.New(), "BP5", func(s *gen.RfqComparisonSupplier) { s.ExchangeRateMissing = true }),
			sup(uuid.New(), "BP6", func(*gen.RfqComparisonSupplier) {}),
			sup(uuid.New(), "BP7", func(s *gen.RfqComparisonSupplier) {
				s.Answered, s.Complete, s.SupplierQuotationID, s.SupplierReference, s.ValidUntil = false, false, gen.OptUUID{}, gen.OptString{}, gen.OptDate{}
			})}}
	if change != nil {
		change(&c)
	}
	return marshalled(t, &c)
}

// sentTo records what a write was sent: its If-Match, its key and its
// body, and answers with the body given.
func sentTo(sent *string, status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // a test's own stub
		*sent = r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(b)
		answer(status, body)(w, r)
	}
}

var (
	rfqDenied      = answer(403, problemJSON(403, "identity.permission_missing"))
	rfqUnavailable = answer(503, problemJSON(503, "platform.unavailable"))
)

// TestRfqsStubbed: the list and a request's page from a stub behind the
// real sign-in: a page of a company's requests in a status with a next
// page and the way to a new one; a request with its quotations, what its
// award created linked by what the person may read, and the decisions
// its status takes; the list or the request refused, not found or
// unavailable; the quotations refused in their place.
func TestRfqsStubbed(t *testing.T) {
	t.Parallel()
	x := newRfqStub()
	contract, order, requisition := uuid.New(), uuid.New(), uuid.New()
	awarded := func(r *gen.Rfq) {
		r.ContractID, r.ContractDocumentNumber = gen.NewOptUUID(contract), gen.NewOptString("CT100002")
		r.PurchaseOrderID, r.PurchaseOrderDocumentNumber = gen.NewOptUUID(order), gen.NewOptString("PO100004")
		r.RequisitionID, r.RequisitionDocumentNumber = gen.NewOptUUID(requisition), gen.NewOptString("PR100001")
		r.AwardReason, r.ClosingReason = gen.NewOptString("Delivers sooner"), gen.NewOptString("Far above the estimate")
	}
	all := []string{permReadRfqs, permManageRfqs, permReadCompanies, permReadContracts, permReadOrders, permReadRequisitions, permReadSuppliers}
	base := func(perms []string, status string, change func(*gen.Rfq)) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":             answer(200, meJSON(perms...)),
			"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/rfqs":           answer(200, `{"items":[`+x.rfq(t, "published", nil)+`,`+x.rfq(t, "frozen", nil)+`],"next_page_token":"t2"}`),
			"GET /v1/rfqs/":          answer(200, x.rfq(t, status, change)),
			"GET /v1/rfqs/" + x.id.String() + "/quotations": answer(200, x.quotations(t)),
		}
	}
	st := &stubbed{routes: base(all, "awarded", awarded)}
	_, b, _ := stubStack(t, st)
	r := b.get(ui.RfqsPath + "?status=published&legal_entity_id=" + x.company.String() + "&page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Requests for quotation", "RQ100000 Acme GmbH 2027-01-15 EUR 2 2 Published", "frozen", "New request")
	if want := ui.RfqsPath + "?legal_entity_id=" + x.company.String() + "&page=t2&status=published"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": x.company.String(), "status": "published", "page_token": "t1", "page_size": "25", "order_by": "document_number desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listRfqs %s: got %q, want %q", name, got, want)
		}
	}
	status(t, "a company that is no id", b.get(ui.RfqsPath+"?legal_entity_id=x"), http.StatusBadRequest)
	status(t, "a request that is no id", b.get(ui.RfqsPath+"/x"), http.StatusNotFound)

	d := b.get(rfqPath(x.id) + "?done=awarded")
	status(t, "an awarded request", d, http.StatusOK)
	dp := d.page(t)
	holds(t, "an awarded request", dp.mainText(), "RQ100000", "Awarded", "The request is awarded.", "CT100002", "PO100004", "PR100001", "Delivers sooner", "Far above the estimate",
		"1 CHAIR-01 Office chairs 40 EA 520000 Office equipment 2027-01-15", "BP1 Tyrell", "Q-BP1", "Every item", "16,500.00 EUR", "Without items 2", "900.00 USD", "Not awarded")
	for _, href := range []string{ui.ContractPath(contract.String()), ui.PurchaseOrderPath(order.String()), ui.RequisitionPath(requisition.String()),
		ui.SuppliersPath + "/" + x.first.String(), ui.RfqComparisonPath(x.id.String())} {
		if !linked(dp, href) {
			t.Errorf("an awarded request: got no link to %s, want one", href)
		}
	}
	if len(dp.all("form", "")) != 1 { // the sign-out alone
		t.Errorf("an awarded request: got %d forms, want no decision offered", len(dp.all("form", ""))-1)
	}

	for name, tc := range map[string]struct {
		perms  []string
		status string
		forms  []string
		not    []string
	}{
		"a draft":             {all, "draft", []string{ui.RfqPublish, ui.RfqCancel}, []string{ui.RfqClose}},
		"published":           {all, "published", []string{ui.RfqClose, ui.RfqCancel}, []string{ui.RfqPublish}},
		"read only":           {[]string{permReadRfqs}, "published", nil, []string{ui.RfqPublish, ui.RfqClose, ui.RfqCancel}},
		"closed, a manager's": {all, "closed", nil, []string{ui.RfqPublish, ui.RfqClose, ui.RfqCancel}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, &stubbed{routes: base(tc.perms, tc.status, awarded)})
			p := b.get(rfqPath(x.id)).page(t)
			for _, verb := range tc.forms {
				f := formTo(p, ui.RfqActionPath(x.id.String(), verb))
				if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
					t.Errorf("%s: got no form with the version read and a key, want one", verb)
				}
			}
			for _, verb := range tc.not {
				if formTo(p, ui.RfqActionPath(x.id.String(), verb)) != nil {
					t.Errorf("%s: got its form, want none", verb)
				}
			}
			if got, want := linked(p, ui.NewRfqQuotationPath(x.id.String())), tc.status == "published" && len(tc.perms) > 1; got != want {
				t.Errorf("the way to a quotation: got %v, want %v", got, want)
			}
			if got, want := linked(p, ui.ContractPath(contract.String())), len(tc.perms) > 1; got != want {
				t.Errorf("the contract linked: got %v, want %v", got, want)
			}
			holds(t, name, p.mainText(), "CT100002", "PO100004", "PR100001", "BP1")
		})
	}

	quotes := "GET /v1/rfqs/" + x.id.String() + "/quotations"
	for name, tc := range map[string]struct {
		path   string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"the list refused":           {ui.RfqsPath, "GET /v1/rfqs", rfqDenied, 403, "The requests could not be shown"},
		"the list unavailable":       {ui.RfqsPath, "GET /v1/rfqs", rfqUnavailable, 503, ""},
		"the list: who am I":         {ui.RfqsPath, "GET /v1/me", rfqUnavailable, 503, ""},
		"a request refused":          {rfqPath(x.id), "GET /v1/rfqs/", rfqDenied, 403, "The request could not be shown"},
		"a request not found":        {rfqPath(x.id), "GET /v1/rfqs/", answer(404, problemJSON(404, "request.not_found")), 404, ""},
		"a request: who am I":        {rfqPath(x.id), "GET /v1/me", rfqUnavailable, 503, ""},
		"the quotations refused":     {rfqPath(x.id), quotes, rfqDenied, 200, "The quotations could not be shown"},
		"the quotations unavailable": {rfqPath(x.id), quotes, rfqUnavailable, 503, ""},
		"no quotation":               {rfqPath(x.id), quotes, answer(200, `{"items":[]}`), 200, "No quotation is recorded yet."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := base([]string{permReadRfqs}, "draft", nil)
			routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
			if strings.Contains(r.body, `href="`+ui.NewRfqPath) {
				t.Error("a person who may only read: got the way to a new request, want none")
			}
		})
	}
}

// TestRfqDecisionsStubbed: a request's decisions as sent: the version
// read as If-Match, the form's key and, closing or cancelling, the
// reason; done, the request's page says so; a reason missing or too long
// said before any call; a form that is not the page's; the API's refusal
// in the page's words with the reason kept.
func TestRfqDecisionsStubbed(t *testing.T) {
	x := newRfqStub()
	var sent string
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":    answer(200, meJSON(permReadRfqs, permManageRfqs)),
		"GET /v1/rfqs/": answer(200, x.rfq(t, "published", nil)),
		"GET /v1/rfqs/" + x.id.String() + "/quotations": answer(200, `{"items":[]}`),
	}
	for _, verb := range []string{ui.RfqPublish, ui.RfqClose, ui.RfqCancel} {
		routes["POST /v1/rfqs/"+x.id.String()+":"+verb] = sentTo(&sent, 200, x.rfq(t, "closed", nil))
	}
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "comment": {" Far above the estimate "}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	for verb, body := range map[string]string{ui.RfqPublish: "", ui.RfqClose: `{"reason":"Far above the estimate"}`, ui.RfqCancel: `{"reason":"Far above the estimate"}`} {
		done := b.do(http.MethodPost, ui.RfqActionPath(x.id.String(), verb), form(nil))
		if done.status != http.StatusSeeOther || done.location() != rfqPath(x.id)+"?done="+verb {
			t.Errorf("%s: got %d to %q, want the request's page", verb, done.status, done.location())
		}
		if want := `"3" ` + key + " " + body; sent != want {
			t.Errorf("%s sent: got %q, want %q", verb, sent, want)
		}
	}
	for verb, says := range map[string]string{ui.RfqPublish: "The request is published.", ui.RfqClose: "The request is closed without an award.", ui.RfqCancel: "The request is cancelled."} {
		holds(t, verb, b.get(rfqPath(x.id)+"?done="+verb).page(t).mainText(), says)
	}
	closing := ui.RfqActionPath(x.id.String(), ui.RfqClose)
	status(t, "a request that is no id", b.do(http.MethodPost, ui.RfqsPath+"/x/close", form(nil)), http.StatusNotFound)
	status(t, "no key", b.do(http.MethodPost, closing, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)
	status(t, "no version", b.do(http.MethodPost, closing, form(url.Values{"if_match": {""}})), http.StatusBadRequest)

	sent = ""
	for name, tc := range map[string]struct{ reason, says string }{
		"no reason":         {"  ", "Give the reason."},
		"a reason too long": {strings.Repeat("é", 501), "The reason has more than 500 characters."},
	} {
		r := b.do(http.MethodPost, closing, form(url.Values{"comment": {tc.reason}}))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
	}
	if sent != "" {
		t.Errorf("a reason that is not valid: got %q sent, want no call", sent)
	}
	status(t, "publishing needs no reason", b.do(http.MethodPost, ui.RfqActionPath(x.id.String(), ui.RfqPublish), form(url.Values{"comment": nil})), http.StatusSeeOther)

	for name, tc := range map[string]struct {
		verb   string
		status int
		code   string
		says   []string
	}{
		"another status":     {ui.RfqClose, 409, "procurement.invalid_status", []string{"The request was not closed", "is not in the status this needs"}},
		"a version passed":   {ui.RfqCancel, 412, "request.version_mismatch", []string{"The request was not cancelled", "The request was changed meanwhile."}},
		"due date passed":    {ui.RfqPublish, 422, "procurement.rfq_due_date_past", []string{"The request was not published", "is before the company's date today"}},
		"a supplier blocked": {ui.RfqPublish, 422, "procurement.supplier_not_usable", []string{"The request was not published", "A supplier is not one an order could be placed with"}},
		"not permitted":      {ui.RfqClose, 403, "identity.permission_missing", []string{"The request was not closed", "You do not have the permission this needs."}},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/rfqs/"+x.id.String()+":"+tc.verb] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, ui.RfqActionPath(x.id.String(), tc.verb), form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), append(tc.says, tc.code)...)
			if tc.verb != ui.RfqPublish && !strings.Contains(r.body, "Far above the estimate</textarea>") {
				t.Error("the reason after the refusal: want it kept in its field")
			}
		})
	}
	st.routes["POST /v1/rfqs/"+x.id.String()+":close"] = rfqUnavailable
	status(t, "the API unavailable", b.do(http.MethodPost, closing, form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I, unavailable", b.do(http.MethodPost, closing, form(nil)), http.StatusServiceUnavailable)
}

// TestNewRfqStubbed: the form's states from a stub: fresh, with three
// lines and the company's accounts suggested; from a requisition, with
// neither currency nor lines; for a person who may not manage requests,
// no form and nothing read; a requisition that is no id; without a
// company to choose.
func TestNewRfqStubbed(t *testing.T) {
	t.Parallel()
	company, requisition := uuid.New(), uuid.NewString()
	base := func(perms ...string) *stubbed {
		return &stubbed{routes: map[string]http.HandlerFunc{
			"GET /v1/me":             answer(200, meJSON(perms...)),
			"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/accounts":       answer(200, `{"items":[`+reconciliationJSON(uuid.New(), "520000", "none")+`]}`),
		}}
	}
	_, b, _ := stubStack(t, base(permReadRfqs, permManageRfqs, permReadCompanies, permReadAccounts))
	r := b.get(ui.NewRfqPath)
	status(t, "a fresh form", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a fresh form", p.mainText(), "New request for quotation", "Acme GmbH", "Add a line", "Create the draft")
	f := formTo(p, ui.NewRfqPath)
	if n := strings.Count(r.body, `name="item_key"`); n != rfqStartLines || field(f, "idempotency_key") == "" {
		t.Errorf("a fresh form: got %d lines, want %d and a key", n, rfqStartLines)
	}
	if strings.Contains(r.body, `list="rfq-accounts"`) {
		t.Error("a fresh form of a person who reads no list: got the accounts suggested, want the typed field alone (ADR-0087)")
	}

	from := b.get(ui.NewRfqFor(requisition, company.String()))
	status(t, "from a requisition", from, http.StatusOK)
	holds(t, "from a requisition", from.page(t).mainText(), "Created from a requisition")
	if field(formTo(from.page(t), ui.NewRfqPath), "requisition") != requisition || strings.Contains(from.body, `name="item_key"`) || strings.Contains(from.body, `name="currency"`) {
		t.Error("from a requisition: want it kept in the form, and neither currency nor lines")
	}
	status(t, "a requisition that is no id", b.get(ui.NewRfqPath+"?requisition=x"), http.StatusNotFound)

	barred := base(permReadRfqs, permReadCompanies, permReadAccounts)
	_, bb, token := stubStack(t, barred)
	for name, r := range map[string]response{
		"the form":  bb.get(ui.NewRfqPath),
		"its write": bb.do(http.MethodPost, ui.NewRfqPath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
	} {
		status(t, name, r, http.StatusForbidden)
		holds(t, name, r.page(t).mainText(), "You cannot manage requests for quotation")
		if formTo(r.page(t), ui.NewRfqPath) != nil {
			t.Errorf("%s: got the form for a person who may not manage requests, want none", name)
		}
	}
	if n := len(barred.queries); n != 2 { // who am I, twice
		t.Errorf("a person who may not manage requests: got %d reads, want who they are alone", n)
	}

	_, nb, _ := stubStack(t, base(permReadRfqs, permManageRfqs))
	none := nb.get(ui.NewRfqPath)
	status(t, "no company to choose", none, http.StatusOK)
	st := base()
	st.routes["GET /v1/me"] = rfqUnavailable
	_, ub, _ := stubStack(t, st)
	status(t, "who am I, unavailable", ub.get(ui.NewRfqPath), http.StatusServiceUnavailable)
}

// TestCreateRfqStubbed: what is sent from the form: the suppliers and
// the accounts by their ids, the items typed, the form's key; from a
// requisition, neither currency nor items; a line added; what is not
// valid said before any call, and what is not known after the lookups,
// with everything typed kept; the API's refusal in the form's words.
func TestCreateRfqStubbed(t *testing.T) {
	x, account, requisition := newRfqStub(), uuid.New(), uuid.New()
	var sent string
	partners := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("number") {
		case "BP1":
			answer(200, `{"items":[`+partnerJSON(x.first, "BP1", "Tyrell")+`]}`)(w, r)
		case "BP2":
			answer(200, `{"items":[`+partnerJSON(x.second, "BP2", "Cabot")+`]}`)(w, r)
		case "BP8":
			rfqDenied(w, r)
		default:
			answer(200, `{"items":[]}`)(w, r)
		}
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, meJSON(permReadRfqs, permManageRfqs, permReadCompanies, permReadAccounts, permReadSuppliers)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/accounts":          answer(200, `{"items":[`+reconciliationJSON(account, "520000", "none")+`]}`),
		"GET /v1/business-partners": partners,
		"POST /v1/rfqs":             sentTo(&sent, 201, x.rfq(t, "draft", nil)),
	}
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {x.company.String()}, "currency": {" eur "}, "due_date": {"2027-01-15"},
			"suppliers": {"BP1, BP2\n"}, "item_key": {"CHAIR-01", "", "DESK-01"}, "item_description": {"Office chairs", "", "Desks"},
			"item_quantity": {"40", "", "12.5"}, "item_unit": {"ea", "", "EA"}, "item_account": {"520000", "", "520000"}, "item_delivery": {"2027-02-01", "", ""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, ui.NewRfqPath, form(nil))
	if done.status != http.StatusSeeOther || done.location() != rfqPath(x.id)+"?done=created" {
		t.Fatalf("created: got %d to %q, want the request's page: %s", done.status, done.location(), done.body)
	}
	holds(t, "what was sent", sent, key, `"legal_entity_id":"`+x.company.String()+`"`, `"currency":"EUR"`, `"due_date":"2027-01-15"`,
		`"supplier_ids":["`+x.first.String()+`","`+x.second.String()+`"]`, `"material_key":"CHAIR-01"`, `"description":"Office chairs"`,
		`"quantity":{"value":"40","unit":"EA"}`, `"account_id":"`+account.String()+`"`, `"delivery_date":"2027-02-01"`, `"material_key":"DESK-01"`)
	if strings.Count(sent, `"material_key"`) != 2 || strings.Contains(sent, "requisition_id") {
		t.Errorf("what was sent: got %s, want two items and no requisition", sent)
	}

	from := b.do(http.MethodPost, ui.NewRfqPath, form(url.Values{"requisition": {requisition.String()}, "currency": nil, "item_key": nil}))
	status(t, "from a requisition", from, http.StatusSeeOther)
	holds(t, "from a requisition, sent", sent, `"requisition_id":"`+requisition.String()+`"`, `"supplier_ids"`)
	if strings.Contains(sent, `"items"`) || strings.Contains(sent, `"currency"`) {
		t.Errorf("from a requisition: got %s sent, want neither items nor currency", sent)
	}

	added := b.do(http.MethodPost, ui.NewRfqPath, form(url.Values{"op": {ui.OpAdd}}))
	status(t, "a line added", added, http.StatusOK)
	if n := strings.Count(added.body, `name="item_key"`); n != 4 || field(formTo(added.page(t), ui.NewRfqPath), "due_date") != "2027-01-15" {
		t.Errorf("a line added: got %d lines, want 4 and what was typed kept", n)
	}
	full := b.do(http.MethodPost, ui.NewRfqPath, form(url.Values{"op": {ui.OpAdd}, "item_key": make([]string, maxRfqLines+2)}))
	if n := strings.Count(full.body, `name="item_key"`); n != maxRfqLines || strings.Contains(full.page(t).mainText(), "Add a line") {
		t.Errorf("a full form: got %d lines, want %d and no way to add one", n, maxRfqLines)
	}

	for name, change := range map[string]url.Values{"no key": {"idempotency_key": {"x"}}, "a requisition that is no id": {"requisition": {"x"}}} {
		status(t, name, b.do(http.MethodPost, ui.NewRfqPath, form(change)), http.StatusBadRequest)
	}
	sent = ""
	for name, tc := range map[string]struct {
		change url.Values
		says   []string
	}{
		"nothing typed": {url.Values{"legal_entity_id": {"x"}, "currency": {"EURO"}, "due_date": {"15 January"}, "suppliers": {" "}, "item_key": {"", ""},
			"item_description": nil, "item_quantity": nil, "item_unit": nil, "item_account": nil, "item_delivery": nil},
			[]string{"Choose a company.", "Name at least one supplier by its number.", "Enter at least one item."}},
		"too many suppliers": {url.Values{"suppliers": {strings.Repeat("BP1;", maxCodeLookups+1)}}, []string{"This form takes at most 20 suppliers."}},
		"a line not valid": {url.Values{"item_key": {strings.Repeat("K", 41), "X"}, "item_description": {"Chairs"}, "item_quantity": {"many"}, "item_unit": {"e a"},
			"item_account": {"520000"}, "item_delivery": {"soon"}}, []string{"This is longer than the ERP takes.", "This is required.", "year-month-day"}},
		"a supplier no one has": {url.Values{"suppliers": {"BP1 BP9"}}, []string{"No business partner has the number BP9."}},
		"a lookup refused":      {url.Values{"suppliers": {"BP8"}}, []string{"You may not look this up"}},
		"an account not known":  {url.Values{"item_account": {"999999", "", "520000"}}, []string{"No account of the company's chart has this number."}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, ui.NewRfqPath, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says...)
			if sent != "" {
				t.Errorf("%s: got %q sent, want no call", name, sent)
			}
		})
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"a supplier repeated": {422, "procurement.rfq_supplier_repeated", "A supplier is named more than once."},
		"a key twice":         {422, "procurement.duplicate_material_key", "Two items have the same material key."},
		"an account":          {422, "procurement.account_not_postable", "An item's account cannot be posted to in this company."},
		"a requisition":       {409, "procurement.requisition_on_contract", "The requisition names a contract"},
		"not permitted":       {403, "identity.permission_missing", "You do not have the permission this needs."},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/rfqs"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, ui.NewRfqPath, form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The request was not created", tc.says, tc.code)
			f := formTo(p, ui.NewRfqPath)
			if got := field(f, "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
			if field(f, "currency") != "EUR" || !strings.Contains(r.body, `value="CHAIR-01"`) || !strings.Contains(r.body, "BP1, BP2") {
				t.Error("after the refusal: want what was typed kept")
			}
		})
	}
	st.routes["POST /v1/rfqs"] = rfqUnavailable
	status(t, "the API unavailable", b.do(http.MethodPost, ui.NewRfqPath, form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I, unavailable", b.do(http.MethodPost, ui.NewRfqPath, form(nil)), http.StatusServiceUnavailable)
}

// TestRfqQuotationStubbed: a quotation's form and what it sends: the
// request's suppliers and items, the request's currency at first; each
// price with its item's number, a line left empty left out; a request
// that takes no quotation; a person who may not manage requests; what is
// not valid said before any call; the API's refusal with everything
// typed kept.
func TestRfqQuotationStubbed(t *testing.T) {
	x := newRfqStub()
	var sent string
	recorded := x.quotation1(x.second, "BP2", "Cabot", "recorded", "USD", "900.00", []int32{2})
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":    answer(200, meJSON(permReadRfqs, permManageRfqs)),
		"GET /v1/rfqs/": answer(200, x.rfq(t, "published", nil)),
		"POST /v1/rfqs/" + x.id.String() + "/quotations": sentTo(&sent, 201, marshalled(t, &recorded)),
	}
	path := ui.NewRfqQuotationPath(x.id.String())
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	r := b.get(path)
	status(t, "a fresh form", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a fresh form", p.mainText(), "Record a quotation", "RQ100000", "BP1 Tyrell", "BP2 Cabot", "CHAIR-01", "DESK-01", "Record the quotation")
	f := formTo(p, path)
	if field(f, "currency") != "EUR" || strings.Count(r.body, `name="item_no"`) != 2 || strings.Count(r.body, `name="price"`) != 2 {
		t.Errorf("a fresh form: got currency %q, want the request's and a price for each of its two items", field(f, "currency"))
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "supplier_id": {x.second.String()}, "supplier_reference": {" Q-457 "}, "valid_until": {"2027-01-31"},
			"currency": {"usd"}, "item_no": {"1", "2"}, "price": {"112.50", " "}, "price_unit": {"10", ""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, path, form(nil))
	if done.status != http.StatusSeeOther || done.location() != rfqPath(x.id)+"?done=quoted" {
		t.Fatalf("recorded: got %d to %q, want the request's page: %s", done.status, done.location(), done.body)
	}
	holds(t, "what was sent", sent, key, `"supplier_id":"`+x.second.String()+`"`, `"supplier_reference":"Q-457"`, `"valid_until":"2027-01-31"`, `"currency":"USD"`,
		`"rfq_item_no":1`, `"unit_price":{"amount":"112.50","currency":"USD"}`, `"price_unit":10`)
	if strings.Contains(sent, `"rfq_item_no":2`) {
		t.Errorf("what was sent: got %s, want the line left empty left out", sent)
	}
	status(t, "without a price unit", b.do(http.MethodPost, path, form(url.Values{"price_unit": {"", ""}})), http.StatusSeeOther)
	if strings.Contains(sent, "price_unit") {
		t.Errorf("without a price unit: got %s sent, want none", sent)
	}

	status(t, "a request that is no id", b.get(ui.RfqsPath+"/x/quotations/new"), http.StatusNotFound)
	status(t, "a write to no id", b.do(http.MethodPost, ui.RfqsPath+"/x/quotations/new", form(nil)), http.StatusNotFound)
	for name, change := range map[string]url.Values{"no key": {"idempotency_key": {"x"}}, "lines that do not pair up": {"price": {"1"}},
		"an item that is no number": {"item_no": {"x", "2"}}} {
		status(t, name, b.do(http.MethodPost, path, form(change)), http.StatusBadRequest)
	}
	sent = ""
	for name, tc := range map[string]struct {
		change url.Values
		says   []string
	}{
		"nothing typed": {url.Values{"supplier_id": {""}, "supplier_reference": {""}, "valid_until": {"soon"}, "currency": {"dollars"}, "price": {"", ""}, "price_unit": {"", ""}},
			[]string{"Choose the supplier that quoted.", "This is required.", "Enter the price of at least one item."}},
		"a reference too long": {url.Values{"supplier_reference": {strings.Repeat("Q", 41)}}, []string{"This is longer than the ERP takes."}},
		"a price not valid": {url.Values{"price": {"1,2,3", "5"}, "price_unit": {"0", "x"}},
			[]string{"Enter the price as digits", "Enter the price unit as a whole number from 1."}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, path, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says...)
			if sent != "" {
				t.Errorf("%s: got %q sent, want no call", name, sent)
			}
		})
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"a second quotation": {409, "procurement.quotation_exists", "This supplier already has a quotation for the request."},
		"from a requisition": {422, "procurement.rfq_from_requisition", "it takes quotations in its own currency only"},
		"a currency":         {422, "procurement.unknown_currency", "The ERP does not know this currency."},
		"not published":      {409, "procurement.invalid_status", "is not in the status this needs"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/rfqs/"+x.id.String()+"/quotations"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, path, form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The quotation was not recorded", tc.says, tc.code)
			f := formTo(p, path)
			if field(f, "supplier_reference") != "Q-457" || field(f, "currency") != "USD" || field(f, "valid_until") != "2027-01-31" || !strings.Contains(r.body, `value="112.50"`) {
				t.Error("after the refusal: want what was typed kept")
			}
			if got := field(f, "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	st.routes["POST /v1/rfqs/"+x.id.String()+"/quotations"] = rfqUnavailable
	status(t, "the API unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)

	st.routes["GET /v1/rfqs/"] = answer(200, x.rfq(t, "awarded", nil))
	closed := b.get(path)
	status(t, "a request that takes no quotation", closed, http.StatusOK)
	holds(t, "a request that takes no quotation", closed.page(t).mainText(), "This request takes no quotation")
	if formTo(closed.page(t), path) != nil {
		t.Error("a request that takes no quotation: got the form, want none")
	}
	st.routes["GET /v1/rfqs/"] = rfqDenied
	status(t, "the request refused", b.get(path), http.StatusForbidden)

	st.queries, st.routes["GET /v1/me"] = nil, answer(200, meJSON(permReadRfqs))
	for name, r := range map[string]response{"the form": b.get(path), "its write": b.do(http.MethodPost, path, form(nil))} {
		status(t, name, r, http.StatusForbidden)
		holds(t, name, r.page(t).mainText(), "You cannot manage requests for quotation")
	}
	if n := len(st.queries); n != 2 {
		t.Errorf("a person who may not manage requests: got %d reads, want who they are alone", n)
	}
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I, unavailable", b.get(path), http.StatusServiceUnavailable)
	status(t, "a write: who am I, unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}

// TestRfqComparisonStubbed: the comparison as the API returns it: its
// order, ranks, totals, converted totals, rate and lowest marks, and why
// a quotation is not ranked; the award offered to a person who may award
// a published request with a ranked quotation, to a contract or, with
// the orders' permission, a purchase order, and to a purchase order
// alone for a request from a requisition; the comparison refused.
func TestRfqComparisonStubbed(t *testing.T) {
	t.Parallel()
	x := newRfqStub()
	path, award := ui.RfqComparisonPath(x.id.String()), ui.RfqActionPath(x.id.String(), ui.RfqAward)
	base := func(perms []string, rfq func(*gen.Rfq), compared func(*gen.RfqComparison)) *stubbed {
		return &stubbed{routes: map[string]http.HandlerFunc{
			"GET /v1/me":    answer(200, meJSON(perms...)),
			"GET /v1/rfqs/": answer(200, x.rfq(t, "published", rfq)),
			"GET /v1/rfqs/" + x.id.String() + "/comparison": answer(200, x.comparison(t, compared)),
		}}
	}
	every := []string{permReadRfqs, permAwardRfqs, permCreateOrders}
	_, b, _ := stubStack(t, base(every, nil, nil))
	r := b.get(path)
	status(t, "the comparison", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the comparison", p.mainText(), "Comparison of quotations", "RQ100000", "Acme GmbH", "average", "2027-01-15",
		"1 BP1 Supplier BP1 Q-BP1 2027-01-15 Ranked 5,000.00 EUR 5,000.00 EUR", "6,000.00 USD 5,520.00 EUR 1 USD = 0.920000000000 EUR, valid from 2027-01-15",
		"Without items 2", "Expired", "No exchange rate", "Not ranked", "No quotation", "4,000.00 EUR Lowest", "4,500.00 USD 4,140.00 EUR", "Award the request")
	f := formTo(p, award)
	if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
		t.Fatal("the award: got no form with the version read and a key, want one")
	}
	for _, want := range []string{`value="` + x.quotation.String() + `"`, "1 · BP1 Supplier BP1", "2 · BP2 Supplier BP2", `value="contract"`, `value="purchase_order"`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("the award's form: want it to hold %q", want)
		}
	}
	if strings.Contains(r.body, "· BP3") {
		t.Error("the award's form: got a quotation the API does not rank, want the ranked ones alone")
	}
	status(t, "a request that is no id", b.get(ui.RfqsPath+"/x/comparison"), http.StatusNotFound)

	fromRequisition := func(r *gen.Rfq) { r.RequisitionID = gen.NewOptUUID(uuid.New()) }
	for name, tc := range map[string]struct {
		perms    []string
		rfq      func(*gen.Rfq)
		compared func(*gen.RfqComparison)
		form     bool
		targets  []string
	}{
		"may award, no orders":                    {[]string{permReadRfqs, permAwardRfqs}, nil, nil, true, []string{"contract"}},
		"from a requisition":                      {every, fromRequisition, nil, true, []string{"purchase_order"}},
		"from a requisition, no orders":           {[]string{permReadRfqs, permAwardRfqs}, fromRequisition, nil, false, nil},
		"may only read":                           {[]string{permReadRfqs}, nil, nil, false, nil},
		"nothing ranked":                          {every, nil, func(c *gen.RfqComparison) { c.RankedCount = 0 }, false, nil},
		"awarded already":                         {every, nil, func(c *gen.RfqComparison) { c.Status = "awarded" }, false, nil},
		"no supplier, no item (a draft's)":        {every, nil, func(c *gen.RfqComparison) { c.Status, c.Suppliers, c.Items = "draft", nil, nil }, false, nil},
		"a status the workspace does not know of": {every, nil, func(c *gen.RfqComparison) { c.Status = "frozen" }, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, base(tc.perms, tc.rfq, tc.compared))
			r := b.get(path)
			status(t, name, r, http.StatusOK)
			if got := formTo(r.page(t), award) != nil; got != tc.form {
				t.Errorf("the award offered: got %v, want %v", got, tc.form)
			}
			for _, target := range []string{"contract", "purchase_order"} {
				want := false
				for _, v := range tc.targets {
					want = want || v == target
				}
				if got := strings.Contains(r.body, `value="`+target+`"`); got != want {
					t.Errorf("an award to a %s offered: got %v, want %v", target, got, want)
				}
			}
		})
	}

	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"the comparison refused":     {"GET /v1/rfqs/" + x.id.String() + "/comparison", rfqDenied, 403, "The comparison could not be shown"},
		"the comparison unavailable": {"GET /v1/rfqs/" + x.id.String() + "/comparison", rfqUnavailable, 503, ""},
		"the request refused":        {"GET /v1/rfqs/" + x.id.String(), rfqDenied, 403, "The request could not be shown"},
		"who am I, unavailable":      {"GET /v1/me", rfqUnavailable, 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := base(every, nil, nil)
			st.routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, st)
			r := b.get(path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestAwardRfqStubbed: the award as sent: the quotation, what it creates,
// the contract's validity and the reason, at the version read and with
// the form's key; done, the request's page; what is not valid said
// before any call; the API's refusal on the comparison with everything
// typed kept.
func TestAwardRfqStubbed(t *testing.T) {
	x := newRfqStub()
	var sent string
	award := ui.RfqActionPath(x.id.String(), ui.RfqAward)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":    answer(200, meJSON(permReadRfqs, permAwardRfqs, permCreateOrders)),
		"GET /v1/rfqs/": answer(200, x.rfq(t, "published", nil)),
		"GET /v1/rfqs/" + x.id.String() + "/comparison": answer(200, x.comparison(t, nil)),
		"POST /v1/rfqs/" + x.id.String() + ":award":     sentTo(&sent, 200, x.rfq(t, "awarded", nil)),
	}}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "quotation_id": {x.quotation.String()}, "award_to": {"contract"},
			"valid_from": {"2027-02-01"}, "valid_to": {"2027-12-31"}, "comment": {" Delivers sooner "}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, award, form(nil))
	if done.status != http.StatusSeeOther || done.location() != rfqPath(x.id)+"?done=awarded" {
		t.Fatalf("awarded: got %d to %q, want the request's page: %s", done.status, done.location(), done.body)
	}
	if want := `"3" ` + key + ` {"quotation_id":"` + x.quotation.String() + `","award_to":"contract","valid_from":"2027-02-01","valid_to":"2027-12-31","reason":"Delivers sooner"}`; sent != want {
		t.Errorf("what was sent: got %s, want %s", sent, want)
	}
	status(t, "to an order", b.do(http.MethodPost, award, form(url.Values{"award_to": {""}, "valid_from": {""}, "valid_to": {""}, "comment": {""}})), http.StatusSeeOther)
	if want := `"3" ` + key + ` {"quotation_id":"` + x.quotation.String() + `"}`; sent != want {
		t.Errorf("only the quotation sent: got %s, want %s", sent, want)
	}

	status(t, "a request that is no id", b.do(http.MethodPost, ui.RfqsPath+"/x/award", form(nil)), http.StatusNotFound)
	status(t, "no key", b.do(http.MethodPost, award, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)
	status(t, "no version", b.do(http.MethodPost, award, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	sent = ""
	invalid := b.do(http.MethodPost, award, form(url.Values{"quotation_id": {"x"}, "valid_from": {"February"}, "valid_to": {"later"}, "comment": {strings.Repeat("é", 501)}}))
	status(t, "nothing valid", invalid, http.StatusUnprocessableEntity)
	holds(t, "nothing valid", invalid.page(t).mainText(), "Choose the quotation that wins.", "year-month-day", "The reason has more than 500 characters.")
	if got := field(formTo(invalid.page(t), award), "valid_from"); got != "February" || sent != "" {
		t.Errorf("nothing valid: got the date %q kept and %q sent, want it kept and no call", got, sent)
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"expired since":      {409, "procurement.quotation_expired", "The quotation is no longer valid"},
		"no rate":            {409, "procurement.quotation_no_exchange_rate", "has no average exchange rate"},
		"a reason needed":    {422, "procurement.award_reason_required", "give the reason it wins"},
		"validity":           {422, "procurement.invalid_validity", "is before its first"},
		"dates missing":      {422, "request.validation_failed", "an award to a contract needs both validity dates"},
		"a version passed":   {412, "request.version_mismatch", "The request was changed meanwhile."},
		"not a human's call": {403, "identity.permission_missing", "You do not have the permission this needs."},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/rfqs/"+x.id.String()+":award"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, award, form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The request was not awarded", tc.says, tc.code, "Comparison of quotations")
			f := formTo(p, award)
			if field(f, "valid_from") != "2027-02-01" || field(f, "valid_to") != "2027-12-31" || !strings.Contains(r.body, "Delivers sooner</textarea>") {
				t.Error("after the refusal: want what was typed kept")
			}
			if got := field(f, "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	st.routes["POST /v1/rfqs/"+x.id.String()+":award"] = rfqUnavailable
	status(t, "the API unavailable", b.do(http.MethodPost, award, form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I, unavailable", b.do(http.MethodPost, award, form(nil)), http.StatusServiceUnavailable)
}
