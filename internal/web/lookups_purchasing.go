package web

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the purchasing screens (lookup roll-out, wave 2,
// lane lp: product owner 2026-12-28, ADR-0087): what a purchasing form
// picked, found through the API's pick lists under the lookup's
// permissions (pickedEntry's rule, lookups_sources.go), with the form's
// own company.

// supplierIn is the supplier a purchasing form names, or why there is
// none: the one picked from the list of the suppliers set up in the
// form's company, by its number, for a person who reads that list
// (pickedFinder); the supplier typed, by number or name, for one who
// does not (typedSupplier, under the suppliers' own read).
func (s *Server) supplierIn(ctx context.Context, m me, company uuid.UUID, typed string) (uuid.UUID, i18n.Key) {
	find, picks := s.pickedFinder(ctx, m, ui.LookupSupplier, company)
	if !picks {
		return s.typedSupplier(ctx, typed)
	}
	id, _, why := find(typed)
	return id, why
}

// mayNameSupplier reports whether the person can name a supplier at all:
// they read the suppliers' pick list, or the suppliers themselves.
func mayNameSupplier(m me) bool {
	return m.may(permReadSuppliers) || lookupSources[ui.LookupSupplier].readable(m)
}

// supplierListed is a document's supplier as the company's suppliers'
// pick list names it, for a person who reads that list and not the
// suppliers themselves (pickedNames: its first page, an entry no longer
// chosen anew among them); false when the list does not hold it.
func (s *Server) supplierListed(ctx context.Context, m me, company, id uuid.UUID) (gen.LookupEntry, bool) {
	e, ok := s.pickedNames(ctx, m, ui.LookupSupplier, company)[id]
	return e, ok
}

// supplierNumber is a document's supplier as its form names it: by the
// number the API's expansion gave (expanded), else by the number the
// company's pick list holds, else by its id, which is sent as it is.
// The API expands a supplier only for a person who reads suppliers, so
// without the list a person who picks would be shown an id the picker
// then refuses.
func (s *Server) supplierNumber(ctx context.Context, m me, company, id uuid.UUID, expanded string) string {
	if expanded = strings.TrimSpace(expanded); expanded != "" {
		return expanded
	}
	if e, ok := s.supplierListed(ctx, m, company, id); ok {
		return e.Code
	}
	return id.String()
}

// pickedAccounts are a company's accounts as a send finds them by
// number: for a person who reads the accounts' pick list, the list's
// entries still chosen anew and its finder (pickedCodes), so that what
// the picker offered is held to the picker's rule whatever the chart's
// own page holds (an account blocked for posting in the company is on
// that page and is no entry to choose); for anyone else the chart's
// page and the accounts' own finder, as before the lists.
func (s *Server) pickedAccounts(ctx context.Context, m me, company uuid.UUID, chart book) (book, finder) {
	return s.pickedCodes(ctx, m, ui.LookupAccount, company, func() (book, finder) { return chart, s.accountFinder(ctx, company) })
}

// accountNumbers name a company's accounts by their ids as a form shows
// a document's: by the number the chart's page holds, else, for a person
// who reads the accounts' pick list, the number its first page holds
// (read once, when the chart lacks an account); "" for one neither holds.
func (s *Server) accountNumbers(ctx context.Context, m me, company uuid.UUID, ch chart) func(uuid.UUID) string {
	var listed map[uuid.UUID]gen.LookupEntry
	return func(id uuid.UUID) string {
		if a, ok := ch.byID[id]; ok {
			return a.Number
		}
		if listed == nil {
			listed = s.pickedNames(ctx, m, ui.LookupAccount, company)
		}
		return listed[id].Code
	}
}

// formCenters are a company's cost centers by code as a form shows a
// document's: the pick list's for a person who reads it (pickedNames:
// one no longer chosen anew among them, since a draft may still name
// it and is shown its code, not its id), else the cost centers' own
// page, none without the permission to read them.
func (s *Server) formCenters(ctx context.Context, m me, company uuid.UUID) book {
	if lookupSources[ui.LookupCostCenter].readable(m) {
		b := book{ids: map[string]uuid.UUID{}, more: true}
		for id, e := range s.pickedNames(ctx, m, ui.LookupCostCenter, company) {
			b.ids[e.Code] = id
		}
		return b
	}
	if !m.may(permReadCenters) {
		return book{}
	}
	b, _ := s.costCenters(ctx, company)
	return b
}

// pickedOnce holds the codes a form's lines send as they are (a unit, a
// tax code, picked from the list drawn for their column) to the picker's
// rule (pickedCode), each code read once: why a code is no entry of its
// list, "" for one that is. Within left lookups; past them, and for a
// person who may not read the list, the API judges the code as before.
func (s *Server) pickedOnce(ctx context.Context, m me, kind string, company uuid.UUID, left *int) func(code string) i18n.Key {
	why := map[string]i18n.Key{}
	return func(code string) i18n.Key {
		if _, read := why[code]; !read && code != "" && *left > 0 {
			*left--
			why[code] = s.pickedCode(ctx, m, kind, company, code, false)
		}
		return why[code]
	}
}

// plantLists are the plants and the storage locations a form without a
// company offers (a stock transport order, between two plants of any
// companies): the org units the form reads to send their ids, as
// lists. The API's lists of plants and storage locations are a
// company's, and such a form has none to ask them with. A plant is
// listed once by its code; a storage location by its plant's code and
// its own (ui.LocationCode), since its code is unique in its plant
// only. Without a unit read the fields stay typed.
func plantLists(orgs movementOrgs) (plants, locations ui.Lookup) {
	plants, locations = ui.Lookup{Kind: ui.LookupPlant, Listed: true}, ui.Lookup{Kind: ui.LookupStorageLocation, Listed: true}
	codes, seen := map[uuid.UUID]string{}, map[string]bool{}
	for _, u := range orgs.units {
		if u.Kind == "plant" {
			if codes[u.ID] = u.Code; !seen[u.Code] {
				seen[u.Code] = true
				plants.Entries = append(plants.Entries, ds.Entry{Code: u.Code, Name: u.Name})
			}
		}
	}
	for _, u := range orgs.units {
		if plant, under := codes[u.ParentID.Or(uuid.Nil)]; under && u.Kind == "storage_location" {
			locations.Entries = append(locations.Entries, ds.Entry{Code: ui.LocationCode(plant, u.Code), Name: u.Name})
		}
	}
	return listedOrTyped(plants), listedOrTyped(locations)
}

// locationsUnder are the storage locations of one plant as a list, each
// by its own code: the list of a form whose plant is fixed (the goods
// issue of an intercompany order, from its supplying plant).
func locationsUnder(orgs movementOrgs, plant uuid.UUID) ui.Lookup {
	l := ui.Lookup{Kind: ui.LookupStorageLocation, Listed: true}
	for _, u := range orgs.units {
		if u.Kind == "storage_location" && u.ParentID.Or(uuid.Nil) == plant {
			l.Entries = append(l.Entries, ds.Entry{Code: u.Code, Name: u.Name})
		}
	}
	return listedOrTyped(l)
}

// locationOf is the storage location a line picked under its plant: the
// location's own code where the list gave it with its plant's
// (P100/FG01), which must be the line's plant; a code typed without a
// plant is the location's own, as before.
func (o movementOrgs) locationOf(plant gen.OrgUnit, code string) (uuid.UUID, i18n.Key) {
	if at, own, both := strings.Cut(code, "/"); both {
		if !strings.EqualFold(at, plant.Code) {
			return uuid.Nil, i18n.MovementLocationUnknown
		}
		code = own
	}
	return o.location(plant.ID, code)
}
