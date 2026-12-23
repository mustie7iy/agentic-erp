package partner

import (
	"context"

	"github.com/google/uuid"
)

// Languages returns the languages the partners are written to in (ISO
// 639-1, two lower-case letters), keyed by id: what a dunning notice's
// letter is chosen by (collections, V071). A partner without a language,
// or an id that names no partner, is left out. A language is no personal
// data, so a blocked partner's is given as any other's.
func (Payees) Languages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return texts(ctx, `SELECT id, language FROM partner.business_partner WHERE id = ANY($1) AND language IS NOT NULL`, ids, "languages")
}
