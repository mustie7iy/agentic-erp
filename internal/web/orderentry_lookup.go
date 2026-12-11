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

// orderEntryUnread is what a list that could not be read says on the
// field that needed it: refused (a permission the person lacks), else
// failed, logged by the operation, the answer's status and its problem's
// code, never the answer itself, which may hold another party's data.
func (s *Server) orderEntryUnread(ctx context.Context, operation string, res any, err error) i18n.Key {
	prob, _ := problemOf(res) // an answer that is no problem has no status and no code
	if prob.Status == http.StatusForbidden {
		return i18n.EntryLookupRefused
	}
	s.Log.WarnContext(ctx, "web: a list of a sales form could not be read", "operation", operation, "status", prob.Status, "code", prob.Code,
		"unanswered", err != nil)
	return i18n.EntryLookupFailed
}

// orderEntryCustomer is the customer a person typed: an id as it is, else
// the customer with the number, else the one customer whose name begins
// so; or why there is none.
func (s *Server) orderEntryCustomer(ctx context.Context, typed string) (uuid.UUID, i18n.Key) {
	if id, err := uuid.Parse(typed); err == nil {
		return id, ""
	}
	customer := gen.NewOptString("customer")
	for _, by := range []gen.ListBusinessPartnersParams{{Number: gen.NewOptString(typed), Role: customer},
		{NamePrefix: gen.NewOptString(typed), Role: customer, PageSize: gen.NewOptInt32(2)}} {
		res, err := s.API.ListBusinessPartners(ctx, by)
		page, ok := res.(*gen.BusinessPartnerPage)
		switch {
		case !ok:
			return uuid.Nil, s.orderEntryUnread(ctx, "listBusinessPartners", res, err)
		case len(page.Items) == 1:
			return page.Items[0].ID, ""
		case len(page.Items) > 1:
			return uuid.Nil, i18n.OrderEntryCustomerSeveral
		}
	}
	return uuid.Nil, i18n.OrderEntryCustomerUnknown
}

// orderEntryPlants are the company's plants (listOrgUnits), none when
// they could not be read (then why: the API refuses a person who may not
// read them, who can see no company to sell in either).
func (s *Server) orderEntryPlants(ctx context.Context, company uuid.UUID) ([]gen.OrgUnit, i18n.Key) {
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{LegalEntityID: gen.NewOptUUID(company), Kind: gen.NewOptString("plant"),
		PageSize: gen.NewOptInt32(orderEntryMaxPlants)})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		return nil, s.orderEntryUnread(ctx, "listOrgUnits", res, err)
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

// orderEntryMaterialFinder finds a material by its number
// (listMaterials), keeping each it finds in seen: its description and
// base unit fill a line that leaves them empty.
func (s *Server) orderEntryMaterialFinder(ctx context.Context, seen map[uuid.UUID]gen.Material) finder {
	return func(number string) (uuid.UUID, bool, i18n.Key) {
		res, err := s.API.ListMaterials(ctx, gen.ListMaterialsParams{Number: gen.NewOptString(number)})
		page, ok := res.(*gen.MaterialPage)
		switch {
		case !ok:
			return uuid.Nil, false, s.orderEntryUnread(ctx, "listMaterials", res, err)
		case len(page.Items) == 0:
			return uuid.Nil, false, ""
		}
		seen[page.Items[0].ID] = page.Items[0]
		return page.Items[0].ID, true, ""
	}
}

// resolveOrderEntry looks up the codes the form names, in the company and
// its chart, and sets their ids, or says on each field what is not known:
// a new order's customer and plant (edit false), then each new line's
// material and account, each code once and at most maxCodeLookups of
// them one by one.
func (s *Server) resolveOrderEntry(ctx context.Context, company uuid.UUID, ch chart, t *orderEntryTyped, edit bool) {
	if !edit {
		var why i18n.Key
		if t.customer, why = s.orderEntryCustomer(ctx, t.v[ui.FieldOrderEntryCustomer]); why != "" {
			t.fail(ui.FieldOrderEntryCustomer, why)
		}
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
	materials := lk.lookUp(codes(ui.FieldOrderEntryMaterial), book{more: true}, i18n.OrderEntryMaterialUnknown, s.orderEntryMaterialFinder(ctx, seen))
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

// orderEntrySuggestions answers the forms' suggestions alone, for the
// company its address names: the customers, materials, units and plants
// a page of each list holds, each list only for a person who may read
// it, and none for one who may write neither orders nor prices.
func (s *Server) orderEntrySuggestions(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	var l ui.OrderEntryLists
	if company, err := uuid.Parse(r.URL.Query().Get(ui.FieldCompany)); err == nil && (m.may(permOrderEntryWrite) || m.may(permOrderEntryRecord)) {
		l = s.orderEntryLists(r.Context(), m, company)
	}
	s.render(w, r, http.StatusOK, ui.OrderEntrySuggestions(l))
}

// orderEntryOption is a suggestion: a code or a number, with its name
// beside it.
func orderEntryOption(code, name string) ui.Option {
	return ui.Option{Value: code, Text: code + " " + name}
}

// orderEntryLists reads the company's suggestions.
func (s *Server) orderEntryLists(ctx context.Context, m me, company uuid.UUID) ui.OrderEntryLists {
	var l ui.OrderEntryLists
	if m.may(permReadSuppliers) {
		res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Role: gen.NewOptString("customer"),
			PageSize: gen.NewOptInt32(orderEntryMaxSuggestions)})
		if page, ok := res.(*gen.BusinessPartnerPage); ok {
			for _, b := range page.Items {
				l.Customers = append(l.Customers, orderEntryOption(b.Number, b.Name))
			}
		} else {
			s.orderEntryUnread(ctx, "listBusinessPartners", res, err)
		}
	}
	if m.may(permOrderEntryMaterials) {
		l.Materials, l.Units = s.orderEntryMaterialLists(ctx)
	}
	if m.may(permReadCompanies) {
		plants, _ := s.orderEntryPlants(ctx, company) // a suggestion that cannot be read is none: the field is typed
		for _, u := range plants {
			l.Plants = append(l.Plants, orderEntryOption(u.Code, u.Name))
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
			materials = append(materials, orderEntryOption(mt.Number, mt.Description))
		}
	} else {
		s.orderEntryUnread(ctx, "listMaterials", res, err)
	}
	ures, err := s.API.ListUnitsOfMeasure(ctx)
	if list, ok := ures.(*gen.UnitOfMeasureList); ok {
		for _, u := range list.Items {
			if !u.Retired {
				units = append(units, orderEntryOption(u.Code, u.Name))
			}
		}
	} else {
		s.orderEntryUnread(ctx, "listUnitsOfMeasure", ures, err)
	}
	return materials, units
}
