package web

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An order as a person types it names its supplier by number or by the
// beginning of its name, its accounts and materials by number, its cost
// centers, plants, storage locations and purchasing organization by code
// and its contract by number; the API takes ids. Each becomes its id
// here, before the write, as the journal entry's codes do
// (entry_lookup.go, whose lookUp, book and finders these use): an account
// from the company's chart, a cost center from a page of the company's,
// a material by the API's own filter, the org units from the company's
// page of them, the contract from the supplier's. A code that is an id is
// taken as it is: a draft's form names so what no page held. These
// lookups prepare the write and are not a page's reads; a code the API
// does not know is said on its field, and so is a lookup that fails,
// logged by its operation, status and code alone.

// The most org units, suggestions of a kind and contracts the form reads:
// the API's largest page of org units and contracts, a hundred of each
// list the form suggests from.
const (
	maxOrgUnits       = 500
	maxOrderContracts = 500
	maxSuggestions    = 100
)

// lookupUnread is what a list that could not be read says on the field
// of a form (Purchasing's or Sales') that needed it: refused (a
// permission the person lacks), else failed, logged without the answer,
// which may hold another party's data.
func (s *Server) lookupUnread(ctx context.Context, operation string, res any, err error) i18n.Key {
	if prob, _ := problemOf(res); prob.Status == http.StatusForbidden { // an answer that is no problem has no status
		return i18n.EntryLookupRefused
	}
	s.warnUnread(ctx, "web: a list of a form could not be read", operation, res, err)
	return i18n.EntryLookupFailed
}

// warnUnread logs a read that failed without failing its page: the
// operation, the answer's status and its problem's code, and whether the
// API answered at all. Never the answer or the error themselves, which
// can hold another party's data or an address with its query.
func (s *Server) warnUnread(ctx context.Context, msg, operation string, res any, err error) {
	prob, _ := problemOf(res) // an answer that is no problem has no status and no code
	s.Log.WarnContext(ctx, msg, "operation", operation, "status", prob.Status, "code", prob.Code, "unanswered", err != nil)
}

// listed is a page of one of the API's lists the person may read by perm,
// ok false when they may not or it could not be read (logged).
func listed[P any](ctx context.Context, s *Server, m me, perm, operation string, call func() (any, error)) (P, bool) {
	var none P
	if !m.may(perm) {
		return none, false
	}
	res, err := call()
	page, ok := res.(P)
	if !ok {
		s.lookupUnread(ctx, operation, res, err)
	}
	return page, ok
}

// orgBook are a company's org units as a page of listOrgUnits holds
// them: a plant's or a purchasing organization's id by its kind and code,
// a storage location's by its plant's id and its code, and why they
// could not be read.
type orgBook struct {
	ids   map[string]uuid.UUID
	units []gen.OrgUnit
	err   i18n.Key
}

// orgUnits reads the company's org units.
func (s *Server) orgUnits(ctx context.Context, m me, company uuid.UUID) orgBook {
	b := orgBook{ids: map[string]uuid.UUID{}}
	if !m.may(permReadCompanies) {
		b.err = i18n.EntryLookupRefused
		return b
	}
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxOrgUnits)})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		b.err = s.lookupUnread(ctx, "listOrgUnits", res, err)
		return b
	}
	b.units = page.Items
	for _, u := range page.Items {
		under := u.Kind
		if parent, ok := u.ParentID.Get(); ok && u.Kind == "storage_location" {
			under = parent.String()
		}
		b.ids[under+" "+u.Code] = u.ID
	}
	return b
}

// find is the id of the unit with the code under a kind, or a plant's
// id for a storage location; a code that is an id is the id. Else why
// there is none: the units could not be read, or none has the code.
func (b orgBook) find(under, code string, unknown i18n.Key) (uuid.UUID, i18n.Key) {
	if id, err := uuid.Parse(code); err == nil {
		return id, ""
	}
	if id, ok := b.ids[under+" "+code]; ok {
		return id, ""
	}
	if b.err != "" {
		return uuid.Nil, b.err
	}
	return uuid.Nil, unknown
}

// code is the unit's code, its id when the page does not hold it.
func (b orgBook) code(id uuid.UUID) string {
	for _, u := range b.units {
		if u.ID == id {
			return u.Code
		}
	}
	return id.String()
}

// typedSupplier is the supplier a person typed in a purchasing form (an
// order's, a requisition's, a contract's).
func (s *Server) typedSupplier(ctx context.Context, typed string) (uuid.UUID, i18n.Key) {
	return s.typedPartner(ctx, typed, gen.ListBusinessPartnersParams{}, gen.NewOptString("supplier"), i18n.POFormSupplierSeveral,
		i18n.POFormSupplierUnknown)
}

