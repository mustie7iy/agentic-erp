package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// leaseModPage is a page of the contract's modifications: a
// modification that posted its entry, with a next page.
func leaseModPage(t *testing.T, x leaseStub) string {
	t.Helper()
	pg := gen.LeaseModificationPage{NextPageToken: gen.NewOptString("m2"), Items: []gen.LeaseModification{{ID: uuid.New(), LeaseContractID: x.contract,
		DocumentNumber: "LC000001", LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", ScheduleVersion: 2, ContractVersion: 3,
		Kind: "modification", EffectiveDate: leaseAt.AddDate(0, 6, 0), ChangesFrom: leaseAt.AddDate(0, 7, 0), FirstLineNo: 8, TermMonthsBefore: 30,
		TermMonthsAfter: 42, PaymentBefore: eur("1000.00"), PaymentAfter: eur("900.00"), AnnualDiscountRatePercentBefore: "4.5",
		AnnualDiscountRatePercentAfter: "5.25", LiabilityBefore: eur("22000.00"), LiabilityAfter: eur("31000.00"), RightOfUseBefore: eur("21000.00"),
		RightOfUseAfter: eur("30000.00"), ProfitOrLoss: eur("0.00"), Reason: "Extended by a year", Currency: "EUR",
		JournalEntryID: gen.NewOptUUID(uuid.New()), JournalEntryYear: gen.NewOptInt32(2026), JournalEntryNumber: gen.NewOptString("100000077"),
		CreatedAt: leaseAt, CreatedBy: x.by}}}
	return mrpBody(t, &pg)
}

// leaseModJSON is the modification leaseModPage lists, as the API
// answers its creation.
func leaseModJSON(t *testing.T, x leaseStub) string {
	t.Helper()
	var pg gen.LeaseModificationPage
	if err := pg.UnmarshalJSON([]byte(leaseModPage(t, x))); err != nil {
		t.Fatal(err)
	}
	return mrpBody(t, &pg.Items[0])
}

// leaseModOver are the stub's contract, active at ETag "2", its
// modifications at /modifications, and the modification's answer.
func leaseModOver(t *testing.T, x leaseStub, mods http.HandlerFunc) map[string]http.HandlerFunc {
	t.Helper()
	contract := leaseContractJSON(t, x, "active", 30)
	return map[string]http.HandlerFunc{
		"GET /v1/lease-contracts/": func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/modifications"):
				mods(w, r)
			case strings.HasSuffix(r.URL.Path, "/schedule"):
				answer(200, leaseScheduleJSON(t, x, 1))(w, r)
			default:
				tagged(`"2"`, contract)(w, r)
			}
		},
		"POST /v1/lease-contracts/": answer(201, leaseModJSON(t, x)),
	}
}

// leaseRunWithPayments is the run of January 2026 with n postings and
// 30 payments posted to the lessor.
func leaseRunWithPayments(t *testing.T, x leaseStub) string {
	t.Helper()
	r := gen.LeaseRun{ID: x.run, LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 1,
		PostingDate: leaseAt, Currency: "EUR", ContractCount: 30, PostingCount: 0, InterestAmount: eur("0.00"), DepreciationAmount: eur("0.00"),
		PaymentCount: 30, PaymentAmount: eur("30000.00"), CreatedAt: leaseAt, CreatedBy: x.by}
	for i := range 30 {
		r.Payments = append(r.Payments, gen.LeaseRunPayment{LeaseContractID: x.contract, DocumentNumber: fmt.Sprintf("LP%06d", i+1), LessorID: x.lessor,
			LessorNumber: "BP1", LessorName: "Tyrell", FirstPaymentNo: int32(i + 1), LastPaymentNo: int32(i + 1), PaymentAmount: eur("1000.00"),
			PostingDate: leaseAt, JournalEntryID: uuid.New(), JournalEntryYear: 2026, JournalEntryNumber: fmt.Sprintf("19%08d", i+1)})
	}
	return mrpBody(t, &r)
}

