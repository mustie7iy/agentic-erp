package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// allocRefused is a refusal of the code naming the fields.
func allocRefused(status int, code string, fields ...string) http.HandlerFunc {
	items := make([]string, 0, len(fields))
	for _, f := range fields {
		items = append(items, fmt.Sprintf(`{"field":%q,"code":"invalid","message":"x"}`, f))
	}
	return answer(status, fmt.Sprintf(`{"type":"about:blank","title":"Stubbed","status":%d,"code":%q,"errors":[%s]}`, status, code,
		strings.Join(items, ",")))
}

// sentKeyKept checks that the page's form carries the key the person
// sent (refused by the workspace's own checks) or a fresh one (refused by
// the API, which would answer the same key with its first answer).
func sentKeyKept(t *testing.T, what string, r response, action, sent string, kept bool) {
	t.Helper()
	got := formKeyOf(t, r, action)
	if kept && got != sent {
		t.Errorf("%s: got the key %q, want the one sent, %q", what, got, sent)
	}
	if !kept && (got == sent || got == "") {
		t.Errorf("%s: got the key %q, want a fresh one", what, got)
	}
}

// TestAllocCycleFormStubbed: the form of the person's only company with
// its centers, accounts and key figures suggested; a line asked for; what
// is typed wrong refused beside its field with the key kept and nothing
// sent; codes no center or account has refused so; the cycle sent with
// its ids, shares and currency, then its page; the API's refusal said
// beside the fields and lines it names with a fresh key; a company not
// the person's asked for again; the API down failing the page.
func TestAllocCycleFormStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	const action = "/allocation-cycles/new"
	company := as.company.String()
	r := b.get(action)
	status(t, "the form", r, http.StatusOK)
	holds(t, "the form", r.page(t).raw, "EUR", `value="1000"`, "699000 Assessments", "EMPL Employees", `value="`+company+`"`)
	send := func(key string, pairs ...string) response {
		return b.do(http.MethodPost, action, allocForm(token, key, append([]string{"legal_entity_id", company}, pairs...)...))
	}
	r = send(uuid.NewString(), "op", "add", "receiver", "2000", "receiver", "", "receiver", "")
	status(t, "a line", r, http.StatusOK)
	if got := strings.Count(r.page(t).raw, `name="receiver"`); got != 4 {
		t.Errorf("a line: got %d lines, want 4", got)
	}
	key := uuid.NewString()
	full := make([]string, 0, 200)
	for range 100 {
		full = append(full, "receiver", "")
	}
	if got := strings.Count(send(uuid.NewString(), append([]string{"op", "add"}, full...)...).page(t).raw, `name="receiver"`); got != 100 {
		t.Errorf("a line too many: got %d lines, want 100", got)
	}
	r = send(key, "receiver", "", "percentage", "")
	status(t, "nothing typed", r, http.StatusUnprocessableEntity)
	holds(t, "nothing typed", r.page(t).mainText(), "Enter a code.", "Enter a name.", "Choose a kind.", "Enter the sender", "Enter at least one receiver.")
	sentKeyKept(t, "nothing typed", r, action, key, true)
	r = send(key, "code", "a b", "name", strings.Repeat("n", 101), "kind", "distribution", "sender", "1000", "receiver", "", "percentage", "0",
		"amount", "-1", "receiver", "2000", "percentage", "101", "amount", "x")
	status(t, "typed wrong", r, http.StatusUnprocessableEntity)
	holds(t, "typed wrong", r.page(t).mainText(), "A code has up to 12", "at most 100 characters", "Enter the receiver", "A percentage is above 0", "An amount is a number above zero")
	r = send(key, "code", "C1", "name", "N", "kind", "assessment", "sender", "9999", "receiver", "8888", "assessment_account", "111111",
		"basis_accounts", "222222")
	status(t, "unknown", r, http.StatusUnprocessableEntity)
	holds(t, "unknown", r.page(t).mainText(), "no cost center of this code", "no account of this number")
	r = send(key, "code", "C1", "name", "N", "kind", "assessment", "sender", "1000", "receiver", "2000", "statistical_key_figure_id", "x")
	status(t, "a key figure no id", r, http.StatusUnprocessableEntity)
	holds(t, "a key figure no id", r.page(t).mainText(), "Choose one of the key figures offered.")
	if n := as.writes("createAllocationCycle"); n != 0 {
		t.Fatalf("typed wrong: got %d writes, want none", n)
	}
	r = send(key, "code", "new", "name", "New", "kind", "assessment", "share_basis", "fixed_amounts", "sender", "1000", "assessment_account", "699000",
		"basis_accounts", " 699000 ", "basis_accounts", "", "basis_accounts", "699000", "statistical_key_figure_id", as.key.String(), "receiver", "2000", "percentage", "60.5", "amount", "1000")
	status(t, "created", r, http.StatusSeeOther)
	if got, want := r.location(), "/allocation-cycles/"+as.cycle.String()+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	sent, _ := as.last("createAllocationCycle")
	if sent.key != key {
		t.Errorf("created: sent the key %q, want the form's, %q", sent.key, key)
	}
	holds(t, "created", sent.body, `"code":"NEW"`, `"kind":"assessment"`, `"share_basis":"fixed_amounts"`, as.admin.String(), as.sales.String(),
		as.account.String(), as.key.String(), `"percentage":"60.5"`, `"currency":"EUR"`)
	as.answerWith("createAllocationCycle", allocRefused(422, "controlling.allocation_cycle_invalid", "code", "receivers[0].percentage",
		"receivers[5].amount", "receivers[0].unknown", "segments[0].x", "elsewhere"))
	r = send(key, "code", "C1", "name", "N", "kind", "distribution", "sender", "1000", "receiver", "2000", "percentage", "50")
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The cycle was not created", "The cycle is not valid")
	sentKeyKept(t, "refused", r, action, key, false)
	as.answerWith("createAllocationCycle", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", send(key, "code", "C1", "name", "N", "kind", "distribution", "sender", "1000", "receiver", "2000"), http.StatusServiceUnavailable)
	r = b.do(http.MethodPost, action, allocForm(token, key, "legal_entity_id", uuid.NewString()))
	status(t, "not the person's company", r, http.StatusUnprocessableEntity)
	as.down.Store("GET /v1/legal-entities")
	holds(t, "no company", b.get(action).page(t).mainText(), "No company to choose")
}

