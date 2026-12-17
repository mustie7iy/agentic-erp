package web

import (
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// navOperation is an operation's x-permission and x-also-permissions.
type navOperation struct {
	Permission string
	Also       []string
}

// alsoPermissions are the contract's operations by id.
func alsoPermissions(t *testing.T) map[string]navOperation {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(api.Spec(), &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]navOperation{}
	for _, methods := range doc.Paths {
		for _, node := range methods {
			var op struct {
				ID         string   `yaml:"operationId"`
				Permission string   `yaml:"x-permission"`
				Also       []string `yaml:"x-also-permissions"`
			}
			if err := node.Decode(&op); err == nil && op.ID != "" {
				out[op.ID] = navOperation{op.Permission, op.Also}
			}
		}
	}
	return out
}

// TestNavigationNeedsWhatThePageNeeds: a navigation row is shown only to
// a person who holds what its page's own read needs (the crawl's
// nav-nowhere findings, ADR-0052 As built: the crawl): besides one of the
// row's Any, each x-also-permission of the operations its page calls by
// one of Any, which the row's All names, and nothing more; and the
// spend's All, the reads behind its analytics queries (the spend lines'
// datasets, the organisation and the names), as the analytics' own
// Source.Permissions names them.
func TestNavigationNeedsWhatThePageNeeds(t *testing.T) {
	ops := alsoPermissions(t)
	for _, row := range ui.Navigation {
		if row.Path == "" || row.Public || row.Path == ui.SpendPath {
			continue
		}
		t.Run(row.Path, func(t *testing.T) {
			var needed []string
			for _, call := range Screens["GET "+row.Path] {
				op := ops[call.ID]
				if slices.Contains(row.Any, op.Permission) {
					needed = append(needed, op.Also...)
				}
			}
			for _, p := range needed {
				if !slices.Contains(row.All, p) && !slices.Contains(row.Any, p) {
					t.Errorf("the page's read needs %s: got the row's All %v, want it named", p, row.All)
				}
			}
			for _, p := range row.All {
				if !slices.Contains(needed, p) {
					t.Errorf("the row's All names %s: got the page's reads needing %v, want only what they need", p, needed)
				}
			}
		})
	}
	model, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	var datasets []string
	for _, metric := range []string{metricSpend, metricUnder, metricOff} {
		for _, base := range model.BaseMetrics(metric) {
			if source := model.Metric(base).Source; !slices.Contains(datasets, source) {
				datasets = append(datasets, source)
			}
		}
	}
	want := analytics.Source{Datasets: datasets}.Permissions()
	for _, row := range ui.Navigation {
		if row.Path == ui.SpendPath && (!slices.Equal(slices.Sorted(slices.Values(row.All)), slices.Sorted(slices.Values(want))) ||
			!slices.Equal(row.Any, []string{permSpendAnalytics})) {
			t.Errorf("the spend's row: got Any %v and All %v, want Any [%s] and All %v", row.Any, row.All, permSpendAnalytics, want)
		}
	}
}
