package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"
)

// The tax screens against a stub (batch 117, lane tax): the fixture holds
// no tax registrations, returns or tax items, and the states of a return
// (approved, filed, an amendment withdrawn) take a second person and a
// closed year to reach, so the API's answers are the contract's examples,
// from a stub behind the real sign-in.

// cad is an amount in CAD, as the API gives it.
func cad(amount string) string { return fmt.Sprintf(`{"amount":%q,"currency":"CAD"}`, amount) }

// registrationsJSON is a page of registrations with a next page: a tax
// group's, ended, of a frequency and a status the workspace does not
// know, and a company's own, running.
func registrationsJSON(group, own, company uuid.UUID) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"items":[
		{"id":%q,"code":"FTA_VAT","legal_entity_id":%q,"company_code":"5000","group_members":[{"legal_entity_id":%q,"company_code":"5100"},
			{"legal_entity_id":%q,"company_code":"5200"}],"authority":"FTA","number_last4":"9003","return_type":"VAT201","frequency":"weekly",
			"first_period_start":"2026-01-01","last_period_end":"2026-09-30","status":"suspended"},
		{"id":%q,"code":"GSTHST","legal_entity_id":%q,"company_code":"3000","group_members":[],"authority":"CRA","number_last4":"0001",
			"return_type":"GST34","frequency":"quarterly","first_period_start":"2026-01-01","status":"active"}],"next_page_token":"r2"}`,
		group, u(), u(), u(), own, company)
}

// periodsJSON is a page of a registration's periods with a next page, up
// to its company's date in the time zone named.
func periodsJSON(reg uuid.UUID) string {
	return fmt.Sprintf(`{"registration_id":%q,"registration_code":"GSTHST","start_date_to":"2026-10-31","time_zone":"America/Toronto",
		"items":[{"start_date":"2026-07-01","end_date":"2026-09-30"},{"start_date":"2026-04-01","end_date":"2026-06-30"}],"next_page_token":"p2"}`, reg)
}

// draftJSON is a draft return: a selection box with a prior-period part,
// a box of a kind the workspace does not know, and prior-period items
// above the pack's threshold.
func draftJSON(reg uuid.UUID) string {
	return fmt.Sprintf(`{"registration_id":%q,"registration_code":"GSTHST","return_type":"GST34","return_name":"Stubbed return","period_start":"2026-07-01",
		"period_end":"2026-09-30","pack":{"country":"CA","version":"2026.6"},"currency":"CAD","item_count":2,
		"prior_period":{"item_count":1,"tax":%s,"threshold":%s,"above_threshold":true},
		"boxes":[{"code":"B1","label":"Stubbed sum","kind":"selection","amount":%s,"prior_period_amount":%s,"item_count":2},
			{"code":"B2","label":"Stubbed balance","kind":"lookup","amount":%s,"prior_period_amount":%s}]}`,
		reg, cad("-10.00"), cad("1000.00"), cad("60.00"), cad("10.00"), cad("-12345.67"), cad("0.00"))
}

// draftItemsJSON is a page of a box's tax items with a next page: one of
// the period, and a prior-period one of a direction the workspace does
// not know.
func draftItemsJSON(entry uuid.UUID) string {
	u := uuid.NewString
	item := func(number, taxDate, direction string, prior bool) string {
		return fmt.Sprintf(`{"fiscal_year":2026,"journal_entry_id":%q,"document_number":%q,"posting_date":"2026-11-01","header_text":"Billing","item_no":1,
			"legal_entity_id":%q,"company_code":"3000","tax_date":%q,"tax_code":"GO5","component":"gst","jurisdiction":"CA","direction":%q,
			"kind":"standard","account_key":"output","base":%s,"tax":%s,"recoverable":%s,"box_amount":%s,"prior_period":%t}`,
			entry, number, u(), taxDate, direction, cad("-1000.00"), cad("-50.00"), cad("0.00"), cad("50.00"), prior)
	}
	return `{"box":"B1","currency":"CAD","items":[` + item("100028", "2026-09-30", "output", false) + "," + item("100007", "2026-03-31", "sideways", true) +
		`],"next_page_token":"i2"}`
}

// taxReturnJSON is a prepared return of the registration in the status,
// with further fields (extra, a leading comma each): a selection box and
// a box computed from it.
func taxReturnJSON(id, reg uuid.UUID, kind, status, extra string) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-05T14:00:00Z","created_by":%q,"updated_at":"2026-10-15T09:30:00Z","registration_id":%q,
		"registration_code":"GSTHST","kind":%q,"period_start":"2026-07-01","period_end":"2026-09-30","status":%q,"return_type":"GST34",
		"return_name":"Stubbed return","pack":{"country":"CA","version":"2026.6"},"currency":"CAD","item_count":2,"items_hash":"9f2c1e0b5a7d",
		"prior_period":{"item_count":0,"tax":%s,"above_threshold":false},
		"boxes":[{"code":"B1","label":"Stubbed sum","kind":"selection","amount":%s,"prior_period_amount":%s,"corrected_amount":%s,"item_count":2},
			{"code":"B2","label":"Stubbed balance","kind":"expression","amount":%s,"prior_period_amount":%s,"corrected_amount":%s}],
		"approval_request_id":%q%s}`, id, u(), reg, kind, status, cad("0.00"), cad("60.00"), cad("10.00"), cad("61.00"), cad("60.00"), cad("10.00"),
		cad("61.00"), u(), extra)
}