// TestAllocRunFormStubbed: the run's form with the company's year and the
// cycle's ETag; a period typed wrong refused with the key kept and nothing
// sent; the run sent with its period, If-Match and key, then the run's
// page, or the cycle's saying nothing was posted; the API's refusal
// explained with a fresh key; the API down or the cycle not found.
func TestAllocRunFormStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	action := "/allocation-cycles/" + as.cycle.String() + "/run"
	r := b.get(action)
	status(t, "the form", r, http.StatusOK)
	holds(t, "the form", r.page(t).raw, "Run and post", `value="2026"`, `value="&#34;3&#34;"`, "SHARED")
	send := func(key, year, period string) response {
		return b.do(http.MethodPost, action, allocForm(token, key, "if_match", `"3"`, "fiscal_year", year, "period", period))
	}
	key := uuid.NewString()
	r = send(key, "20x6", "")
	status(t, "typed wrong", r, http.StatusUnprocessableEntity)
	holds(t, "typed wrong", r.page(t).mainText(), "A fiscal year is a year", "Enter the period.")
	sentKeyKept(t, "typed wrong", r, action, key, true)
	if n := as.writes("runAllocationCycle"); n != 0 {
		t.Fatalf("typed wrong: got %d writes, want none", n)
	}
	r = send(key, "2026", "11")
	status(t, "posted", r, http.StatusSeeOther)
	if got, want := r.location(), "/allocation-runs/"+as.run.String()+"?done=posted"; got != want {
		t.Errorf("posted: got %q, want %q", got, want)
	}
	sent, _ := as.last("runAllocationCycle")
	if sent.key != key || sent.ifMatch != `"3"` || sent.body != `{"fiscal_year":2026,"fiscal_period":11}` {
		t.Errorf("posted: sent %+v, want the form's key, If-Match \"3\" and 2026/11", sent)
	}
	as.answerWith("runAllocationCycle", answer(200, `{"allocation_cycle_id":"`+as.cycle.String()+`","allocation_cycle_code":"SHARED",
		"allocation_cycle_name":"S","legal_entity_id":"`+as.company.String()+`","fiscal_year":2026,"fiscal_period":10,"posted":false}`))
	r = send(uuid.NewString(), "2026", "10")
	if got, want := r.location(), "/allocation-cycles/"+as.cycle.String()+"?done=nothing&fiscal_year=2026&period=10"; got != want {
		t.Errorf("nothing posted: got %q, want %q", got, want)
	}
	as.answerWith("runAllocationCycle", allocRefused(409, "controlling.allocation_run_exists"))
	r = send(key, "2026", "11")
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The cycle was not run", "already run for this period")
	sentKeyKept(t, "refused", r, action, key, false)
	as.answerWith("runAllocationCycle", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", send(key, "2026", "11"), http.StatusServiceUnavailable)
	other := "/allocation-cycles/" + uuid.NewString() + "/run"
	status(t, "not found", b.do(http.MethodPost, other, allocForm(token, key, "if_match", `"3"`)), http.StatusNotFound)
	status(t, "not found", b.get(other), http.StatusNotFound)
}

