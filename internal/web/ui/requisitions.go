package ui

// Requisitions: the list, a requisition with its approval, its form, its submission and cancellation, and the purchase order made from it (batch 118, lane requisitions; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Requisition.

// RequisitionsPath is the requisitions' list, NewRequisitionPath the form
// of a new one.
const (
	RequisitionsPath   = purchasingPath + "/requisitions"
	NewRequisitionPath = RequisitionsPath + "/new"
)

// RequisitionPath is a requisition's page.
func RequisitionPath(id string) string { return RequisitionsPath + "/" + id }
