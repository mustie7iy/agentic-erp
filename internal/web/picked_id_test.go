package web

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// unencoded is a document that does not encode.
type unencoded struct{}

func (unencoded) MarshalJSON() ([]byte, error) { return nil, errors.New("no document") }

// TestPickedID: an id in a picker's field is held to the picker's rule
// (product owner 2026-12-28: a picker is never a free-text box). A form
// takes the id of an entry of its list that is still chosen anew, and
// one the document it changes names; any other id, an entry's no longer
// chosen among them, is refused in the picker's words. A filter takes
// an id as it is. One case a family of pickers: the shared finder, a
// customer of the receivables' and of the sales' forms, a supplier, a
// plant, and the materials of the purchasing and the sales lines.
func TestPickedID(t *testing.T) {
	t.Parallel()
	listed, retired, unknown, held := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	entries := func(prefix string) []gen.LookupEntry {
		old := withID(prefix+"-OLD", "No longer chosen", retired)
		old.Inactive = gen.NewOptBool(true)
		return []gen.LookupEntry{withID(prefix+"-1", "Listed", listed), old}
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(lookupPermissions...))}}
	servePickLists(t, st, map[string][]gen.LookupEntry{"customer": entries("BP"), "supplier": entries("BP"), "plant": entries("P"),
		"material": entries("M"), "account": entries("4")})
	own := refusing(st, "GET /v1/business-partners", "GET /v1/materials", "GET /v1/org-units", "GET /v1/accounts")
	s, _, _ := stubStack(t, st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permLookupCodes: true, permLookupParties: true}}
	company := uuid.New()
	account, _ := s.srv.pickedFinder(ctx, all, ui.LookupAccount, company)
	why := func(_ uuid.UUID, _ bool, why i18n.Key) i18n.Key { return why }
	families := map[string]func(ctx context.Context, id string) i18n.Key{
		"the shared finder":      func(_ context.Context, id string) i18n.Key { return why(account(id)) },
		"a receivables customer": func(ctx context.Context, id string) i18n.Key { _, why := s.srv.customerID(ctx, all, id); return why },
		"a sales customer": func(ctx context.Context, id string) i18n.Key {
			_, why := s.srv.salesCustomer(ctx, all, company, id, false)
			return why
		},
		"a supplier": func(ctx context.Context, id string) i18n.Key {
			_, why := s.srv.supplierIn(ctx, all, company, id)
			return why
		},
		"a requisition's supplier": func(ctx context.Context, id string) i18n.Key {
			typed := requisitionTyped{supplier: id}
			s.srv.requisitionSupplier(ctx, all, company, &typed)
			return typed.errs[ui.FieldRequisitionSupplier]
		},
		"a plant": func(ctx context.Context, id string) i18n.Key {
			_, why := s.srv.orderEntryPlantOf(ctx, all, company, id)
			return why
		},
		"a purchasing line": func(ctx context.Context, id string) i18n.Key {
			return why(s.srv.orderMaterials(ctx, all, map[uuid.UUID]gen.Material{})(id))
		},
		"a sales line": func(ctx context.Context, id string) i18n.Key {
			return why(s.srv.orderEntryMaterials(ctx, all, map[uuid.UUID]gen.Material{})(id))
		},
		"a line's code book": func(ctx context.Context, id string) i18n.Key {
			return (&lookups{left: 1}).lookUp([]string{id}, book{more: true}, "", account)[id].err
		},
	}
	for name, ask := range families {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if name != "the shared finder" && name != "a line's code book" { // these two hold the context they were made with
				if got := ask(withHeld(ctx, &gen.PurchaseOrder{SupplierID: held}), held.String()); got != "" {
					t.Errorf("an id the document names: got %q, want it taken", got)
				}
			}
			for what, tc := range map[string]struct {
				id   uuid.UUID
				want i18n.Key
			}{
				"an entry still chosen":  {listed, ""},
				"an entry no longer so":  {retired, i18n.DSPickNotListed},
				"an id of no entry":      {unknown, i18n.DSPickNotListed},
				"another document's own": {held, i18n.DSPickNotListed},
			} {
				if got := ask(ctx, tc.id.String()); got != tc.want {
					t.Errorf("%s: got %q, want %q", what, got, tc.want)
				}
			}
		})
	}
	t.Cleanup(func() { // once the families, which run in parallel, are done
		if n := own.Load(); n != 0 {
			t.Errorf("got the records' own lists read %d times, want none: an id is held to the pick list", n)
		}
	})
	// A filter takes an id as it is, and a person who may not read the
	// list sends one as before.
	if find, _ := s.srv.pickedBy(ctx, all, ui.LookupAccount, company, true); why(find(unknown.String())) != "" {
		t.Error("a filter: got an id refused, want it taken as it is")
	}
	typed := requisitionTyped{supplier: unknown.String()}
	if got := s.srv.requisitionSupplier(ctx, me{}, company, &typed); got.Value != unknown || len(typed.errs) != 0 {
		t.Errorf("a person who types: got %+v and %v, want the id sent as it is", got, typed.errs)
	}
	// A document that does not encode names no id.
	if got := s.srv.pickedID(withHeld(ctx, unencoded{}), all, ui.LookupAccount, company, unknown, false); got != i18n.DSPickNotListed {
		t.Errorf("a document that does not encode: got %q, want the id held to the list", got)
	}
}
