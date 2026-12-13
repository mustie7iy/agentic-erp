package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestCostPlanLinesStubbed: the lines of the first company in its year
// today, with their next page and the ways to plan; a center's, a profit
// center's and an account's code typed are listed by their ids, a batch
// with the way back to every line; a code no center has is said beside
// its field and nothing is listed; a version or batch that is no id, a
// year that is none, refused before the API is asked; no company; the
// lines refused or down; a reader offered no way to plan.
func TestCostPlanLinesStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	batch := cs.batch.ID.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the lines": {"/plan-lines", http.StatusOK, []string{"1000 Admin", "PC1 Retail", "610000 Office", "(500.00)", "PLAN", "page=l2",
			`href="/plan-lines/new?legal_entity_id=` + cs.company.String(), `href="/plan-lines/upload?`, `value="2026"`}},
		"filtered": {"/plan-lines?cost_center=1000&profit_center=pc1&account=610000&plan_category_id=" + cs.open.String() + "&plan_batch_id=" + batch +
			"&done=applied", http.StatusOK, []string{"The batch was applied", "Show every line"}},
		"unknown":   {"/plan-lines?cost_center=9999", http.StatusOK, []string{"Nothing is listed for these filters"}},
		"bad ids":   {"/plan-lines?plan_category_id=x&plan_batch_id=y", http.StatusBadRequest, []string{"A version or batch in the address is not valid."}},
		"bad batch": {"/plan-lines?plan_batch_id=y", http.StatusBadRequest, []string{"Nothing is listed for these filters"}},
		"bad year":  {"/plan-lines?fiscal_year=x", http.StatusBadRequest, []string{"Nothing is listed for these filters"}},
	})
	for key, want := range map[string]string{"cost_center_id": cs.center.String(), "profit_center_id": cs.profit.String(), "account_id": cs.account.String(),
		"plan_batch_id": batch} {
		if !cs.queried(key, want) {
			t.Errorf("filtered: got no %s, want %s", key, want)
		}
	}
	cs.perms.Store([]string{"controlling.plan.read", permReadCompanies})
	if p := b.get("/plan-lines").page(t); strings.Contains(p.raw, "/plan-lines/new") {
		t.Error("a reader: got the way to plan lines, want none")
	}
	cs.down.Store("GET /v1/legal-entities")
	holds(t, "no company", b.get("/plan-lines").page(t).mainText(), "There is no company to plan in")
	cs.down.Store("GET /v1/plan-lines")
	status(t, "down", b.get("/plan-lines"), http.StatusServiceUnavailable)
	cs.down.Store("")
	cs.st.routes["GET /v1/plan-lines"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/plan-lines")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The plan lines cannot be shown")
}

