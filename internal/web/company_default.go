package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The company a screen opens on when its address names none (batch 131,
// lane defaults). Nothing the workspace can read today names a person's
// own company: getCurrentPrincipal lists the companies of a person scoped
// to some (listLegalEntities already lists those alone) and none for one
// who may act in all, and the session holds no company. What it can read
// is the company the person last looked at: the address of the page the
// person came from (the Referer, which the workspace's Referrer-Policy,
// same-origin, sends between its own pages alone), as SAP's GUI fills a
// company code field with the value last entered in the session (its
// SET/GET parameter BUK). So a screen opens on the company its address
// names; else on the one the page before named, when the person may see
// it (it is one of the options the API listed for the person); else on
// the first of the options, by name, as before.

// companyParams are the names a page's address gives its company under:
// the filters' legal_entity_id and the explorer's, the metrics' and the
// saved reports' company.
var companyParams = []string{ui.FieldCompany, ui.FieldExploreCompany}

// recentCompany is the company the page the person came from names in its
// address; "" when there is none. It is only ever a candidate:
// defaultCompany takes it when the API listed it for the person.
func recentCompany(r *http.Request) string { return recentParam(r, companyParams...) }

// recentParam is the first of the named values the address of the page
// the person came from holds; "" when it holds none, or the page is not
// one of the workspace's own (another host).
func recentParam(r *http.Request, names ...string) string {
	from, err := url.Parse(r.Referer())
	if err != nil || from.Host != r.Host {
		return ""
	}
	q := from.Query()
	for _, name := range names {
		if v := q.Get(name); v != "" {
			return v
		}
	}
	return ""
}

// defaultCompany is the company a screen is of: the one asked for (its
// address or form names it; the API judges it), else the recent one when
// it is among the options, else the first option; "" without either. The
// default is marked chosen.
func defaultCompany(asked, recent string, options []ui.Option) string {
	if asked != "" || len(options) == 0 {
		return asked
	}
	// An option's value is a company's id, never "": no recent company
	// finds none.
	i := max(0, slices.IndexFunc(options, func(o ui.Option) bool { return o.Value == recent }))
	options[i].Selected = true
	return options[i].Value
}

// defaultCompanyIn is defaultCompany of the company the address's query q
// names, the default written back into q: every link the page builds from
// q (its next page, its tabs, its downloads) then carries the company it
// shows. A link without it would be judged afresh, with another Referer:
// a next page of another company's, under a page token the API binds to
// the company it was given for.
func defaultCompanyIn(q url.Values, recent string, options []ui.Option) string {
	asked := q.Get(ui.FieldCompany)
	company := defaultCompany(asked, recent, options)
	if asked == "" && company != "" {
		q.Set(ui.FieldCompany, company)
	}
	return company
}

// defaultPlant is the plant a screen of one plant is of when its address
// names none: the plant the page before named, when it is one of the
// plants the API listed for the person; else the first, in the API's
// order, of the recent company's plants; else the first plant; "" without
// plants.
func defaultPlant(r *http.Request, plants []gen.OrgUnit) string {
	if len(plants) == 0 {
		return ""
	}
	plant, company := recentParam(r, ui.FieldPlant), recentCompany(r)
	i := slices.IndexFunc(plants, func(u gen.OrgUnit) bool { return u.ID.String() == plant })
	if i < 0 {
		i = max(0, slices.IndexFunc(plants, func(u gen.OrgUnit) bool { return u.LegalEntityID.String() == company }))
	}
	return plants[i].ID.String()
}
