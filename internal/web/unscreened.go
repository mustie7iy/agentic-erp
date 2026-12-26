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
	rProposalRead    = "What an agent reads before it proposes, under its own *.propose permission (ADR-0063, V008); people read the same on the screens of the documents."
	rOneByID         = "Its list's screen shows it; reading one by its id serves API consumers."
	rMigration       = "The implementation team runs a data migration from the command line (erp migrate, docs/migration.md)."
	rPurchasingLater = "Planned among the Purchasing screens left for later (batch 118)."
	rPackApply       = "Planned with the configuration change request screens (T73k; ADR-0052 §2 lists it in that job): applying a pack drafts a change request."
	rAgentRunner     = "The agent's runner claims, renews and fails the runs people ask for with the agent's own token (ADR-0086, S2, S3); people follow them on the ask-an-agent screen."
	rLossAllowance   = "Planned with the screens of the allowance for expected credit losses (V020): the provision matrix, its proposed rates and the runs, their posting, reversal and report."
	rContacts        = "Planned with the screens of a customer's contact persons (V231), from the customer's page."
	rMemoRequests    = "Planned with the screens of credit and debit memo requests (V302, V303, V307): cancelling a posted one; the request's page shows the other actions."
	rWriteDown       = "Planned with the screens of the write-down of inventories to net realisable value (V373): the values, the runs, their lines and posting."
	rMassChange      = "Planned with the screen of mass changes of materials (V342); its approval request's page summarises one already."

	uCollections   = "No screen yet, and no tracker leaf plans one: dunning letters, their e-mails and their recipients." + gapOfADR
	uCountPlan     = "No screen yet, and no tracker leaf plans one: cycle counting indicators and the ABC analysis that sets them."
	uBatch         = "No screen yet, and no tracker leaf plans one: creating a batch by hand (a goods receipt creates its batches)."
	uUnits         = "No screen yet, and no tracker leaf plans one: the tenant's own units of measure."
	uExpenses      = "No screen yet, and no tracker leaf plans one: employees' expense reports, their submission by the employees and who is an employee (an approval request's page summarises a submitted report)."
	uIntercompany  = "No screen yet, and no tracker leaf plans one: intercompany billing and the goods issue and supplier invoice it involves."
	uCatalogManage = "No screen yet, and no tracker leaf plans one: loading and maintaining catalog items."
	uContract      = "No screen yet, and no tracker leaf plans one: cancelling a contract."
	uSTO           = "No screen yet, and no tracker leaf plans one: stock transport orders between plants."
	uRecords       = "No screen yet, and no tracker leaf plans one: the personal data inventory, a data subject's records and personal data deletion runs (ADR-0079)."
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
	"proposeForecastVarianceComment": {catMachine, rProposal, ""},
	"proposeMemoRecord":              {catMachine, rProposal, ""},
	// closing
	"proposeAccrual":         {catMachine, rProposal, ""},
	"proposeVarianceComment": {catMachine, rProposal, ""},
	// collections
	"getDunningLetter":       {catUndecided, uCollections, ""},
	"sendDunningRun":         {catUndecided, uCollections, ""},
	"listDunningEmails":      {catUndecided, uCollections, ""},
	"listDunningRecipients":  {catUndecided, uCollections, ""},
	"createDunningRecipient": {catUndecided, uCollections, ""},
	"updateDunningRecipient": {catUndecided, uCollections, ""},
	// configuration
	"applyCountryPack": {catLater, rPackApply, "T73k"},
	// controlling
	// consolidation
	"getConsolidationGroup": {catMachine, rOneByID, ""},
	// credit
	"getCreditLimit": {catMachine, rOneByID, ""},
	// einvoicing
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
	"getExchangeRate": {catMachine, rOneByID, ""},
	// materials
	"createUnitOfMeasure":      {catUndecided, uUnits, ""},
	"updateUnitOfMeasure":      {catUndecided, uUnits, ""},
	"getUnitOfMeasure":         {catMachine, rOneByID, ""},
	"removeUnitOfMeasure":      {catUndecided, uUnits, ""},
	"createMaterialMassChange": {catLater, rMassChange, lMassChange},
	"listMaterialMassChanges":  {catLater, rMassChange, lMassChange},
	// partner
	"listContactPersons":  {catLater, rContacts, lContacts},
	"createContactPerson": {catLater, rContacts, lContacts},
	"getContactPerson":    {catLater, rContacts, lContacts},
	"updateContactPerson": {catLater, rContacts, lContacts},
	// payables
	"submitExpenseReport":   {catUndecided, uExpenses, ""},
	"listMyExpenseReports":  {catUndecided, uExpenses, ""},
	"createExpenseEmployee": {catUndecided, uExpenses, ""},
	"listExpenseEmployees":  {catUndecided, uExpenses, ""},
	"removeExpenseEmployee": {catUndecided, uExpenses, ""},
	"getMatchResult":        {catMachine, rOneByID, ""},
	// payments
	"getBankFile":              {catMachine, rOneByID, ""},
	"proposeBankStatementLine": {catMachine, rProposal, ""},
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
	"createCreditLossMatrix":                {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossMatrix":                   {catLater, rLossAllowance, lLossAllowance},
	"updateCreditLossMatrix":                {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRateProposal":             {catLater, rLossAllowance, lLossAllowance},
	"listCreditLossRuns":                    {catLater, rLossAllowance, lLossAllowance},
	"createCreditLossRun":                   {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRun":                      {catLater, rLossAllowance, lLossAllowance},
	"listCreditLossRunCustomers":            {catLater, rLossAllowance, lLossAllowance},
	"postCreditLossRun":                     {catLater, rLossAllowance, lLossAllowance},
	"reverseCreditLossRun":                  {catLater, rLossAllowance, lLossAllowance},
	"getCreditLossRunReport":                {catLater, rLossAllowance, lLossAllowance},
	"getReceiptMatchCandidates":             {catMachine, rProposalRead, ""},
	"proposeReceiptMatch":                   {catMachine, rProposal, ""},
	// records
	"getPersonalDataDeletionPreview":   {catUndecided, uRecords, ""},
	"createPersonalDataDeletionRun":    {catUndecided, uRecords, ""},
	"getPersonalDataDeletionRun":       {catUndecided, uRecords, ""},
	"listPersonalDataDeletionSubjects": {catUndecided, uRecords, ""},
	"getPersonalDataInventory":         {catUndecided, uRecords, ""},
	"getPersonalDataSubject":           {catUndecided, uRecords, ""},
	// sales
	"getCustomerSalesData":      {catMachine, rOneByID, ""},
	"createIntercompanyBilling": {catUndecided, uIntercompany, ""},
	"getSalesPrice":             {catMachine, rOneByID, ""},
	"cancelCreditMemoRequest":   {catLater, rMemoRequests, lMemoRequests},
	// tax
	// inventory: the write-down to net realisable value (V373)
	"loadNetRealizableValues":        {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValues":        {catLater, rWriteDown, lWriteDown},
	"createNetRealizableValueRun":    {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValueRuns":     {catLater, rWriteDown, lWriteDown},
	"getNetRealizableValueRun":       {catLater, rWriteDown, lWriteDown},
	"listNetRealizableValueRunLines": {catLater, rWriteDown, lWriteDown},
	"postNetRealizableValueRun":      {catLater, rWriteDown, lWriteDown},
}
