package identity_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestMyPreferences (lane shellnav; ADR-0085 As built shellnav): a person
// who never changed them has the defaults at version 0; a change at the
// version read pins screens in the order given and sets the colour, at
// the next version, audited; a stale version or a missing If-Match
// changes nothing; a visit moves a screen to the front of the recent
// ones, five at most, without moving the version or writing an audit
// entry; an unknown colour is refused; another principal reads its own
// alone, and an agent may not change them or record a visit. Screens
// named in recent_removed leave the recent screens (lane recentrm): the
// others keep their order, one not among them is no error, no version
// moves for them alone, the removal is audited, a stale version removes
// nothing, and a visit brings a removed screen back.
func TestMyPreferences(t *testing.T) {
	ten := pgtest.NewTenant(t)
	api := apitest.New(t)
	me := apitest.Client{T: t, API: api, Tenant: ten, As: ten.Human}
	got, tag := me.Must(http.StatusOK, "GET", "/v1/me/preferences", "", "")
	wantPrefs(t, "defaults", got, "[]", "[]", "indigo", 0)
	if tag != `"0"` {
		t.Errorf("defaults: ETag %s, want \"0\"", tag)
	}
	// A person who has opened no screen removes nothing: no row of
	// either kind, no error, the version still 0, the call audited.
	got, tag = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"recent_removed": ["/a"]}`, `"0"`)
	wantPrefs(t, "no screen opened yet", got, "[]", "[]", "indigo", 0)
	if tag != `"0"` {
		t.Errorf("no screen opened yet: ETag %s, want \"0\"", tag)
	}
	// With a screen opened and nothing else changed yet, the removal is
	// at version 0 and leaves it there: no row of the settings is made.
	me.Must(http.StatusOK, "POST", "/v1/me/recent-screens", `{"path": "/z"}`, "")
	got, tag = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"recent_removed": ["/z"]}`, `"0"`)
	wantPrefs(t, "the one screen opened removed", got, "[]", "[]", "indigo", 0)
	if tag != `"0"` {
		t.Errorf("the one screen opened removed: ETag %s, want \"0\"", tag)
	}

	got, tag = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"pinned": ["/leases", "/journal"], "sidebar": "graphite"}`, `"0"`)
	wantPrefs(t, "first change", got, "[/leases /journal]", "[]", "graphite", 1)
	got, _ = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"pinned": ["/journal"]}`, tag)
	wantPrefs(t, "second change", got, "[/journal]", "[]", "graphite", 2)
	me.Problem(http.StatusPreconditionFailed, "request.version_mismatch", "PATCH", "/v1/me/preferences", `{"sidebar": "stone"}`, tag)
	me.Problem(http.StatusPreconditionRequired, "request.precondition_required", "PATCH", "/v1/me/preferences", `{"sidebar": "stone"}`, "")
	me.Problem(http.StatusUnprocessableEntity, "request.invalid_value", "PATCH", "/v1/me/preferences", `{"sidebar": "red"}`, `"2"`)
	for name, body := range map[string]string{
		"thirteen pinned": `{"pinned": ["/a", "/b", "/c", "/d", "/e", "/f", "/g", "/h", "/i", "/j", "/k", "/l", "/m"]}`,
		"one twice":       `{"pinned": ["/a", "/a"]}`,
		"another site":    `{"pinned": ["//evil"]}`,
		"nothing":         `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			if code, m, _ := me.In(t).Do("PATCH", "/v1/me/preferences", body, `"2"`); code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
				t.Errorf("got %d %v, want it refused", code, m)
			}
		})
	}

	for _, path := range []string{"/a", "/b", "/c", "/d", "/e", "/f", "/b"} {
		got, tag = me.Must(http.StatusOK, "POST", "/v1/me/recent-screens", `{"path": "`+path+`"}`, "")
	}
	wantPrefs(t, "visits", got, "[/journal]", "[/b /f /e /d /c]", "graphite", 2)
	if tag != `"2"` {
		t.Errorf("visits: ETag %s, want the version unmoved", tag)
	}
	if n := preferenceAudits(t, ten, "identity.workspace_preference.update"); n != 4 {
		t.Errorf("audit: got %d entries, want the two changes and the two removals before them alone", n)
	}

	recentRemoved(t, me, ten)

	other := apitest.Client{T: t, API: api, Tenant: ten, As: ten.Agent}
	got, _ = other.Must(http.StatusOK, "GET", "/v1/me/preferences", "", "")
	wantPrefs(t, "another principal", got, "[]", "[]", "indigo", 0)
	other.Problem(http.StatusForbidden, "identity.agent_not_allowed", "PATCH", "/v1/me/preferences", `{"recent_removed": ["/a"]}`, `"0"`)
	other.Problem(http.StatusForbidden, "identity.agent_not_allowed", "PATCH", "/v1/me/preferences", `{"sidebar": "stone"}`, `"0"`)
	other.Problem(http.StatusForbidden, "identity.agent_not_allowed", "POST", "/v1/me/recent-screens", `{"path": "/a"}`, "")
}

// recentRemoved removes recent screens of me, whose preferences are at
// version 2 with /journal pinned, graphite, and /b /f /e /d /c opened
// last, audited four times so far.
func recentRemoved(t *testing.T, me apitest.Client, ten pgtest.Tenant) {
	t.Helper()
	got, tag := me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"recent_removed": ["/f", "/c", "/never-opened"]}`, `"2"`)
	wantPrefs(t, "two removed", got, "[/journal]", "[/b /e /d]", "graphite", 2)
	if tag != `"2"` {
		t.Errorf("two removed: ETag %s, want the version unmoved", tag)
	}
	got, _ = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"recent_removed": ["/f"]}`, `"2"`)
	wantPrefs(t, "removed again", got, "[/journal]", "[/b /e /d]", "graphite", 2)
	got, _ = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"recent_removed": []}`, `"2"`)
	wantPrefs(t, "none named", got, "[/journal]", "[/b /e /d]", "graphite", 2)
	if n := preferenceAudits(t, ten, "identity.workspace_preference.update"); n != 7 {
		t.Errorf("audit: got %d entries, want three more for the three removals", n)
	}
	var fields string
	pgtest.Scan(t, `SELECT detail->>'changed_fields' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'identity.workspace_preference.update' ORDER BY seq DESC LIMIT 1`,
		[]any{ten.ID}, &fields)
	if fields != `["recent_removed"]` {
		t.Errorf("audit: changed fields %s, want recent_removed alone", fields)
	}
	me.Problem(http.StatusPreconditionFailed, "request.version_mismatch", "PATCH", "/v1/me/preferences", `{"recent_removed": ["/b"]}`, `"1"`)
	me.Problem(http.StatusPreconditionRequired, "request.precondition_required", "PATCH", "/v1/me/preferences", `{"recent_removed": ["/b"]}`, "")
	for name, body := range map[string]string{
		"six removed":  `{"recent_removed": ["/a", "/b", "/c", "/d", "/e", "/f"]}`,
		"one twice":    `{"recent_removed": ["/a", "/a"]}`,
		"another site": `{"recent_removed": ["//evil"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if code, m, _ := me.In(t).Do("PATCH", "/v1/me/preferences", body, `"2"`); code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
				t.Errorf("got %d %v, want it refused", code, m)
			}
		})
	}
	got, _ = me.Must(http.StatusOK, "GET", "/v1/me/preferences", "", "")
	wantPrefs(t, "read back", got, "[/journal]", "[/b /e /d]", "graphite", 2)
	got, _ = me.Must(http.StatusOK, "POST", "/v1/me/recent-screens", `{"path": "/f"}`, "")
	wantPrefs(t, "opened again", got, "[/journal]", "[/f /b /e /d]", "graphite", 2)
	got, tag = me.Must(http.StatusOK, "PATCH", "/v1/me/preferences", `{"pinned": [], "recent_removed": ["/f", "/b", "/e", "/d"]}`, `"2"`)
	wantPrefs(t, "unpinned and all removed", got, "[]", "[]", "graphite", 3)
	if tag != `"3"` {
		t.Errorf("unpinned and all removed: ETag %s, want the pins' next version", tag)
	}
}

func wantPrefs(t *testing.T, what string, got map[string]any, pinned, recent, sidebar string, version float64) {
	t.Helper()
	for field, w := range map[string]any{"pinned": pinned, "recent": recent, "sidebar": sidebar, "version": version} {
		g := got[field]
		if list, ok := g.([]any); ok {
			g = fmt.Sprint(list)
		}
		if g != w {
			t.Errorf("%s: %s: got %v, want %v", what, field, g, w)
		}
	}
}

func preferenceAudits(t *testing.T, ten pgtest.Tenant, action string) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = $2`, []any{ten.ID, action}, &n)
	return n
}