// TestCostPlanBatchStubbed: the form asks for the company first, then
// plans in its currency with its accounts and cost centers suggested;
// another line is added on asking; the lines' codes are sent as ids with
// the periods and amounts typed, and the batch's key once: the form sent
// again sends the same key, the API's replay says nothing changed; what
// is wrong is said on its line before the API is asked; the API's
// refusal on the line it names; a key reused with other lines takes a
// new key; no company to plan in; a person who may not plan is told so
// with 403 and no write.
func TestCostPlanBatchStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	const path = "/plan-lines/new"
	company := cs.company.String()
	form := path + "?legal_entity_id=" + company + "&plan_category_id=" + cs.open.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"choose":  {path, http.StatusOK, []string{"Choose the company first", "Acme GmbH"}},
		"company": {form, http.StatusOK, []string{"Amounts are in EUR", `value="2026"`, `value="610000"`, `value="1000"`, "Acme GmbH"}},
	})
	page := b.get(form).page(t)
	sent := formValues(formTo(page, path))
	lines := url.Values{"line_cost_center": {"1000", "", ""}, "line_profit_center": {"", "pc1", ""}, "line_account": {"610000", "610000", ""},
		"line_period": {"1", "2", ""}, "line_amount": {"1200.50", "-3", ""}}
	for k, v := range lines {
		sent[k] = v
	}
	r := b.do(http.MethodPost, path, sent)
	status(t, "applied", r, http.StatusSeeOther)
	if !strings.Contains(r.location(), "done=applied") || !strings.Contains(r.location(), "plan_batch_id="+cs.batch.ID.String()) {
		t.Errorf("applied: got %q, want the batch's lines saying so", r.location())
	}
	first, key := cs.sent("applyPlanBatch")
	for _, want := range []string{`"cost_center_id":"` + cs.center.String(), `"profit_center_id":"` + cs.profit.String(), `"amount":"1200.50"`,
		`"currency":"EUR"`, `"fiscal_period":2`, `"batch_key":"` + sent.Get("batch_key")} {
		if !strings.Contains(first, want) {
			t.Errorf("applied: got %s, want %s in it", first, want)
		}
	}
	replayed := cs.batch
	replayed.Replayed = true
	cs.answerWith("applyPlanBatch", answerOf(t, &replayed))
	r = b.do(http.MethodPost, path, sent)
	if !strings.Contains(r.location(), "done=replayed") {
		t.Errorf("resubmit: got %q, want the batch replayed", r.location())
	}
	if again, k := cs.sent("applyPlanBatch"); again != first || k != key {
		t.Errorf("resubmit: got %s with key %q, want the same batch and key as %s", again, k, first)
	}
	checkCostPlanBatchRefusals(t, cs, b, sent)
}

