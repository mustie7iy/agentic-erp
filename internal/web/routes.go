package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The screens' routes (ADR-0052 §2), apart from the server's wiring and
// the sign-in's own routes (server.go's mux): a new screen adds its routes
// here, which is a screens-only change (scripts/ci-changes.sh, 06 §6.5,
// ADR-0053 As built 2026-12-09), where a change to server.go takes the
// full gates. TestScreenRoutesAreGuarded (routes_guard_test.go) holds
// every route registered here to a method, GET or POST, to a signed-in
// person (signedIn outermost) and, for a POST, to the session's CSRF token
// (csrf, csrfUpload or csrfStream) before its handler runs.

// screenRoutes routes every screen of the workspace: one routes function
// per lane, called in this order (a table, so the list grows by a line
// and the function stays short).
func (s *Server) screenRoutes(route func(string, http.HandlerFunc)) {
	for _, routes := range []func(func(string, http.HandlerFunc)){
		s.approvalRoutes,
		s.invoiceRoutes,
		s.bankRoutes,
		s.paymentRoutes,
		s.closeRoutes,
		s.journalRoutes,
		s.reportRoutes,
		// The Finance lanes of batch 117, each in its own file.
		s.consolidationRoutes,
		s.cashRoutes,
		s.closingRoutes,
		s.supplierRoutes,
		s.masterdataRoutes,
		s.taxRoutes,
		s.yearEndRoutes,
		s.clearingRoutes,
		// The Purchasing lanes of batch 118, each in its own file.
		s.purchaseOrderRoutes,
		s.orderFormRoutes,
		s.goodsReceiptRoutes,
		s.requisitionRoutes,
		s.rfqRoutes,
		s.contractRoutes,
		s.orderChangeRoutes,
		s.spendRoutes,
		// The Sales lanes of batch 119, each in its own file.
		s.customerRoutes,
		s.quotationRoutes,
		s.salesOrderRoutes,
		s.orderEntryRoutes,
		s.billingRoutes,
		s.arInvoiceRoutes,
		s.arReceiptRoutes,
		s.receiptProposalRoutes,
		s.receivableRoutes,
		s.collectionRoutes,
		// The Stock and supply lanes of batch 120, each in its own file.
		s.outboundRoutes,
		s.stockRoutes,
		s.materialRoutes,
		s.materialFormRoutes,
		s.movementRoutes,
		s.invCountRoutes,
		s.valuationRoutes,
		s.mrpRoutes,
		s.sopRoutes,
		// The Controlling lanes of batch 121, each in its own file.
		s.centerRoutes,
		s.profitCenterRoutes,
		s.hierarchyRoutes,
		s.costPlanRoutes,
		s.coReportRoutes,
		s.intOrderRoutes,
		s.settlementRoutes,
		s.allocationRoutes,
		// The lanes of batch 122 (Finance's assets, leases and revenue,
		// Controlling's analytics), each in its own file, several to a
		// line to keep the function within its length.
		s.fixedAssetRoutes, s.assetPostingRoutes, s.deprRunRoutes, s.leaseRoutes, s.revRecRoutes, s.assetRetireRoutes,
		s.savedReportRoutes, s.metricRoutes, s.exploreRoutes,
		// The Administration lanes of batch 123, each in its own file.
		s.userRoutes, s.roleRoutes, s.orgUnitRoutes, s.agentRoutes, s.connectorRoutes, s.webhookRoutes, s.changeReqRoutes,
		s.numberingRoutes,
		// The Administration lanes of batch 135 (wave 2), each in its own file.
		s.recordRoutes, s.controlRoutes, s.riskRoutes, s.oversightRoutes,
		// The screens built since batch 140, in a list of their own.
		s.laterScreenRoutes,
	} {
		routes(route)
	}
}