// TestLeaseModifyStubbed: the modification's form and list from a stub:
// the form at the contract's version, every field the screen checks
// itself, what is sent, the API's refusal on a field and in the screen's
// words, a person who may not modify; the list with its entry linked and
// a next page, the way to the form only on an active contract for a
// person who may; the run's payments on a page of their own.
func TestLeaseModifyStubbed(t *testing.T) {
	x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
	st := &stubbed{}
	_, b, token := stubStack(t, st)
	lease := ui.LeasePath(x.contract.String())
	modify, mods := lease+"/modify", lease+"/modifications"
	all := append([]string{permLeaseModify}, leaseAll...)
	reader := []string{permLeaseRead, permReadCompanies}
	list := answer(200, leaseModPage(t, x))
	over := leaseModOver(t, x, list)
	plus := func(extra map[string]http.HandlerFunc) map[string]http.HandlerFunc {
		out := map[string]http.HandlerFunc{}
		for k, h := range over {
			out[k] = h
		}
		for k, h := range extra {
			out[k] = h
		}
		return out
	}
	meDown := plus(map[string]http.HandlerFunc{"GET /v1/me": answer(503, problemJSON(503, "platform.unavailable"))})
	gone := plus(map[string]http.HandlerFunc{"GET /v1/lease-contracts/": answer(404, problemJSON(404, "platform.not_found"))})
	typed := url.Values{"if_match": {`"2"`}, "kind": {"modification"}, "effective_date": {"2026-07-01"}, "changes_from": {"2026-08-01"},
		"term_months": {"42"}, "payment_amount": {"900.00"}, "annual_discount_rate_percent": {"5.25"}, "reason": {"Extended by a year"}}
	change := func(kv ...string) url.Values {
		v := url.Values{}
		for k, vs := range typed {
			v[k] = vs
		}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	fieldRefused := answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"leases.revised_rate_required",`+
		`"errors":[{"field":"annual_discount_rate_percent","code":"x","message":"m"},{"field":"else","code":"x","message":"m"}]}`)
	for name, tc := range map[string]leaseCase{
		"form: fresh":            {path: modify, over: over, status: 200, holds: []string{"Modify the lease", "LC000001", "Remeasure and post"}},
		"form: barred":           {path: modify, over: over, perms: reader, status: 403, holds: []string{"You may not modify lease contracts."}},
		"form: no id":            {path: ui.LeasesPath + "/x/modify", status: 404},
		"form: none":             {path: modify, over: gone, status: 404},
		"form: who it is down":   {path: modify, over: meDown, status: 503},
		"modify: done":           {path: modify, over: over, form: typed, status: 303},
		"modify: no version":     {path: modify, over: over, form: url.Values{"kind": {"modification"}}, status: 400},
		"modify: barred":         {path: modify, over: over, perms: reader, form: typed, status: 403},
		"modify: no id":          {path: ui.LeasesPath + "/x/modify", form: typed, status: 404},
		"modify: none":           {path: modify, over: gone, form: typed, status: 404},
		"modify: who it is down": {path: modify, over: meDown, form: typed, status: 503},
		"modify: everything missing": {path: modify, over: over, form: url.Values{"if_match": {`"2"`}}, status: 422,
			holds: []string{"Choose the kind of change.", "Enter the effective date as year-month-day."}},
		"modify: everything wrong": {path: modify, over: over, form: change("kind", "ending", "effective_date", "1.7.", "changes_from", "x",
			"term_months", "601", "payment_amount", "a lot", "reason", " "), status: 422, holds: []string{"Enter a whole number of months from 1 to 600."}},
		"modify: refused on a field": {path: modify, over: plus(map[string]http.HandlerFunc{"POST /v1/lease-contracts/": fieldRefused}), form: typed,
			status: 422, holds: []string{"The lease was not modified", "This change needs the revised discount rate"}},
		"modify: refused": {path: modify, over: plus(map[string]http.HandlerFunc{"POST /v1/lease-contracts/": answer(409,
			problemJSON(409, "leases.modification_before_posted"))}), form: typed, status: 409, holds: []string{"A lease run has posted that interval already"}},
		"modify: the API down": {path: modify, over: plus(map[string]http.HandlerFunc{"POST /v1/lease-contracts/": answer(500,
			problemJSON(500, "platform.internal"))}), form: typed, status: 503},
		"list: a next page": {path: mods + "?done=modified", over: over, status: 200, holds: []string{"The lease is remeasured", "Extended by a year",
			"30 to 42", "100000077"}},
		"list: read only":      {path: mods, over: over, perms: reader, status: 200, holds: []string{"Extended by a year"}},
		"list: no id":          {path: ui.LeasesPath + "/x/modifications", status: 404},
		"list: none":           {path: mods, over: gone, status: 404},
		"list: who it is down": {path: mods, over: meDown, status: 503},
		"list: refused": {path: mods, over: leaseModOver(t, x, answer(403, problemJSON(403, "identity.permission_missing"))), status: 403,
			holds: []string{"The modifications could not be listed"}},
		"list: the API down": {path: mods, over: leaseModOver(t, x, answer(500, problemJSON(500, "platform.internal"))), status: 503},
		"run: payments, page 2": {path: ui.LeaseRunPath(x.run.String()) + "?payments_from=26", status: 200,
			over:  map[string]http.HandlerFunc{"GET /v1/lease-runs/": answer(200, leaseRunWithPayments(t, x))},
			holds: []string{"Payments posted to the lessors", "LP000030", "1900000030", "30,000.00"}},
	} {
		t.Run(name, func(t *testing.T) {
			perms := tc.perms
			if perms == nil {
				perms = all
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
				r = b.do(http.MethodPost, tc.path, v)
			}
			status(t, name, r, tc.status)
			if len(tc.holds) > 0 {
				holds(t, name, r.page(t).mainText(), tc.holds...)
			}
		})
	}

	st.routes = leaseRoutes(t, x, all, over)
	p := b.get(mods).page(t)
	if !linked(p, modify) || nextPageOf(p, 0) == "" {
		t.Error("the modifications: got no way to the form or no next page")
	}
	if got := field(formTo(b.get(modify).page(t), modify), "if_match"); got != `"2"` {
		t.Errorf("the form's If-Match: got %q, want the contract's ETag", got)
	}
	lp := b.get(lease).page(t)
	if !linked(lp, modify) || !linked(lp, mods) {
		t.Error("an active contract: got no link to its modification or its modifications")
	}
	var sent bodies
	st.routes["POST /v1/lease-contracts/"] = sent.answering(answer(201, leaseModJSON(t, x)))
	done := b.do(http.MethodPost, modify, func() url.Values {
		v := change()
		v.Set("csrf_token", token)
		v.Set("idempotency_key", uuid.NewString())
		return v
	}())
	if done.status != http.StatusSeeOther || done.location() != mods+"?done=modified" {
		t.Errorf("modified: got %d to %q, want the modifications", done.status, done.location())
	}
	holds(t, "what was sent", sent.last(), `"kind":"modification"`, `"effective_date":"2026-07-01"`, `"changes_from":"2026-08-01"`,
		`"term_months":42`, `"payment_amount":{"amount":"900.00","currency":"EUR"}`, `"annual_discount_rate_percent":"5.25"`, `"reason":"Extended by a year"`)

	st.routes = leaseRoutes(t, x, reader, over)
	if ro := b.get(mods).page(t); linked(ro, modify) {
		t.Error("a person who may not modify: got the way to the form")
	}
	st.routes = leaseRoutes(t, x, all, leaseModOver(t, x, list))
	st.routes["GET /v1/lease-contracts/"] = func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/modifications") {
			list(w, r)
			return
		}
		tagged(`"2"`, leaseContractJSON(t, x, "draft", 30))(w, r)
	}
	if dp := b.get(mods).page(t); linked(dp, modify) {
		t.Error("a draft: got the way to modify it")
	}
}