// typedCustomer is the customer a person typed in a sales form or filter
// (an order's, a quotation's, an invoice's, a statement's, an incoming
// payment's): only a partner in the role is found, by number or name.
func (s *Server) typedCustomer(ctx context.Context, typed string) (uuid.UUID, i18n.Key) {
	customer := gen.NewOptString("customer")
	return s.typedPartner(ctx, typed, gen.ListBusinessPartnersParams{Role: customer}, customer, i18n.CustomerTypedSeveral,
		i18n.CustomerTypedUnknown)
}

// typedPartner is the partner a person typed: an id as it is, else the
// partner with the number (byNumber's filter beside it), else the one
// partner in the role whose name begins so; or why there is none
// (several, unknown, or the lookup refused or failed: lookupUnread).
func (s *Server) typedPartner(ctx context.Context, typed string, byNumber gen.ListBusinessPartnersParams, role gen.OptString,
	several, unknown i18n.Key) (uuid.UUID, i18n.Key) {
	b, why := s.typedPartnerOf(ctx, typed, byNumber, role, several, unknown)
	return b.ID, why
}

// typedPartnerOf is typedPartner's partner as the API gave it, its number
// and name with its id; an id typed is taken as it is, without them.
func (s *Server) typedPartnerOf(ctx context.Context, typed string, byNumber gen.ListBusinessPartnersParams, role gen.OptString,
	several, unknown i18n.Key) (gen.BusinessPartner, i18n.Key) {
	if id, err := uuid.Parse(typed); err == nil {
		return gen.BusinessPartner{ID: id}, ""
	}
	byNumber.Number = gen.NewOptString(typed)
	for _, by := range []gen.ListBusinessPartnersParams{byNumber, {NamePrefix: gen.NewOptString(typed), Role: role, PageSize: gen.NewOptInt32(2)}} {
		res, err := s.API.ListBusinessPartners(ctx, by)
		page, ok := res.(*gen.BusinessPartnerPage)
		switch {
		case !ok:
			return gen.BusinessPartner{}, s.lookupUnread(ctx, "listBusinessPartners", res, err)
		case len(page.Items) == 1:
			return page.Items[0], ""
		case len(page.Items) > 1:
			return gen.BusinessPartner{}, several
		}
	}
	return gen.BusinessPartner{}, unknown
}

// typedCustomerOf is typedCustomer's customer as the API gave it.
func (s *Server) typedCustomerOf(ctx context.Context, typed string) (gen.BusinessPartner, i18n.Key) {
	customer := gen.NewOptString("customer")
	return s.typedPartnerOf(ctx, typed, gen.ListBusinessPartnersParams{Role: customer}, customer, i18n.CustomerTypedSeveral,
		i18n.CustomerTypedUnknown)
}

// orderContract is the contract the person typed: an id as it is, else
// the company's contract with the supplier under the number
// (listContracts); or why there is none.
func (s *Server) orderContract(ctx context.Context, company, supplier uuid.UUID, typed string) (uuid.UUID, i18n.Key) {
	if id, err := uuid.Parse(typed); err == nil {
		return id, ""
	}
	res, err := s.API.ListContracts(ctx, gen.ListContractsParams{LegalEntityID: gen.NewOptUUID(company), SupplierID: gen.NewOptUUID(supplier),
		PageSize: gen.NewOptInt32(maxOrderContracts)})
	page, ok := res.(*gen.ContractPage)
	if !ok {
		return uuid.Nil, s.lookupUnread(ctx, "listContracts", res, err)
	}
	for _, c := range page.Items {
		if c.DocumentNumber == typed {
			return c.ID, ""
		}
	}
	return uuid.Nil, i18n.POFormContractUnknown
}

// materialFinder finds a material by its number (listMaterials), keeping
// each it finds in seen: its description and base unit fill a line that
// leaves them empty.
func (s *Server) materialFinder(ctx context.Context, seen map[uuid.UUID]gen.Material) finder {
	return func(number string) (uuid.UUID, bool, i18n.Key) {
		res, err := s.API.ListMaterials(ctx, gen.ListMaterialsParams{Number: gen.NewOptString(number)})
		page, ok := res.(*gen.MaterialPage)
		switch {
		case !ok:
			return uuid.Nil, false, s.lookupUnread(ctx, "listMaterials", res, err)
		case len(page.Items) == 0:
			return uuid.Nil, false, ""
		}
		seen[page.Items[0].ID] = page.Items[0]
		return page.Items[0].ID, true, ""
	}
}

