package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new stock transport order (createStockTransportOrder,
// human-only): the supplying and the receiving plant by their codes and
// up to three items, each a material by its number, a quantity and unit,
// and the storage locations it leaves and enters by their codes. The
// workspace turns each code into its id before the write, as the goods
// movement's form does (movements_lookup.go); a line left empty is left
// out; every rule is the API's, said by the problem's code with what was
// typed kept. An order of more items is the API's.

// stockOrderLines is how many items the form takes.
const stockOrderLines = 3

// stockOrderLineFields are a line's fields, in the form's order.
var stockOrderLineFields = []string{ui.FieldStockMaterial, ui.FieldStockQuantity, ui.FieldItemUnit, ui.FieldStockFromLocation, ui.FieldStockToLocation}

// stockOrderTyped is the form as typed: the plants, the lines by their
// fields' names, and what is wrong with each.
type stockOrderTyped struct {
	from, to       string
	fromErr, toErr i18n.Key
	lines          []map[string]string
	errs           []map[string]i18n.Key
	linesErr       i18n.Key
}

// fail records what is wrong with a line's field.
func (t *stockOrderTyped) fail(line int, field string, k i18n.Key) {
	if t.errs[line] == nil {
		t.errs[line] = map[string]i18n.Key{}
	}
	t.errs[line][field] = k
}

// wrong reports whether anything typed is wrong.
func (t *stockOrderTyped) wrong() bool {
	for _, e := range t.errs {
		if len(e) > 0 {
			return true
		}
	}
	return t.fromErr != "" || t.toErr != "" || t.linesErr != ""
}

// newStockOrder is the form, fresh.
func (s *Server) newStockOrder(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := stockOrderTyped{lines: make([]map[string]string, stockOrderLines), errs: make([]map[string]i18n.Key, stockOrderLines)}
	s.showStockOrderForm(w, r, p, m, http.StatusOK, t, s.movementOrgUnits(r.Context(), m), nil)
}

// showStockOrderForm renders the form with status: what was typed, what
// is wrong with it, a fresh idempotency key, the plants, storage
// locations and materials it suggests and the API's refusal. A person
// who may not write stock transport orders gets no form and nothing is
// read.
func (s *Server) showStockOrderForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t stockOrderTyped, orgs movementOrgs,
	refused *ui.Refusal) {
	shell := s.page(i18n.StockOrderNewTitle, ui.StockOrdersPath, p, m)
	if !m.may(permWriteStockOrders) {
		s.render(w, r, http.StatusForbidden, ui.NewStockOrder(shell, ui.StockOrderForm{Barred: true}))
		return
	}
	f := ui.StockOrderForm{From: t.from, To: t.to, FromError: t.fromErr, ToError: t.toErr, LinesError: t.linesErr, CSRF: p.CSRF, Key: uuid.NewString(),
		Refusal: refused}
	// The pick lists (ADR-0087): the plants and their storage locations
	// from the units read (plantLists), the units read for their list,
	// the materials asked for as the person types.
	f.Picks = ui.StockOrderPicks{Materials: s.lookupOf(m, ui.LookupMaterial), Units: s.lookupList(r.Context(), m, ui.LookupUnit, uuid.Nil)}
	f.Picks.Plants, f.Picks.Locations = plantLists(orgs)
	for i := range t.lines {
		f.Lines = append(f.Lines, ui.StockOrderLine{No: i + 1, Values: t.lines[i], Errors: t.errs[i]})
	}
	s.render(w, r, status, ui.NewStockOrder(shell, f))
}

// stockOrderRead is the form as posted, trimmed, its codes in capitals.
func stockOrderRead(r *http.Request) stockOrderTyped {
	t := stockOrderTyped{from: strings.ToUpper(strings.TrimSpace(r.PostForm.Get(ui.FieldStockFrom))),
		to:    strings.ToUpper(strings.TrimSpace(r.PostForm.Get(ui.FieldStockTo))),
		lines: make([]map[string]string, stockOrderLines), errs: make([]map[string]i18n.Key, stockOrderLines)}
	for i := range t.lines {
		t.lines[i] = map[string]string{}
		for _, name := range stockOrderLineFields {
			if vs := r.PostForm[name]; i < len(vs) {
				t.lines[i][name] = strings.TrimSpace(vs[i])
			}
		}
		t.lines[i][ui.FieldItemUnit] = strings.ToUpper(t.lines[i][ui.FieldItemUnit])
	}
	return t
}

// blankLine reports whether a line holds nothing: it is left out.
func blankLine(v map[string]string) bool {
	for _, typed := range v {
		if typed != "" {
			return false
		}
	}
	return true
}

