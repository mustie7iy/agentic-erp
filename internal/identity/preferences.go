package identity

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A person's workspace preferences (product owner 2026-12-21, lane
// shellnav; ADR-0085 As built shellnav): the screens pinned at the top of
// the web workspace's side bar, the screens opened last and the side
// bar's colour. They are the caller's own: every statement here names the
// caller's principal (reqctx), never an id from the request, and
// row-level security keeps them to the tenant. The paths are the
// workspace's, opaque here: the workspace shows one only where the
// person's side bar has its row, so no preference widens what anyone
// sees or may do.

// Preferences are a principal's preferences as stored: Version 0 with the
// defaults for a principal who never changed them.
type Preferences struct {
	Pinned  []string
	Recent  []string
	Sidebar string
	Version int32
}

// RecentScreens is how many screens opened last the preferences give.
const RecentScreens = 5

// DefaultSidebar is the side bar's colour until the person chooses one.
const DefaultSidebar = "indigo"

// readPreferences reads the caller's preferences; lock holds their row,
// when there is one, for the update that follows.
func readPreferences(ctx context.Context, tx pgx.Tx, p reqctx.Principal, lock bool) (Preferences, error) {
	out := Preferences{Pinned: []string{}, Sidebar: DefaultSidebar}
	q := `SELECT pinned, sidebar, version FROM identity.workspace_preference WHERE principal_id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	err := tx.QueryRow(ctx, q, p.ID).Scan(&out.Pinned, &out.Sidebar, &out.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, fmt.Errorf("identity: preferences of %s: %w", p.ID, err)
	}
	out.Recent = []string{}
	err = tx.QueryRow(ctx, `SELECT paths FROM identity.recent_screen WHERE principal_id = $1`, p.ID).Scan(&out.Recent)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, fmt.Errorf("identity: recent screens of %s: %w", p.ID, err)
	}
	return out, nil
}

// GetMyPreferences implements GET /v1/me/preferences.
func (e *Endpoints) GetMyPreferences(ctx context.Context) (gen.GetMyPreferencesRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	prefs, err := readPreferences(ctx, tx, p, false)
	if err != nil {
		return nil, err
	}
	return &gen.WorkspacePreferencesHeaders{ETag: gen.NewOptString(etag.Format(prefs.Version)), Response: preferencesToAPI(prefs)}, nil
}

// UpdateMyPreferences implements PATCH /v1/me/preferences: the pinned
// screens (replaced as a whole) and the side bar's colour, at the version
// If-Match names, audited. The first change creates the row from the
// defaults at version 0; two first changes at once leave one, the other
// answered 412 as a stale version is. Screens named in recent_removed
// leave the recent screens (lane recentrm, product owner 2026-12-25):
// checked against the same version, which is the pins' and the colour's
// and so does not move for them alone, and audited as a change is.
func (e *Endpoints) UpdateMyPreferences(ctx context.Context, req *gen.WorkspacePreferencesUpdate,
	params gen.UpdateMyPreferencesParams) (gen.UpdateMyPreferencesRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	prefs, err := readPreferences(ctx, tx, p, true)
	if err != nil {
		return nil, err
	}
	if err := etag.Check(params.IfMatch, prefs.Version); err != nil {
		return nil, err
	}
	changed, err := applyPreferences(&prefs, req)
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		if err := savePreferences(ctx, tx, p, &prefs); err != nil {
			return nil, err
		}
	}
	if req.RecentRemoved != nil {
		if err := removeRecent(ctx, tx, p, &prefs, fromScreenPaths(req.RecentRemoved)); err != nil {
			return nil, err
		}
		changed = append(changed, "recent_removed")
	}
	// audit.Record fails only outside a request's unit of work (no
	// buffer), as grants.go returns it.
	return &gen.UpdateMyPreferencesOKHeaders{ETag: gen.NewOptString(etag.Format(prefs.Version)), Response: preferencesToAPI(prefs)},
		audit.Record(ctx, "identity.workspace_preference.update", "identity.workspace_preference", p.ID,
			map[string]any{"changed_fields": changed, "version": prefs.Version})
}

// Sidebars are the side bar's colours (design system 2.2), the default
// first; the contract's list is open, the stored one is not.
var Sidebars = []string{DefaultSidebar, "stone", "graphite"}

// applyPreferences applies the merge patch's stored fields, those the
// version covers: absent fields stay as they are. changed names the
// fields given.
func applyPreferences(prefs *Preferences, req *gen.WorkspacePreferencesUpdate) ([]string, error) {
	changed := []string{}
	if req.Pinned != nil {
		prefs.Pinned = fromScreenPaths(req.Pinned)
		changed = append(changed, "pinned")
	}
	if req.Sidebar.Set {
		if !slices.Contains(Sidebars, req.Sidebar.Value) {
			return nil, problem.Invalid("request.invalid_value", "sidebar", "The side bar's colour is one of indigo, stone and graphite.")
		}
		prefs.Sidebar = req.Sidebar.Value
		changed = append(changed, "sidebar")
	}
	return changed, nil
}

// savePreferences writes prefs at the next version: the row created at
// version 1, or updated from the version read under its lock.
func savePreferences(ctx context.Context, tx pgx.Tx, p reqctx.Principal, prefs *Preferences) error {
	q := `UPDATE identity.workspace_preference SET pinned = $3, sidebar = $4, version = version + 1 WHERE tenant_id = $1 AND principal_id = $2`
	if prefs.Version == 0 {
		q = `INSERT INTO identity.workspace_preference (tenant_id, principal_id, pinned, sidebar) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`
	}
	tag, err := tx.Exec(ctx, q, p.TenantID, p.ID, prefs.Pinned, prefs.Sidebar)
	if err != nil {
		return fmt.Errorf("identity: save preferences of %s: %w", p.ID, err)
	}
	if tag.RowsAffected() == 0 {
		// Another first change came first, between the read and the
		// insert: the version read (0) is no longer the row's.
		return etag.Check(etag.Format(0), 1)
	}
	prefs.Version++
	return nil
}

// removeRecent takes paths out of the caller's recent screens, the others
// keeping their order, in one statement, so a visit recorded at the same
// time is neither lost nor undone. A path that is not among them, or a
// caller who has opened no screen yet, changes nothing: removing twice is
// removing once. The time of the last visit stays as it is.
func removeRecent(ctx context.Context, tx pgx.Tx, p reqctx.Principal, prefs *Preferences, paths []string) error {
	err := tx.QueryRow(ctx, `UPDATE identity.recent_screen
		SET paths = ARRAY(SELECT u.path FROM unnest(paths) WITH ORDINALITY AS u(path, position) WHERE u.path <> ALL($3::text[]) ORDER BY u.position)
		WHERE tenant_id = $1 AND principal_id = $2 RETURNING paths`, p.TenantID, p.ID, paths).Scan(&prefs.Recent)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("identity: remove recent screens of %s: %w", p.ID, err)
	}
	return nil
}

// RecordScreenVisit implements POST /v1/me/recent-screens: the
// screen at path is the caller's latest. A visit is activity, as a
// session's last sight is: it moves no version and writes no audit entry.
// The answer is the preferences with the visit among the recent screens.
func (e *Endpoints) RecordScreenVisit(ctx context.Context, req *gen.ScreenVisit, _ gen.RecordScreenVisitParams) (gen.RecordScreenVisitRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	// The screen goes first, once; the oldest beyond RecentScreens go.
	if _, err := tx.Exec(ctx, `INSERT INTO identity.recent_screen (tenant_id, principal_id, paths, visited_at) VALUES ($1, $2, ARRAY[$3::text], now())
		ON CONFLICT (tenant_id, principal_id) DO UPDATE
		SET paths = (ARRAY[$3::text] || array_remove(identity.recent_screen.paths, $3::text))[1:$4::integer], visited_at = excluded.visited_at`,
		p.TenantID, p.ID, string(req.Path), RecentScreens); err != nil {
		return nil, fmt.Errorf("identity: record a visit of %s: %w", p.ID, err)
	}
	prefs, err := readPreferences(ctx, tx, p, false)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateMyPreferencesOKHeaders{ETag: gen.NewOptString(etag.Format(prefs.Version)), Response: preferencesToAPI(prefs)}, nil
}

func preferencesToAPI(p Preferences) gen.WorkspacePreferences {
	return gen.WorkspacePreferences{Pinned: toScreenPaths(p.Pinned), Recent: toScreenPaths(p.Recent), Sidebar: p.Sidebar, Version: p.Version}
}

func toScreenPaths(paths []string) []gen.ScreenPath {
	out := make([]gen.ScreenPath, len(paths))
	for i, p := range paths {
		out[i] = gen.ScreenPath(p)
	}
	return out
}

func fromScreenPaths(paths []gen.ScreenPath) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = string(p)
	}
	return out
}
