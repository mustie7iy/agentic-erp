package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the Administration screens (lookup roll-out, wave
// 3, lane la: product owner 2026-12-27 and 2026-12-28, ADR-0087).
// Everything is read from the API's pick lists (lookups_sources.go), as
// the signed-in person, under the lookup's permissions, and a search
// picker's value goes through pickedEntry.

// pickedAmong holds the fields named to the picker's rule: each that is
// filled and not wrong already must be an entry of the tenant's list of
// the kind, or says why (pickedCode); nothing is asked of a person who
// may not read the list, whose code the API judges as before.
func (s *Server) pickedAmong(ctx context.Context, m me, kind string, values map[string]string, errs map[string]i18n.Key, names ...string) {
	for _, name := range names {
		if values[name] == "" || errs[name] != "" {
			continue
		}
		if why := s.pickedCode(ctx, m, kind, uuid.Nil, values[name], false); why != "" {
			errs[name] = why
		}
	}
}

// permissionsPicked is pickedAmong for a form's permission codes, each
// searched in the API's catalog.
func (s *Server) permissionsPicked(ctx context.Context, m me, d *supplierDraft, names ...string) {
	s.pickedAmong(ctx, m, ui.LookupPermission, d.values, d.errs, names...)
}
