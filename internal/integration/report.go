package integration

import (
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
)

// Report is a migration run's report as it is stored with the run, and as
// the contract's MigrationRunReport declares it (reportToAPI;
// TestReportMatchesContract holds the two to the same keys, the extract's
// tables named in lower case in the contract, extractToAPI). The extract's
// counts and the quality gate's findings are written when the run starts;
// the load's part once the gate passed, and the reconciliation's once the
// run is reconciled. Stored reports are decoded leniently (encoding/json),
// so a report written before a key existed still reads, without it.
type Report struct {
	Extract map[string]int `json:"extract"` // rows per SAP table (sap.Extract.Counts)
	Quality []Issue        `json:"quality"`
	*LoadResult
	*Reconciliation
}

// LoadResult is the load's part of a report: the rows it refused or noted,
// and what it created.
type LoadResult struct {
	Refusals []Issue      `json:"load"`
	Loaded   LoadedCounts `json:"loaded"`
	// PriceBatches are the price batches the load recorded of SAP's
	// condition records (V277), by which its records are listed.
	PriceBatches []PriceBatchRef `json:"price_batches,omitempty"`
	// SalesOrdersRemaining are the open sales orders the load left for the
	// next run, beyond the most one run takes over (V258).
	SalesOrdersRemaining int `json:"sales_orders_remaining,omitempty"`
	// CustomerExposures are the credit exposures of the customers whose
	// open sales orders the load took over, read again after them (V258).
	CustomerExposures []CustomerExposure `json:"customer_exposures,omitempty"`
}

// CustomerExposure is a customer's credit exposure in a company after a
// run took its open sales orders over (V258): plain amounts of the
// company's currency, Limit nil when no limit is in effect.
type CustomerExposure struct {
	CompanyCode    string    `json:"company_code"`
	LegalEntityID  uuid.UUID `json:"legal_entity_id"`
	CustomerID     uuid.UUID `json:"customer_id"`
	CustomerNumber string    `json:"customer_number"`
	Currency       string    `json:"currency"`
	Exposure       string    `json:"exposure"`
	Limit          *string   `json:"limit,omitempty"`
	Within         bool      `json:"within"`
}

// LoadedCounts counts what a run's load created, by kind. A kind it created none
// of is left out of the report, as the contract says; the loader names
// every field (TestEveryReportFieldIsWritten).
type LoadedCounts struct {
	Suppliers              int `json:"suppliers,omitempty"`
	SuppliersExtended      int `json:"suppliers_extended,omitempty"`
	SuppliersBlocked       int `json:"suppliers_blocked,omitempty"`
	Customers              int `json:"customers,omitempty"`
	CustomersExtended      int `json:"customers_extended,omitempty"`
	CustomersOfSuppliers   int `json:"customers_of_suppliers,omitempty"`
	CustomersBlocked       int `json:"customers_blocked,omitempty"`
	CreditLimits           int `json:"credit_limits,omitempty"`
	DunningBlocks          int `json:"dunning_blocks,omitempty"`
	PurchaseOrders         int `json:"purchase_orders,omitempty"`
	GoodsReceipts          int `json:"goods_receipts,omitempty"`
	SupplierInvoices       int `json:"supplier_invoices,omitempty"`
	PostedInvoicesInvoiced int `json:"posted_invoices_invoiced,omitempty"`
	JournalEntries         int `json:"journal_entries,omitempty"`
	DownPayments           int `json:"down_payments,omitempty"`
	Clearings              int `json:"clearings,omitempty"`
	GRIRPositions          int `json:"gr_ir_positions,omitempty"`
	GRIRTopUps             int `json:"gr_ir_top_ups,omitempty"`
	Segments               int `json:"segments,omitempty"`
	ProfitCenters          int `json:"profit_centers,omitempty"`
	ProfitCentersExtended  int `json:"profit_centers_extended,omitempty"`
	CostCenters            int `json:"cost_centers,omitempty"`
	Hierarchies            int `json:"hierarchies,omitempty"`
	HierarchyNodes         int `json:"hierarchy_nodes,omitempty"`
	HierarchyPlaces        int `json:"hierarchy_places,omitempty"`
	Plants                 int `json:"plants,omitempty"`
	StorageLocations       int `json:"storage_locations,omitempty"`
	Materials              int `json:"materials,omitempty"`
	MaterialsExtended      int `json:"materials_extended,omitempty"`
	MaterialValuations     int `json:"material_valuations,omitempty"`
	InitialEntries         int `json:"initial_entries,omitempty"`
	BatchStocks            int `json:"batch_stocks,omitempty"`
	SerialNumbers          int `json:"serial_numbers,omitempty"`
	Prices                 int `json:"prices,omitempty"`
	SalesOrders            int `json:"sales_orders,omitempty"`
}

