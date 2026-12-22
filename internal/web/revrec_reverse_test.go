package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestRevRecRunReverseStubbed (V047): a run in force offers its reversal
// to a person who may run recognition, and to no one else; a reason not typed
// is said beside its field; reversed, the run's page says so; the API's
// refusal is said with the reason kept; the API down, a run that is no
// id and a form without its version are answered as such.
func TestRevRecRunReverseStubbed(t *testing.T) {
	t.Parallel()
	x := newRevRecStub()
	st := revRecStubbed(t, x, revRecPermissions...)
	run := revRecStubRun(x, 1)
	st.routes["POST /v1/revenue-recognition-runs/"] = answerOf(t, &run)
	_, b, token := stubStack(t, st)
	path := ui.RevenueRunReversePath(x.run.String())
	if body := b.get(ui.RevenueRunPath(x.run.String())).body; !strings.Contains(body, `action="`+path+`"`) {
		t.Fatalf("a run in force: got no reversal form")
	}
	r := b.do(http.MethodPost, path, revRecForm(token, ui.FieldRevRecReason, " "))
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	holds(t, "no reason", r.page(t).mainText(), "Enter the reason.")
	r = b.do(http.MethodPost, path, revRecForm(token, ui.FieldRevRecReason, "Run too early"))
	if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "done=reversed") {
		t.Fatalf("the reversal: got %d to %q, want the run's page saying so", r.status, r.location())
	}
	holds(t, "the reversal", b.follow(r.location()).page(t).mainText(), "The run was reversed")

	st.routes["POST /v1/revenue-recognition-runs/"] = answer(409, problemJSON(409, "revenue.recognition_run_not_latest"))
	r = b.do(http.MethodPost, path, revRecForm(token, ui.FieldRevRecReason, "Run too early"))
	status(t, "not the latest", r, http.StatusConflict)
	holds(t, "not the latest", r.page(t).mainText(), "The run could not be reversed", "reverse the later runs first")
	if !strings.Contains(r.body, "Run too early") {
		t.Error("not the latest: got the reason dropped")
	}
	st.routes["POST /v1/revenue-recognition-runs/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API down", b.do(http.MethodPost, path, revRecForm(token, ui.FieldRevRecReason, "x")), http.StatusServiceUnavailable)
	status(t, "a run that is no id", b.do(http.MethodPost, ui.RevenueRunReversePath("x"), revRecForm(token)), http.StatusNotFound)
	status(t, "no version", b.do(http.MethodPost, path, revRecForm(token, "if_match", "")), http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, path, revRecForm(token, ui.FieldRevRecReason, "x")), http.StatusServiceUnavailable)

	reader := revRecStubbed(t, x, permRevRecRead, permReadCompanies)
	_, rb, _ := stubStack(t, reader)
	if body := rb.get(ui.RevenueRunPath(x.run.String())).body; strings.Contains(body, path) {
		t.Error("a reader: got the reversal offered")
	}
}
