package web

import (
	"net/http"
	"strings"
	"testing"
)

// TestScreenSearch: against the real API, the search without words lists
// the screens the person's side bar is drawn from, a pruned one (the
// journal's templates) included and a screen the person may not open
// (the payment runs) not; words that name one screen go on to it; words
// that name none say so; each answer calls only what the inventory lists.
func TestScreenSearch(t *testing.T) {
	t.Parallel()
	s, _ := cashStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()

	all := b.get("/screens")
	status(t, "every screen", all, http.StatusOK)
	list := all.page(t).mainText()
	holds(t, "every screen", list, "Screens", "Cash", "Bank", "Journal entries", "Recurring entries")
	if strings.Contains(list, "Payment runs") {
		t.Error("every screen: got the payment runs, which the person may not read")
	}
	inventoried(t, "GET /screens", rec.take())

	one := b.get("/screens?q=CASH")
	status(t, "one screen", one, http.StatusSeeOther)
	if got := one.location(); got != "/cash" {
		t.Errorf("one screen: went on to %q, want /cash", got)
	}
	rec.take()

	none := b.get("/screens?q=payment+runs")
	status(t, "none", none, http.StatusOK)
	holds(t, "none", none.page(t).mainText(), "No screen you may open is named so")
	rec.take()
}

// TestScreenSearchWithoutThePerson: a search whose person the API does
// not give is unavailable.
func TestScreenSearchWithoutThePerson(t *testing.T) {
	t.Parallel()
	_, b, _ := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}})
	status(t, "the person", b.get("/screens?q=cash"), http.StatusServiceUnavailable)
}
