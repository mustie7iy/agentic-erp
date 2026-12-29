package ui

import "github.com/mustie7iy/agentic-erp/internal/web/ui/ds"

// The purchasing forms' pick lists as a person who reads every list is
// given them (lookup roll-out, lane lp): the samples components() draws
// with them are what TestFixedFieldsArePickLists finds picked.
var (
	lpUnits      = listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "BOX", Name: "Box"})
	lpCurrencies = listedOf(LookupCurrency, ds.Entry{Code: "EUR", Name: "Euro"}, ds.Entry{Code: "USD", Name: "US Dollar"})
	lpTaxCodes   = listedOf(LookupInputTaxCode, ds.Entry{Code: "V19", Name: "Input tax 19%"})
	lpTerms      = listedOf(LookupPaymentTerm, ds.Entry{Code: "NT30", Name: "30 days net"})
	lpPlants     = listedOf(LookupPlant, ds.Entry{Code: "P1", Name: "Hamburg"}, ds.Entry{Code: "P100", Name: "Hamburg"})
	lpLocations  = listedOf(LookupStorageLocation, ds.Entry{Code: "P1/S1", Name: "Main"}, ds.Entry{Code: "P100/P100S", Name: "Main"})
)

// contractPicksOf, requisitionPicksOf, poFormPicksOf, poChangePicksOf,
// rfqPicksOf and stockOrderPicksOf are each form's lists, every one
// read.
func contractPicksOf() ContractPicks {
	return ContractPicks{Supplier: listedOf(LookupSupplier), Currency: lpCurrencies, Units: lpUnits, Accounts: listedOf(LookupAccount)}
}

func requisitionPicksOf() RequisitionPicks {
	return RequisitionPicks{Supplier: listedOf(LookupSupplier), Currency: lpCurrencies, Units: lpUnits, Accounts: listedOf(LookupAccount),
		Centers: listedOf(LookupCostCenter)}
}

func poFormPicksOf() POFormPicks {
	return POFormPicks{Supplier: listedOf(LookupSupplier), Materials: listedOf(LookupMaterial), Accounts: listedOf(LookupAccount),
		Centers: listedOf(LookupCostCenter), Currency: lpCurrencies, Terms: lpTerms, Orgs: listedOf(LookupPurchasingOrg, ds.Entry{Code: "PO01", Name: "Central"}),
		Units: lpUnits, TaxCodes: lpTaxCodes, Plants: lpPlants, Locations: lpLocations}
}

func poChangePicksOf() POChangePicks {
	return POChangePicks{Company: "c1", Terms: lpTerms, TaxCodes: lpTaxCodes, Units: lpUnits, Accounts: listedOf(LookupAccount),
		Centers: listedOf(LookupCostCenter)}
}

func rfqPicksOf() RfqPicks {
	return RfqPicks{Currency: lpCurrencies, Units: lpUnits, Accounts: listedOf(LookupAccount)}
}

func stockOrderPicksOf() StockOrderPicks {
	return StockOrderPicks{Plants: lpPlants, Locations: lpLocations, Materials: listedOf(LookupMaterial), Units: lpUnits}
}