// reportToAPI is the report as the contract declares it. The lists of a
// part that ran are present even when empty; the reconciliation's missing
// documents and issues only when it has some, as they are stored.
func reportToAPI(r Report) gen.MigrationRunReport {
	out := gen.MigrationRunReport{Extract: extractToAPI(r.Extract), Quality: listOf(r.Quality, issueToAPI)}
	if r.LoadResult != nil {
		out.Load = listOf(r.Refusals, issueToAPI)
		out.Loaded.SetTo(loadedToAPI(r.Loaded))
		for _, b := range r.PriceBatches {
			out.PriceBatches = append(out.PriceBatches, gen.MigrationPriceBatch{CompanyCode: b.CompanyCode, LegalEntityID: b.LegalEntityID,
				BatchID: b.BatchID, Records: b.Records})
		}
		if r.SalesOrdersRemaining > 0 {
			out.SalesOrdersRemaining.SetTo(r.SalesOrdersRemaining)
		}
		for _, x := range r.CustomerExposures {
			out.CustomerExposures = append(out.CustomerExposures, gen.MigrationCustomerExposure{CompanyCode: x.CompanyCode,
				LegalEntityID: x.LegalEntityID, CustomerID: x.CustomerID, CustomerNumber: x.CustomerNumber, Currency: x.Currency,
				Exposure: x.Exposure, Limit: apitypes.OptString(x.Limit), Within: x.Within})
		}
	}
	if r.Reconciliation != nil {
		out.Checks = listOf(r.Checks, func(c Check) gen.MigrationCheck {
			return gen.MigrationCheck{CompanyCode: c.CompanyCode, Name: c.Name, Sap: c.SAP, Platform: c.Platform, Pass: c.Pass}
		})
		out.Diffs = listOf(r.Diffs, func(d Diff) gen.MigrationDiff {
			return gen.MigrationDiff{CompanyCode: d.CompanyCode, Key: d.Key, Sap: d.SAP, Platform: d.Platform}
		})
		out.MissingDocuments = r.Missing
		if r.Issues != nil {
			out.Issues = listOf(r.Issues, issueToAPI)
		}
		out.Passed.SetTo(r.Passed)
	}
	return out
}