// laterScreenRoutes routes the screens built since batch 140: the lanes'
// routes functions in this order, kept apart from screenRoutes so that
// neither list outgrows a function's length.
func (s *Server) laterScreenRoutes(route func(string, http.HandlerFunc)) {
	for _, routes := range []func(func(string, http.HandlerFunc)){
		// The screens of what batches 140 and 141 built (lane scr141).
		s.coSegmentRoutes, s.priceBatchRoutes, s.scheduleLineRoutes,
		// The screens' search and the person's preferences (lane
		// shellnav, screens_search.go, preferences.go).
		s.screenSearchRoutes, s.prefRoutes,
		s.refundRoutes, s.coLevelsRoutes,
		// The screens of lane scrpay: e-invoices, payables, payments (scrpay.go).
		s.scrpayRoutes,
		// The screens of every operation without one (PO 2026-12-22), each
		// lane in its own file.
		s.liquidityRoutes,
		// Collections' and receivables' screens of the operations without one (lane scrcoll).
		s.collRecordRoutes, s.arDocRoutes,
		// Dunning letters, e-mails and their addresses (lane scrdun, dunning_mail.go).
		s.dunningMailRoutes,
		// The screens of sales and partners left to build (lane scrsales).
		s.returnsRoutes, s.memoRequestsRoutes, s.salesDataRoutes, s.privacyRoutes, s.partnerChangeRoutes, s.icBillingPageRoutes, s.salesCaptureRoutes,
		// The screens of batch 145's write-downs, credit losses and mass
		// changes (lane scr147).
		s.writeDownRoutes, s.creditLossRoutes, s.massChangeRoutes,
		// Purchasing's remaining operations and the employees' expense
		// pages (lane scrpur, scrpur.go).
		s.scrpurRoutes,
		// The forms' pick lists (lane lk0, lookups.go; ADR-0087).
		s.lookupRoutes,
		// The tax number schemes (lane tns, taxschemes.go; ADR-0088).
		s.taxSchemeRoutes,
	} {
		routes(route)
	}
}

// approvalRoutes routes the approvals' pages (T73d).
func (s *Server) approvalRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ApprovalsPath, s.signedIn(s.inbox))
	route("GET "+ui.ApprovalsPath+"/{id}", s.signedIn(s.request))
	for verb := range decideOps {
		route("POST "+ui.ApprovalsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decide(verb))))
	}
}

// invoiceRoutes routes the supplier invoices' pages (T73e), the capture
// by upload's included.
func (s *Server) invoiceRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.InvoicesPath, s.signedIn(s.invoices))
	route("GET "+ui.CapturePath, s.signedIn(s.capture))
	route("POST "+ui.CapturePath, s.signedIn(s.csrfStream(s.captureDocument)))
	route("GET "+ui.InvoicesPath+"/{id}", s.signedIn(s.invoice))
	route("GET "+ui.InvoicesPath+"/{id}/order", s.signedIn(s.order))
	route("GET "+ui.InvoicesPath+"/{id}/document", s.signedIn(s.document))
	route("GET "+ui.InvoicesPath+"/{id}/edit", s.signedIn(s.editInvoice))
	route("POST "+ui.InvoicesPath+"/{id}/edit", s.signedIn(s.csrf(s.saveInvoice)))
	route("GET "+ui.InvoicesPath+"/{id}/"+ui.DownPaymentsVerb, s.signedIn(s.downPayments))
	route("POST "+ui.InvoicesPath+"/{id}/"+ui.DownPaymentsVerb, s.signedIn(s.csrf(s.clearDownPayments)))
	for verb := range actionOps {
		route("POST "+ui.InvoicesPath+"/{id}/"+verb, s.signedIn(s.csrf(s.act(verb))))
	}
	route("POST "+ui.InvoicesPath+"/{id}/recommendations/{rec}/decide", s.signedIn(s.csrf(s.decideRecommendation)))
}

// bankRoutes routes the bank statements' pages (T73g).
func (s *Server) bankRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.BankPath, s.signedIn(s.statements))
	route("POST "+ui.UploadPath, s.signedIn(s.csrfUpload(s.importStatement)))
	route("GET "+ui.UploadPath+"/{id}", s.signedIn(s.statement))
	for verb := range lineOps {
		route("POST "+ui.UploadPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideLine(verb))))
	}
	route("POST "+ui.UploadPath+"/{id}/"+rulesVerb, s.signedIn(s.csrf(s.rerunRules)))
	route("GET "+ui.UploadPath+"/{id}/lines/{line}/payments", s.signedIn(s.linePayments))
	route("GET "+ui.UploadPath+"/{id}/file", s.signedIn(s.statementFile))
	route("GET "+ui.BankPath+"/house-banks/{id}/reconciliation", s.signedIn(s.reconciliation))
}

