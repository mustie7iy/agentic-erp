package ui

import (
	"strconv"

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
// and screens they have, as stat tiles, then the companies as the API
// lists them, the screens their permissions offer (the navigation's
// rows), and the jobs still to become a screen.
func Home(s Shell, h HomePage) templ.Component {
	return Screen(s, homePage(s, h))
}

// homePage fills the dashboard.
func homePage(s Shell, h HomePage) ds.DashboardPage {
	screens := homeScreens(s.Nav)
	return ds.DashboardPage{
		Header: ds.PageHeader{Title: ds.M(i18n.HomeTitle)},
		Notice: ds.Message{Tone: ds.Info, ID: "home-notice", Title: ds.M(i18n.HomeNotice), Body: ds.M(i18n.HomeNoticeMsg)},
		Tiles: []ds.Stat{
			{Label: ds.M(i18n.HomeCompanies), Value: count(len(h.Companies)), Span: 4},
			{Label: ds.M(i18n.HomeScreens), Value: count(len(screens)), Span: 4},
			{Label: ds.M(i18n.HomeJobs), Value: count(len(Jobs)), Span: 4},
		},
		Cards: []templ.Component{
			ds.Card{Title: ds.M(i18n.HomeCompanies), Body: homeCompanies(h.Companies), Span: 4},
			ds.Card{Title: ds.M(i18n.HomeScreens), Body: homeWork(screens), Span: 4},
			ds.Card{Title: ds.M(i18n.HomeJobs), Body: homeJobs(), Foot: ds.M(i18n.HomeJobsCount, len(Jobs)), Span: 4},
		},
	}
}

// count is a count as a tile's figure.
func count(n int) ds.Msg { return ds.Raw(strconv.Itoa(n)) }

// homeScreens are the screens the person may open: the navigation's rows
// that are links, without home itself.
func homeScreens(nav []ds.NavRow) []ds.NavRow {
	var rows []ds.NavRow
	for _, r := range nav {
		if r.Path != "" && r.Path != "/" {
			rows = append(rows, r)
		}
	}
	return rows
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

// homeWork lists the screens as links.
func homeWork(screens []ds.NavRow) templ.Component {
	var list ds.List
	for _, r := range screens {
		list = append(list, ds.ListItem{Title: ds.M(r.Label), Href: r.Path, End: ds.Glyph{Name: "chevron-right", Small: true, Flip: true}})
	}
	return list
}

// homeJobs lists the jobs still to become a screen.
func homeJobs() templ.Component {
	var list ds.List
	for _, job := range Jobs {
		list = append(list, ds.ListItem{Title: ds.M(job), End: ds.Tag{Label: ds.M(i18n.TagPlanned)}})
	}
	return list
}