// taxPerms are every permission the tax screens hide by, with those of
// the companies' names, the entries a tax item links and the approvals.
var taxPerms = []string{permReadRegistrations, permReadReturns, permPrepareReturns, permFileReturns, permReadCompanies, permReadEntries, permReadApprovals}

// offeredForm is the page's form posting to action, nil when it has
// none (page.form fails the test instead): what a lane's test asks to
// hold that an action is not offered.
func offeredForm(p page, action string) *html.Node {
	for _, f := range p.all("form", "") {
		if attrOf(f, "action") == action {
			return f
		}
	}
	return nil
}

// TestTaxStubbed: the registrations' list with a next page, a company
// named and one that is not, values the workspace does not know shown as
// they are and the number by its last characters alone; a registration
// with a page more of periods and of returns; a draft with its boxes,
// labels and amounts as the API gives them, a box's items with a page
// more, and its preparation; a prepared return approved, with both
// decisions at its ETag, and an amendment filed and withdrawn.
func TestTaxStubbed(t *testing.T) {
	t.Parallel()
	group, reg, company, entry, approved, amendment, amended, prepared := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	u := uuid.NewString
	done := fmt.Sprintf(`,"amends_id":%q,"approved_by":%q,"approved_at":"2026-10-06T10:00:00Z","filing":{"confirmation_number":"CRA-2026-1015-00042",
		"filed_on":"2026-10-15","recorded_by":%q,"recorded_at":"2026-10-15T09:30:00Z"},"decision":{"decided_by":%q,"decided_at":"2026-10-16T08:00:00Z",
		"comment":"Stubbed reason"}`, amended, u(), u(), u())
	registrations, returns := "GET /v1/tax-registrations/"+reg.String(), "/v1/tax-returns/"
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                              answer(200, meJSON(taxPerms...)),
		"GET /v1/principal-names":                                 answer(200, `{"items":[]}`),
		"GET /v1/legal-entities":                                  answer(200, `{"items":[`+companyJSON(company, "3000", "Maple Inc", "CA", "CAD")+`]}`),
		"GET /v1/tax-registrations":                               answer(200, registrationsJSON(group, reg, company)),
		registrations + "/periods":                                answer(200, periodsJSON(reg)),
		registrations + "/returns":                                answer(200, `{"items":[`+taxReturnJSON(prepared, reg, "correction", "on_hold", "")+`],"next_page_token":"t2"}`),
		registrations + "/draft-return":                           answer(200, draftJSON(reg)),
		registrations + "/draft-return/items":                     answer(200, draftItemsJSON(entry)),
		"POST /v1/tax-registrations/" + reg.String() + "/returns": answer(201, taxReturnJSON(prepared, reg, "original", "prepared", "")),
		"GET " + returns + approved.String(): func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"7"`)
			answer(200, taxReturnJSON(approved, reg, "original", "approved", ""))(w, r)
		},
		"GET " + returns + amendment.String(): answer(200, taxReturnJSON(amendment, reg, "amendment", "filed", done)),
		"GET " + returns + prepared.String():  answer(200, taxReturnJSON(prepared, reg, "original", "prepared", "")),
		"POST " + returns:                     answer(200, taxReturnJSON(approved, reg, "original", "filed", "")),
	}}
	_, b, token := stubStack(t, st)

	l := b.get("/tax?authority=CRA&legal_entity_id=" + company.String() + "&page=r1").page(t)
	holds(t, "the list", l.mainText(), "FTA_VAT 5000 5100 5200 FTA 9003 VAT201 weekly 2026-01-01 2026-09-30 suspended",
		"GSTHST 3000 Maple Inc – CRA 0001 GST34 Quarterly 2026-01-01 – Active")
	if more := nextPageOf(l, 0); more != "/tax?authority=CRA&legal_entity_id="+company.String()+"&page=r2" {
		t.Errorf("the list's next page: got %q", more)
	}
	if asked := st.queriesWith("authority", "CRA"); len(asked) != 1 || asked[0].Get("page_token") != "r1" || asked[0].Get("legal_entity_id") != company.String() {
		t.Errorf("the list's filters: got %v, want the authority, the company and the page asked of the API", asked)
	}

	rp := b.get(registrationPath(reg) + "?periods_page=p1&returns_page=t1").page(t)
	holds(t, "the registration", rp.mainText(), "Tax registration GSTHST", "Periods starting on or before 2026-10-31", "America/Toronto",
		"2026-07-01 2026-09-30 2026-04-01 2026-06-30", "2026-07-01 2026-09-30 correction on_hold GST34 Unknown 2026-10-05")
	links := map[string]bool{nextPageOf(rp, 0): true, nextPageOf(rp, 1): true}
	for _, want := range []string{registrationPath(reg) + "?periods_page=p2&returns_page=t1", registrationPath(reg) + "?periods_page=p1&returns_page=t2"} {
		if !links[want] {
			t.Errorf("next page link %q: not in %v", want, links)
		}
	}
	draft := registrationPath(reg) + "/draft?period_start=2026-07-01"
	if !strings.Contains(rp.raw, `href="`+draft+`"`) || !strings.Contains(rp.raw, `href="`+taxReturnPath(prepared)+`"`) {
		t.Errorf("the registration: no link to the period's draft %s or to its return", draft)
	}

	d := b.get(draft + "&box=B1&items_page=i1").page(t)
	holds(t, "the draft", d.mainText(), "Draft return GSTHST", "Return type GST34", "Stubbed return", "Country pack CA 2026.6", "Currency CAD",
		"Their tax (10.00) CAD", "Country pack's threshold 1,000.00 CAD", "Above the threshold Yes",
		"B1 Stubbed sum Sum of tax items 60.00 CAD 10.00 CAD 2", "B2 Stubbed balance lookup (12,345.67) CAD 0.00 CAD –",
		"Tax items of box B1", "100028 1 2026-09-30 2026-11-01 3000 GO5 gst Output (1,000.00) CAD (50.00) CAD 0.00 CAD 50.00 CAD No",
		"100007 1 2026-03-31 2026-11-01 3000 GO5 gst sideways", "Yes", "Prepare return")
	if strings.Contains(d.mainText(), "Total") {
		t.Error("the draft: got a total drawn, want the API's boxes alone")
	}
	if more := nextPageOf(d, 0); more != registrationPath(reg)+"/draft?box=B1&items_page=i2&period_start=2026-07-01#tax-items" {
		t.Errorf("the items' next page: got %q", more)
	}
	if asked := st.queriesWith("box", "B1"); len(asked) != 1 || asked[0].Get("page_token") != "i1" || asked[0].Get("period_start") != "2026-07-01" {
		t.Errorf("the box's items: got %v, want the box, the period and the page asked of the API", asked)
	}
	if !strings.Contains(d.raw, `href="`+registrationPath(reg)+`/draft?box=B1&amp;period_start=2026-07-01#tax-items"`) || !strings.Contains(d.raw, `href="`+entryPath(entry)+`"`) {
		t.Error("the draft: no link from the selection box to its items, or from an item to its entry")
	}
	if strings.Contains(d.raw, "box=B2") {
		t.Error("the draft: a box of an unknown kind links to items, want none")
	}

	form := d.form(registrationPath(reg) + "/prepare")
	r := b.do(http.MethodPost, registrationPath(reg)+"/prepare", url.Values{"csrf_token": {token}, "idempotency_key": {field(form, "idempotency_key")},
		"period_start": {field(form, "period_start")}, "kind": {"original"}})
	if r.status != http.StatusSeeOther || r.location() != taxReturnPath(prepared)+"?done=prepared" {
		t.Errorf("prepared: got %d to %q, want the return's page", r.status, r.location())
	}
	holds(t, "the prepared return", b.get(r.location()).page(t).mainText(), "The return is prepared and waits for its approval.", "Tax return GSTHST Prepared",
		"Withdraw return")

	a := b.get(taxReturnPath(approved)).page(t)
	holds(t, "the approved return", a.mainText(), "Tax return GSTHST Approved", "Kind Original", "Hash of the claimed items 9f2c1e0b5a7d",
		"B1 Stubbed sum Sum of tax items 60.00 CAD 10.00 CAD 61.00 CAD 2", "B2 Stubbed balance Computed from other boxes 60.00 CAD 10.00 CAD 61.00 CAD –",
		"Open the approval request", "Record as filed", "Withdraw return")
	for verb, fields := range map[string]url.Values{
		"file":     {"confirmation_number": {" CRA-1 "}, "filed_on": {"2026-10-15"}},
		"withdraw": {"comment": {"Prepared too early"}},
	} {
		f := offeredForm(a, taxReturnPath(approved)+"/"+verb)
		if f == nil || field(f, "if_match") != `"7"` {
			t.Fatalf("%s: no form at the return's ETag", verb)
		}
		fields.Set("csrf_token", token)
		fields.Set("if_match", field(f, "if_match"))
		fields.Set("idempotency_key", field(f, "idempotency_key"))
		r := b.do(http.MethodPost, taxReturnPath(approved)+"/"+verb, fields)
		want := map[string]string{"file": "filed", "withdraw": "withdrawn"}[verb]
		if r.status != http.StatusSeeOther || r.location() != taxReturnPath(approved)+"?done="+want {
			t.Errorf("%s: got %d to %q, want the return's page saying %s", verb, r.status, r.location(), want)
		}
	}
	holds(t, "filed", b.get(taxReturnPath(approved)+"?done=filed").page(t).mainText(), "The return is recorded as filed.")

	am := b.get(taxReturnPath(amendment)).page(t)
	holds(t, "the amendment", am.mainText(), "Tax return GSTHST Filed", "Kind Amendment", "Amends The filed return it corrects", "Approved on 2026-10-06",
		"Authority's confirmation number CRA-2026-1015-00042", "2026-10-15", "Withdrawal or rejection", "Stubbed reason")
	if !strings.Contains(am.raw, `href="`+taxReturnPath(amended)+`"`) {
		t.Error("the amendment: no link to the return it amends")
	}
	if n := len(am.all("form", "erp-action-form")); n != 0 {
		t.Errorf("the filed return: got %d decision forms, want none", n)
	}
}

// TestTaxAdvisory: a person who may read registrations alone sees a
// registration's periods without links to drafts and without its
// returns; one who may read returns alone gets no form on a draft or a
// return, no link to an entry or to the approval request.
func TestTaxAdvisory(t *testing.T) {
	t.Parallel()
	reg, ret := uuid.New(), uuid.New()
	routes := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":                answer(200, meJSON(perms...)),
			"GET /v1/principal-names":   answer(200, `{"items":[]}`),
			"GET /v1/tax-registrations": answer(200, `{"items":[]}`),
			"GET /v1/tax-registrations/" + reg.String() + "/periods":            answer(200, periodsJSON(reg)),
			"GET /v1/tax-registrations/" + reg.String() + "/draft-return":       answer(200, draftJSON(reg)),
			"GET /v1/tax-registrations/" + reg.String() + "/draft-return/items": answer(200, draftItemsJSON(uuid.New())),
			"GET /v1/tax-returns/": answer(200, taxReturnJSON(ret, reg, "original", "approved", "")),
		}
	}
	_, b, _ := stubStack(t, &stubbed{routes: routes(permReadRegistrations)})
	l := b.get("/tax").page(t)
	holds(t, "no registrations", l.mainText(), "No tax registrations to show")
	if len(l.all("select", "")) != 0 {
		t.Error("the list without the companies: offers a company filter")
	}
	rp := b.get(registrationPath(reg)).page(t)
	if strings.Contains(rp.raw, "/draft?") || strings.Contains(rp.mainText(), "Returns") {
		t.Error("a reader of registrations alone: got a draft's link or the returns, want neither")
	}
	_, b, _ = stubStack(t, &stubbed{routes: routes(permReadReturns)})
	d := b.get(registrationPath(reg) + "/draft?period_start=2026-07-01&box=B1").page(t)
	a := b.get(taxReturnPath(ret)).page(t)
	if n := len(d.all("form", "erp-action-form")) + len(a.all("form", "erp-action-form")); n != 0 {
		t.Errorf("a reader of returns alone: got %d forms, want none", n)
	}
	if strings.Contains(d.raw, "/journal/") || strings.Contains(a.raw, `href="/approvals/`) {
		t.Error("a reader of returns alone: got a link to an entry or to the approval request, want neither")
	}
	holds(t, "the return read", a.mainText(), "Tax return GSTHST Approved")
}

