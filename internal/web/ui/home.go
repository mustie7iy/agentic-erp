package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HomePage is the home page's data: the companies the person may work in,
// as the API lists them, or none.
type HomePage struct {
	Companies []string
}

// Home is the signed-in person's home, the worked example of the
// dashboard template (ds.DashboardPage, README.md): how many companies
// they may work in, as a stat tile, then the companies as the API lists
// them. The screens are in the navigation, so the home does not list
// them again (polish 2, ADR-0085).
func Home(s Shell, h HomePage) templ.Component {
	return Screen(s, homePage(h))
}

// homePage fills the dashboard.
func homePage(h HomePage) ds.DashboardPage {
	return ds.DashboardPage{
		Header: ds.PageHeader{Title: ds.M(i18n.HomeTitle)},
		Tiles:  []ds.Stat{{Label: ds.M(i18n.HomeCompanies), Value: number(len(h.Companies)), Span: 4}},
		Cards:  []templ.Component{ds.Card{Title: ds.M(i18n.HomeCompanies), Body: homeCompanies(h.Companies), Span: 6}},
	}
}

// homeCompanies are the companies by name, another party's text; none
// says what to do.
func homeCompanies(companies []string) templ.Component {
	if len(companies) == 0 {
		return ds.Empty{Icon: "building", Title: ds.M(i18n.HomeNoCompanies)}
	}
	var list ds.List
	for _, c := range companies {
		list = append(list, ds.ListItem{Title: ds.Principal{Name: c}})
	}
	return list
}
