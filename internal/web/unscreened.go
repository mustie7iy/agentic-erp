package web

// The operations of the contract that no screen calls, each with why
// (product owner 2026-12-16: the workspace and the API provably in sync
// both ways; ADR-0052 §10, As built). Screens lists what each route calls;
// this lists the rest. TestEveryOperationScreenedOrClassified holds the two
// to the contract: every operation is in exactly one of them, so a new
// operation cannot merge unclassified, and an operation a screen starts
// calling leaves this list in the same change. TestScreenCoverage writes
// docs/design/screen-coverage.md from both, for the product owner.

// category says why an operation has no screen.
type category string

const (
	// catMachine: an API consumer's, an agent's, a webhook's or a
	// connector's operation, with no screen by design.
	catMachine category = "machine"
	// catOperator: run by operators or the implementation team from the
	// control plane or the command line.
	catOperator category = "operator"
	// catLater: approved but not built; leaf names the open tracker leaf
	// that plans its screen.
	catLater category = "later"
	// catUndecided: whether it gets a screen is the product owner's
	// decision.
	catUndecided category = "undecided"
)

// noScreen is an operation's reason for having no screen. leaf, for
// catLater alone, is a T-number an open leaf of docs/tracker.json names or
// the start of an open leaf's title.
type noScreen struct {
	category category
	reason   string
	leaf     string
}

// The open tracker leaves that plan screens for operations no screen calls
// yet.
const (
	lPurchasing    = "Purchasing screens left for later (batch 118's plan)"
	lSales         = "Sales screens left for later (batch 119)"
	lLossAllowance = "V020 screens: the provision matrix"
	lContacts      = "V231 screens: a customer's contact persons"
	lMemoRequests  = "V302 screens: credit and debit memo requests"
	lWriteDown     = "V373 screens: net realisable values"
	lMassChange    = "V342 screens: a mass change of materials"
)