// TestTaxRefused: what the API refuses is said in the person's words, by
// its code, with the API's status: the list, the returns and a box's
// items in their place, a draft the API does not compute yet, a
// preparation and a decision with what was sent kept; a filter, a period
// or a field that is not valid is said before the API is asked; a form
// that is not the page's is refused; a registration or a return the API
// does not know is not found.
func TestTaxRefused(t *testing.T) {
	t.Parallel()
	reg, ret := uuid.New(), uuid.New()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	notFound := answer(404, problemJSON(404, "request.not_found"))
	periods, draft := "GET /v1/tax-registrations/"+reg.String()+"/periods", "GET /v1/tax-registrations/"+reg.String()+"/draft-return"
	base := func(more map[string]http.HandlerFunc) map[string]http.HandlerFunc {
		routes := map[string]http.HandlerFunc{
			"GET /v1/me":              answer(200, meJSON(taxPerms...)),
			"GET /v1/principal-names": answer(200, `{"items":[]}`),
			"GET /v1/legal-entities":  answer(500, problemJSON(500, "platform.internal")),
			periods:                   answer(200, periodsJSON(reg)),
			draft:                     answer(200, draftJSON(reg)),
			"GET /v1/tax-returns/":    answer(200, taxReturnJSON(ret, reg, "original", "approved", "")),
		}
		for k, v := range more {
			routes[k] = v
		}
		return routes
	}
	long := strings.Repeat("9", maxConfirmation+1)
	regPath, retPath := registrationPath(reg), taxReturnPath(ret)
	post := func(fields ...string) url.Values {
		v := url.Values{"if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}}
		for i := 0; i+1 < len(fields); i += 2 {
			v.Set(fields[i], fields[i+1])
		}
		return v
	}
	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		path   string
		form   url.Values // nil: a GET
		status int
		wants  []string
	}{
		"list: a company that is no id": {nil, "/tax?legal_entity_id=x", nil, 400, []string{"A filter in the address is not valid"}},
		"list: an authority too long":   {nil, "/tax?authority=" + strings.Repeat("A", maxAuthority+1), nil, 400, []string{"A filter in the address is not valid"}},
		"list: refused": {map[string]http.HandlerFunc{"GET /v1/tax-registrations": forbidden}, "/tax", nil, 403,
			[]string{"The tax registrations could not be shown", "You do not have the permission this needs."}},
		"registration: no id":     {nil, "/tax/registrations/x", nil, 404, nil},
		"registration: not found": {map[string]http.HandlerFunc{periods: notFound}, regPath, nil, 404, nil},
		"registration: refused": {map[string]http.HandlerFunc{periods: answer(409, problemJSON(409, "config.not_bootstrapped"))}, regPath, nil, 409,
			[]string{"The tax registration could not be shown", "config.not_bootstrapped", "Back to the tax registrations"}},
		"registration: returns refused": {map[string]http.HandlerFunc{"GET /v1/tax-registrations/" + reg.String() + "/returns": forbidden}, regPath, nil, 200,
			[]string{"2026-07-01 2026-09-30", "The returns could not be shown", "You do not have the permission this needs."}},
		"draft: no id":      {nil, "/tax/registrations/x/draft?period_start=2026-07-01", nil, 404, nil},
		"draft: no period":  {nil, regPath + "/draft", nil, 400, []string{"The address names no period."}},
		"draft: not a date": {nil, regPath + "/draft?period_start=July", nil, 400, []string{"The address names no period."}},
		"draft: not found":  {map[string]http.HandlerFunc{draft: notFound}, regPath + "/draft?period_start=2026-07-01", nil, 404, nil},
		"draft: not ended":  {map[string]http.HandlerFunc{draft: answer(409, problemJSON(409, "tax.period_not_ended"))}, regPath + "/draft?period_start=2026-10-01", nil, 200, []string{"This period has not ended yet", "computed once the period has ended"}},
		"draft: undefined":  {map[string]http.HandlerFunc{draft: answer(409, problemJSON(409, "tax.return_undefined"))}, regPath + "/draft?period_start=2026-10-01", nil, 409, []string{"The draft return could not be shown", "tax.return_undefined"}},
		"draft: not a period": {map[string]http.HandlerFunc{draft: answer(422, problemJSON(422, "tax.not_a_period"))}, regPath + "/draft?period_start=2026-07-02", nil, 422,
			[]string{"This day starts none of the registration's periods."}},
		"draft: a box that sums no items": {map[string]http.HandlerFunc{draft + "/items": answer(422, problemJSON(422, "tax.not_a_selection_box"))},
			regPath + "/draft?period_start=2026-07-01&box=B2", nil, 200, []string{"B1 Stubbed sum", "The box's tax items could not be shown", "This box lists no tax items"}},
		"prepare: no id":        {nil, "/tax/registrations/x/prepare", post(), 404, nil},
		"prepare: not the form": {nil, regPath + "/prepare", url.Values{"period_start": {"2026-07-01"}}, 400, []string{"Back to the tax registrations"}},
		"prepare: no period":    {nil, regPath + "/prepare", post("kind", "original"), 422, []string{"The address names no period."}},
		"prepare: refused": {map[string]http.HandlerFunc{"POST /v1/tax-registrations/": answer(409, problemJSON(409, "tax.fiscal_period_open"))}, regPath + "/prepare",
			post("period_start", "2026-07-01", "kind", "amendment"), 409,
			[]string{"The return was not prepared", "A fiscal period that overlaps the tax period is still open.", "B1 Stubbed sum", "Prepare return"}},
		"prepare: refused, and the draft too": {map[string]http.HandlerFunc{"POST /v1/tax-registrations/": answer(409, problemJSON(409, "tax.return_exists")),
			draft: answer(422, problemJSON(422, "tax.not_a_period"))}, regPath + "/prepare", post("period_start", "2026-07-01"), 409,
			[]string{"The period already has a return.", "This day starts none of the registration's periods."}},
		"return: no id":     {nil, "/tax/returns/x", nil, 404, nil},
		"return: not found": {map[string]http.HandlerFunc{"GET /v1/tax-returns/": notFound}, retPath, nil, 404, nil},
		"return: refused": {map[string]http.HandlerFunc{"GET /v1/tax-returns/": forbidden}, retPath, nil, 403,
			[]string{"The tax return could not be shown", "You do not have the permission this needs."}},
		"file: no id":        {nil, "/tax/returns/x/file", post(), 404, nil},
		"file: not the form": {nil, retPath + "/file", url.Values{"idempotency_key": {uuid.NewString()}}, 400, []string{"Back to the tax return"}},
		"file: nothing typed": {nil, retPath + "/file", post("confirmation_number", "  "), 422,
			[]string{"Enter the authority's confirmation number.", "Enter a date as year-month-day"}},
		"file: a number too long": {nil, retPath + "/file", post("confirmation_number", long, "filed_on", "2026-10-15"), 422,
			[]string{"Enter a confirmation number of at most 100 characters."}},
		"file: refused": {map[string]http.HandlerFunc{"POST /v1/tax-returns/": answer(422, problemJSON(422, "tax.invalid_filed_on"))}, retPath + "/file",
			post("confirmation_number", "CRA-1", "filed_on", "2026-09-30"), 422,
			[]string{"This was not done", "The filing's date must be after the period's end", "tax.invalid_filed_on"}},
		"withdraw: no reason": {nil, retPath + "/withdraw", post("comment", " "), 422, []string{"Enter the reason."}},
		"withdraw: the return changed": {map[string]http.HandlerFunc{"POST /v1/tax-returns/": answer(412, problemJSON(412, "request.version_mismatch"))},
			retPath + "/withdraw", post("comment", "Prepared too early"), 412, []string{"The return changed since this page was loaded."}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: base(tc.routes)})
			r := b.get(tc.path)
			if tc.form != nil {
				tc.form.Set("csrf_token", token)
				r = b.do(http.MethodPost, tc.path, tc.form)
			}
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.wants...)
		})
	}
}

