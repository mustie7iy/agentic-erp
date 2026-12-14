package ui

// Configuration change requests and regression suites (batch 123, lane
// changereqs; ADR-0009, ADR-0048, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with ChangeReq, its names too (never
// Config…: internal/web's config*.go are guarded files, Change… are other
// views').

// ChangeRequestsPath is the change requests' list, NewChangeRequestPath
// the form of a new one, RegressionSuitesPath the regression suites' list.
const (
	ChangeRequestsPath   = "/change-requests"
	NewChangeRequestPath = ChangeRequestsPath + "/new"
	RegressionSuitesPath = "/regression-suites"
)

// ChangeRequestPath is a change request's page.
func ChangeRequestPath(id string) string { return ChangeRequestsPath + "/" + id }
