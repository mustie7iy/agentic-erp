package web

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A sales order as a person types it names its customer by number or by
// the beginning of its name, its plant by code, its materials and revenue
// accounts by number; the API takes ids. Each becomes its id here, before
// the write, as the journal entry's codes do (entry_lookup.go, whose
// lookups, book and accountFinder these use): the customer by the API's
// filters, the plant from the company's plants, a material by the API's
// own filter, an account from the company's chart. A code that is an id
// is taken as it is. These lookups prepare the write and are not a page's
// reads; a code the API does not know is said on its field, and so is a
// lookup that fails, logged by its operation, status and code alone.

// The most plants and suggestions of a kind the forms read: the API's
// largest page of org units, a hundred of each list the form suggests
// from.
const (
	orderEntryMaxPlants      = 500
	orderEntryMaxSuggestions = 100
)

// orderEntryPlants are the company's plants (listOrgUnits), none when
// they could not be read (then why: the API refuses a person who may not
// read them, who can see no company to sell in either).
func (s *Server) orderEntryPlants(ctx context.Context, company uuid.UUID) ([]gen.OrgUnit, i18n.Key) {
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{LegalEntityID: gen.NewOptUUID(company), Kind: gen.NewOptString("plant"),
		PageSize: gen.NewOptInt32(orderEntryMaxPlants)})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		return nil, s.lookupUnread(ctx, "listOrgUnits", res, err)
	}
	return page.Items, ""
}

// orderEntryPlant is the plant a person typed: an id as it is, else the
// company's plant with the code; or why there is none.
func (s *Server) orderEntryPlant(ctx context.Context, company uuid.UUID, typed string) (uuid.UUID, i18n.Key) {
	if id, err := uuid.Parse(typed); err == nil {
		return id, ""
	}
	plants, why := s.orderEntryPlants(ctx, company)
	for _, u := range plants {
		if u.Code == typed {
			return u.ID, ""
		}
	}
	if why != "" {
		return uuid.Nil, why
	}
	return uuid.Nil, i18n.OrderEntryPlantUnknown
}

// orderEntryParty is the bill-to party or the payer a new order's form
// names in the field (V251): the customer typed there, looked up as the
// order's customer is, or said on the field not to be known. A field left
// empty sends none, and the API names the party.
func (s *Server) orderEntryParty(ctx context.Context, t *orderEntryTyped, field string) gen.OptUUID {
	typed := t.v[field]
	if typed == "" {
		return gen.OptUUID{}
	}
	id, why := s.typedCustomer(ctx, typed)
	if why != "" {
		t.fail(field, why)
		return gen.OptUUID{}
	}
	return gen.NewOptUUID(id)
}

// resolveOrderEntry looks up the codes the form names, in the company and
// its chart, and sets their ids, or says on each field what is not known:
// a new order's customer and plant (edit false), then each new line's
// material and account, each code once and at most maxCodeLookups of
// them one by one.
func (s *Server) resolveOrderEntry(ctx context.Context, company uuid.UUID, ch chart, t *orderEntryTyped, edit bool) {
	if !edit {
		var why i18n.Key
		if t.customer, why = s.typedCustomer(ctx, t.v[ui.FieldOrderEntryCustomer]); why != "" {
			t.fail(ui.FieldOrderEntryCustomer, why)
		}
		t.billTo, t.payer = s.orderEntryParty(ctx, t, ui.FieldOrderEntryBillTo), s.orderEntryParty(ctx, t, ui.FieldOrderEntryPayer)
		if code := t.v[ui.FieldOrderEntryPlant]; code != "" {
			id, why := s.orderEntryPlant(ctx, company, code)
			if why != "" {
				t.fail(ui.FieldOrderEntryPlant, why)
			}
			t.plant = gen.NewOptUUID(id)
		}
	}
	codes := func(field string) []string {
		var out []string
		for _, l := range t.lines {
			if l.itemNo == "" {
				out = append(out, l.v[field])
			}
		}
		return out
	}
	lk := &lookups{left: maxCodeLookups}
	seen := map[uuid.UUID]gen.Material{}
	materials := lk.lookUp(codes(ui.FieldOrderEntryMaterial), book{more: true}, i18n.OrderEntryMaterialUnknown, s.materialFinder(ctx, seen))
	accounts := lk.lookUp(codes(ui.FieldOrderEntryAccount), book{ids: ch.byNumber, more: ch.more}, i18n.EntryAccountUnknown, s.accountFinder(ctx, company))
	for i := range t.lines {
		l := &t.lines[i]
		if l.itemNo != "" {
			continue
		}
		l.take(ui.FieldOrderEntryMaterial, materials)
		l.take(ui.FieldOrderEntryAccount, accounts)
		l.finish(seen)
	}
}