// TestAllocRunStubbed: a run's page with its facts, entry, receivers and
// the form that reverses it; a reversed run with its reversal and no form;
// a reader told why there is none, and so when the cycle cannot be read;
// the reversal sent with the cycle's ETag and its key, then the page says
// so; its refusal explained on the page; a run not found, refused or the
// API down.
func TestAllocRunStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	path := "/allocation-runs/" + as.run.String()
	checkAllocPages(t, b, map[string]allocCheck{
		"in force": {path + "?done=posted", http.StatusOK, []string{"The cycle was run and its entry posted.", "SHARED", "1,234.56", "100000043",
			"Carla", "2000", "100.00", `action="` + path + `/reverse"`, `href="/journal/entries/`, `href="/allocation-cycles/` + as.cycle.String(),
			`href="/cost-centers/`}},
		"reversed":  {"/allocation-runs/" + as.reversed.String(), http.StatusOK, []string{"Its reversal", "100000050", "Reversed"}},
		"not found": {"/allocation-runs/" + uuid.New().String(), http.StatusNotFound, nil},
	})
	if p := b.get("/allocation-runs/" + as.reversed.String()).page(t); strings.Contains(p.raw, "/reverse") {
		t.Error("reversed: got the form to reverse it, want none")
	}
	as.perms.Store([]string{permAllocRead})
	p := b.get(path).page(t)
	holds(t, "a reader", p.mainText(), "Reversing a run needs the permission")
	if strings.Contains(p.raw, "/reverse") || strings.Contains(p.raw, `href="/journal/entries/`) {
		t.Error("a reader: got the reversal or the entry, want neither")
	}
	as.perms.Store(allocPerms)
	as.down.Store("GET /v1/allocation-cycles/")
	holds(t, "the cycle unread", b.get(path).page(t).mainText(), "could not be read")
	as.down.Store("GET /v1/allocation-runs/")
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
	as.down.Store("")
	key := uuid.NewString()
	reverse := func() response {
		return b.do(http.MethodPost, path+"/reverse", allocForm(token, key, "if_match", `"3"`))
	}
	r := reverse()
	status(t, "reversed", r, http.StatusSeeOther)
	if got, want := r.location(), path+"?done=reversed"; got != want {
		t.Errorf("reversed: got %q, want %q", got, want)
	}
	if sent, _ := as.last("reverseAllocationRun"); sent.key != key || sent.ifMatch != `"3"` {
		t.Errorf("reversed: sent %+v, want the form's key and If-Match \"3\"", sent)
	}
	as.answerWith("reverseAllocationRun", allocRefused(409, "controlling.allocation_run_reversed"))
	r = reverse()
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The run was not reversed", "The run was already reversed.")
	sentKeyKept(t, "refused", r, path+"/reverse", key, false)
	as.answerWith("reverseAllocationRun", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "reverse down", reverse(), http.StatusServiceUnavailable)
	as.st.routes["GET /v1/allocation-runs/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "Back to the allocation runs")
}