// TestTaxKeepsWhatWasTyped: a decision that is not valid, or that the API
// refuses, is shown again with what the person typed, at the return's
// ETag and under a new idempotency key; a refused preparation keeps the
// kind chosen.
func TestTaxKeepsWhatWasTyped(t *testing.T) {
	t.Parallel()
	reg, ret := uuid.New(), uuid.New()
	_, b, token := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                  answer(200, meJSON(taxPerms...)),
		"GET /v1/principal-names":     answer(200, `{"items":[]}`),
		"GET /v1/tax-registrations/":  answer(200, draftJSON(reg)),
		"POST /v1/tax-registrations/": answer(409, problemJSON(409, "tax.nothing_to_amend")),
		"GET /v1/tax-returns/":        answer(200, taxReturnJSON(ret, reg, "original", "approved", "")),
		"POST /v1/tax-returns/":       answer(409, problemJSON(409, "tax.invalid_return_status")),
	}})
	key := uuid.NewString()
	filed := b.do(http.MethodPost, taxReturnPath(ret)+"/file", url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {key},
		"confirmation_number": {"CRA-77"}, "filed_on": {"2026-10-15"}})
	status(t, "the filing refused", filed, http.StatusConflict)
	f := filed.page(t).form(taxReturnPath(ret) + "/file")
	typed := map[string]string{}
	walk(f, func(n *html.Node) {
		if n.Data == "input" {
			typed[attrOf(n, "name")] = attrOf(n, "value")
		}
	})
	if typed["confirmation_number"] != "CRA-77" || typed["filed_on"] != "2026-10-15" {
		t.Errorf("the filing refused: got the fields %v, want what was typed", typed)
	}
	if typed["if_match"] != `"3"` || typed["idempotency_key"] == key || typed["idempotency_key"] == "" {
		t.Errorf("the filing refused: got If-Match %q and key %q, want the return's version and a new key", typed["if_match"], typed["idempotency_key"])
	}
	holds(t, "the filing refused", filed.page(t).mainText(), "The return's status does not allow this.")

	withdrawn := b.do(http.MethodPost, taxReturnPath(ret)+"/withdraw", url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {key},
		"comment": {"Prepared for the wrong period"}})
	status(t, "the withdrawal refused", withdrawn, http.StatusConflict)
	holds(t, "the withdrawal refused", text(withdrawn.page(t).form(taxReturnPath(ret)+"/withdraw")), "Prepared for the wrong period")

	prepared := b.do(http.MethodPost, registrationPath(reg)+"/prepare", url.Values{"csrf_token": {token}, "idempotency_key": {key},
		"period_start": {"2026-07-01"}, "kind": {"amendment"}})
	status(t, "the amendment refused", prepared, http.StatusConflict)
	holds(t, "the amendment refused", prepared.page(t).mainText(), "There is nothing to amend")
	chosen := ""
	walk(prepared.page(t).form(registrationPath(reg)+"/prepare"), func(n *html.Node) {
		if _, selected := attr(n, "selected"); n.Data == "option" && selected {
			chosen = attrOf(n, "value")
		}
	})
	if chosen != "amendment" {
		t.Errorf("the amendment refused: got the kind %q chosen, want the amendment", chosen)
	}
}

