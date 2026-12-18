package apitools_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
)

// TestSessionForRun: a session started under a context bound to a run
// names the run (run_id), so its end settles it (ADR-0086 S3), and the
// run knows its session; a second start under the run is refused before
// the API is called; a start the API refuses leaves the run without one;
// a session started with no run bound names none.
func TestSessionForRun(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]string
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Errorf("the start's body: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, b)
		refused := refuse
		mu.Unlock()
		if refused {
			w.WriteHeader(http.StatusUnprocessableEntity)
			w.Write([]byte(`{"code": "request.reference_not_found"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id": "s1", "autonomy_level": 1}`))
	}))
	t.Cleanup(srv.Close)
	c := &apitools.Client{BaseURL: srv.URL, Token: "a"}

	refuse = true
	ctx, run := apitools.ForRun(context.Background(), "r1")
	if _, err := apitools.StartSession(ctx, c, "p", "m"); err == nil {
		t.Error("a start refused: got no error, want one")
	}
	if run.Session() != "" {
		t.Errorf("a start refused: got session %q, want none", run.Session())
	}
	refuse = false
	s, err := apitools.StartSession(ctx, c, "p", "m")
	if err != nil {
		t.Fatalf("the run's session: got %v, want it started", err)
	}
	if s.ID != "s1" {
		t.Errorf("the session started: got %q, want s1", s.ID)
	}
	if run.Session() != "s1" {
		t.Errorf("the run's session: got %q, want s1", run.Session())
	}
	if _, err := apitools.StartSession(ctx, c, "p", "m"); !errors.Is(err, apitools.ErrSecondSession) {
		t.Errorf("a second session for the run: got %v, want %v", err, apitools.ErrSecondSession)
	}
	if _, err := apitools.StartSession(context.Background(), c, "p", "m"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for i, want := range []string{"r1", "r1", ""} {
		if got := bodies[i]["run_id"]; got != want {
			t.Errorf("start %d's run_id: got %q, want %q", i+1, got, want)
		}
	}
	if len(bodies) != 3 {
		t.Errorf("starts sent: got %d, want 3", len(bodies))
	}
}