// TestAllocKeyStubbed: a key figure's page asking for a period, in the
// company's year; its values in a period with the API's total and next
// page; a period typed wrong said on its field; the values refused in
// their place or the API down; a reader not offered to post; one not
// found or refused.
func TestAllocKeyStubbed(t *testing.T) {
	as, b, _ := newAllocStub(t)
	path := "/key-figures/" + as.key.String()
	checkAllocPages(t, b, map[string]allocCheck{
		"no period": {path, http.StatusOK, []string{"EMPL", "Employees", "Acme GmbH", "Choose a fiscal year and period", `value="2026"`,
			`href="` + path + `/post"`, "Show its audit history"}},
		"a period": {path + "?fiscal_year=2026&period=11&done=posted&page=v1", http.StatusOK, []string{"The values were posted.", "2000", "3.5",
			`page=v2`}},
		"typed wrong": {path + "?fiscal_year=2026&period=x", http.StatusBadRequest, []string{"A period is a whole number"}},
		"not found":   {"/key-figures/" + uuid.New().String(), http.StatusNotFound, nil},
	})
	values := "GET /v1/statistical-key-figures/" + as.key.String() + "/values"
	as.down.Store(values)
	status(t, "values down", b.get(path+"?fiscal_year=2026&period=11"), http.StatusServiceUnavailable)
	as.down.Store("")
	as.st.routes[values] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "values refused", b.get(path+"?fiscal_year=2026&period=11").page(t).mainText(), "The values could not be shown")
	as.perms.Store([]string{permAllocKeyRead})
	if p := b.get(path).page(t); strings.Contains(p.raw, `href="`+path+`/post"`) {
		t.Error("a reader: got the way to post values, want none")
	}
	as.perms.Store(allocPerms)
	as.st.routes["GET /v1/statistical-key-figures/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "Back to the statistical key figures")
}

// TestAllocKeyFormStubbed: the form with the company the address names;
// what is typed wrong refused with the key kept and nothing sent; the key
// figure sent in capitals, then its page; the API's refusal said beside
// the field it names with a fresh key; the API down.
func TestAllocKeyFormStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	const action = "/key-figures/new"
	company := as.company.String()
	holds(t, "the form", b.get(action+"?legal_entity_id="+company).page(t).raw, "Acme GmbH", "Create the key figure")
	key := uuid.NewString()
	send := func(pairs ...string) response { return b.do(http.MethodPost, action, allocForm(token, key, pairs...)) }
	r := send("code", "a b", "name", strings.Repeat("n", 101), "unit", "")
	status(t, "typed wrong", r, http.StatusUnprocessableEntity)
	holds(t, "typed wrong", r.page(t).mainText(), "Choose a company.", "A code has up to 12", "at most 100 characters", "A unit is up to 6")
	sentKeyKept(t, "typed wrong", r, action, key, true)
	holds(t, "nothing typed", send("legal_entity_id", company).page(t).mainText(), "Enter a code.", "Enter a name.")
	if n := as.writes("createStatisticalKeyFigure"); n != 0 {
		t.Fatalf("typed wrong: got %d writes, want none", n)
	}
	r = send("legal_entity_id", company, "code", "empl", "name", "Employees", "unit", "ea")
	status(t, "created", r, http.StatusSeeOther)
	if got, want := r.location(), "/key-figures/"+as.key.String()+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	sent, _ := as.last("createStatisticalKeyFigure")
	holds(t, "created", sent.body, `"code":"EMPL"`, `"unit":"EA"`, company)
	if sent.key != key {
		t.Errorf("created: sent the key %q, want the form's", sent.key)
	}
	as.answerWith("createStatisticalKeyFigure", allocRefused(409, "controlling.statistical_key_figure_exists", "code", "elsewhere"))
	r = send("legal_entity_id", company, "code", "EMPL", "name", "Employees", "unit", "EA")
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "already has a key figure of this code")
	sentKeyKept(t, "refused", r, action, key, false)
	as.answerWith("createStatisticalKeyFigure", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", send("legal_entity_id", company, "code", "EMPL", "name", "Employees", "unit", "EA"), http.StatusServiceUnavailable)
}

