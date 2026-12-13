package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// costPlanData is what costPlanStack's tenant holds: the open versions
// PLAN (with a line of cost center 1000 in period 1) and FC (with one of
// cost center 2000), and company 2000.
type costPlanData struct {
	plan, fc, company string
}

// costPlanStack is the workspace in front of a configured tenant whose
// approver plans, locks and reads accounts and cost centers.
func costPlanStack(t *testing.T) (*stack, *costPlanData) {
	t.Helper()
	d := &costPlanData{}
	perms := []string{"controlling.plan.read", permCostPlanWrite, permCostPlanLock, permReadAccounts}
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		c := f.CostCenters(t, nil)
		expense := f.Account(t, "2000", "610000")
		d.plan = f.Plan(t, "PLAN", f.DE, 2026, "seed-plan", fixture.PlanLine(c.Admin, false, expense, 1, "100.00", "EUR")).String()
		d.fc = f.Plan(t, "FC", f.DE, 2026, "seed-fc", fixture.PlanLine(c.Sales, false, expense, 1, "40.00", "EUR")).String()
		d.company = f.DE.String()
	}})
	return s, d
}

// TestCostPlans: against the real API, the versions are listed and a new
// one created; a version's page shows its lines; a batch typed in the
// form is applied and listed, and the same form sent again applies
// nothing twice (the API replays it), while its key sent with other
// lines is refused and the form takes a new key; a file is loaded; the
// plan is copied into a version, asked again whether to replace the
// target's plan, and replaced; a version is locked, refuses a batch, and
// is unlocked. Each route calls only what its inventory lists.
func TestCostPlans(t *testing.T) {
	t.Parallel()
	s, d := costPlanStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, route, r, http.StatusOK)
		inventoried(t, route, rec.take())
		p := r.page(t)
		holds(t, route, p.mainText(), wants...)
		return p
	}
	post := func(route, path string, v url.Values, want int) response {
		t.Helper()
		r := b.do(http.MethodPost, path, v)
		status(t, route, r, want)
		inventoried(t, route, rec.take())
		return r
	}
	get("GET /plan-categories", "/plan-categories", "PLAN", "Category FC", "Open")
	get("GET /plan-categories/{id}", "/plan-categories/"+d.plan+"?legal_entity_id="+d.company, "Category PLAN", "1000", "610000", "100.00")
	form := get("GET /plan-categories/new", "/plan-categories/new")
	v := formValues(formTo(form, "/plan-categories/new"))
	v.Set("code", "draft")
	v.Set("name", "Draft")
	r := post("POST /plan-categories/new", "/plan-categories/new", v, http.StatusSeeOther)
	draft := strings.TrimSuffix(strings.TrimPrefix(r.location(), "/plan-categories/"), "?done=created")
	get("GET /plan-categories/{id}", r.location(), "The plan version was created.", "DRAFT", "Draft")
	checkCostPlanBatch(t, b, rec, d)
	checkCostPlanUpload(t, b, rec, d)
	copyPath := "/plan-categories/" + d.plan + "/copy"
	v = formValues(formTo(get("GET /plan-categories/{id}/copy", copyPath, "Category FC"), copyPath))
	v.Set("target_plan_category_id", draft)
	v.Set("legal_entity_id", d.company)
	v.Set("percentage", "110")
	r = post("POST /plan-categories/{id}/copy", copyPath, v, http.StatusSeeOther)
	holds(t, "copied", b.get(r.location()).page(t).mainText(), "The plan was copied", "DRAFT")
	rec.take()
	v = formValues(formTo(b.get(copyPath).page(t), copyPath))
	rec.take()
	v.Set("target_plan_category_id", draft)
	v.Set("legal_entity_id", d.company)
	r = post("POST /plan-categories/{id}/copy", copyPath, v, http.StatusConflict)
	v = formValues(formTo(r.page(t), copyPath))
	if v.Get("replace") != "true" {
		t.Fatalf("planned: got %v, want the question whether to replace", v)
	}
	post("POST /plan-categories/{id}/copy", copyPath, v, http.StatusSeeOther)
	planPath := "/plan-categories/" + d.plan
	v = formValues(formTo(get("GET /plan-categories/{id}", planPath), planPath+"/lock"))
	r = post("POST /plan-categories/{id}/lock", planPath+"/lock", v, http.StatusSeeOther)
	p := get("GET /plan-categories/{id}", r.location(), "The version was locked.", "Locked")
	if strings.Contains(p.raw, "/plan-lines/new?") {
		t.Error("locked: got the way to plan lines, want none")
	}
	post("POST /plan-categories/{id}/unlock", planPath+"/unlock", formValues(formTo(p, planPath+"/unlock")), http.StatusSeeOther)
}

