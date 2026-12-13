package ui

import "net/url"

// Saved reports and their runs (batch 122, lane savedreports; ADR-0044,
// ADR-0076, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with SavedRep, its names too: Report… are Finance's reports
// (reports.go). The explorer links to a new report with its query
// (NewSavedReportFor).

// SavedReportsPath is the saved reports' list, NewSavedReportPath the form
// of a new one, ReportRunsPath the report runs'.
const (
	SavedReportsPath   = "/saved-reports"
	NewSavedReportPath = SavedReportsPath + "/new"
	ReportRunsPath     = "/report-runs"
)

// SavedReportPath is a saved report's page with its runs and shares.
func SavedReportPath(id string) string { return SavedReportsPath + "/" + id }

// NewSavedReportFor is the form of a new report holding the explorer's
// query, its fields as the explorer's form sent them ("" values left out).
func NewSavedReportFor(query url.Values) string { return listPath(NewSavedReportPath, query) }

// ReportRunPath is a report run's page.
func ReportRunPath(id string) string { return ReportRunsPath + "/" + id }