// checkCostPlanBatchRefusals: the batch form's refusals, before and by
// the API, and its 403.
func checkCostPlanBatchRefusals(t *testing.T, cs *costPlanStub, b *browser, sent url.Values) {
	t.Helper()
	const path = "/plan-lines/new"
	post := func(change url.Values) response {
		v := url.Values{}
		for k, x := range sent {
			v[k] = x
		}
		for k, x := range change {
			v[k] = x
		}
		return b.do(http.MethodPost, path, v)
	}
	r := post(url.Values{"op": {"add"}})
	status(t, "add", r, http.StatusOK)
	if p := r.page(t); !strings.Contains(p.raw, `id="costplan-line-3-line_account"`) {
		t.Error("add: got no third line, want one more")
	}
	r = post(url.Values{"line_cost_center": {"1000", "x!"}, "line_profit_center": {"PC1", ""}, "line_account": {"999999", ""}, "line_period": {"17", "1"},
		"line_amount": {"x", "1"}, "fiscal_year": {"x"}, "plan_category_id": {""}, "batch_key": {" "}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	holds(t, "wrong", r.page(t).mainText(), "A line plans a cost center or a profit center, not both.", "Type a period from 1 to 16.",
		"Choose the plan version.", "Enter the account's number.")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got != sent.Get("idempotency_key") {
		t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, sent.Get("idempotency_key"))
	}
	r = post(url.Values{"line_account": {"999999", "610000"}, "line_cost_center": {"9999", ""}, "line_profit_center": {"", "NONE"}})
	status(t, "unknown", r, http.StatusUnprocessableEntity)
	holds(t, "unknown", r.page(t).mainText(), "No account of the company's chart has this number.", "The company has no cost center with this code.",
		"The company has no profit center with this code.")
	many := url.Values{}
	for _, name := range []string{"line_account", "line_period", "line_amount"} {
		many[name] = strings.Split(strings.Repeat("1,", costPlanMaxLines+1), ",")[:costPlanMaxLines+1]
	}
	many["line_cost_center"], many["line_profit_center"] = nil, nil
	r = post(many)
	status(t, "too many", r, http.StatusUnprocessableEntity)
	holds(t, "too many", r.page(t).mainText(), "The form takes at most 100 lines")
	r = post(url.Values{"line_account": {""}, "line_cost_center": {""}, "line_profit_center": {""}, "line_period": {""}, "line_amount": {""}})
	status(t, "no line", r, http.StatusUnprocessableEntity)
	holds(t, "no line", r.page(t).mainText(), "Type at least one line.")
	status(t, "other company", post(url.Values{"legal_entity_id": {uuid.NewString()}}), http.StatusUnprocessableEntity)
	cs.answerWith("applyPlanBatch", answer(422, `{"type":"about:blank","title":"x","status":422,"code":"controlling.plan_batch_invalid",
		"errors":[{"field":"lines[1].account_id","code":"not_plannable","message":"x"},{"field":"fiscal_year","code":"closed","message":"x"},
		{"field":"plan_category_id","code":"gone","message":"x"},{"field":"lines[0].other","code":"x","message":"x"}]}`))
	r = post(nil)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The batch was not applied", "Refused by the ERP (not_plannable).", "Refused by the ERP (closed).")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got == sent.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, sent.Get("idempotency_key"))
	}
	cs.answerWith("applyPlanBatch", answer(409, problemJSON(409, "controlling.plan_batch_reused")))
	r = post(nil)
	status(t, "reused", r, http.StatusConflict)
	if p := r.page(t); field(formTo(p, path), "batch_key") == sent.Get("batch_key") {
		t.Error("reused: got the same batch key, want a new one")
	}
	cs.answerWith("applyPlanBatch", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", post(nil), http.StatusServiceUnavailable)
	status(t, "no key", post(url.Values{"idempotency_key": {"x"}}), http.StatusBadRequest)
	cs.down.Store("GET /v1/legal-entities")
	holds(t, "no company", b.get(path).page(t).mainText(), "There is no company to plan in")
	cs.down.Store("")
	cs.perms.Store([]string{"controlling.plan.read"})
	writes := cs.writes.Load()
	status(t, "barred", b.get(path), http.StatusForbidden)
	status(t, "barred post", post(nil), http.StatusForbidden)
	if cs.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// costPlanUpload posts the file form drawn at page with the fields
// changed and the file (none for nil).
func costPlanUpload(b *browser, page string, file []byte, change url.Values) response {
	b.s.t.Helper()
	const path = "/plan-lines/upload"
	v := formValues(formTo(b.get(page).page(b.s.t), path))
	for k, x := range change {
		v[k] = x
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, xs := range v {
		for _, x := range xs {
			_ = w.WriteField(k, x) // into memory
		}
	}
	if file != nil {
		part, _ := w.CreateFormFile("file", "plan.csv") // into memory
		_, _ = part.Write(file)
	}
	_ = w.Close()
	return b.raw(http.MethodPost, path, &body, w.FormDataContentType())
}

// TestCostPlanUploadStubbed: the file is sent whole with the version,
// company, year and the batch's key, and leads to the lines it wrote; no
// file, a file above the API's size, or no version are said before the
// API is asked; the rows the API refuses are listed by line and column,
// a reused key replaced; a person who may not plan is told so with 403
// and no write.
func TestCostPlanUploadStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	page := "/plan-lines/upload?plan_category_id=" + cs.open.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{"the form": {page, http.StatusOK, []string{"Load plan lines from a file", `value="2026"`, "PLAN Budget"}}})
	csv := []byte("fiscal_period,account,amount,currency\n1,610000,100.00,EUR\n")
	r := costPlanUpload(b, page, csv, nil)
	status(t, "uploaded", r, http.StatusSeeOther)
	if !strings.Contains(r.location(), "done=uploaded") {
		t.Errorf("uploaded: got %q, want the batch's lines saying so", r.location())
	}
	if body, key := cs.sent("uploadPlanLines"); !strings.Contains(body, "1,610000,100.00,EUR") || !strings.Contains(body, "web-") || key == "" {
		t.Errorf("uploaded: got %s with key %q, want the file, the batch's key and a key", body, key)
	}
	key := uuid.NewString()
	r = costPlanUpload(b, page, nil, url.Values{"plan_category_id": {""}, "legal_entity_id": {"x"}, "fiscal_year": {""}, "batch_key": {""},
		"idempotency_key": {key}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	holds(t, "wrong", r.page(t).mainText(), "Choose the CSV file.", "Choose the plan version.", "Choose a company.")
	if got := field(formTo(r.page(t), "/plan-lines/upload"), "idempotency_key"); got != key {
		t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	r = costPlanUpload(b, page, bytes.Repeat([]byte("x"), costPlanMaxFile+1), nil)
	status(t, "large", r, http.StatusUnprocessableEntity)
	holds(t, "large", r.page(t).mainText(), "The file is larger than 1 MB.")
	cs.answerWith("uploadPlanLines", answer(422, `{"type":"about:blank","title":"x","status":422,"code":"controlling.plan_upload_invalid",
		"errors":[{"field":"rows[3].account","code":"unknown","message":"x"},{"field":"rows[2].amount","code":"invalid","message":"x"},
		{"field":"rows[2].account","code":"unknown","message":"x"},{"field":"file","code":"no_header","message":"x"}]}`))
	r = costPlanUpload(b, page, csv, url.Values{"idempotency_key": {key}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), "/plan-lines/upload"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	holds(t, "refused", r.page(t).mainText(), "The file was not loaded", "2 account unknown 2 amount invalid 3 account unknown",
		"Refused by the ERP (no_header).")
	cs.answerWith("uploadPlanLines", answer(409, problemJSON(409, "controlling.plan_batch_reused")))
	r = costPlanUpload(b, page, csv, nil)
	status(t, "reused", r, http.StatusConflict)
	holds(t, "reused", r.page(t).mainText(), "The form now has a new key")
	cs.answerWith("uploadPlanLines", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanUpload(b, page, csv, nil), http.StatusServiceUnavailable)
	status(t, "no key", costPlanUpload(b, page, csv, url.Values{"idempotency_key": {""}}), http.StatusBadRequest)
	cs.perms.Store([]string{"controlling.plan.read"})
	writes := cs.writes.Load()
	status(t, "barred", b.get(page), http.StatusForbidden)
	if cs.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestCostPlanEdgesStubbed: the pages when the person cannot be read
// fail; a company that is no id is said on its field; versions that
// cannot be listed are not offered; cost centers that cannot be listed
// are not suggested.
func TestCostPlanEdgesStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	cs.down.Store("GET /v1/plan-categories")
	if p := b.get("/plan-lines").page(t); strings.Contains(p.raw, `id="costplan-lines-version"`) {
		t.Error("versions down: got the version filter, want none")
	}
	cs.down.Store("GET /v1/cost-centers")
	if p := b.get("/plan-lines/new?legal_entity_id=" + cs.company.String()).page(t); strings.Contains(p.raw, `<datalist id="costplan-centers"><option`) {
		t.Error("centers down: got cost centers suggested, want none")
	}
	cs.down.Store("")
	r := b.get("/plan-lines?legal_entity_id=x")
	status(t, "company no id", r, http.StatusBadRequest)
	holds(t, "company no id", r.page(t).mainText(), "Choose a company.")
	token := b.csrf()
	cs.down.Store("GET /v1/me")
	for _, path := range []string{"/plan-categories", "/plan-categories/" + cs.open.String(), "/plan-categories/" + cs.open.String() + "/copy",
		"/plan-lines", "/plan-lines/new", "/plan-lines/upload"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
	for _, path := range []string{"/plan-categories/new", "/plan-lines/new"} {
		status(t, path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}), http.StatusServiceUnavailable)
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("csrf_token", token)                 // into memory
	_ = w.WriteField("idempotency_key", uuid.NewString()) // into memory
	_ = w.Close()
	status(t, "upload", b.raw(http.MethodPost, "/plan-lines/upload", &body, w.FormDataContentType()), http.StatusServiceUnavailable)
}
