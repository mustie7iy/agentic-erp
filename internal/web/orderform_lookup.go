package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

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
// then each line's. What a person picked from a list they read is found
// in that list, under the lookup's permissions (ADR-0087); the org units
// are read once, when a field of a person who reads no list of them
// names one.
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
	if t.supplier, why = s.supplierIn(ctx, m, company, t.v[ui.FieldSupplier]); why != "" {
		t.fail(ui.FieldSupplier, why)
	}
	if code := t.v[ui.FieldPOPurchasingOrg]; code != "" {
		id, why := s.orderPlaces(ctx, m, company, orgs).org(code)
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
	s.resolveOrderLines(ctx, m, company, ch, t.lines, s.orderPlaces(ctx, m, company, orgs))
}

// orderPlaces find the org units an order names by their codes: its
// purchasing organization, a line's plant and, under the plant, its
// storage location.
type orderPlaces struct {
	org, plant func(code string) (uuid.UUID, i18n.Key)
	location   func(plant uuid.UUID, plantCode, code string) (uuid.UUID, i18n.Key)
}

// orderPlaces are the company's: each kind found in its pick list by a
// person who reads it (pickedFinder, each code read once), else among
// the company's org units (orgs). A storage location picked is named
// with its plant (ui.LocationCode), which is the line's plant or the
// location is none of the plant's.
func (s *Server) orderPlaces(ctx context.Context, m me, company uuid.UUID, orgs func() orgBook) orderPlaces {
	p := orderPlaces{
		org: func(code string) (uuid.UUID, i18n.Key) {
			return orgs().find("purchasing_org", code, i18n.POFormOrgUnknown)
		},
		plant: func(code string) (uuid.UUID, i18n.Key) { return orgs().find("plant", code, i18n.POFormPlantUnknown) },
		location: func(plant uuid.UUID, _, code string) (uuid.UUID, i18n.Key) {
			return orgs().find(plant.String(), code, i18n.POFormLocationUnknown)
		},
	}
	picked := func(kind string) (func(string) (uuid.UUID, i18n.Key), bool) {
		find, picks := s.pickedFinder(ctx, m, kind, company)
		if !picks {
			return nil, false
		}
		type place struct {
			id  uuid.UUID
			why i18n.Key
		}
		read := map[string]place{}
		return func(code string) (uuid.UUID, i18n.Key) {
			if _, done := read[code]; !done {
				id, _, why := find(code)
				read[code] = place{id, why}
			}
			return read[code].id, read[code].why
		}, true
	}
	if find, picks := picked(ui.LookupPurchasingOrg); picks {
		p.org = find
	}
	if find, picks := picked(ui.LookupPlant); picks {
		p.plant = find
	}
	if find, picks := picked(ui.LookupStorageLocation); picks {
		p.location = func(_ uuid.UUID, plantCode, code string) (uuid.UUID, i18n.Key) {
			if under, _, named := strings.Cut(code, "/"); !named || !strings.EqualFold(under, plantCode) {
				return uuid.Nil, i18n.POFormLocationUnknown
			}
			return find(code)
		}
	}
	return p
}

// orderMaterials finds a line's material by its number: the one picked
// from the materials' list by a person who reads it (pickedEntry), whose
// description fills a line that leaves it empty, and whose base unit
// does when the person reads the materials themselves (materialFinder);
// for anyone else the material by the materials' own read, as before.
func (s *Server) orderMaterials(ctx context.Context, m me, seen map[uuid.UUID]gen.Material) finder {
	own := s.materialFinder(ctx, seen)
	if !lookupSources[ui.LookupMaterial].readable(m) {
		return own
	}
	return func(number string) (uuid.UUID, bool, i18n.Key) {
		e, _, why := s.pickedEntry(ctx, m, ui.LookupMaterial, uuid.Nil, number, false)
		switch {
		case why != "":
			return uuid.Nil, false, why
		case !e.ID.Set:
			return uuid.Nil, false, i18n.DSPickNotListed
		}
		seen[e.ID.Value] = gen.Material{ID: e.ID.Value, Number: e.Code, Description: e.Name}
		if m.may(permReadMaterials) {
			own(e.Code) // the material's base unit, which the list does not hold: a read that fails leaves the unit for the person to pick
		}
		return e.ID.Value, true, ""
	}
}