// TestAllocPostFormStubbed: the posting's form in the company's year with
// its centers suggested; a line asked for; what is typed wrong refused
// beside its line with the key kept and nothing sent; a code no center
// has refused so; the values sent with their centers' ids, then the key
// figure's page of the period; the API's refusal said beside the lines it
// names with a fresh key; the API down; a key figure not found.
func TestAllocPostFormStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	action := "/key-figures/" + as.key.String() + "/post"
	r := b.get(action)
	status(t, "the form", r, http.StatusOK)
	holds(t, "the form", r.page(t).raw, `value="2026"`, `value="2000"`, "EMPL")
	key := uuid.NewString()
	send := func(pairs ...string) response { return b.do(http.MethodPost, action, allocForm(token, key, pairs...)) }
	r = send("op", "add", "cost_center", "2000", "value", "1")
	if got := strings.Count(r.page(t).raw, `name="cost_center"`); got != 2 {
		t.Errorf("a line: got %d lines, want 2", got)
	}
	r = send("fiscal_year", "2026", "cost_center", "", "value", "")
	status(t, "nothing typed", r, http.StatusUnprocessableEntity)
	holds(t, "nothing typed", r.page(t).mainText(), "Enter the period.", "Enter at least one value.")
	sentKeyKept(t, "nothing typed", r, action, key, true)
	r = send("fiscal_year", "2026", "period", "11", "cost_center", "", "value", "0", "cost_center", "2000", "value", "x")
	status(t, "typed wrong", r, http.StatusUnprocessableEntity)
	holds(t, "typed wrong", r.page(t).mainText(), "Enter the cost center", "A value is a number other than zero")
	r = send("fiscal_year", "2026", "period", "11", "cost_center", "9999", "value", "1")
	status(t, "unknown", r, http.StatusUnprocessableEntity)
	holds(t, "unknown", r.page(t).mainText(), "no cost center of this code")
	if n := as.writes("createStatisticalKeyFigurePosting"); n != 0 {
		t.Fatalf("typed wrong: got %d writes, want none", n)
	}
	r = send("fiscal_year", "2026", "period", "11", "cost_center", "2000", "value", "-3.5", "line_remove", "2", "cost_center", "1000", "value", "9")
	status(t, "posted", r, http.StatusSeeOther)
	if got, want := r.location(), "/key-figures/"+as.key.String()+"?done=posted&fiscal_year=2026&period=11"; got != want {
		t.Errorf("posted: got %q, want %q", got, want)
	}
	sent, _ := as.last("createStatisticalKeyFigurePosting")
	if want := `{"fiscal_year":2026,"fiscal_period":11,"lines":[{"cost_center_id":"` + as.sales.String() + `","value":"-3.5"}]}`; sent.body != want ||
		sent.key != key {
		t.Errorf("posted: sent %+v, want %s under the form's key", sent, want)
	}
	as.answerWith("createStatisticalKeyFigurePosting", allocRefused(422, "controlling.statistical_key_figure_posting_invalid", "lines[0].value",
		"fiscal_period"))
	r = send("fiscal_year", "2026", "period", "11", "cost_center", "2000", "value", "1")
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The values were not posted", "Some lines are not valid")
	sentKeyKept(t, "refused", r, action, key, false)
	as.answerWith("createStatisticalKeyFigurePosting", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", send("fiscal_year", "2026", "period", "11", "cost_center", "2000", "value", "1"), http.StatusServiceUnavailable)
	other := "/key-figures/" + uuid.NewString() + "/post"
	status(t, "not found", b.get(other), http.StatusNotFound)
	status(t, "not found sent", b.do(http.MethodPost, other, allocForm(token, key)), http.StatusNotFound)
}