// checkCostPlanBatch plans a line of cost center 1000 in period 2 into
// PLAN through the form, sends the form again, then its key with another
// amount.
func checkCostPlanBatch(t *testing.T, b *browser, rec *recorded, d *costPlanData) {
	t.Helper()
	form := "/plan-lines/new?legal_entity_id=" + d.company + "&plan_category_id=" + d.plan
	r := b.get(form)
	status(t, "the batch form", r, http.StatusOK)
	inventoried(t, "GET /plan-lines/new", rec.take())
	v := formValues(formTo(r.page(t), "/plan-lines/new"))
	v["line_cost_center"], v["line_profit_center"], v["line_account"] = []string{"1000"}, []string{""}, []string{"610000"}
	v["line_period"], v["line_amount"], v["line_remove"] = []string{"2"}, []string{"250.00"}, nil
	r = b.do(http.MethodPost, "/plan-lines/new", v)
	status(t, "applied", r, http.StatusSeeOther)
	inventoried(t, "POST /plan-lines/new", rec.take())
	lines := b.get(r.location())
	status(t, "the batch's lines", lines, http.StatusOK)
	inventoried(t, "GET /plan-lines", rec.take())
	holds(t, "the batch's lines", lines.page(t).mainText(), "The batch was applied", "1000", "250.00")
	v.Set("idempotency_key", uuid.NewString())
	r = b.do(http.MethodPost, "/plan-lines/new", v)
	if !strings.Contains(r.location(), "done=replayed") {
		t.Errorf("resubmit: got %d %q, want the batch replayed", r.status, r.location())
	}
	rec.take()
	v.Set("idempotency_key", uuid.NewString())
	v.Set("line_amount", "300.00")
	r = b.do(http.MethodPost, "/plan-lines/new", v)
	status(t, "reused", r, http.StatusConflict)
	rec.take()
	p := r.page(t)
	holds(t, "reused", p.mainText(), "The form now has a new key")
	if field(formTo(p, "/plan-lines/new"), "batch_key") == v.Get("batch_key") {
		t.Error("reused: got the same batch key, want a new one")
	}
}

// checkCostPlanUpload loads a line of cost center 2000 in period 3 into
// PLAN from a file.
func checkCostPlanUpload(t *testing.T, b *browser, rec *recorded, d *costPlanData) {
	t.Helper()
	page := "/plan-lines/upload?legal_entity_id=" + d.company + "&plan_category_id=" + d.plan
	r := b.get(page)
	status(t, "the file form", r, http.StatusOK)
	inventoried(t, "GET /plan-lines/upload", rec.take())
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, xs := range formValues(formTo(r.page(t), "/plan-lines/upload")) {
		_ = w.WriteField(k, xs[0]) // into memory
	}
	part, _ := w.CreateFormFile("file", "plan.csv") // into memory
	_, _ = part.Write([]byte("fiscal_period,account,amount,currency,cost_center\n3,610000,75.00,EUR,2000\n"))
	_ = w.Close()
	r = b.raw(http.MethodPost, "/plan-lines/upload", &body, w.FormDataContentType())
	status(t, "uploaded", r, http.StatusSeeOther)
	inventoried(t, "POST /plan-lines/upload", rec.take())
	holds(t, "uploaded", b.get(r.location()).page(t).mainText(), "The file was loaded", "2000", "75.00")
	rec.take()
}
