package web

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the form that asks an agent for a run (lookup
// roll-out, wave 3, lane la: product owner 2026-12-27 and 2026-12-28,
// ADR-0087; the form is ADR-0086's). A parameter that names something
// the tenant keeps a list of is picked from the API's pick list, read
// under the lookup's permissions: a company, a role and a plan category
// from a drop-down, a customer and a material from a search, whose value
// goes through pickedEntry. The lists are the tenant's: the form's
// company is a code, not the id a company's list is read with, so a
// plant, whose list is a company's, stays typed.

// agentRunLists are the parameters picked from a list, by name: the
// kind of list, and whether it is searched (a long one) or a drop-down.
var agentRunLists = map[string]struct {
	kind   string
	search bool
}{
	"company":  {ui.LookupCompanyCode, false},
	"role":     {ui.LookupAccessRole, false},
	"category": {ui.LookupPlanningVersion, false},
	"customer": {ui.LookupCustomer, true},
	"material": {ui.LookupMaterial, true},
}

// agentRunPicks gives the form's fields their lists: a drop-down's
// entries read, a search's as the person may read it. A searched field
// that holds an id (a page that leads here names a customer so) shows
// the entry's code in its place where the list's first page holds it.
func (s *Server) agentRunPicks(ctx context.Context, m me, f *ui.AgentRunForm) {
	for i, field := range f.Fields {
		l, listed := agentRunLists[strings.TrimPrefix(field.Name, ui.FieldAgentRunParam)]
		switch {
		case !listed:
			continue
		case !l.search:
			f.Fields[i].List, f.Fields[i].Choose = s.lookupList(ctx, m, l.kind, uuid.Nil), true
			continue
		}
		f.Fields[i].List = s.lookupOf(m, l.kind)
		if id, err := uuid.Parse(f.Values[field.Name]); err == nil {
			if e, held := s.pickedNames(ctx, m, l.kind, uuid.Nil)[id]; held {
				f.Values[field.Name] = e.Code
			}
		}
	}
}

// agentRunPicked holds the parameters searched in a list to the picker's
// rule, for a person who reads the list: each given is an entry of it,
// sent as the agent takes it (a customer by the entry's id, a material
// by its number), or its field says why and nothing is sent. A person
// who may not read a list sends what was typed, which the API judges as
// before; so it judges a drop-down's choice.
func (s *Server) agentRunPicked(ctx context.Context, m me, a askable, params map[string]string) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	for _, p := range a.params {
		l, listed := agentRunLists[p.name]
		if !listed || !l.search || params[p.name] == "" {
			continue
		}
		if p.kind != runID {
			if why := s.pickedCode(ctx, m, l.kind, uuid.Nil, params[p.name], false); why != "" {
				errs[fieldName(p, "")] = ui.FormSaid{Key: why}
			}
			continue
		}
		find, picks := s.pickedFinder(ctx, m, l.kind, uuid.Nil)
		if !picks {
			continue
		}
		id, found, why := find(params[p.name])
		if !found {
			errs[fieldName(p, "")] = ui.FormSaid{Key: why}
			continue
		}
		params[p.name] = id.String()
	}
	return errs
}