// resolveOrder looks up the codes the form names, in the company and its
// chart, and sets their ids, or says on each field what is not known: the
// supplier, the purchasing organization and the contract of the header,
// then each line's. The org units are read once, when a field names one.
func (s *Server) resolveOrder(ctx context.Context, m me, company uuid.UUID, ch chart, t *orderTyped) {
	var read *orgBook
	orgs := func() orgBook {
		if read == nil {
			b := s.orgUnits(ctx, m, company)
			read = &b
		}
		return *read
	}
	var why i18n.Key
	if t.supplier, why = s.typedSupplier(ctx, t.v[ui.FieldSupplier]); why != "" {
		t.fail(ui.FieldSupplier, why)
	}
	if code := t.v[ui.FieldPOPurchasingOrg]; code != "" {
		id, why := orgs().find("purchasing_org", code, i18n.POFormOrgUnknown)
		if why != "" {
			t.fail(ui.FieldPOPurchasingOrg, why)
		}
		t.purchasingOrg = gen.NewOptUUID(id)
	}
	if number := t.v[ui.FieldPOContract]; number != "" && t.errs[ui.FieldSupplier].Key == "" {
		id, why := s.orderContract(ctx, company, t.supplier, number)
		if why != "" {
			t.fail(ui.FieldPOContract, why)
		}
		t.contract = gen.NewOptUUID(id)
	}
	s.resolveOrderLines(ctx, company, ch, t.lines, orgs)
}

// resolveOrderLines looks up the codes the lines name: the materials by
// number, the accounts in the chart and the cost centers in a page of the
// company's (read only when a line names one), each code once and at
// most maxCodeLookups of them one by one; then each line's plant and
// storage location, and what its material gives it.
func (s *Server) resolveOrderLines(ctx context.Context, company uuid.UUID, ch chart, lines []orderLine, orgs func() orgBook) {
	lk := &lookups{left: maxCodeLookups}
	seen := map[uuid.UUID]gen.Material{}
	codes := func(field string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = l.v[field]
		}
		return out
	}
	materials := lk.lookUp(codes(ui.FieldPOMaterial), book{more: true}, i18n.POFormMaterialUnknown, s.materialFinder(ctx, seen))
	accounts, centers := s.accountsAndCenters(ctx, lk, company, book{ids: ch.byNumber, more: ch.more}, codes(ui.FieldPOAccount), codes(ui.FieldPOCostCenter))
	for i := range lines {
		lines[i].take(ui.FieldPOMaterial, materials)
		lines[i].take(ui.FieldPOAccount, accounts)
		lines[i].take(ui.FieldPOCostCenter, centers)
		lines[i].place(orgs)
		lines[i].finish(seen)
	}
}

// take sets the id the line's code of the field was looked up to, or
// says on the field why it has none.
func (l *orderLine) take(field string, got map[string]found) {
	f, named := got[l.v[field]]
	switch {
	case !named:
	case f.err == i18n.EntryTooManyCodes:
		l.fail(field, i18n.POFormTooManyCodes)
	case f.err != "":
		l.fail(field, f.err)
	default:
		if l.ids == nil {
			l.ids = map[string]uuid.UUID{}
		}
		l.ids[field] = f.id
	}
}

// place sets the line's plant and, under it, its storage location, by
// their codes among the company's org units.
func (l *orderLine) place(orgs func() orgBook) {
	plant, location := l.v[ui.FieldPOPlant], l.v[ui.FieldPOLocation]
	switch {
	case plant == "" && location == "":
		return
	case plant == "":
		l.fail(ui.FieldPOLocation, i18n.POFormLocationNeedsPlant)
		return
	}
	id, why := orgs().find("plant", plant, i18n.POFormPlantUnknown)
	if why != "" {
		l.fail(ui.FieldPOPlant, why)
		return
	}
	l.item.PlantID = gen.NewOptUUID(id)
	if location == "" {
		return
	}
	under, why := orgs().find(id.String(), location, i18n.POFormLocationUnknown)
	if why != "" {
		l.fail(ui.FieldPOLocation, why)
		return
	}
	l.item.StorageLocationID = gen.NewOptUUID(under)
}

// finish completes the item that is sent with the ids looked up: its
// account, its cost center and its material, whose description and base
// unit the line takes where it left them empty (shown so when the form
// is rendered again); a line still without one of them says so.
func (l *orderLine) finish(seen map[uuid.UUID]gen.Material) {
	it := &l.item
	it.AccountID = l.ids[ui.FieldPOAccount]
	if id, ok := l.ids[ui.FieldPOCostCenter]; ok {
		it.CostCenterID = gen.NewOptUUID(id)
	}
	if id, ok := l.ids[ui.FieldPOMaterial]; ok {
		it.MaterialID = gen.NewOptUUID(id)
		if l.v[ui.FieldPODescription] == "" {
			l.v[ui.FieldPODescription] = seen[id].Description
		}
		if l.v[ui.FieldPOUnit] == "" {
			l.v[ui.FieldPOUnit] = seen[id].BaseUnit
		}
	}
	l.named(true)
	it.Description, it.Quantity.Unit = l.v[ui.FieldPODescription], l.v[ui.FieldPOUnit]
}