// The reasons, worded for the product owner. gapOfADR ends those of the
// areas ADR-0052 §2 gave their screens in the step building their API.
const (
	gapOfADR = " ADR-0052 §2 gives this area its screens in the step that builds its API, so this is a gap against that decision."

	rAgentOwn        = "An agent records its own session, tool calls and recommendations (ADR-0036); people read them on the agents' screens."
	rProposal        = "An agent's proposal (a propose operation under its own *.propose permission); a person accepts or rejects what it proposes."
	rOneByID         = "Its list's screen shows it; reading one by its id serves API consumers."
	rMigration       = "The implementation team runs a data migration from the command line (erp migrate, docs/migration.md)."
	rPurchasingLater = "Planned among the Purchasing screens left for later (batch 118)."
	rSalesLater      = "Planned among the Sales screens left for later (batch 119)."
	rPackApply       = "Planned with the configuration change request screens (T73k; ADR-0052 §2 lists it in that job): applying a pack drafts a change request."
	rAgentRunner     = "The agent's runner claims, renews and fails the runs people ask for with the agent's own token (ADR-0086, S2, S3); people follow them on the ask-an-agent screen."
	rLossAllowance   = "Planned with the screens of the allowance for expected credit losses (V020): the provision matrix, its proposed rates and the runs, their posting, reversal and report."
	rContacts        = "Planned with the screens of a customer's contact persons (V231), from the customer's page."
	rMemoRequests    = "Planned with the screens of credit and debit memo requests (T85c, V302, V303, V306, V307): asked, decided, posted, cancelled and paid out."
	rWriteDown       = "Planned with the screens of the write-down of inventories to net realisable value (V373): the values, the runs, their lines and posting."
	rMassChange      = "Planned with the screen of mass changes of materials (V342); its approval request's page summarises one already."
	rMasterData      = "Planned with the master data and change request screens after go-live (T73k; the command line meanwhile)."

	uCash          = "No screen yet, and no tracker leaf plans one: cash actuals, forecast snapshots and their export to treasury systems, the group forecast and the forecast variance with its comments." + gapOfADR
	uMemo          = "No screen yet, and no tracker leaf plans one: cash memo records (expected receipts and payments) and the agent's proposed ones." + gapOfADR
	uClose         = "No screen yet, and no tracker leaf plans one: the close calendar, assigning close tasks and variance comments." + gapOfADR
	uCollections   = "No screen yet, and no tracker leaf plans one: collector assignments, contacts with customers, promises to pay, dunning blocks, a dispute case's change and dunning letters." + gapOfADR
	uConsolidation = "No screen yet, and no tracker leaf plans one: the group chart of accounts and the consolidated asset history sheet."
	uEInvoices     = "No screen yet, and no tracker leaf plans one: received e-invoices and their handling, transmission deadlines and an outgoing e-invoice's tax data."
	uCountPlan     = "No screen yet, and no tracker leaf plans one: cycle counting indicators and the ABC analysis that sets them."
	uBatch         = "No screen yet, and no tracker leaf plans one: creating a batch by hand (a goods receipt creates its batches)."
	uTemplates     = "No screen yet, and no tracker leaf plans one: saving or changing a recurring entry's template (the templates' screens read and retire them)."
	uUnits         = "No screen yet, and no tracker leaf plans one: the tenant's own units of measure."
	uPrivacy       = "No screen yet, and no tracker leaf plans one: blocking a business partner's personal data."
	uDownPayment   = "No screen yet, and no tracker leaf plans one: cancelling a down payment request."
	uExpenses      = "No screen yet, and no tracker leaf plans one: employees' expense reports, their submission by the employees and who is an employee (an approval request's page summarises a submitted report)."
	uIntercompany  = "No screen yet, and no tracker leaf plans one: intercompany billing and the goods issue and supplier invoice it involves."
	uDirectInvoice = "No screen yet, and no tracker leaf plans one: entering a supplier invoice without a document (the workspace captures one from its document)."
	uBankFile      = "No screen yet, and no tracker leaf plans one: a bank file's download and the bank's status report on it."
	uGap           = "No screen yet, and no tracker leaf plans one: accepting a gap between bank statements."
	uCatalogManage = "No screen yet, and no tracker leaf plans one: loading and maintaining catalog items."
	uContract      = "No screen yet, and no tracker leaf plans one: cancelling a contract."
	uSTO           = "No screen yet, and no tracker leaf plans one: stock transport orders between plants."
	uCustomerDP    = "No screen yet, and no tracker leaf plans one: customer down payments." + gapOfADR
	uReset         = "No screen yet, and no tracker leaf plans one: undoing an application of an incoming payment's credit." + gapOfADR
	uDraftInvoice  = "No screen yet, and no tracker leaf plans one: changing a draft customer invoice (V002; the invoices' screens enter, post and cancel one)." + gapOfADR
	uRecords       = "No screen yet, and no tracker leaf plans one: the personal data inventory, a data subject's records and personal data deletion runs (ADR-0079)."
	uSalesData     = "No screen yet, and no tracker leaf plans one: setting up or changing a customer's sales data."
	uReturns       = "No screen yet, and no tracker leaf plans one: returns orders and their receipts."
	uOrderCapture  = "No screen yet, and no tracker leaf plans one: capturing a sales order from a customer's purchase order document."
	uRejection     = "No screen yet, and no tracker leaf plans one: withdrawing a sales order item's rejection."
	uTaxAudit      = "No screen yet, and no tracker leaf plans one: the FTA VAT Audit File."
)