// take sets the id the line's code of the field was looked up to, or
// says on the field why it has none.
func (l *orderEntryLine) take(field string, got map[string]found) {
	f, named := got[l.v[field]]
	switch {
	case !named:
	case f.err == i18n.EntryTooManyCodes:
		l.fail(field, i18n.OrderEntryTooManyCodes)
	case f.err != "":
		l.fail(field, f.err)
	default:
		if l.ids == nil {
			l.ids = map[string]uuid.UUID{}
		}
		l.ids[field] = f.id
	}
}

// finish completes the item that is sent with the ids looked up: its
// account and its material, whose description and base unit the line
// takes where it left them empty (shown so when the form is rendered
// again); a line still without a description or a unit says so.
func (l *orderEntryLine) finish(seen map[uuid.UUID]gen.Material) {
	it := &l.item
	it.AccountID = l.ids[ui.FieldOrderEntryAccount]
	if id, ok := l.ids[ui.FieldOrderEntryMaterial]; ok {
		it.MaterialID = gen.NewOptUUID(id)
		if l.v[ui.FieldOrderEntryDescription] == "" {
			l.v[ui.FieldOrderEntryDescription] = seen[id].Description
		}
		if l.v[ui.FieldOrderEntryUnit] == "" {
			l.v[ui.FieldOrderEntryUnit] = seen[id].BaseUnit
		}
	}
	l.named(true)
	if d := l.v[ui.FieldOrderEntryDescription]; d != "" {
		it.Description = gen.NewOptString(d)
	}
	it.Quantity.Unit = l.v[ui.FieldOrderEntryUnit]
}

// formSuggestions answers the forms' suggestions alone, for the
// company its address names: the customers, materials, units and plants
// a page of each list holds, each list only for a person who may read
// it, and none for one who may write neither orders nor prices.
func (s *Server) formSuggestions(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	var l ui.OrderEntryLists
	if company, err := uuid.Parse(r.URL.Query().Get(ui.FieldCompany)); err == nil && (m.may(permWriteSalesOrders) || m.may(permOrderEntryRecord)) {
		l = s.orderEntryLists(r.Context(), m, company)
	}
	s.render(w, r, http.StatusOK, ui.OrderEntrySuggestions(l))
}

// orderEntryLists reads the company's suggestions.
func (s *Server) orderEntryLists(ctx context.Context, m me, company uuid.UUID) ui.OrderEntryLists {
	var l ui.OrderEntryLists
	if m.may(permReadSuppliers) {
		res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Role: gen.NewOptString("customer"),
			PageSize: gen.NewOptInt32(orderEntryMaxSuggestions)})
		if page, ok := res.(*gen.BusinessPartnerPage); ok {
			for _, b := range page.Items {
				l.Customers = append(l.Customers, option(b.Number, b.Name))
			}
		} else {
			s.lookupUnread(ctx, "listBusinessPartners", res, err)
		}
	}
	if m.may(permReadMaterials) {
		l.Materials, l.Units = s.orderEntryMaterialLists(ctx)
	}
	if m.may(permReadCompanies) {
		plants, _ := s.orderEntryPlants(ctx, company) // a suggestion that cannot be read is none: the field is typed
		for _, u := range plants {
			l.Plants = append(l.Plants, option(u.Code, u.Name))
		}
	}
	return l
}

// orderEntryMaterialLists are a page of the tenant's materials and the
// units of measure in use, as suggestions.
func (s *Server) orderEntryMaterialLists(ctx context.Context) (materials, units []ui.Option) {
	res, err := s.API.ListMaterials(ctx, gen.ListMaterialsParams{PageSize: gen.NewOptInt32(orderEntryMaxSuggestions)})
	if page, ok := res.(*gen.MaterialPage); ok {
		for _, mt := range page.Items {
			materials = append(materials, option(mt.Number, mt.Description))
		}
	} else {
		s.lookupUnread(ctx, "listMaterials", res, err)
	}
	ures, err := s.API.ListUnitsOfMeasure(ctx)
	if list, ok := ures.(*gen.UnitOfMeasureList); ok {
		for _, u := range list.Items {
			if !u.Retired {
				units = append(units, option(u.Code, u.Name))
			}
		}
	} else {
		s.lookupUnread(ctx, "listUnitsOfMeasure", ures, err)
	}
	return materials, units
}