// accountsAndCenters looks up the accounts and the cost centers the
// lines of a purchasing form name by their codes (an order's, a
// requisition's, an order change's added items), within the form's
// budget of lookups: the accounts against the chart already read, the
// cost centers read only when a line names one. A code left empty is in
// neither answer.
func (s *Server) accountsAndCenters(ctx context.Context, lk *lookups, company uuid.UUID, chart book, accounts, centers []string) (gotAccounts,
	gotCenters map[string]found) {
	gotAccounts = lk.lookUp(accounts, chart, i18n.EntryAccountUnknown, s.accountFinder(ctx, company))
	if !slices.ContainsFunc(centers, func(c string) bool { return c != "" }) {
		return gotAccounts, nil
	}
	known, find := s.costCenters(ctx, company)
	return gotAccounts, lk.lookUp(centers, known, i18n.EntryCostCenterUnknown, find)
}

// centerCodes are the codes of the company's cost centers by id, as a
// page of them holds them; none when the person may not read them.
func (s *Server) centerCodes(ctx context.Context, m me, company uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if !m.may(permReadCenters) {
		return out
	}
	known, _ := s.costCenters(ctx, company)
	for code, id := range known.ids {
		out[id] = code
	}
	return out
}

// materials are a page of the tenant's materials, none when the person
// may not read them or they could not be read.
func (s *Server) materials(ctx context.Context, m me) []gen.Material {
	page, ok := listed[*gen.MaterialPage](ctx, s, m, permReadMaterials, "listMaterials", func() (any, error) {
		return s.API.ListMaterials(ctx, gen.ListMaterialsParams{PageSize: gen.NewOptInt32(maxSuggestions)})
	})
	if !ok {
		return nil
	}
	return page.Items
}

// materialNumbers are the materials' numbers by id.
func (s *Server) materialNumbers(ctx context.Context, m me) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, mt := range s.materials(ctx, m) {
		out[mt.ID] = mt.Number
	}
	return out
}

// orderFormSuggestions answers the form's suggestions alone, for the
// company its address names: the suppliers, materials, cost centers,
// units and org units a page of each list holds, each list only for a
// person who may read it, and none for one who may not create orders.
func (s *Server) orderFormSuggestions(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	var l ui.POFormLists
	if company, err := uuid.Parse(r.URL.Query().Get(ui.FieldCompany)); err == nil && m.may(permCreateOrders) {
		l = s.orderLists(r.Context(), m, company)
	}
	s.render(w, r, http.StatusOK, ui.POFormSuggestions(l))
}

// option is a suggestion: a code or a number, with its name beside it.
func option(code, name string) ui.Option { return ui.Option{Value: code, Text: code + " " + name} }

// orderLists reads the company's suggestions.
func (s *Server) orderLists(ctx context.Context, m me, company uuid.UUID) ui.POFormLists {
	var l ui.POFormLists
	if page, ok := listed[*gen.BusinessPartnerPage](ctx, s, m, permReadSuppliers, "listBusinessPartners", func() (any, error) {
		return s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Role: gen.NewOptString("supplier"), PageSize: gen.NewOptInt32(maxSuggestions)})
	}); ok {
		for _, b := range page.Items {
			l.Suppliers = append(l.Suppliers, option(b.Number, b.Name))
		}
	}
	for _, mt := range s.materials(ctx, m) {
		l.Materials = append(l.Materials, option(mt.Number, mt.Description))
	}
	if page, ok := listed[*gen.CostCenterPage](ctx, s, m, permReadCenters, "listCostCenters", func() (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxSuggestions)})
	}); ok {
		for _, c := range page.Items {
			l.Centers = append(l.Centers, option(c.Code, c.Name))
		}
	}
	if list, ok := listed[*gen.UnitOfMeasureList](ctx, s, m, permReadMaterials, "listUnitsOfMeasure", func() (any, error) {
		return s.API.ListUnitsOfMeasure(ctx)
	}); ok {
		for _, u := range list.Items {
			if !u.Retired {
				l.Units = append(l.Units, option(u.Code, u.Name))
			}
		}
	}
	for _, u := range s.orgUnits(ctx, m, company).units {
		switch u.Kind {
		case "plant":
			l.Plants = append(l.Plants, option(u.Code, u.Name))
		case "storage_location":
			l.Locations = append(l.Locations, option(u.Code, u.Name))
		case "purchasing_org":
			l.Orgs = append(l.Orgs, option(u.Code, u.Name))
		}
	}
	return l
}
