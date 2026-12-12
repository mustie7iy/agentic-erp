package ui

// Sales and operations planning: the plans, one with its lines, its form,
// fixing and submission for approval (batch 120, lane sop; ADR-0084,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Sop.

// SopPlansPath is the S&OP plans' list, NewSopPlanPath the form of a new
// one.
const (
	SopPlansPath   = planningPath + "/sop"
	NewSopPlanPath = SopPlansPath + "/new"
)

// SopPlanPath is an S&OP plan's page.
func SopPlanPath(id string) string { return SopPlansPath + "/" + id }
