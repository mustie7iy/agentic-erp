package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// prefScene is a tenant and one of its people.
type prefScene struct{ tenant, person uuid.UUID }

func (s prefScene) seed() []stmt {
	return []stmt{
		step(`INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Acme ' || $1::uuid, 'eu-west', 'EUR', 'active')`, s.tenant),
		step(`INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
			VALUES ($1, $2, 'human', 'https://idp.example.com', $3, 'P', 'active', $1, $1)`, s.tenant, s.person, "idp|"+s.person.String()),
	}
}

func (s prefScene) prefs(pinned []string, sidebar string) stmt {
	if pinned == nil {
		pinned = []string{} // nil is sent as NULL
	}
	return step(`INSERT INTO identity.workspace_preference (tenant_id, principal_id, pinned, sidebar) VALUES ($1, $2, $3, $4)`, s.tenant, s.person, pinned, sidebar)
}

func (s prefScene) visit(paths ...string) stmt {
	return step(`INSERT INTO identity.recent_screen (tenant_id, principal_id, paths, visited_at) VALUES ($1, $2, $3, now())`, s.tenant, s.person, paths)
}

// TestWorkspacePreferenceRules (lane shellnav, migration 000655; ADR-0085
// As built shellnav): a person's pinned screens are at most twelve
// distinct screen paths, the side bar's colour one of three; a change
// moves the version by one and never the person; the screens opened last
// are one row per person, at most five distinct screen paths, their
// paths and time alone changed; a row belongs to a principal of the
// tenant; none is deleted.
func TestWorkspacePreferenceRules(t *testing.T) {
	need(t)
	twelve := make([]string, 13)
	for i := range twelve {
		twelve[i] = "/s" + strings.Repeat("x", i)
	}
	cases := []struct {
		name string
		run  func(s prefScene) []stmt
		want string // empty: allowed
	}{
		{"pinned screens and a colour", func(s prefScene) []stmt {
			return []stmt{s.prefs([]string{"/", "/fixed-assets", "/a_b/c-1"}, "graphite")}
		}, ""},
		{"twelve pinned", func(s prefScene) []stmt { return []stmt{s.prefs(twelve[:12], "indigo")} }, ""},
		{"thirteen pinned", func(s prefScene) []stmt { return []stmt{s.prefs(twelve, "indigo")} }, "workspace_preference_pinned_check"},
		{"a screen pinned twice", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"/a", "/a"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path without its slash", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"a"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path to another site", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"//evil"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path ending in a slash", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"/a/"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path with a query", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"/a?b=1"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path in capitals", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"/A"}, "indigo")} }, "workspace_preference_pinned_check"},
		{"a path of 201 characters", func(s prefScene) []stmt { return []stmt{s.prefs([]string{"/" + strings.Repeat("a", 200)}, "indigo")} }, "workspace_preference_pinned_check"},
		{"an unknown colour", func(s prefScene) []stmt { return []stmt{s.prefs(nil, "red")} }, "workspace_preference_sidebar_check"},
		{"another tenant's principal", func(s prefScene) []stmt {
			return []stmt{step(`INSERT INTO identity.workspace_preference (tenant_id, principal_id) VALUES ($1, gen_random_uuid())`, s.tenant)}
		}, "foreign key"},
		{"changed at the next version", func(s prefScene) []stmt {
			return []stmt{s.prefs(nil, "indigo"), step(`UPDATE identity.workspace_preference SET sidebar = 'stone', version = version + 1 WHERE principal_id = $1`, s.person)}
		}, ""},
		{"changed without the next version", func(s prefScene) []stmt {
			return []stmt{s.prefs(nil, "indigo"), step(`UPDATE identity.workspace_preference SET sidebar = 'stone' WHERE principal_id = $1`, s.person)}
		}, "optimistic lock"},
		{"set at version 0", func(s prefScene) []stmt {
			return []stmt{step(`INSERT INTO identity.workspace_preference (tenant_id, principal_id, version) VALUES ($1, $2, 0)`, s.tenant, s.person)}
		}, "workspace_preference_version_check"},
		{"the person changed", func(s prefScene) []stmt {
			return []stmt{s.prefs(nil, "indigo"), step(`UPDATE identity.workspace_preference SET principal_id = gen_random_uuid(), version = version + 1`)}
		}, "permission denied"},
		{"preferences deleted", func(s prefScene) []stmt {
			return []stmt{s.prefs(nil, "indigo"), step(`DELETE FROM identity.workspace_preference`)}
		}, "permission denied"},
		{"the screens opened last", func(s prefScene) []stmt { return []stmt{s.visit("/journal", "/cash")} }, ""},
		{"a visit moves them", func(s prefScene) []stmt {
			return []stmt{s.visit("/journal"), step(`UPDATE identity.recent_screen SET paths = '{/cash,/journal}', visited_at = now() + interval '1 second'`)}
		}, ""},
		{"five screens", func(s prefScene) []stmt { return []stmt{s.visit("/a", "/b", "/c", "/d", "/e")} }, ""},
		{"six screens", func(s prefScene) []stmt { return []stmt{s.visit("/a", "/b", "/c", "/d", "/e", "/f")} }, "recent_screen_paths_check"},
		{"a screen twice", func(s prefScene) []stmt { return []stmt{s.visit("/journal", "/journal")} }, "recent_screen_paths_check"},
		{"no screen path", func(s prefScene) []stmt { return []stmt{s.visit("journal")} }, "recent_screen_paths_check"},
		{"a second row for the person", func(s prefScene) []stmt { return []stmt{s.visit("/journal"), s.visit("/cash")} }, "recent_screen_pkey"},
		{"the recent screens' person changed", func(s prefScene) []stmt {
			return []stmt{s.visit("/journal"), step(`UPDATE identity.recent_screen SET principal_id = gen_random_uuid()`)}
		}, "permission denied"},
		{"the recent screens deleted", func(s prefScene) []stmt {
			return []stmt{s.visit("/journal"), step(`DELETE FROM identity.recent_screen`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := prefScene{tenant: id(), person: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, append(s.seed(), c.run(s)...)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestWorkspacePreferenceIsolation (migration 000655; ADR-0003): another
// tenant reads none of a person's preferences or visits.
func TestWorkspacePreferenceIsolation(t *testing.T) {
	need(t)
	s := prefScene{tenant: id(), person: id()}
	mustApp(t, s.tenant, func(tx pgx.Tx) error {
		return all(tx, append(s.seed(), s.prefs([]string{"/a"}, "stone"), s.visit("/a"))...)
	})
	mustApp(t, id(), func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM identity.workspace_preference) + (SELECT count(*) FROM identity.recent_screen)`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("another tenant: got %d rows, want none", n)
		}
		return nil
	})
}
