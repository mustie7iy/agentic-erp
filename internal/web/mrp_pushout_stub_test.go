package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestMrpPushOutStubbed (V462): the plan's push-out tolerance on its
// form and page. A new plan is created with it; a number out of 1 to 999
// is said on the field before the API is called, what was typed kept;
// the API's own refusal of it is said on the field too. A change shows
// the plan's, patches another number or null for none, and a refused
// change is drawn again as typed at the version it was posted with, not
// the one read since.
func TestMrpPushOutStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	var version atomic.Int32
	version.Store(3)
	st.routes["GET /v1/material-plans/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"`+string(rune('0'+version.Load()))+`"`)
		answer(200, mrpPlanJSON(t, x, func(p *gen.MaterialPlan) { p.PushOutToleranceDays = gen.NewOptInt32(5) }))(w, r)
	}
	var sent sentCall
	st.routes["POST /v1/material-plans"] = receive(&sent, 201, mrpPlanJSON(t, x, nil))
	st.routes["PATCH /v1/material-plans/"] = receive(&sent, 200, mrpPlanJSON(t, x, nil))
	_, b, _ := stubStack(t, st)
	create := "/planning/plans/new"
	typed := url.Values{"material": {"MA000009"}, "reorder_point": {"30"}, "account": {"150000"}, "plant_id": {x.plant.String()},
		"push_out_tolerance_days": {"14"}}
	if r := b.do(http.MethodPost, create, mrpPlanValues(t, b, create, typed)); r.status != http.StatusSeeOther ||
		!strings.Contains(sent.body, `"push_out_tolerance_days":14`) {
		t.Errorf("created with a tolerance: got %d sending %s, want 303 and 14 days", r.status, sent.body)
	}
	sent = sentCall{}
	for _, days := range []string{"0", "1000", "soon"} {
		typed.Set("push_out_tolerance_days", days)
		wrong := b.do(http.MethodPost, create, mrpPlanValues(t, b, create, typed))
		status(t, "a tolerance of "+days, wrong, http.StatusUnprocessableEntity)
		holds(t, "a tolerance of "+days, wrong.page(t).mainText(), "Enter a whole number of days from 1 to 999, or leave it empty.")
		if got := field(wrong.page(t).form(create), "push_out_tolerance_days"); got != days || sent.body != "" {
			t.Errorf("a tolerance of %s: got %q kept and %q sent, want it kept and nothing sent", days, got, sent.body)
		}
	}
	refusal := answer(422, problemJSON(422, mrpPushOutCode))
	st.routes["POST /v1/material-plans"] = refusal
	typed.Set("push_out_tolerance_days", "7")
	refused := b.do(http.MethodPost, create, mrpPlanValues(t, b, create, typed))
	status(t, "the API's refusal of a new plan's tolerance", refused, http.StatusUnprocessableEntity)
	holds(t, "the API's refusal of a new plan's tolerance", refused.page(t).mainText(), "The push-out tolerance is from 1 to 999 days.",
		"Enter a whole number of days from 1 to 999, or leave it empty.", mrpPushOutCode)
	if got := field(refused.page(t).form(create), "push_out_tolerance_days"); got != "7" {
		t.Errorf("the API's refusal: got %q kept, want 7", got)
	}

	holds(t, "the plan", b.get(mrpPlanPath(x.plan)).page(t).mainText(), "Push-out tolerance 5 days")
	edit := ui.MaterialPlanEditPath(x.plan.String())
	if got := field(b.get(edit).page(t).form(edit), "push_out_tolerance_days"); got != "5" {
		t.Errorf("the change's form: got a tolerance of %q, want the plan's 5", got)
	}
	for days, want := range map[string]any{"9": float64(9), "": nil} {
		r := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, url.Values{"push_out_tolerance_days": {days}}))
		var patch map[string]any
		if err := json.Unmarshal([]byte(sent.body), &patch); err != nil {
			t.Fatalf("a tolerance changed to %q: got %d sending %q: %v", days, r.status, sent.body, err)
		}
		if got, has := patch["push_out_tolerance_days"]; r.status != http.StatusSeeOther || !has || got != want || len(patch) != 1 {
			t.Errorf("a tolerance changed to %q: got %d sending %s, want 303 and only %v", days, r.status, sent.body, want)
		}
	}
	posted := mrpPlanValues(t, b, edit, url.Values{"push_out_tolerance_days": {"8"}})
	version.Store(4) // the plan is changed by another after the form was opened
	st.routes["PATCH /v1/material-plans/"] = refusal
	again := b.do(http.MethodPost, edit, posted)
	status(t, "the API's refusal of a changed tolerance", again, http.StatusUnprocessableEntity)
	holds(t, "the API's refusal of a changed tolerance", again.page(t).mainText(), "Enter a whole number of days from 1 to 999, or leave it empty.")
	form := again.page(t).form(edit)
	if got := field(form, "push_out_tolerance_days"); got != "8" {
		t.Errorf("the refused change: got %q kept, want 8", got)
	}
	if got := field(form, "if_match"); got != `"3"` || posted.Get("if_match") != `"3"` {
		t.Errorf("the refused change drawn again: got version %s (posted %s), want the posted \"3\", not the one read since", got, posted.Get("if_match"))
	}
}
