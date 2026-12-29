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
// accounts by number, picked from their lists (ADR-0087) or typed by a
// person who may not read one; the API takes ids. Each becomes its id
// here, before the write, as the journal entry's codes do (entry_lookup.go, whose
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
// names in the field (V251): the customer picked or typed there, looked
// up as the order's customer is, or said on the field not to be known. A
// field left empty sends none, and the API names the party.
func (s *Server) orderEntryParty(ctx context.Context, m me, company uuid.UUID, t *orderEntryTyped, field string) gen.OptUUID {
	typed := t.v[field]
	if typed == "" {
		return gen.OptUUID{}
	}
	id, why := s.salesCustomer(ctx, m, company, typed, false)
	if why != "" {
		t.fail(field, why)
		return gen.OptUUID{}
	}
	return gen.NewOptUUID(id)
}

// orderEntryPlantOf is the plant a new order names: the one picked from
// the company's plants, found there under the lookup's permissions by a
// person who reads that list (pickedFinder, ADR-0087), else the one
// typed (orderEntryPlant); or why there is none.
func (s *Server) orderEntryPlantOf(ctx context.Context, m me, company uuid.UUID, code string) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedFinder(ctx, m, ui.LookupPlant, company)
	if !picks {
		return s.orderEntryPlant(ctx, company, code)
	}
	id, _, why := find(code)
	return id, why
}

// orderEntryMaterials is the finder of the materials the lines name.
// A person who reads the materials' pick list picked each from it: it is
// held to the picker's rule (pickedEntry), found under the lookup's
// permissions, and, where the person reads materials too, read for the
// description and the base unit an empty line takes (materialFinder);
// without that read the line takes the entry's name as its description.
// Anyone else's numbers are found by the materials' own read, as before.
func (s *Server) orderEntryMaterials(ctx context.Context, m me, seen map[uuid.UUID]gen.Material) finder {
	own := s.materialFinder(ctx, seen)
	if l := s.lookupOf(m, ui.LookupMaterial); !l.Listed || l.Unread {
		return own
	}
	return func(number string) (uuid.UUID, bool, i18n.Key) {
		if id, err := uuid.Parse(number); err == nil {
			why := s.pickedID(ctx, m, ui.LookupMaterial, uuid.Nil, id, false) // an id the draft or the list holds, sent back as it is
			return id, why == "", why
		}
		e, _, why := s.pickedEntry(ctx, m, ui.LookupMaterial, uuid.Nil, number, false)
		switch {
		case why != "":
			return uuid.Nil, false, why
		case !e.ID.Set:
			return uuid.Nil, false, i18n.DSPickNotListed
		}
		if m.may(permReadMaterials) {
			if id, found, _ := own(number); found {
				return id, true, ""
			}
		}
		seen[e.ID.Value] = gen.Material{ID: e.ID.Value, Number: e.Code, Description: e.Name}
		return e.ID.Value, true, ""
	}
}

// orderEntryHeaderListed holds the codes the header sends as they are to
// the picker's rule (pickedCode, ADR-0087): a new order's currency, and
// the payment terms and the delivery block where they are chosen anew (a
// change keeps what its order has, whatever the lists hold today). What
// is no entry of its list is said on its field.
func (s *Server) orderEntryHeaderListed(ctx context.Context, m me, t *orderEntryTyped, so *gen.SalesOrder) {
	was := map[string]string{}
	codes := []struct{ field, kind string }{{ui.FieldOrderEntryTerm, ui.LookupPaymentTerm}, {ui.FieldOrderEntryBlock, ui.LookupDeliveryBlock}}
	if so != nil {
		was[ui.FieldOrderEntryTerm], was[ui.FieldOrderEntryBlock] = so.PaymentTermCode, so.DeliveryBlockCode.Or("")
	} else {
		codes = append(codes, struct{ field, kind string }{ui.FieldCurrency, ui.LookupCurrency})
	}
	for _, c := range codes {
		if code := t.v[c.field]; code != "" && code != was[c.field] {
			if why := s.pickedCode(ctx, m, c.kind, uuid.Nil, code, false); why != "" {
				t.fail(c.field, why)
			}
		}
	}
}

// resolveOrderEntry looks up the codes the form names, in the company and
// its chart, and sets their ids, or says on each field what is not known:
// a new order's customer, parties and plant (so nil), then each new
// line's material and account, each code once and at most
// maxCodeLookups of them one by one. What was picked from a list is
// found through the API's lookup and held to the picker's rule
// (ADR-0087): the header's codes, the lines' units and tax codes too.
func (s *Server) resolveOrderEntry(ctx context.Context, m me, company uuid.UUID, ch chart, t *orderEntryTyped, so *gen.SalesOrder) {
	s.orderEntryHeaderListed(ctx, m, t, so)
	if so == nil {
		var why i18n.Key
		if t.customer, why = s.salesCustomer(ctx, m, company, t.v[ui.FieldOrderEntryCustomer], false); why != "" {
			t.fail(ui.FieldOrderEntryCustomer, why)
		}
		t.billTo, t.payer = s.orderEntryParty(ctx, m, company, t, ui.FieldOrderEntryBillTo), s.orderEntryParty(ctx, m, company, t, ui.FieldOrderEntryPayer)
		if code := t.v[ui.FieldOrderEntryPlant]; code != "" {
			id, why := s.orderEntryPlantOf(ctx, m, company, code)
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
	materials := lk.lookUp(codes(ui.FieldOrderEntryMaterial), book{more: true}, i18n.OrderEntryMaterialUnknown, s.orderEntryMaterials(ctx, m, seen))
	known, find := s.pickedOf(ctx, m, ui.LookupAccount, company, book{ids: ch.byNumber, more: ch.more}, s.accountFinder(ctx, company))
	accounts := lk.lookUp(codes(ui.FieldOrderEntryAccount), known, i18n.EntryAccountUnknown, find)
	units := s.codesListed(ctx, m, ui.LookupUnit, uuid.Nil, lk, codes(ui.FieldOrderEntryUnit))
	taxCodes := s.codesListed(ctx, m, ui.LookupOutputTaxCode, company, lk, codes(ui.FieldOrderEntryTaxCode))
	key := s.keysPicked(ctx, m, company, &lk.left)
	for i := range t.lines {
		l := &t.lines[i]
		if l.itemNo != "" {
			continue
		}
		// A new item's key is one of the keys in use, sent as the list
		// spells it (the API prices an item by its key, compared exactly).
		if spelled, why := key(l.v[ui.FieldOrderEntryKey]); why != "" {
			l.fail(ui.FieldOrderEntryKey, why)
		} else if spelled != "" {
			l.item.ItemKey = gen.NewOptString(spelled)
		}
		l.take(ui.FieldOrderEntryMaterial, materials)
		l.take(ui.FieldOrderEntryAccount, accounts)
		l.listed(ui.FieldOrderEntryUnit, units)
		l.listed(ui.FieldOrderEntryTaxCode, taxCodes)
		l.finish(seen)
	}
}

// listed says on the line's field that its code is no entry of its list
// (why, by code: codesListed).
func (l *orderEntryLine) listed(field string, why map[string]i18n.Key) {
	if k := why[l.v[field]]; k != "" {
		l.fail(field, k)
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