// unscreened are the contract's operations that no screen calls, by
// operationId, grouped by the contract's first tag.
var unscreened = map[string]noScreen{
	// agents
	"startAgentSession":    {catMachine, rAgentOwn, ""},
	"recordAgentToolCall":  {catMachine, rAgentOwn, ""},
	"endAgentSession":      {catMachine, rAgentOwn, ""},
	"createRecommendation": {catMachine, rAgentOwn, ""},
	"claimAgentRun":        {catMachine, rAgentRunner, ""},
	"failAgentRun":         {catMachine, rAgentRunner, ""},
	"renewAgentRun":        {catMachine, rAgentRunner, ""},
	// cash
	"listCashActualLines":                   {catUndecided, uCash, ""},
	"getCashActuals":                        {catUndecided, uCash, ""},
	"listCashExports":                       {catUndecided, uCash, ""},
	"getCashExport":                         {catUndecided, uCash, ""},
	"listCashSnapshots":                     {catUndecided, uCash, ""},
	"takeCashSnapshot":                      {catUndecided, uCash, ""},
	"getCashSnapshot":                       {catUndecided, uCash, ""},
	"createCashExport":                      {catUndecided, uCash, ""},
	"listCashSnapshotFlows":                 {catUndecided, uCash, ""},
	"getGroupLiquidityForecast":             {catUndecided, uCash, ""},
	"getLiquidityForecastVariance":          {catUndecided, uCash, ""},
	"proposeForecastVarianceComment":        {catMachine, rProposal, ""},
	"createForecastVarianceComment":         {catUndecided, uCash, ""},
	"listForecastVarianceComments":          {catUndecided, uCash, ""},
	"getForecastVarianceComment":            {catUndecided, uCash, ""},
	"acceptForecastVarianceCommentProposal": {catUndecided, uCash, ""},
	"rejectForecastVarianceCommentProposal": {catUndecided, uCash, ""},
	"listForecastVarianceDocuments":         {catUndecided, uCash, ""},
	"proposeMemoRecord":                     {catMachine, rProposal, ""},
	"uploadMemoRecords":                     {catUndecided, uMemo, ""},
	"createMemoRecord":                      {catUndecided, uMemo, ""},
	"listMemoRecords":                       {catUndecided, uMemo, ""},
	"getMemoRecord":                         {catUndecided, uMemo, ""},
	"updateMemoRecord":                      {catUndecided, uMemo, ""},
	"acceptMemoRecordProposal":              {catUndecided, uMemo, ""},
	"cancelMemoRecord":                      {catUndecided, uMemo, ""},
	"realiseMemoRecord":                     {catUndecided, uMemo, ""},
	"rejectMemoRecordProposal":              {catUndecided, uMemo, ""},
	// closing
	"proposeAccrual":         {catMachine, rProposal, ""},
	"getCloseCalendar":       {catUndecided, uClose, ""},
	"updateCloseTask":        {catUndecided, uClose, ""},
	"proposeVarianceComment": {catMachine, rProposal, ""},
	"createVarianceComment":  {catUndecided, uClose, ""},
	"listVarianceComments":   {catUndecided, uClose, ""},
	"getVarianceComment":     {catUndecided, uClose, ""},
	"acceptVarianceComment":  {catUndecided, uClose, ""},
	"rejectVarianceComment":  {catUndecided, uClose, ""},
	"updateYearCloseTask":    {catUndecided, uClose, ""},
	// collections
	"createCollectorAssignment": {catUndecided, uCollections, ""},
	"listCollectorAssignments":  {catUndecided, uCollections, ""},
	"getCollectorAssignment":    {catUndecided, uCollections, ""},
	"removeCollectorAssignment": {catUndecided, uCollections, ""},
	"listCustomerContacts":      {catUndecided, uCollections, ""},
	"createCustomerContact":     {catUndecided, uCollections, ""},
	"getCustomerContact":        {catUndecided, uCollections, ""},
	"updateDisputeCase":         {catUndecided, uCollections, ""},
	"listDunningBlocks":         {catUndecided, uCollections, ""},
	"createDunningBlock":        {catUndecided, uCollections, ""},
	"getDunningBlock":           {catUndecided, uCollections, ""},
	"getDunningLetter":          {catUndecided, uCollections, ""},
	"sendDunningRun":            {catUndecided, uCollections, ""},
	"listDunningEmails":         {catUndecided, uCollections, ""},
	"listDunningRecipients":     {catUndecided, uCollections, ""},
	"createDunningRecipient":    {catUndecided, uCollections, ""},
	"updateDunningRecipient":    {catUndecided, uCollections, ""},
	"releaseDunningBlock":       {catUndecided, uCollections, ""},
	"listPromisesToPay":         {catUndecided, uCollections, ""},
	"createPromiseToPay":        {catUndecided, uCollections, ""},
	"getPromiseToPay":           {catUndecided, uCollections, ""},
	// configuration
	"applyCountryPack": {catLater, rPackApply, "T73k"},
	// controlling
	// consolidation
	"getConsolidationGroup":            {catMachine, rOneByID, ""},
	"getConsolidatedAssetHistorySheet": {catUndecided, uConsolidation, ""},
	"listGroupAccounts":                {catUndecided, uConsolidation, ""},
	// credit
	"getCreditLimit": {catMachine, rOneByID, ""},
	// einvoicing
	"listEInvoiceTransmissionDeadlines": {catUndecided, uEInvoices, ""},
	"listEInvoices":                     {catUndecided, uEInvoices, ""},
	"getEInvoice":                       {catUndecided, uEInvoices, ""},
	"getEInvoiceContent":                {catUndecided, uEInvoices, ""},
	"dismissEInvoice":                   {catUndecided, uEInvoices, ""},
	"linkEInvoice":                      {catUndecided, uEInvoices, ""},
	"retryEInvoice":                     {catUndecided, uEInvoices, ""},
	"fetchEInvoices":                    {catUndecided, uEInvoices, ""},
	"getOutgoingEInvoice":               {catMachine, rOneByID, ""},
	"retryOutgoingEInvoiceTaxData":      {catUndecided, uEInvoices, ""},
	"withdrawOutgoingEInvoiceTaxData":   {catUndecided, uEInvoices, ""},
	// integration
	"listMigrationRuns":     {catOperator, rMigration, ""},
	"createMigrationRun":    {catOperator, rMigration, ""},
	"getMigrationRun":       {catOperator, rMigration, ""},
	"reconcileMigrationRun": {catOperator, rMigration, ""},
	"startMigrationRun":     {catOperator, rMigration, ""},
	// inventory
	"createBatch":                    {catUndecided, uBatch, ""},
	"getCycleCountAbcAnalysis":       {catUndecided, uCountPlan, ""},
	"listCycleCountAbcApplications":  {catUndecided, uCountPlan, ""},
	"createCycleCountAbcApplication": {catUndecided, uCountPlan, ""},
	"getCycleCountAbcApplication":    {catUndecided, uCountPlan, ""},
	"getCycleCountAbcShares":         {catUndecided, uCountPlan, ""},
	"listCycleCountCalendar":         {catUndecided, uCountPlan, ""},
	"listCycleCountIndicators":       {catUndecided, uCountPlan, ""},
	"createCycleCountIndicator":      {catUndecided, uCountPlan, ""},
	"getCycleCountIndicator":         {catUndecided, uCountPlan, ""},
	"updateCycleCountIndicator":      {catUndecided, uCountPlan, ""},
	"listCycleCountMaterials":        {catUndecided, uCountPlan, ""},
	"createCycleCountMaterial":       {catUndecided, uCountPlan, ""},
	"updateCycleCountMaterial":       {catUndecided, uCountPlan, ""},
	"getCycleCountMaterial":          {catUndecided, uCountPlan, ""},
	"removeCycleCountMaterial":       {catUndecided, uCountPlan, ""},
	// ledger
	"createEntryTemplate": {catUndecided, uTemplates, ""},
	"updateEntryTemplate": {catUndecided, uTemplates, ""},
	"getExchangeRate":     {catMachine, rOneByID, ""},
	// materials
	"createUnitOfMeasure":      {catUndecided, uUnits, ""},
	"updateUnitOfMeasure":      {catUndecided, uUnits, ""},
	"getUnitOfMeasure":         {catMachine, rOneByID, ""},
	"removeUnitOfMeasure":      {catUndecided, uUnits, ""},
	"createMaterialMassChange": {catLater, rMassChange, lMassChange},
	"listMaterialMassChanges":  {catLater, rMassChange, lMassChange},
	// partner
	"requestBankAccountChange": {catLater, rMasterData, "T73k"},
	"getBankAccount":           {catLater, rMasterData, "T73k"},
	"requestBankAccountEnd":    {catLater, rMasterData, "T73k"},
	"blockPersonalData":        {catUndecided, uPrivacy, ""},
	"unblockPersonalData":      {catUndecided, uPrivacy, ""},
	"createPartnerChange":      {catLater, rMasterData, "T73k"},
	"listContactPersons":       {catLater, rContacts, lContacts},
	"createContactPerson":      {catLater, rContacts, lContacts},
	"getContactPerson":         {catLater, rContacts, lContacts},
	"updateContactPerson":      {catLater, rContacts, lContacts},
	// payables
	"createDownPaymentRequest":         {catLater, rPurchasingLater, lPurchasing},
	"getDownPaymentRequest":            {catMachine, rOneByID, ""},
	"cancelDownPaymentRequest":         {catUndecided, uDownPayment, ""},
	"listExpenseReports":               {catUndecided, uExpenses, ""},
	"createExpenseReport":              {catUndecided, uExpenses, ""},
	"postExpenseReport":                {catUndecided, uExpenses, ""},
	"submitExpenseReport":              {catUndecided, uExpenses, ""},
	"listMyExpenseReports":             {catUndecided, uExpenses, ""},
	"createExpenseEmployee":            {catUndecided, uExpenses, ""},
	"listExpenseEmployees":             {catUndecided, uExpenses, ""},
	"removeExpenseEmployee":            {catUndecided, uExpenses, ""},
	"enterIntercompanySupplierInvoice": {catUndecided, uIntercompany, ""},
	"getMatchResult":                   {catMachine, rOneByID, ""},
	"createSupplierInvoice":            {catUndecided, uDirectInvoice, ""},
	// payments
	"getBankFile":              {catMachine, rOneByID, ""},
	"getBankFileContent":       {catUndecided, uBankFile, ""},
	"reportBankFileStatus":     {catUndecided, uBankFile, ""},
	"proposeBankStatementLine": {catMachine, rProposal, ""},
	"acceptBankStatementGap":   {catUndecided, uGap, ""},
	// procurement
	"listCatalogItems":                      {catLater, rPurchasingLater, lPurchasing},
	"createCatalogItem":                     {catUndecided, uCatalogManage, ""},
	"getCatalogItem":                        {catLater, rPurchasingLater, lPurchasing},
	"addCatalogItemPrice":                   {catUndecided, uCatalogManage, ""},
	"retireCatalogItem":                     {catUndecided, uCatalogManage, ""},
	"mapCatalogItemMaterials":               {catUndecided, uCatalogManage, ""},
	"updateContract":                        {catLater, rPurchasingLater, lPurchasing},
	"createScheduleLine":                    {catLater, rPurchasingLater, lPurchasing},
	"setPurchaseOrderItemDeliveryCompleted": {catLater, rPurchasingLater, lPurchasing},
	"cancelContract":                        {catUndecided, uContract, ""},
	"renewContract":                         {catLater, rPurchasingLater, lPurchasing},
	"createGrIrClearing":                    {catLater, rPurchasingLater, lPurchasing},
	"listGrIrClearings":                     {catLater, rPurchasingLater, lPurchasing},
	"postIntercompanyGoodsIssue":            {catUndecided, uIntercompany, ""},
	"withdrawRfqAward":                      {catLater, rPurchasingLater, lPurchasing},
	"listStockTransportOrders":              {catUndecided, uSTO, ""},
	"createStockTransportOrder":             {catUndecided, uSTO, ""},
	"getStockTransportOrder":                {catUndecided, uSTO, ""},
	"cancelStockTransportOrder":             {catUndecided, uSTO, ""},
	"postStockTransportGoodsIssue":          {catUndecided, uSTO, ""},
	"postStockTransportGoodsReceipt":        {catUndecided, uSTO, ""},
	// receivables
	"createBadDebtRelief":                {catLater, rSalesLater, lSales},
	"listBadDebtReliefs":                 {catLater, rSalesLater, lSales},
	"getBadDebtRelief":                   {catLater, rSalesLater, lSales},
	"listCustomerDownPayments":           {catUndecided, uCustomerDP, ""},
	"createCustomerDownPayment":          {catUndecided, uCustomerDP, ""},
	"getCustomerDownPayment":             {catUndecided, uCustomerDP, ""},
	"cancelCustomerDownPayment":          {catUndecided, uCustomerDP, ""},
	"refundCreditMemoRequest":            {catLater, rMemoRequests, lMemoRequests},
	"clearCustomerDownPayment":           {catUndecided, uCustomerDP, ""},
	"receiveCustomerDownPayment":         {catUndecided, uCustomerDP, ""},
	"reverseCustomerDownPayment":         {catUndecided, uCustomerDP, ""},
	"reverseCustomerDownPaymentClearing": {catUndecided, uCustomerDP, ""},
	"resetIncomingPaymentApplication":    {catUndecided, uReset, ""},
	"updateCustomerInvoice":              {catUndecided, uDraftInvoice, ""},
	"createCreditLossMatrix":             {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossMatrix":                {catLater, rLossAllowance, lLossAllowance},
	"updateCreditLossMatrix":             {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRateProposal":          {catLater, rLossAllowance, lLossAllowance},
	"listCreditLossRuns":                 {catLater, rLossAllowance, lLossAllowance},
	"createCreditLossRun":                {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRun":                   {catLater, rLossAllowance, lLossAllowance},
	"listCreditLossRunCustomers":         {catLater, rLossAllowance, lLossAllowance},
	"postCreditLossRun":                  {catLater, rLossAllowance, lLossAllowance},
	"reverseCreditLossRun":               {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRunReport":             {catLater, rLossAllowance, lLossAllowance},
	// records
	"getPersonalDataDeletionPreview":   {catUndecided, uRecords, ""},
	"createPersonalDataDeletionRun":    {catUndecided, uRecords, ""},
	"getPersonalDataDeletionRun":       {catUndecided, uRecords, ""},
	"listPersonalDataDeletionSubjects": {catUndecided, uRecords, ""},
	"getPersonalDataInventory":         {catUndecided, uRecords, ""},
	"getPersonalDataSubject":           {catUndecided, uRecords, ""},
	// sales
	"listCreditMemoRequests":          {catLater, rMemoRequests, lMemoRequests},
	"createCreditMemoRequest":         {catLater, rMemoRequests, lMemoRequests},
	"getCreditMemoRequest":            {catLater, rMemoRequests, lMemoRequests},
	"declineCreditMemoRequest":        {catLater, rMemoRequests, lMemoRequests},
	"postCreditMemoRequest":           {catLater, rMemoRequests, lMemoRequests},
	"releaseCreditMemoRequest":        {catLater, rMemoRequests, lMemoRequests},
	"cancelCreditMemoRequest":         {catLater, rMemoRequests, lMemoRequests},
	"createCustomerSalesData":         {catUndecided, uSalesData, ""},
	"getCustomerSalesData":            {catMachine, rOneByID, ""},
	"updateCustomerSalesData":         {catUndecided, uSalesData, ""},
	"createIntercompanyBilling":       {catUndecided, uIntercompany, ""},
	"listIntercompanyBillings":        {catUndecided, uIntercompany, ""},
	"getIntercompanyBilling":          {catUndecided, uIntercompany, ""},
	"listReturnsOrders":               {catUndecided, uReturns, ""},
	"createReturnsOrder":              {catUndecided, uReturns, ""},
	"getReturnsOrder":                 {catUndecided, uReturns, ""},
	"confirmReturnReceipt":            {catUndecided, uReturns, ""},
	"listReturnReceipts":              {catUndecided, uReturns, ""},
	"reverseReturnReceipt":            {catUndecided, uReturns, ""},
	"confirmReturnsOrder":             {catUndecided, uReturns, ""},
	"createSalesOrderUpload":          {catUndecided, uOrderCapture, ""},
	"getSalesOrderUpload":             {catUndecided, uOrderCapture, ""},
	"withdrawSalesOrderItemRejection": {catUndecided, uRejection, ""},
	"captureSalesOrder":               {catUndecided, uOrderCapture, ""},
	"getSalesPrice":                   {catMachine, rOneByID, ""},
	// tax
	"listTaxAuditFiles":      {catUndecided, uTaxAudit, ""},
	"generateTaxAuditFile":   {catUndecided, uTaxAudit, ""},
	"getTaxAuditFile":        {catUndecided, uTaxAudit, ""},
	"getTaxAuditFileContent": {catUndecided, uTaxAudit, ""},
	// inventory: the write-down to net realisable value (V373)
	"loadNetRealizableValues":        {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValues":        {catLater, rWriteDown, lWriteDown},
	"createNetRealizableValueRun":    {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValueRuns":     {catLater, rWriteDown, lWriteDown},
	"getNetRealizableValueRun":       {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValueRunLines": {catLater, rWriteDown, lWriteDown},
	"postNetRealizableValueRun":      {catLater, rWriteDown, lWriteDown},
}
