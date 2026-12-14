package ui

import "testing"

// TestAssetPaths: the addresses Finance's lanes of batch 122 link to each
// other by (a fixed asset and its forms, an acquisition from a clearing
// line or for an asset, an impairment, a retirement and a transfer for an
// asset, a depreciation run, the asset history sheet, a lease and a lease
// run, a revenue contract and a sales order's new one, the recognition
// runs) are the ones their routes are registered at (batch 122 scaffold).
func TestAssetPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"fixed assets":        {FixedAssetsPath, "/fixed-assets"},
		"fixed asset":         {FixedAssetPath("a1"), "/fixed-assets/a1"},
		"new fixed asset":     {NewFixedAssetPath, "/fixed-assets/new"},
		"acquisitions":        {AcquisitionsPath, "/asset-acquisitions"},
		"acquisition":         {AcquisitionPath("q1"), "/asset-acquisitions/q1"},
		"acquire from a line": {NewAcquisitionFor("l 1"), "/asset-acquisitions/new?source=l+1"},
		"acquire an asset":    {NewAcquisitionForAsset("a1"), "/asset-acquisitions/new?asset=a1"},
		"clearing items":      {ClearingItemsPath, "/asset-clearing-items"},
		"impairments":         {ImpairmentsPath, "/asset-impairments"},
		"impairment":          {ImpairmentPath("i1"), "/asset-impairments/i1"},
		"impair an asset":     {NewImpairmentFor("a1"), "/asset-impairments/new?asset=a1"},
		"retirements":         {RetirementsPath, "/asset-retirements"},
		"retirement":          {RetirementPath("r1"), "/asset-retirements/r1"},
		"retire an asset":     {NewRetirementFor("a1"), "/asset-retirements/new?asset=a1"},
		"transfers":           {TransfersPath, "/asset-transfers"},
		"transfer":            {TransferPath("t1"), "/asset-transfers/t1"},
		"transfer an asset":   {NewTransferFor("a1"), "/asset-transfers/new?asset=a1"},
		"depreciation runs":   {DepreciationRunsPath, "/depreciation-runs"},
		"depreciation run":    {DepreciationRunPath("d1"), "/depreciation-runs/d1"},
		"asset history sheet": {AssetHistorySheetPath, "/asset-history-sheet"},
		"leases":              {LeasesPath, "/leases"},
		"lease":               {LeasePath("c1"), "/leases/c1"},
		"lease runs":          {LeaseRunsPath, "/lease-runs"},
		"lease run":           {LeaseRunPath("n1"), "/lease-runs/n1"},
		"revenue contracts":   {RevenueContractsPath, "/revenue-contracts"},
		"revenue contract":    {RevenueContractPath("c1"), "/revenue-contracts/c1"},
		"an order's contract": {NewRevenueContractFor("o 1"), "/revenue-contracts/new?order=o+1"},
		"recognition runs":    {RevenueRunsPath, "/revenue-runs"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