// extractToAPI names each table sap.Extract.Counts counts. The stored
// report keys a table by SAP's name (T001, AGR_DEFINE), as reports were
// written before the contract declared them; the contract's JSON names are
// snake_case (04 API style), so it keys each by that name in lower case
// (t001, agr_define), and the conversion maps between them rather than a
// data migration rewriting stored reports. A table a stored report
// predates reads as no rows.
func extractToAPI(c map[string]int) gen.MigrationExtractCounts {
	return gen.MigrationExtractCounts{T001: c["T001"], Skb1: c["SKB1"], Lfa1: c["LFA1"], Adrc: c["ADRC"], Lfb1: c["LFB1"], Lfbk: c["LFBK"], Ekko: c["EKKO"],
		Ekpo: c["EKPO"], Mseg: c["MSEG"], Rbkp: c["RBKP"], Rseg: c["RSEG"], Acdoca: c["ACDOCA"], T052: c["T052"], T007a: c["T007A"],
		T030: c["T030"], T169g: c["T169G"], T012k: c["T012K"], T074: c["T074"], AgrDefine: c["AGR_DEFINE"], AgrTcodes: c["AGR_TCODES"],
		AgrUsers: c["AGR_USERS"], Csks: c["CSKS"], Cskt: c["CSKT"], Cepc: c["CEPC"], Cepct: c["CEPCT"], CepcBukrs: c["CEPC_BUKRS"],
		FaglSegm: c["FAGL_SEGM"], FaglSegmt: c["FAGL_SEGMT"], Tka01: c["TKA01"], Setheader: c["SETHEADER"], Setheadert: c["SETHEADERT"],
		Setnode: c["SETNODE"], Setleaf: c["SETLEAF"], Mara: c["MARA"], Makt: c["MAKT"], Marm: c["MARM"], Marc: c["MARC"], Mard: c["MARD"],
		Mbew: c["MBEW"], T001w: c["T001W"], T001l: c["T001L"], Kna1: c["KNA1"], Knb1: c["KNB1"], Knb5: c["KNB5"], Knvv: c["KNVV"],
		Knvp: c["KNVP"], Knvk: c["KNVK"], Knbk: c["KNBK"], Tvko: c["TVKO"], Adr6: c["ADR6"],
		Mch1: c["MCH1"], Mcha: c["MCHA"], Mchb: c["MCHB"], Equi: c["EQUI"], Eqbs: c["EQBS"],
		Knkk: c["KNKK"], T014: c["T014"], A004: c["A004"], A005: c["A005"], A305: c["A305"], Konp: c["KONP"], Konm: c["KONM"], Konw: c["KONW"],
		Vbak: c["VBAK"], Vbap: c["VBAP"], Vbup: c["VBUP"], Lips: c["LIPS"], Vbkd: c["VBKD"], Vbep: c["VBEP"], Konv: c["KONV"]}
}

func loadedToAPI(l LoadedCounts) gen.MigrationLoadedCounts {
	return gen.MigrationLoadedCounts{Suppliers: count(l.Suppliers), SuppliersExtended: count(l.SuppliersExtended),
		SuppliersBlocked: count(l.SuppliersBlocked), Customers: count(l.Customers), CustomersExtended: count(l.CustomersExtended),
		CustomersBlocked:     count(l.CustomersBlocked),
		CustomersOfSuppliers: count(l.CustomersOfSuppliers), CreditLimits: count(l.CreditLimits), DunningBlocks: count(l.DunningBlocks),
		PurchaseOrders: count(l.PurchaseOrders), GoodsReceipts: count(l.GoodsReceipts),
		SupplierInvoices: count(l.SupplierInvoices), PostedInvoicesInvoiced: count(l.PostedInvoicesInvoiced),
		JournalEntries: count(l.JournalEntries), DownPayments: count(l.DownPayments), Clearings: count(l.Clearings),
		GrIrPositions: count(l.GRIRPositions), GrIrTopUps: count(l.GRIRTopUps), Segments: count(l.Segments), ProfitCenters: count(l.ProfitCenters),
		ProfitCentersExtended: count(l.ProfitCentersExtended), CostCenters: count(l.CostCenters), Hierarchies: count(l.Hierarchies),
		HierarchyNodes: count(l.HierarchyNodes), HierarchyPlaces: count(l.HierarchyPlaces), Plants: count(l.Plants), StorageLocations: count(l.StorageLocations),
		Materials: count(l.Materials), MaterialsExtended: count(l.MaterialsExtended), MaterialValuations: count(l.MaterialValuations),
		InitialEntries: count(l.InitialEntries), BatchStocks: count(l.BatchStocks),
		SerialNumbers: count(l.SerialNumbers), Prices: count(l.Prices), SalesOrders: count(l.SalesOrders)}
}

// count is a loaded count as the contract has it: absent when nothing of
// the kind was created.
func count(n int) gen.OptInt {
	if n == 0 {
		return gen.OptInt{}
	}
	return gen.NewOptInt(n)
}

func issueToAPI(i Issue) gen.MigrationIssue {
	return gen.MigrationIssue{Severity: i.Severity, Table: i.Table, Key: i.Key, Message: i.Message}
}

// listOf converts a list, empty rather than nil when there is nothing in it.
func listOf[T, A any](in []T, toAPI func(T) A) []A {
	out := make([]A, 0, len(in))
	for _, v := range in {
		out = append(out, toAPI(v))
	}
	return out
}
