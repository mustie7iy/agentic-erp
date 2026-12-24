package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new count document (createPhysicalInventoryDocument;
// batch 120, lane invcounts; SAP MI01): a storage location, chosen under
// its plant, and the materials counted there by their numbers, typed or
// brought from the counts due, and the stock type they are counted in
// (V356: unrestricted unless another is chosen). The plant sent is the
// storage location's own. Each number is looked up (listMaterials) before the API is
// called, so a number no material has is said beside the field; every
// other rule is the API's (a material kept there, valued, counted by no
// other open document), said by its problem's code with what was typed
// kept.

// invCountMaxItems is the most materials a count document counts (the
// API's limit, PhysicalInventoryDocumentCreate).
const invCountMaxItems = 100

// invCountTyped is the new document's form as sent: the storage
// location's id and the materials' numbers as typed, and what is wrong
// with them.
type invCountTyped struct {
	location, materials      string
	stockType                string
	locationErr, materialErr i18n.Key
	stockTypeErr             i18n.Key
	unknown                  []string
}

// form is the form's view of what was typed, with the storage locations
// to choose.
func (t invCountTyped) form(p *person, units invCountUnits, refused *ui.Refusal) ui.InvCountForm {
	return ui.InvCountForm{CSRF: p.CSRF, Key: uuid.NewString(), Locations: units.locationOptions("", t.location), Location: t.location,
		Materials: t.materials, StockTypes: invCountStockTypes(t.stockType), StockTypeError: t.stockTypeErr, LocationError: t.locationErr,
		MaterialsError: t.materialErr, Unknown: strings.Join(t.unknown, " "), Refusal: refused}
}

// invCountBarred answers a person who may not create count documents
// with the form's page that says so (403), reading nothing more; false
// when they may.
func (s *Server) invCountBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permInvCountWrite) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.NewInvCount(s.page(i18n.InvCountNew, ui.CountsPath, p, m), ui.InvCountForm{Barred: true}))
	return true
}

// invCountNew is the form, with the storage location and the materials
// the address names (the counts due's).
func (s *Server) invCountNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.invCountBarred(w, r, p, m) {
		return
	}
	q := r.URL.Query()
	t := invCountTyped{location: q.Get(ui.FieldInvCountLocation), materials: strings.Join(q[ui.FieldMaterial], "\n"),
		stockType: q.Get(ui.FieldInvCountStockType)}
	s.render(w, r, http.StatusOK, ui.NewInvCount(s.page(i18n.InvCountNew, ui.CountsPath, p, m), t.form(p, s.invCountUnitsOf(r.Context(), m), nil)))
}

// invCountCreate creates the count document: done, the person goes to
// its page, which says so; refused, the form says why with what was
// typed kept.
func (s *Server) invCountCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCountPath, i18n.InvCountBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.invCountBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	t := invCountTyped{location: strings.TrimSpace(r.PostForm.Get(ui.FieldInvCountLocation)),
		materials: strings.TrimSpace(r.PostForm.Get(ui.FieldInvCountMaterials)), stockType: r.PostForm.Get(ui.FieldInvCountStockType)}
	units := s.invCountUnitsOf(ctx, m)
	shell := s.page(i18n.InvCountNew, ui.CountsPath, p, m)
	body := s.invCountBody(ctx, units, &t)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewInvCount(shell, t.form(p, units, nil)))
		return
	}
	res, err := s.API.CreatePhysicalInventoryDocument(ctx, body, gen.CreatePhysicalInventoryDocumentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PhysicalInventoryDocumentHeaders); ok {
		http.Redirect(w, r, invCountPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPhysicalInventoryDocument", res, err); show {
		s.render(w, r, int(prob.Status), ui.NewInvCount(shell, t.form(p, units, explainIn(i18n.InvCountProblems, i18n.InvCountCreateRefused, prob, m))))
	}
}

// invCountBody checks what was sent and looks its materials up: the
// document to create, or nil with what is wrong said on the form. The
// numbers are apart at spaces, commas and line ends, each counted once.
func (s *Server) invCountBody(ctx context.Context, units invCountUnits, t *invCountTyped) *gen.PhysicalInventoryDocumentCreate {
	body := gen.PhysicalInventoryDocumentCreate{}
	location, err := uuid.Parse(t.location)
	plant, known := units.plantOf(location)
	switch {
	case t.location == "":
		t.locationErr = i18n.InvCountLocationNeeded
	case err != nil || !known:
		t.locationErr = i18n.InvCountLocationUnknown
	default:
		body.PlantID, body.StorageLocationID = plant, location
	}
	if _, known := stockTypes[t.stockType]; t.stockType != "" && !known {
		t.stockTypeErr = i18n.InvCountStockTypeWrong
	}
	var numbers []string
	for _, n := range strings.FieldsFunc(t.materials, func(c rune) bool { return c == ',' || unicode.IsSpace(c) }) {
		if !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	switch {
	case len(numbers) == 0:
		t.materialErr = i18n.InvCountMaterialsNeeded
	case len(numbers) > invCountMaxItems:
		t.materialErr = i18n.InvCountMaterialsTooMany
	default:
		body.Items = s.invCountItemsOf(ctx, numbers, t)
	}
	if t.locationErr != "" || t.materialErr != "" || t.stockTypeErr != "" || len(t.unknown) > 0 {
		return nil
	}
	return &body
}

// invCountStockOrder is the order the form offers the stock types in.
var invCountStockOrder = []string{"unrestricted", "quality_inspection", "blocked"}

// invCountStockTypes are the stock types a count counts, chosen the one
// typed (unrestricted when none is).
func invCountStockTypes(chosen string) []ui.LabelOption {
	if chosen == "" {
		chosen = invCountStockOrder[0]
	}
	out := make([]ui.LabelOption, 0, len(invCountStockOrder))
	for _, v := range invCountStockOrder {
		out = append(out, ui.LabelOption{Value: v, Label: labelOf(stockTypes, v), Selected: v == chosen})
	}
	return out
}

// invCountItemsOf are the materials of the numbers, each found by its
// number; a number none has is kept in unknown, and a lookup that fails
// is the field's error.
func (s *Server) invCountItemsOf(ctx context.Context, numbers []string, t *invCountTyped) []gen.PhysicalInventoryItemInput {
	find := s.materialFinder(ctx, map[uuid.UUID]gen.Material{})
	items := make([]gen.PhysicalInventoryItemInput, 0, len(numbers))
	for _, n := range numbers {
		id, found, why := find(n)
		switch {
		case why != "":
			t.materialErr = why
			return nil
		case !found:
			t.unknown = append(t.unknown, n)
		default:
			item := gen.PhysicalInventoryItemInput{MaterialID: id}
			if t.stockType != "" {
				item.StockType = gen.NewOptString(t.stockType)
			}
			items = append(items, item)
		}
	}
	return items
}
