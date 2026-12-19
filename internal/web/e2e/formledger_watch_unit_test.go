package e2e

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestFormLedgerWatch: the watch's reading of an answer, and its check of
// a test's rows against what it saw, fail where they should: a redirect
// to sign in (a step-up's challenge) is not an acceptance, a 422 without
// a field marked invalid is not a refusal at a field, a page answered
// where the form stands is an acceptance only on a row marked answered,
// and a row whose
// answer the watch did not see, or saw outside roundTrip for a round
// trip's row, is reported.
func TestFormLedgerWatch(t *testing.T) {
	for _, c := range []struct {
		name     string
		status   int
		location string
		body     string
		want     sent
	}{
		{"accepted", http.StatusSeeOther, "/suppliers/1?done=block", "", sentAccepted},
		{"challenged", http.StatusSeeOther, "/login?return=%2F", "", sentOther},
		{"refused at a field", http.StatusUnprocessableEntity, "", `<input aria-invalid="true">`, sentRefused},
		{"refused for the form", http.StatusUnprocessableEntity, "", `<p>The file was not imported</p>`, sentOther},
		{"a conflict", http.StatusConflict, "", `<input aria-invalid="true">`, sentOther},
		{"a page", http.StatusOK, "", "<p>Nothing of this run is kept.</p>", sentAnswered},
		{"the continue page to sign in", http.StatusOK, "", `<meta http-equiv="refresh" content="0;url=/login">`, sentOther},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := &written{ResponseWriter: httptest.NewRecorder()}
			if c.location != "" {
				a.Header().Set("Location", c.location)
			}
			a.WriteHeader(c.status)
			if _, err := a.Write([]byte(c.body)); err != nil {
				t.Fatal(err)
			}
			if got := outcome(a); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	ledger := map[string]evidence{
		"POST /a": {accepted: "TestX", refused: "TestX", trip: true},
		"POST /b": {accepted: "TestX"},
		"POST /c": {accepted: "TestY"},
		"POST /d": {accepted: "TestX", trip: true, answered: true},
	}
	for _, c := range []struct {
		name  string
		notes map[string]noted
		want  []string
	}{
		{"all shown", map[string]noted{"POST /a": {accepted: true, refused: true, trippedAccepted: true, trippedRefused: true}, "POST /b": {accepted: true},
			"POST /d": {answered: true, trippedAccepted: true}}, nil},
		{"nothing sent", nil, []string{"POST /a names TestX as sending it and seeing it accepted", "POST /a names TestX as sending it wrong",
			"POST /b names TestX as sending it and seeing it accepted", "POST /d names TestX as sending it and seeing it accepted"}},
		{"a round trip's row sent outside roundTrip", map[string]noted{"POST /a": {accepted: true, refused: true}, "POST /b": {accepted: true},
			"POST /d": {answered: true}}, []string{"POST /a names TestX as sending it and seeing it accepted, through roundTrip", "POST /a names TestX as sending it wrong",
			"POST /d names TestX as sending it and seeing it accepted, through roundTrip"}},
		{"refused, not accepted", map[string]noted{"POST /a": {accepted: true, refused: true, trippedAccepted: true, trippedRefused: true}, "POST /b": {refused: true},
			"POST /d": {answered: true, trippedAccepted: true}}, []string{"POST /b names TestX as sending it and seeing it accepted"}},
		{"a page taken for an acceptance on a row not answered", map[string]noted{"POST /a": {answered: true, refused: true, trippedAccepted: true,
			trippedRefused: true}, "POST /b": {answered: true}, "POST /d": {answered: true, trippedAccepted: true}},
			[]string{"POST /a names TestX as sending it and seeing it accepted, through roundTrip", "POST /b names TestX as sending it and seeing it accepted"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := notesProblems("TestX", ledger, c.notes)
			if len(got) != len(c.want) {
				t.Fatalf("got %d problems %q, want %d", len(got), got, len(c.want))
			}
			for i, want := range c.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("problem %d: got %q, want it to say %q", i, got[i], want)
				}
			}
		})
	}
}