// TestTaxUnavailable: an API that cannot answer, limits the rate or fails
// makes a tax page unavailable, never a half page; its 401 signs the
// person in again, back to the page a form was sent from.
func TestTaxUnavailable(t *testing.T) {
	t.Parallel()
	reg, ret := uuid.New(), uuid.New()
	me := answer(200, meJSON(taxPerms...))
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	limited := answer(429, problemJSON(429, "request.rate_limited"))
	regs := "GET /v1/tax-registrations/" + reg.String()
	regPath, retPath := registrationPath(reg), taxReturnPath(ret)
	draft := regPath + "/draft?period_start=2026-07-01"
	who := func(more map[string]http.HandlerFunc) map[string]http.HandlerFunc {
		routes := map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/principal-names": answer(200, `{"items":[]}`)}
		for k, v := range more {
			routes[k] = v
		}
		return routes
	}
	for name, tc := range map[string]struct {
		routes   map[string]http.HandlerFunc
		method   string
		path     string
		status   int
		location string
	}{
		"list: who am I, 401":         {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, "/tax", http.StatusSeeOther, "return=%2Ftax"},
		"list: rate limited":          {who(map[string]http.HandlerFunc{"GET /v1/tax-registrations": limited}), http.MethodGet, "/tax", http.StatusServiceUnavailable, ""},
		"registration: who am I, 503": {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodGet, regPath, http.StatusServiceUnavailable, ""},
		"registration: unavailable":   {who(map[string]http.HandlerFunc{regs + "/periods": unavailable}), http.MethodGet, regPath, http.StatusServiceUnavailable, ""},
		"registration: returns 503": {who(map[string]http.HandlerFunc{regs + "/periods": answer(200, periodsJSON(reg)), regs + "/returns": unavailable}), http.MethodGet,
			regPath, http.StatusServiceUnavailable, ""},
		"draft: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, draft, http.StatusSeeOther, "period_start%3D2026-07-01"},
		"draft: unavailable":   {who(map[string]http.HandlerFunc{regs + "/draft-return": unavailable}), http.MethodGet, draft, http.StatusServiceUnavailable, ""},
		"draft: items rate limited": {who(map[string]http.HandlerFunc{regs + "/draft-return": answer(200, draftJSON(reg)), regs + "/draft-return/items": limited}),
			http.MethodGet, draft + "&box=B1", http.StatusServiceUnavailable, ""},
		"prepare: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, regPath + "/prepare", http.StatusOK,
			"return=%2Ftax%2Fregistrations%2F" + reg.String()},
		"prepare: unavailable": {who(map[string]http.HandlerFunc{"POST /v1/tax-registrations/": unavailable}), http.MethodPost, regPath + "/prepare",
			http.StatusServiceUnavailable, ""},
		"return: who am I, 401":   {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, retPath, http.StatusSeeOther, "return=%2Ftax%2Freturns%2F" + ret.String()},
		"return: unavailable":     {who(map[string]http.HandlerFunc{"GET /v1/tax-returns/": unavailable}), http.MethodGet, retPath, http.StatusServiceUnavailable, ""},
		"decision: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, retPath + "/file", http.StatusOK, "return=%2Ftax%2Freturns%2F" + ret.String()},
		"file: rate limited":      {who(map[string]http.HandlerFunc{"POST /v1/tax-returns/": limited}), http.MethodPost, retPath + "/file", http.StatusServiceUnavailable, ""},
		"withdraw: unavailable":   {who(map[string]http.HandlerFunc{"POST /v1/tax-returns/": unavailable}), http.MethodPost, retPath + "/withdraw", http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
					"period_start": {"2026-07-01"}, "confirmation_number": {"CRA-1"}, "filed_on": {"2026-10-15"}, "comment": {"Prepared too early"}})
			}
			if r.status != tc.status || !strings.HasSuffix(r.next(t), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.next(t), tc.status, tc.location)
			}
		})
	}
}