// paymentRoutes routes the payment runs' pages (T73f).
func (s *Server) paymentRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.PaymentsPath, s.signedIn(s.runs))
	route("POST "+ui.ProposePath, s.signedIn(s.csrf(s.propose)))
	route("GET "+ui.PaymentsPath+"/{id}", s.signedIn(s.run))
	route("GET "+ui.PaymentsPath+"/{id}/progress", s.signedIn(s.progress))
	route("GET "+ui.PaymentsPath+"/{id}/files", s.signedIn(s.files))
	route("POST "+ui.PaymentsPath+"/{id}/cancel", s.signedIn(s.csrf(s.cancelRunOperation)))
	for verb := range runOps {
		route("POST "+ui.PaymentsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideRun(verb))))
	}
}

// closeRoutes routes the period close's pages (T73i).
func (s *Server) closeRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ClosePath, s.signedIn(s.periods))
	route("GET "+ui.PeriodsBase+"/{id}", s.signedIn(s.period))
	for verb := range periodOps {
		route("POST "+ui.PeriodsBase+"/{id}/"+verb, s.signedIn(s.csrf(s.decidePeriod(verb))))
	}
	route("GET "+ui.ChecksPath, s.signedIn(s.checks))
	route("GET "+ui.RevaluationPath, s.signedIn(s.revaluation))
	route("POST "+ui.PreviewPath, s.signedIn(s.csrf(s.previewRevaluation)))
	route("POST "+ui.RevaluePostPath, s.signedIn(s.csrf(s.postRevaluation)))
	route("GET "+ui.RevaluationPath+"/{id}", s.signedIn(s.revaluationRun))
	route("POST "+ui.RevaluationPath+"/{id}/cancel", s.signedIn(s.csrf(s.cancelRevaluation)))
}

// journalRoutes routes the manual journal entries' pages (T73h).
func (s *Server) journalRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.JournalPath, s.signedIn(s.parkedEntries))
	route("GET "+ui.NewEntryPath, s.signedIn(s.newEntry))
	route("POST "+ui.NewEntryPath, s.signedIn(s.csrf(s.parkEntry)))
	route("POST "+ui.NewEntryFile, s.signedIn(s.csrfUpload(s.parkFile)))
	route("GET "+ui.ParkedBase+"/{id}", s.signedIn(s.parkedEntry))
	route("GET "+ui.ParkedBase+"/{id}/edit", s.signedIn(s.editEntry))
	route("POST "+ui.ParkedBase+"/{id}/edit", s.signedIn(s.csrf(s.saveEntry)))
	route("POST "+ui.ParkedBase+"/{id}/lines", s.signedIn(s.csrfUpload(s.uploadLines)))
	for verb := range parkedOps {
		route("POST "+ui.ParkedBase+"/{id}/"+verb, s.signedIn(s.csrf(s.decideParked(verb))))
	}
	route("GET "+ui.EntriesPath, s.signedIn(s.journalEntries))
	route("GET "+ui.EntriesPath+"/{id}", s.signedIn(s.journalEntry))
	route("POST "+ui.EntriesPath+"/{id}/reverse", s.signedIn(s.csrf(s.reverseEntry)))
}

// reportRoutes routes the reports' pages and downloads (T73j).
func (s *Server) reportRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ReportsPath, s.signedIn(s.reports))
	route("GET "+ui.TrialBalancePath, s.signedIn(s.trialBalance))
	route("GET "+ui.TrialBalancePath+ui.CSVSuffix, s.signedIn(s.trialBalanceCSV))
	route("GET "+ui.AccountEntriesPath, s.signedIn(s.accountEntries))
	route("GET "+ui.OpenItemsPath, s.signedIn(s.openItems))
	route("GET "+ui.OpenItemsPath+ui.CSVSuffix, s.signedIn(s.openItemsCSV))
	route("GET "+ui.GRIRPath, s.signedIn(s.grirReport))
	route("GET "+ui.GRIRPath+ui.CSVSuffix, s.signedIn(s.grirCSV))
	route("GET "+ui.LedgerReconPath, s.signedIn(s.ledgerRecon))
	route("GET "+ui.LedgerReconPath+ui.CSVSuffix, s.signedIn(s.ledgerReconCSV))
	route("GET "+ui.ReconEntriesPath, s.signedIn(s.reconEntries))
	route("GET "+ui.AuditPath, s.signedIn(s.audit))
	route("GET "+ui.AuditPath+ui.CSVSuffix, s.signedIn(s.auditCSV))
}
