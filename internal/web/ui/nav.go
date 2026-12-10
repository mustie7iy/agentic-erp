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
// the module replaces it.
var Navigation = []ds.NavRow{
	{Path: "/", Label: i18n.NavHome, Icon: "home", Public: true},
	{Path: ApprovalsPath, Label: i18n.JobApprovals, Icon: "clipboard-task", Any: []string{"workflow.request.read"}},
	{Module: i18n.ModuleFinance, Path: InvoicesPath, Label: i18n.NavInvoices, Icon: "receipt", Any: []string{"payables.invoice.read"}},
	{Module: i18n.ModuleFinance, Path: BankPath, Label: i18n.NavBank, Icon: "building-bank", Any: []string{"payments.statement.read"}},
	{Module: i18n.ModuleFinance, Path: PaymentsPath, Label: i18n.JobPayments, Icon: "payment", Any: []string{"payments.run.read"}},
	{Module: i18n.ModuleFinance, Path: JournalPath, Label: i18n.JobJournal, Icon: "book-open", Any: []string{"ledger.entry.read"}},
	{Module: i18n.ModuleFinance, Path: ClosePath, Label: i18n.JobClose, Icon: "calendar-checkmark", Any: []string{"ledger.period.read"}},
	{Module: i18n.ModuleFinance, Path: ReportsPath, Label: i18n.JobReports, Icon: "data-bar-vertical",
		Any: []string{"ledger.entry.read", "payments.statement.read", "audit.event.read"}},
	{Module: i18n.ModulePurchasing, Label: i18n.ModulePurchasing, Icon: "cart"},
	{Module: i18n.ModuleSales, Label: i18n.ModuleSales, Icon: "handshake"},
	{Module: i18n.ModuleStock, Label: i18n.ModuleStock, Icon: "box"},
	{Module: i18n.ModuleControlling, Label: i18n.ModuleControlling, Icon: "target"},
	{Module: i18n.ModuleAdministration, Path: "/health", Label: i18n.NavStatus, Icon: "server", Public: true},
}

// NavFor are the navigation's rows a signed-in person sees: those one of
// whose permissions may allows (getCurrentPrincipal's, advisory: the API
// decides each call), and those that ask for none.
func NavFor(may func(permission string) bool) []ds.NavRow {
	return ds.NavFor(Navigation, may)
}
