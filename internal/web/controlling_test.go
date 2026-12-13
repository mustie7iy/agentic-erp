package web

import "testing"

// TestControllingPermissions: the permissions Controlling's lanes share
// (operations.go, batch 121 scaffold) are the x-permission of the
// operations they stand for, so a lane that hides an action or a row by
// one hides it by the contract's own.
func TestControllingPermissions(t *testing.T) {
	ops, _ := contract(t)
	for name, tc := range map[string]struct{ permission, operation string }{
		"read centers":         {permReadCenters, "listCostCenters"},
		"request a center":     {permChangeCenters, "createCostCenter"},
		"request a hierarchy":  {permChangeCenters, "createHierarchy"},
		"read internal orders": {permReadIntOrders, "listInternalOrders"},
		"read settlement runs": {permReadIntOrders, "listInternalOrderSettlementRuns"},
		"read plan versions":   {permReadPlans, "listPlanCategories"},
		"read plan/actual":     {permReadPlans, "listCostCenterPlanActual"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ops[tc.operation].Permission; got != tc.permission {
				t.Errorf("%s: got %q, want %q", tc.operation, got, tc.permission)
			}
		})
	}
}

// TestAssetAndAnalyticsPermissions: the permissions batch 122's lanes
// share (operations.go, batch 122 scaffold) are the x-permission of the
// operations they stand for, as TestControllingPermissions holds
// Controlling's.
func TestAssetAndAnalyticsPermissions(t *testing.T) {
	ops, _ := contract(t)
	for name, tc := range map[string]struct{ permission, operation string }{
		"read assets":               {permReadAssets, "listAssets"},
		"read acquisitions":         {permReadAssets, "listAssetAcquisitions"},
		"read depreciation runs":    {permReadAssets, "listDepreciationRuns"},
		"read retirements":          {permReadAssets, "listAssetRetirements"},
		"acquire an asset":          {permPostAssets, "createAssetAcquisition"},
		"impair an asset":           {permPostAssets, "impairAsset"},
		"retire an asset":           {permPostAssets, "createAssetRetirement"},
		"transfer an asset":         {permPostAssets, "createAssetTransfer"},
		"create a revenue contract": {permWriteRevenue, "createRevenueContract"},
		"create a saved report":     {permWriteReports, "createReport"},
		"read the analytics model":  {permSpendAnalytics, "getAnalyticsModel"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ops[tc.operation].Permission; got != tc.permission {
				t.Errorf("%s: got %q, want %q", tc.operation, got, tc.permission)
			}
		})
	}
}
