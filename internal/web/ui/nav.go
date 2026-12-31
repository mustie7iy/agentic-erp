package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Navigation is the one navigation table of the workspace: every screen's
// row under its module, in the order the side navigation shows them
// (home, finance, purchasing, sales, stock, controlling, administration).
// A lane that adds a screen adds its row here, with the permissions any
// one of which lets a person read it (each the x-permission of an
// operation the screen calls; internal/web's
// TestNavigationAgainstTheContract holds them to the contract's) and an
// icon of the design system's set. A module whose screens do not exist yet
// has one row without a path, shown and not a link: the first screen of
// the module replaces it. A row whose page's read needs more than its own
// permission (an operation's x-also-permissions, the reads behind an
// analytics query) names that in All, so the row is not shown to a person
// the page would refuse (the crawl's findings, 2026-12-17).
//
// Finance's rows are in their final order (batch 117), in the groups a
// finance person works by, each under its heading (polish 2): the ledger
// and its master data, payables, treasury (bank and cash), the closes,
// reporting (tax, consolidation, reports).
// A row marked Planned is a screen a lane of batch 117 is building: it
// has its path and its permissions already and is shown by its name, not
// as a link, until the lane, with the screen's route, deletes
// "Planned: true" from its row. That is the lane's whole change here.
//
// Purchasing's rows are in their final order too (batch 118), in the
// groups a buyer works by: ordering (requisitions, purchase orders),
// sourcing (requests for quotation, contracts), receiving, analysis. Its
// rows are Planned until their lanes build them, as Finance's were. The
// suppliers' page has its one row under Finance: a path is in the table
// once (it is what marks the current row), so Purchasing does not repeat
// it.
//
// Sales' rows are in their final order as well (batch 119), in the groups
// order-to-cash runs through: the customers, the orders (quotations, sales
// orders, the orders blocked for credit, prices), billing (billing
// documents, customer invoices), receivables (incoming payments, aging,
// account statement) and collections (the worklist, dunning, disputes).
// They are Planned until their lanes build them. The customers' row is
// shown by partner.supplier.read, the permission the contract gives
// listBusinessPartners in either role.
//
// Stock and supply's rows are in their final order (batch 120), in the
// groups the inventory controller, the warehouse clerk, the shipping
// clerk and the planner work by: the material master (materials and
// their valuation), the warehouse (stock, stock movements), shipping
// (outbound deliveries), counting (count documents, counts due) and
// planning (material plans, planning runs, S&OP). They are Planned until
// their lanes build them. The valuation is in the material master's group
// (SAP keeps it a view of the material master), so no group holds one row
// of its own name.
//
// Controlling's rows are in their final order (batch 121), in the groups
// the controller and the order controller work by: master data (cost and
// profit centers, segments, hierarchies, the center changes waiting in
// Approvals), cost planning (plan versions, plan lines), internal orders
// (the orders, their settlement runs), period-end (allocation cycles and
// runs, statistical key figures) and management reporting (plan/actual,
// plan comparison, center balances, margin, profitability). They are
// Planned until their lanes build them, each shown by the x-permission of
// its list's operation.
//
// Batch 122 adds two of Finance's groups after the closes, assets and
// leases (fixed assets, acquisitions, the asset clearing account's items,
// retirements, transfers, depreciation runs, the asset history sheet,
// leases, lease runs) and revenue recognition (revenue contracts,
// recognition runs), and Controlling's analytics (saved reports, report
// runs, metric watchers, alerts, the explorer, process maps): analytics
// is no module of its own, the modules being fixed (ADR-0085). They are
// Planned until their lanes build them, each shown by the x-permission of
// its list's operation (the asset history sheet's and the explorer's by
// the read their page makes).
//
// Administration's rows (batch 123) are in six groups the tenant
// administrator works by: access, the organisation, configuration,
// integration, AI and agents, and monitoring, where the service's status
// (/health, public) moved. They are Planned until their lanes build them,
// each shown by the x-permission of its list's operation. The companies
// stay under Finance (a path is in the table once); the org units' page
// links to them.
//
// The side bar's pruning (product owner 2026-12-21): a screen that belongs
// to a document, or is a run, a report or a setting of one area, has no
// line of its own in the side bar; its row names the area's row in Under
// and is reached from that page's area links (ds.Shell.area), from the
// screens' search and from the list of every screen. Thirty-three rows
// moved so (ADR-0085 As built, shellnav); each is shown to no person its
// area's row is not (TestNavPruning). Screens batch 144 adds three such
// rows: the down payment requests under the supplier invoices, the
// outgoing e-invoices and their transmission deadlines under the
// e-invoices. Screens batch 145 adds eight: the intercompany billings under the billing documents; the
// customer down payments and the bad debt reliefs under the customer
// invoices; the customer refunds under the incoming payments; the
// collector assignments, the contacts with customers and the promises to
// pay under the collections worklist; the dunning blocks under dunning.
// Its returns orders and credit memo requests have rows of their own:
// their reads (sales.return.read, sales.credit_memo_request.read) are not
// the billing documents' (sales.billing.read). So has the close calendar:
// the closes' row needs ledger.entry.read too (All), which the calendar's
// read does not (TestNavigationNeedsWhatThePageNeeds).
var Navigation = []ds.NavRow{
	{Path: "/", Label: i18n.NavHome, Icon: "home", Public: true},
	{Path: ApprovalsPath, Label: i18n.JobApprovals, Icon: "clipboard-task", Any: []string{"workflow.request.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: JournalPath, Label: i18n.JobJournal, Icon: "book-open", Any: []string{"ledger.entry.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: TemplatesPath, Under: JournalPath, Label: i18n.ClearingNavTemplates, Icon: "arrow-repeat-all", Any: []string{"ledger.entry.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: ClearingsPath, Label: i18n.ClearingNav, Icon: "link", Any: []string{"ledger.entry.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: AccountsPath, Label: i18n.MasterNavAccounts, Icon: "notebook", Any: []string{"ledger.account.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: ExchangeRatesPath, Label: i18n.MasterNavRates, Icon: "currency-dollar-euro", Any: []string{"ledger.rate.read"}},
	{Module: i18n.ModuleFinance, Group: navLedger, Path: CompaniesPath, Label: i18n.MasterNavCompanies, Icon: "building", Any: []string{"tenancy.org.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: SuppliersPath, Label: i18n.SupplierNav, Icon: "contact-card", Any: []string{"partner.supplier.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: InvoicesPath, Label: i18n.InvoicesTitle, Icon: "receipt", Any: []string{"payables.invoice.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: DPRequestsPath, Under: InvoicesPath, Label: i18n.DPReqLink, Icon: "money-hand", Any: []string{"payables.invoice.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: ExpensesPath, Label: i18n.ExpLink, Icon: "receipt-money", Any: []string{"payables.expense.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: MyExpensesPath, Label: i18n.ExpOwnNav, Icon: "receipt", Any: []string{"payables.expense.submit"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: EInvoicesPath, Label: i18n.EInvNav, Icon: "mail-inbox",
		Any: []string{"einvoicing.einvoice.read", "einvoicing.outgoing.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: OutgoingEInvoicesPath, Under: EInvoicesPath, Label: i18n.EInvOutgoingLink, Icon: "send",
		Any: []string{"einvoicing.outgoing.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: EInvoiceDeadlinesPath, Under: EInvoicesPath, Label: i18n.EInvDeadlinesTitle, Icon: "clock-alarm",
		Any: []string{"einvoicing.outgoing.read"}},
	{Module: i18n.ModuleFinance, Group: navPayables, Path: PaymentsPath, Label: i18n.JobPayments, Icon: "payment", Any: []string{"payments.run.read"}},
	{Module: i18n.ModuleFinance, Group: navCash, Path: BankPath, Label: i18n.NavBank, Icon: "building-bank", Any: []string{"payments.statement.read"}},
	{Module: i18n.ModuleFinance, Group: navCash, Path: CashPath, Label: i18n.CashNav, Icon: "wallet", Any: []string{"cash.position.read"}},
	{Module: i18n.ModuleFinance, Group: navClose, Path: ClosePath, Label: i18n.JobClose, Icon: "calendar-checkmark", Any: []string{"ledger.period.read"}},
	{Module: i18n.ModuleFinance, Group: navClose, Path: ClosingPath, Label: i18n.ClosingNav, Icon: "tasks-app", Any: []string{"closing.close.read"}, All: alsoEntries},
	{Module: i18n.ModuleFinance, Group: navClose, Path: AccrualsPath, Under: ClosingPath, Label: i18n.ClosingNavAccruals, Icon: "calendar-clock", Any: []string{"closing.close.read"}, All: alsoEntries},
	{Module: i18n.ModuleFinance, Group: navClose, Path: YearEndPath, Under: ClosingPath, Label: i18n.YearEndNav, Icon: "archive", Any: []string{"closing.close.read"}, All: alsoEntries},
	{Module: i18n.ModuleFinance, Group: navClose, Path: ClosingCalendarPath, Label: i18n.ClosingCalendarTitle, Icon: "calendar-month", Any: []string{"closing.close.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: FixedAssetsPath, Label: i18n.FixedAssetNav, Icon: "building-factory", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: AcquisitionsPath, Under: FixedAssetsPath, Label: i18n.AssetPostNav, Icon: "add-circle", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: ClearingItemsPath, Under: FixedAssetsPath, Label: i18n.AssetPostNavClearing, Icon: "clipboard-paste", Any: []string{"assets.asset.read"}, All: alsoEntries},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: RetirementsPath, Under: FixedAssetsPath, Label: i18n.AssetRetNav, Icon: "document-dismiss", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: TransfersPath, Under: FixedAssetsPath, Label: i18n.AssetRetNavTransfers, Icon: "arrow-redo", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: DepreciationRunsPath, Under: FixedAssetsPath, Label: i18n.DeprRunNav, Icon: "arrow-trending-down", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: AssetHistorySheetPath, Under: FixedAssetsPath, Label: i18n.DeprRunNavSheet, Icon: "document-bullet-list", Any: []string{"assets.asset.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: LeasesPath, Label: i18n.LeaseNav, Icon: "key", Any: []string{"leases.contract.read"}},
	{Module: i18n.ModuleFinance, Group: navAssets, Path: LeaseRunsPath, Under: LeasesPath, Label: i18n.LeaseNavRuns, Icon: "calendar-month", Any: []string{"leases.contract.read"}},
	{Module: i18n.ModuleFinance, Group: navRevenue, Path: RevenueContractsPath, Label: i18n.RevRecNav, Icon: "document-checkmark", Any: []string{"revenue.contract.read"}},
	{Module: i18n.ModuleFinance, Group: navRevenue, Path: RevenueRunsPath, Under: RevenueContractsPath, Label: i18n.RevRecNavRuns, Icon: "timeline", Any: []string{"revenue.contract.read"}},
	{Module: i18n.ModuleFinance, Group: navReporting, Path: TaxPath, Label: i18n.TaxNav, Icon: "gavel", Any: []string{"tax.registration.read"}},
	{Module: i18n.ModuleFinance, Group: navReporting, Path: ConsolidationPath, Label: i18n.ConsolNav, Icon: "building-multiple", Any: []string{"consolidation.read"}, All: alsoEntries},
	{Module: i18n.ModuleFinance, Group: navReporting, Path: ReportsPath, Label: i18n.JobReports, Icon: "data-bar-vertical",
		Any: []string{"ledger.entry.read", "payments.statement.read", "audit.event.read"}},
	{Module: i18n.ModulePurchasing, Group: navOrdering, Path: RequisitionsPath, Label: i18n.RequisitionNav, Icon: "clipboard-text-ltr", Any: []string{"procurement.requisition.read"}},
	{Module: i18n.ModulePurchasing, Group: navOrdering, Path: PurchaseOrdersPath, Label: i18n.PONav, Icon: "cart", Any: []string{"procurement.order.read"}},
	{Module: i18n.ModulePurchasing, Group: navSourcing, Path: RfqsPath, Label: i18n.RfqNav, Icon: "document-search", Any: []string{"procurement.rfq.read"}},
	{Module: i18n.ModulePurchasing, Group: navSourcing, Path: ContractsPath, Label: i18n.ContractNav, Icon: "signature", Any: []string{"procurement.contract.read"}},
	{Module: i18n.ModulePurchasing, Group: navSourcing, Path: CatalogPath, Label: i18n.CatalogNav, Icon: "book-open", Any: []string{"procurement.catalog.read"}},
	{Module: i18n.ModulePurchasing, Group: navReceiving, Path: GoodsReceiptsPath, Label: i18n.GRNav, Icon: "vehicle-truck-profile", Any: []string{"procurement.receipt.read"}},
	{Module: i18n.ModulePurchasing, Group: navReceiving, Path: StockOrdersPath, Label: i18n.StockOrderNav, Icon: "arrow-swap",
		Any: []string{"procurement.stock_transport.read"}},
	{Module: i18n.ModulePurchasing, Group: navAnalysis, Path: SpendPath, Label: i18n.SpendNav, Icon: "data-pie", Any: []string{"analytics.query.run"}, All: spendReads},
	{Module: i18n.ModulePurchasing, Group: navAnalysis, Path: DeliveryPerformancePath, Under: PurchaseOrdersPath, Label: i18n.SpendNavDelivery, Icon: "data-trending", Any: []string{"procurement.order.read"}},
	{Module: i18n.ModuleSales, Group: navSalesMaster, Path: CustomersPath, Label: i18n.CustomerNav, Icon: "people", Any: []string{"partner.supplier.read"}},
	{Module: i18n.ModuleSales, Group: navSalesOrders, Path: QuotationsPath, Label: i18n.QuotationNav, Icon: "document-text", Any: []string{"sales.quotation.read"}},
	{Module: i18n.ModuleSales, Group: navSalesOrders, Path: SalesOrdersPath, Label: i18n.SalesOrderNav, Icon: "handshake", Any: []string{"sales.order.read"}},
	{Module: i18n.ModuleSales, Group: navSalesOrders, Path: CreditBlocksPath, Under: SalesOrdersPath, Label: i18n.SalesOrderNavBlockedOrders, Icon: "prohibited", Any: []string{"sales.order.read"}},
	{Module: i18n.ModuleSales, Group: navSalesOrders, Path: SalesPricesPath, Label: i18n.OrderEntryNavPrices, Icon: "tag", Any: []string{"sales.price.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: BillingPath, Label: i18n.BillingNav, Icon: "document-arrow-right", Any: []string{"sales.billing.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: ICBillingsPath, Under: BillingPath, Label: i18n.ICBillTitle, Icon: "building-multiple", Any: []string{"sales.billing.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: ArInvoicesPath, Label: i18n.ArInvoiceNav, Icon: "receipt-money", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: CustomerDownPaymentsPath, Under: ArInvoicesPath, Label: i18n.ArDocDownPaymentsTitle, Icon: "money-hand",
		Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: BadDebtReliefsPath, Under: ArInvoicesPath, Label: i18n.ArDocReliefsTitle, Icon: "document-dismiss",
		Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: ReturnsPath, Label: i18n.ReturnsNav, Icon: "arrow-undo", Any: []string{"sales.return.read"}},
	{Module: i18n.ModuleSales, Group: navSalesBilling, Path: MemoRequestsPath, Label: i18n.MemoRequestsNav, Icon: "receipt", Any: []string{"sales.credit_memo_request.read"}},
	{Module: i18n.ModuleSales, Group: navReceivables, Path: ArReceiptsPath, Label: i18n.ArReceiptNav, Icon: "money-hand", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navReceivables, Path: CustomerRefundsPath, Under: ArReceiptsPath, Label: i18n.RefundTitle, Icon: "arrow-undo", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navReceivables, Path: ReceiptProposalsPath, Label: i18n.RcptPropTitle, Icon: "money-hand", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navReceivables, Path: ReceivablesAgingPath, Under: ArInvoicesPath, Label: i18n.ReceivableNavAging, Icon: "data-histogram", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navReceivables, Path: ReceivablesStatementPath, Under: ArInvoicesPath, Label: i18n.ReceivableNavStatement, Icon: "document-table", Any: []string{"receivables.invoice.read"}},
	// The allowance for expected credit losses (V020, lane scr147); the
	// matrix and the proposal are reached from the runs.
	{Module: i18n.ModuleSales, Group: navReceivables, Path: ECLRunsPath, Under: ArInvoicesPath, Label: i18n.ECLTitle, Icon: "money-calculator", Any: []string{"receivables.invoice.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: CollectionsPath, Label: i18n.CollectionNav, Icon: "phone", Any: []string{"collections.worklist.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: CollectorsPath, Under: CollectionsPath, Label: i18n.CollRecCollectorsTitle, Icon: "people", Any: []string{"collections.worklist.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: ContactsPath, Under: CollectionsPath, Label: i18n.CollRecContactsTitle, Icon: "phone", Any: []string{"collections.worklist.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: PromisesPath, Under: CollectionsPath, Label: i18n.CollRecPromisesTitle, Icon: "handshake", Any: []string{"collections.worklist.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: DunningPath, Label: i18n.CollectionNavDunning, Icon: "mail", Any: []string{"collections.dunning.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: BlocksPath, Under: DunningPath, Label: i18n.CollRecBlocksTitle, Icon: "prohibited", Any: []string{"collections.dunning.read"}},
	{Module: i18n.ModuleSales, Group: navCollections, Path: DisputesPath, Label: i18n.CollectionNavDisputes, Icon: "scales", Any: []string{"collections.dispute.read"}},
	{Module: i18n.ModuleStock, Group: navStockMaster, Path: MaterialsPath, Label: i18n.MaterialNav, Icon: "barcode-scanner", Any: []string{"materials.material.read"}},
	{Module: i18n.ModuleStock, Group: navStockMaster, Path: MassChangesPath, Under: MaterialsPath, Label: i18n.MassChangeTitle, Icon: "edit",
		Any: []string{"materials.material.read"}},
	{Module: i18n.ModuleStock, Group: navStockMaster, Path: ValuationsPath, Label: i18n.ValuationNav, Icon: "money-calculator", Any: []string{"inventory.valuation.read"}},
	{Module: i18n.ModuleStock, Group: navStockMaster, Path: WriteDownsPath, Under: ValuationsPath, Label: i18n.WriteDownNav, Icon: "arrow-trending-down",
		Any: []string{"inventory.valuation.read"}},
	{Module: i18n.ModuleStock, Group: navStockMaster, Path: NRVPath, Under: ValuationsPath, Label: i18n.NRVTitle, Icon: "tag",
		Any: []string{"inventory.valuation.read"}},
	{Module: i18n.ModuleStock, Group: navWarehouse, Path: StockPath, Label: i18n.StockNav, Icon: "box-multiple", Any: []string{"inventory.stock.read"}},
	{Module: i18n.ModuleStock, Group: navWarehouse, Path: MovementsPath, Label: i18n.MovementNav, Icon: "arrow-swap", Any: []string{"inventory.stock.read"}},
	{Module: i18n.ModuleStock, Group: navShipping, Path: OutboundDeliveriesPath, Label: i18n.OutboundNav, Icon: "arrow-export", Any: []string{"shipping.delivery.read"}},
	{Module: i18n.ModuleStock, Group: navCounting, Path: CountsPath, Label: i18n.InvCountNav, Icon: "calculator", Any: []string{"inventory.stock.read"}},
	{Module: i18n.ModuleStock, Group: navCounting, Path: CountsDuePath, Under: CountsPath, Label: i18n.InvCountNavDue, Icon: "clock-alarm", Any: []string{"inventory.stock.read"}},
	{Module: i18n.ModuleStock, Group: navPlanning, Path: MaterialPlansPath, Label: i18n.MrpNavPlans, Icon: "data-line", Any: []string{"mrp.plan.read"}},
	{Module: i18n.ModuleStock, Group: navPlanning, Path: PlanningRunsPath, Under: MaterialPlansPath, Label: i18n.MrpNavRuns, Icon: "arrow-sync", Any: []string{"mrp.plan.read"}},
	{Module: i18n.ModuleStock, Group: navPlanning, Path: SopPlansPath, Label: i18n.SopNav, Icon: "chart-multiple", Any: []string{"mrp.sop.read"}},
	{Module: i18n.ModuleControlling, Group: navCOMaster, Path: CostCentersPath, Label: i18n.CenterNav, Icon: "organization", Any: []string{"ledger.cost_center.read"}},
	{Module: i18n.ModuleControlling, Group: navCOMaster, Path: ProfitCentersPath, Label: i18n.ProfitCtrNav, Icon: "target", Any: []string{"ledger.cost_center.read"}},
	{Module: i18n.ModuleControlling, Group: navCOMaster, Path: SegmentsPath, Under: ProfitCentersPath, Label: i18n.ProfitCtrNavSegments, Icon: "layer", Any: []string{"ledger.cost_center.read"}},
	{Module: i18n.ModuleControlling, Group: navCOMaster, Path: HierarchiesPath, Under: CostCentersPath, Label: i18n.HierNav, Icon: "branch", Any: []string{"ledger.cost_center.read"}},
	{Module: i18n.ModuleControlling, Group: navCOMaster, Path: CenterChangesPath, Under: CostCentersPath, Label: i18n.HierNavChanges, Icon: "history", Any: []string{"ledger.cost_center.read"}},
	{Module: i18n.ModuleControlling, Group: navCOPlanning, Path: PlanCategoriesPath, Label: i18n.CostPlanNav, Icon: "stack", Any: []string{"controlling.plan.read"}},
	{Module: i18n.ModuleControlling, Group: navCOPlanning, Path: PlanLinesPath, Under: PlanCategoriesPath, Label: i18n.CostPlanNavLines, Icon: "table", Any: []string{"controlling.plan.read"}},
	{Module: i18n.ModuleControlling, Group: navCOOrders, Path: InternalOrdersPath, Label: i18n.IntOrderNav, Icon: "briefcase", Any: []string{"controlling.order.read"}},
	{Module: i18n.ModuleControlling, Group: navCOOrders, Path: SettlementRunsPath, Under: InternalOrdersPath, Label: i18n.SettleNav, Icon: "arrow-circle-right", Any: []string{"controlling.order.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOPeriod, Path: AllocationCyclesPath, Label: i18n.AllocNav, Icon: "share", Any: []string{"controlling.allocation.read"}},
	{Module: i18n.ModuleControlling, Group: navCOPeriod, Path: AllocationRunsPath, Under: AllocationCyclesPath, Label: i18n.AllocNavRuns, Icon: "flash", Any: []string{"controlling.allocation.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOPeriod, Path: KeyFiguresPath, Label: i18n.AllocNavKeyFigures, Icon: "number-symbol", Any: []string{"controlling.key_figure.read"}},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: PlanActualPath, Label: i18n.CoReportNav, Icon: "data-trending", Any: []string{"controlling.plan.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: PlanComparisonPath, Under: PlanCategoriesPath, Label: i18n.CoReportNavComparison, Icon: "column-triple", Any: []string{"controlling.plan.read"}},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: CenterBalancesPath, Under: CostCentersPath, Label: i18n.CoReportNavBalances, Icon: "savings", Any: []string{"ledger.cost_center.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: MarginReportPath, Label: i18n.CoReportNavMargin, Icon: "arrow-trending", Any: []string{"controlling.margin.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: ProfitabilityPath, Label: i18n.CoReportNavProfitability, Icon: "money", Any: []string{"controlling.profitability.read"}, All: []string{"sales.billing.read"}},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: SegmentMarginPath, Label: i18n.CoReportSegNav, Icon: "data-pie", Any: []string{"controlling.profitability.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navCOReporting, Path: MarginLevelsPath, Label: i18n.CoReportLevelNav, Icon: "data-bar-vertical", Any: []string{"controlling.margin.read"}, All: alsoEntries},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: SavedReportsPath, Label: i18n.SavedRepNav, Icon: "bookmark", Any: []string{"analytics.report.read"}},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: ReportRunsPath, Under: SavedReportsPath, Label: i18n.SavedRepNavRuns, Icon: "document-multiple", Any: []string{"analytics.report.read"}},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: MetricWatchersPath, Label: i18n.MetricNav, Icon: "eye", Any: []string{"analytics.watcher.read"}},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: MetricAlertsPath, Label: i18n.MetricNavAlerts, Icon: "alert", Any: []string{"analytics.alert.read"}},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: ExplorePath, Label: i18n.ExploreNav, Icon: "search-info", Any: []string{"analytics.query.run"}},
	{Module: i18n.ModuleControlling, Group: navAnalytics, Path: ProcessMapsPath, Label: i18n.ExploreNavProcess, Icon: "board", Any: []string{"processmining.log.read"}},
	{Module: i18n.ModuleAdministration, Group: navAccess, Path: UsersPath, Label: i18n.UserNav, Icon: "people", Any: []string{"identity.access.read"}},
	{Module: i18n.ModuleAdministration, Group: navAccess, Path: RolesPath, Label: i18n.AccessRoleNav, Icon: "person-key", Any: []string{"identity.access.read"}},
	{Module: i18n.ModuleAdministration, Group: navAccess, Path: SodRulesPath, Under: RolesPath, Label: i18n.AccessRoleNavSod, Icon: "scales", Any: []string{"identity.access.read"}},
	{Module: i18n.ModuleAdministration, Group: navOrganisation, Path: OrgUnitsPath, Label: i18n.OrgUnitNav, Icon: "organization", Any: []string{"tenancy.org.read"}},
	{Module: i18n.ModuleAdministration, Group: navOrganisation, Path: NumberRangesPath, Label: i18n.NumberingNav, Icon: "number-symbol", Any: []string{"config.version.read"}},
	{Module: i18n.ModuleAdministration, Group: navOrganisation, Path: TaxSchemesPath, Label: i18n.TaxSchemesTitle, Icon: "contact-card", Any: []string{"config.version.read"}},
	{Module: i18n.ModuleAdministration, Group: navConfiguration, Path: ChangeRequestsPath, Label: i18n.ChangeReqNav, Icon: "wrench", Any: []string{"config.change.read"}},
	{Module: i18n.ModuleAdministration, Group: navConfiguration, Path: RegressionSuitesPath, Under: ChangeRequestsPath, Label: i18n.ChangeReqNavSuites, Icon: "beaker", Any: []string{"config.change.read"}},
	{Module: i18n.ModuleAdministration, Group: navConfiguration, Path: ConfigVersionsPath, Label: i18n.NumberingNavVersions, Icon: "code", Any: []string{"config.version.read"}},
	{Module: i18n.ModuleAdministration, Group: navConfiguration, Path: CountryPacksPath, Label: i18n.NumberingNavPacks, Icon: "globe", Any: []string{"config.change.read"}},
	{Module: i18n.ModuleAdministration, Group: navIntegration, Path: ConnectorsPath, Label: i18n.ConnNav, Icon: "puzzle-piece", Any: []string{"integration.connector.read"}},
	{Module: i18n.ModuleAdministration, Group: navIntegration, Path: IntegrationMessagesPath, Under: ConnectorsPath, Label: i18n.ConnNavMessages, Icon: "mail-inbox", Any: []string{"integration.connector.read"}},
	{Module: i18n.ModuleAdministration, Group: navIntegration, Path: WebhooksPath, Label: i18n.HookNav, Icon: "plug-connected", Any: []string{"integration.webhook.read"}},
	{Module: i18n.ModuleAdministration, Group: navAI, Path: AgentSessionsPath, Label: i18n.AgentAdminNav, Icon: "bot", Any: []string{"agents.session.read"}},
	{Module: i18n.ModuleAdministration, Group: navAI, Path: RecommendationsPath, Under: AgentSessionsPath, Label: i18n.AgentAdminNavRecommendations, Icon: "sparkle", Any: []string{"agents.session.read"}},
	{Module: i18n.ModuleAdministration, Group: navAI, Path: AgentRunsPath, Under: AgentSessionsPath, Label: i18n.AgentRunNav, Icon: "send", Any: []string{"agents.session.read"}},
	{Module: i18n.ModuleAdministration, Group: navAI, Path: AIPolicyPath, Label: i18n.AgentAdminNavPolicy, Icon: "shield", Any: []string{"agents.ai_policy.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: RisksPath, Label: i18n.RiskNav, Icon: "warning", Any: []string{"grc.risk.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: GrcControlsPath, Label: i18n.GrcControlNav, Icon: "shield-checkmark", Any: []string{"grc.control.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: GrcControlMatrixPath, Under: GrcControlsPath, Label: i18n.GrcControlMatrixNav, Icon: "table", Any: []string{"grc.control.read"},
		All: []string{"identity.access.read", "config.version.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: RetentionPath, Label: i18n.RecordsNav, Icon: "hourglass", Any: []string{"records.retention.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: LegalHoldsPath, Under: RetentionPath, Label: i18n.RecordsNavHolds, Icon: "gavel", Any: []string{"records.retention.read"}},
	{Module: i18n.ModuleAdministration, Group: navCompliance, Path: ArchivingRunsPath, Label: i18n.RecordsNavRuns, Icon: "archive", Any: []string{"records.archive.run"}},
	{Module: i18n.ModuleAdministration, Group: navMonitoring, Path: OversightJobsPath, Label: i18n.OversightNav, Icon: "clock", Any: []string{"platform.operation.read"}},
	{Module: i18n.ModuleAdministration, Group: navMonitoring, Path: OversightExportsPath, Label: i18n.OversightNavEvidence, Icon: "certificate", Any: []string{"audit.evidence.export"}},
	{Module: i18n.ModuleAdministration, Group: navMonitoring, Path: "/health", Label: i18n.NavStatus, Icon: "server", Public: true},
}

// alsoEntries are what a row whose list shows ledger amounts needs besides
// its own read: the journal's, which the operation's x-also-permissions
// name (the closes, the asset clearing account's items, consolidation,
// settlement and allocation runs, plan/actual, the center balances and
// the margin). A row's All (ds.NavRow) is held to the contract by
// TestNavigationNeedsWhatThePageNeeds (internal/web).
var alsoEntries = []string{"ledger.entry.read"}

// spendReads are the reads behind the spend's analytics queries, which
// the API answers only for a person who holds each (the spend lines'
// datasets, the organisation and the names they show; ADR-0044): with
// analytics.query.run alone the dashboard is refused.
var spendReads = []string{"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "payables.invoice.read", "procurement.order.read",
	"procurement.contract.read", "ledger.cost_center.read"}

// Finance's groups (ds.NavRow.Group), each a heading under the module's
// (polish 2): tax, consolidation and the reports are one group,
// reporting, so no heading names a single row of the same name.
const (
	navLedger    = i18n.NavGroupLedger
	navPayables  = i18n.NavGroupPayables
	navCash      = i18n.NavGroupTreasury
	navClose     = i18n.NavGroupClose
	navReporting = i18n.NavGroupReporting
)

// Finance's groups of batch 122, after the closes: the fixed assets and
// leases (an asset's postings, depreciation, retirements and transfers,
// the lease contracts and their runs) and revenue recognition.
const (
	navAssets  = i18n.NavGroupFixedAssets
	navRevenue = i18n.NavGroupRevenue
)

// Purchasing's groups.
const (
	navOrdering  = i18n.NavGroupOrdering
	navSourcing  = i18n.NavGroupSourcing
	navReceiving = i18n.NavGroupReceiving
	navAnalysis  = i18n.NavGroupAnalysis
)

// Sales' groups, each a heading (polish 2) that names no single row of
// the same name: the customers' master data, selling (quotations, orders,
// credit blocks, prices), invoicing, receivables and collections.
const (
	navSalesMaster  = i18n.NavGroupSalesMaster
	navSalesOrders  = i18n.NavGroupSelling
	navSalesBilling = i18n.NavGroupInvoicing
	navReceivables  = i18n.NavGroupReceivables
	navCollections  = i18n.NavGroupCollections
)

// Stock and supply's groups, each a heading that names no single row of
// the same name: the material master (with the valuation), the warehouse,
// shipping, physical inventory and planning.
const (
	navStockMaster = i18n.NavGroupStockMaster
	navWarehouse   = i18n.NavGroupStorage
	navShipping    = i18n.NavGroupShipping
	navCounting    = i18n.NavGroupCounting
	navPlanning    = i18n.NavGroupPlanning
)

// Controlling's groups: master data, cost planning, internal orders,
// period-end, management reporting and analytics (batch 122).
const (
	navCOMaster    = i18n.NavGroupCOMaster
	navCOPlanning  = i18n.NavGroupCOPlanning
	navCOOrders    = i18n.NavGroupCOOrders
	navCOPeriod    = i18n.NavGroupCOPeriod
	navCOReporting = i18n.NavGroupCOReporting
	navAnalytics   = i18n.NavGroupAnalytics
)

// Administration's groups (batch 123), each a heading that names no
// single row of the same name: access (users, roles, segregation of
// duties), the organisation (org units, number ranges), configuration
// (change requests, regression suites, versions, country packs),
// integration (connectors, their messages, webhooks), AI and agents, and
// monitoring (the service's status). No key holds "pass", "pw", "token",
// "secret" or "cred" (gosec G101 reads such a name as a credential).
const (
	navAccess        = i18n.NavGroupAccess
	navOrganisation  = i18n.NavGroupOrganisation
	navConfiguration = i18n.NavGroupConfiguration
	navIntegration   = i18n.NavGroupIntegration
	navAI            = i18n.NavGroupAI
	navMonitoring    = i18n.NavGroupMonitoring
	// The compliance officer's group (batch 135): the risks, the control
	// library and its matrix, then the records' retention, legal holds
	// and archiving runs.
	navCompliance = i18n.NavGroupCompliance
)

// NavFor are the navigation's rows a signed-in person sees: those one of
// whose permissions may allows (getCurrentPrincipal's, advisory: the API
// decides each call), and those that ask for none.
func NavFor(may func(permission string) bool) []ds.NavRow {
	return ds.NavFor(Navigation, may)
}