// resolveOrderLines looks up the codes the lines name: the materials by
// number, the accounts in the chart and the cost centers in a page of the
// company's (read only when a line names one), each code once and at
// most maxCodeLookups of them one by one; then each line's plant and
// storage location, what its material gives it, and its unit and tax
// code, picked from the lists drawn for their columns, held to the
// picker's rule (pickedOnce).
func (s *Server) resolveOrderLines(ctx context.Context, m me, company uuid.UUID, ch chart, lines []orderLine, places orderPlaces) {
	lk := &lookups{left: maxCodeLookups}
	seen := map[uuid.UUID]gen.Material{}
	codes := func(field string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = l.v[field]
		}
		return out
	}
	materials := lk.lookUp(codes(ui.FieldPOMaterial), book{more: true}, i18n.POFormMaterialUnknown, s.orderMaterials(ctx, m, seen))
	accounts, centers := s.accountsAndCenters(ctx, m, lk, company, book{ids: ch.byNumber, more: ch.more}, codes(ui.FieldPOAccount), codes(ui.FieldPOCostCenter))
	unit, taxCode := s.pickedOnce(ctx, m, ui.LookupUnit, uuid.Nil, &lk.left), s.pickedOnce(ctx, m, ui.LookupInputTaxCode, company, &lk.left)
	for i := range lines {
		lines[i].take(ui.FieldPOMaterial, materials)
		lines[i].take(ui.FieldPOAccount, accounts)
		lines[i].take(ui.FieldPOCostCenter, centers)
		lines[i].place(places)
		lines[i].finish(seen)
		for field, why := range map[string]i18n.Key{ui.FieldPOUnit: unit(lines[i].v[ui.FieldPOUnit]), ui.FieldPOTaxCode: taxCode(lines[i].v[ui.FieldPOTaxCode])} {
			if why != "" && lines[i].errs[field] == "" {
				lines[i].fail(field, why)
			}
		}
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
// their codes among the company's (orderPlaces).
func (l *orderLine) place(places orderPlaces) {
	plant, location := l.v[ui.FieldPOPlant], l.v[ui.FieldPOLocation]
	switch {
	case plant == "" && location == "":
		return
	case plant == "":
		l.fail(ui.FieldPOLocation, i18n.POFormLocationNeedsPlant)
		return
	}
	id, why := places.plant(plant)
	if why != "" {
		l.fail(ui.FieldPOPlant, why)
		return
	}
	l.item.PlantID = gen.NewOptUUID(id)
	if location == "" {
		return
	}
	under, why := places.location(id, plant, location)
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
// neither answer. A person who reads a kind's pick list is offered it by
// the form, and what was picked is found in that list, under the
// lookup's permissions, whatever read of the records the person lacks
// (pickedFinder, formCenters; ADR-0087); anyone else's codes are found
// by the records' own lists, as before.
func (s *Server) accountsAndCenters(ctx context.Context, m me, lk *lookups, company uuid.UUID, chart book, accounts, centers []string) (gotAccounts,
	gotCenters map[string]found) {
	find := s.accountFinder(ctx, company)
	if picked, picks := s.pickedFinder(ctx, m, ui.LookupAccount, company); picks {
		// The chart of a person who may not list the accounts is empty,
		// not the whole chart: a number is then found through the list.
		find, chart.more = picked, chart.more || !m.may(permReadAccounts)
	}
	gotAccounts = lk.lookUp(accounts, chart, i18n.EntryAccountUnknown, find)
	if !slices.ContainsFunc(centers, func(c string) bool { return c != "" }) {
		return gotAccounts, nil
	}
	known, find := s.pickedCodes(ctx, m, ui.LookupCostCenter, company, func() (book, finder) { return s.costCenters(ctx, company) })
	return gotAccounts, lk.lookUp(centers, known, i18n.EntryCostCenterUnknown, find)
}

// centerCodes are the codes of the company's cost centers by id, as
// their pick list or a page of them holds them (formCenters); none when
// the person may read neither.
func (s *Server) centerCodes(ctx context.Context, m me, company uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for code, id := range s.formCenters(ctx, m, company).ids {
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

// materialNumbers are the materials' numbers by id, as their pick list
// holds them for a person who reads it (pickedNames), else as a page of
// the materials does.
func (s *Server) materialNumbers(ctx context.Context, m me) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for id, e := range s.pickedNames(ctx, m, ui.LookupMaterial, uuid.Nil) {
		out[id] = e.Code
	}
	if len(out) > 0 {
		return out
	}
	for _, mt := range s.materials(ctx, m) {
		out[mt.ID] = mt.Number
	}
	return out
}

// purchasingOrgCode is a purchasing organization's code as an order's
// form names it: from the company's pick list for a person who reads it,
// else from the company's org units; its id when neither holds it.
func (s *Server) purchasingOrgCode(ctx context.Context, m me, company, org uuid.UUID) string {
	if e, listed := s.pickedNames(ctx, m, ui.LookupPurchasingOrg, company)[org]; listed {
		return e.Code
	}
	return s.orgUnits(ctx, m, company).code(org)
}

// orderPicks are the order form's pick lists in the company (ADR-0087):
// the suppliers, the materials, the accounts and the cost centers asked
// for as the person types; the currencies, the payment terms, the units
// and the company's purchasing organizations, tax codes of purchases,
// plants and storage locations read for their drop-downs and the lines'
// columns. draft is a draft's change, whose company the form has no
// field of.
func (s *Server) orderPicks(ctx context.Context, m me, company uuid.UUID, draft bool) ui.POFormPicks {
	p := ui.POFormPicks{Supplier: s.lookupOf(m, ui.LookupSupplier), Materials: s.lookupOf(m, ui.LookupMaterial),
		Accounts: s.lookupOf(m, ui.LookupAccount), Centers: s.lookupOf(m, ui.LookupCostCenter),
		Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Terms: s.lookupList(ctx, m, ui.LookupPaymentTerm, uuid.Nil),
		Orgs: s.lookupList(ctx, m, ui.LookupPurchasingOrg, company), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
		TaxCodes: s.lookupList(ctx, m, ui.LookupInputTaxCode, company), Plants: s.lookupList(ctx, m, ui.LookupPlant, company),
		Locations: s.lookupList(ctx, m, ui.LookupStorageLocation, company)}
	if draft {
		p.Company = company.String()
	}
	return p
}

// option is a suggestion: a code or a number, with its name beside it.
func option(code, name string) ui.Option { return ui.Option{Value: code, Text: code + " " + name} }
