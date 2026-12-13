package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// hierData is the stack of a configured tenant whose approver reads and
// requests center changes (batch 121), all of it made through the API:
// company 2000's centers, each in its kind's standard hierarchy
// (fixture.Centers), and a node requested below the cost centers' leaf,
// waiting for approval.
type hierData struct {
	stack
	cost, leaf, change string
}

func newHierarchies(t *testing.T) hierData {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read"}, fixture.JournalPermissions...)...)
	f.Centers(t)
	d := hierData{}
	page, _ := f.Must(200, "GET", "/v1/hierarchies?kind=cost_center", "", "")
	d.cost = page["items"].([]any)[0].(map[string]any)["id"].(string)
	tree, tag := f.Must(200, "GET", "/v1/hierarchies/"+d.cost, "", "")
	for _, n := range tree["nodes"].([]any) {
		if node := n.(map[string]any); node["code"] == "LEAF" {
			d.leaf = node["id"].(string)
		}
	}
	ch, _ := f.Must(200, "POST", fmt.Sprintf("/v1/hierarchies/%s/nodes/%s:add", d.cost, d.leaf), `{"code": "OPS", "name": "Operations", "reason": "New team"}`, tag)
	d.change = ch["id"].(string)
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// checkHierarchies checks the list, a tree, a node, the request forms,
// the new hierarchy's form, the changes' list and a change's page, in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkHierarchies(t *testing.T, s hierData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	node := "/hierarchies/" + s.cost + "/nodes/" + s.leaf
	paths := []string{"/hierarchies", "/hierarchies/" + s.cost, node, node + "/add", node + "/move", node + "/remove",
		"/hierarchies/" + s.cost + "/place?node_id=" + s.leaf, "/hierarchies/new", "/center-changes", "/center-changes/" + s.change}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestHierarchiesInTheBrowser: the hierarchies' pages in English and
// French.
func TestHierarchiesInTheBrowser(t *testing.T) {
	checkHierarchies(t, newHierarchies(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestHierarchiesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestHierarchiesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkHierarchies(t, newHierarchies(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestHierJobsInTheBrowser: the controller's job as they do it, each
// state checked by axe. At a desktop's width they open the cost centers'
// tree from the list and its leaf's page; at a phone's width, in French,
// they request a new name for the leaf and are told on the change's page
// that it waits for approval.
func TestHierJobsInTheBrowser(t *testing.T) {
	s := newHierarchies(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	tree := `main table a[href="/hierarchies/` + s.cost + `"]`
	leaf := `main a[href="/hierarchies/` + s.cost + `/nodes/` + s.leaf + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/hierarchies"), chromedp.WaitReady(chromedp.CSS(tree)), chromedp.Click(chromedp.CSS(tree)),
		chromedp.WaitVisible(chromedp.CSS(leaf)), chromedp.Click(chromedp.CSS(leaf)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/nodes/"+s.leaf, "CC100")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "hierarchies-node-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/hierarchies/"+s.cost+"/nodes/"+s.leaf+"/rename"),
		chromedp.WaitVisible(chromedp.CSS("#hier-name")),
		chromedp.SetValue(chromedp.CSS("#hier-name"), "Feuille"),
		chromedp.SendKeys(chromedp.CSS("#hier-reason"), "Nom français"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#hier-rename-submit').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#hier-rename-submit")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=requested", "attend l'approbation")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "hierarchies-requested-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
