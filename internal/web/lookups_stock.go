package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the Stock and supply screens (lookup roll-out, wave
// 2, lane lst: product owner 2026-12-27 and 2026-12-28, ADR-0087). A
// material is picked from the tenant's materials wherever a filter or a
// form names one; everything is read from the API's pick lists
// (lookups_sources.go), as the signed-in person, under the lookup's
// permissions, and a picker's value goes through pickedEntry.

// pickedMaterial is the material a filter or a form names by its number:
// the one picked from the materials' list, found there under the
// lookup's permissions by a person who reads it (pickedEntry: a number
// that is no entry of the list says so, and a form refuses a material no
// longer chosen anew, which a filter still finds); for a person who does
// not, the material with the number by the materials' own read
// (materialFinder), as before the lists; and for one who holds neither,
// refused. found is false with no reason only for the typed number no
// material has.
func (s *Server) pickedMaterial(ctx context.Context, m me, number string, filter bool) (id uuid.UUID, found bool, why i18n.Key) {
	if find, picks := s.pickedBy(ctx, m, ui.LookupMaterial, uuid.Nil, filter); picks {
		return find(number)
	}
	if !m.may(permReadMaterials) {
		return uuid.Nil, false, i18n.EntryLookupRefused
	}
	return s.materialFinder(ctx, map[uuid.UUID]gen.Material{})(number)
}

// searches reports whether a field of the kind's list is a search of it
// or a drop-down: the workspace lists the kind and the person may read
// it. A form then reads no suggestions of its own for the field.
func searches(l ui.Lookup) bool { return l.Listed && !l.Unread }