// check checks the shapes before anything is looked up: both plants
// named, at least one line, and each line's material, quantity and
// storage locations given, its quantity a number in the person's locale
// and its unit a code. It answers the lines that are not blank, by their
// place, with their quantities.
func (t *stockOrderTyped) check(loc i18n.Locale) map[int]gen.Quantity {
	if t.from == "" {
		t.fromErr = i18n.MovementPlantNeeded
	}
	if t.to == "" {
		t.toErr = i18n.MovementPlantNeeded
	}
	out := map[int]gen.Quantity{}
	for i, v := range t.lines {
		if blankLine(v) {
			continue
		}
		for field, why := range map[string]i18n.Key{ui.FieldStockMaterial: i18n.MovementMaterialNeeded, ui.FieldStockQuantity: i18n.MovementQuantityNeeded,
			ui.FieldStockFromLocation: i18n.MovementLocationNeeded, ui.FieldStockToLocation: i18n.MovementLocationNeeded} {
			if v[field] == "" {
				t.fail(i, field, why)
			}
		}
		value, ok := loc.Quantity(v[ui.FieldStockQuantity])
		if !ok && v[ui.FieldStockQuantity] != "" {
			t.fail(i, ui.FieldStockQuantity, i18n.EntryQuantityInvalid)
		}
		if unit := v[ui.FieldItemUnit]; unit != "" && !unitCode.MatchString(unit) {
			t.fail(i, ui.FieldItemUnit, i18n.EntryUnitInvalid)
		}
		out[i] = gen.Quantity{Value: value, Unit: v[ui.FieldItemUnit]}
	}
	if len(out) == 0 {
		t.linesErr = i18n.MovementLinesNeeded
	}
	return out
}

// resolve looks up what the form names: the two plants by their codes,
// each line's material by its number (picked from the materials' list
// by a person who reads it, orderMaterials; its base unit where the
// line names no unit) and its storage locations under their plants
// (locationOf); what is not known is said on its field. It answers the
// order as it is sent.
func (s *Server) resolveStockOrder(r *http.Request, m me, t *stockOrderTyped, orgs movementOrgs, quantities map[int]gen.Quantity) *gen.StockTransportOrderCreate {
	from, why := orgs.plant(t.from)
	t.fromErr = why
	to, why := orgs.plant(t.to)
	t.toErr = why
	seen := map[uuid.UUID]gen.Material{}
	var numbers []string
	for i := range quantities {
		numbers = append(numbers, t.lines[i][ui.FieldStockMaterial])
	}
	lk := &lookups{left: maxCodeLookups}
	materials := lk.lookUp(numbers, book{more: true}, i18n.MovementMaterialUnknown, s.orderMaterials(r.Context(), m, seen))
	body := &gen.StockTransportOrderCreate{SupplyingPlantID: from.ID, ReceivingPlantID: to.ID}
	for i := range t.lines {
		q, sent := quantities[i]
		if !sent {
			continue
		}
		v := t.lines[i]
		item := gen.StockTransportOrderItemInput{Quantity: q}
		if f := materials[v[ui.FieldStockMaterial]]; f.err != "" {
			t.fail(i, ui.FieldStockMaterial, f.err)
		} else if item.MaterialID = f.id; q.Unit == "" {
			v[ui.FieldItemUnit], item.Quantity.Unit = seen[f.id].BaseUnit, seen[f.id].BaseUnit
			if item.Quantity.Unit == "" { // picked by a person who reads the list and not the material, whose base unit it does not hold
				t.fail(i, ui.FieldItemUnit, i18n.EntryUnitNeeded)
			}
		}
		if t.fromErr == "" {
			if item.SupplyingStorageLocationID, why = orgs.locationOf(from, v[ui.FieldStockFromLocation]); why != "" {
				t.fail(i, ui.FieldStockFromLocation, why)
			}
		}
		if t.toErr == "" {
			if item.ReceivingStorageLocationID, why = orgs.locationOf(to, v[ui.FieldStockToLocation]); why != "" {
				t.fail(i, ui.FieldStockToLocation, why)
			}
		}
		body.Items = append(body.Items, item)
	}
	return body
}

// createStockOrder creates the order the form describes
// (createStockTransportOrder): done, the person goes to the order's
// page, which says so and offers its goods issue; not valid or refused,
// the form says why and keeps what was typed.
func (s *Server) createStockOrder(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewStockOrderPath, i18n.StockOrderBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permWriteStockOrders) {
		s.showStockOrderForm(w, r, p, m, http.StatusForbidden, stockOrderTyped{}, movementOrgs{}, nil)
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	orgs := s.movementOrgUnits(ctx, m)
	t := stockOrderRead(r)
	quantities := t.check(loc)
	var body *gen.StockTransportOrderCreate
	if !t.wrong() {
		body = s.resolveStockOrder(r, m, &t, orgs, quantities)
	}
	if t.wrong() {
		s.showStockOrderForm(w, r, p, m, http.StatusUnprocessableEntity, t, orgs, nil)
		return
	}
	res, err := s.API.CreateStockTransportOrder(ctx, body, gen.CreateStockTransportOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.StockTransportOrderHeaders); ok {
		http.Redirect(w, r, stockOrderPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createStockTransportOrder", res, err); show {
		s.showStockOrderForm(w, r, p, m, int(prob.Status), t, orgs, explainIn(i18n.StockOrderProblems, i18n.StockOrderCreateRefusedTitle, prob, m))
	}
}
