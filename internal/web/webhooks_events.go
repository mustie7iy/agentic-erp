package web

import (
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The event types a webhook may name (ADR-0041): the messages marked
// x-webhook: true in api/asyncapi.yaml, sorted, typed here because the
// API offers no list of them (admin-screens.md, gap 2). erp-web does not
// embed the contract; TestHookEventTypes holds this list to it, so a
// type the contract adds or drops fails the test until it is here.
var hookEventTypes = []string{
	"com.example.erp.cash.cash_snapshot_taken.v1",
	"com.example.erp.cash.memo_record_changed.v1",
	"com.example.erp.closing.accrual_proposal_rejected.v1",
	"com.example.erp.closing.accrual_proposed.v1",
	"com.example.erp.closing.period_close_changed.v1",
	"com.example.erp.closing.period_close_signed_off.v1",
	"com.example.erp.closing.variance_comment_changed.v1",
	"com.example.erp.closing.year_close_changed.v1",
	"com.example.erp.closing.year_close_signed_off.v1",
	"com.example.erp.collections.dunning_notice_cancelled.v1",
	"com.example.erp.collections.dunning_notice_issued.v1",
	"com.example.erp.collections.dunning_run_changed.v1",
	"com.example.erp.configuration.change_request_approved.v1",
	"com.example.erp.configuration.change_request_rejected.v1",
	"com.example.erp.configuration.change_request_submitted.v1",
	"com.example.erp.configuration.change_request_validated.v1",
	"com.example.erp.configuration.change_request_withdrawn.v1",
	"com.example.erp.configuration.configuration_activated.v1",
	"com.example.erp.consolidation.consolidation_run_changed.v1",
	"com.example.erp.consolidation.intercompany_difference_accepted.v1",
	"com.example.erp.credit.credit_limit_changed.v1",
	"com.example.erp.einvoicing.einvoice_changed.v1",
	"com.example.erp.einvoicing.outgoing_einvoice_rendered.v1",
	"com.example.erp.einvoicing.outgoing_einvoice_transmission_changed.v1",
	"com.example.erp.integration.connector_disabled.v1",
	"com.example.erp.integration.connector_enabled.v1",
	"com.example.erp.integration.migration_run_completed.v1",
	"com.example.erp.ledger.clearing_reset.v1",
	"com.example.erp.ledger.cost_center_changed.v1",
	"com.example.erp.ledger.entry_template_changed.v1",
	"com.example.erp.ledger.exchange_rate_maintained.v1",
	"com.example.erp.ledger.hierarchy_changed.v1",
	"com.example.erp.ledger.items_cleared.v1",
	"com.example.erp.ledger.journal_entry_posted.v1",
	"com.example.erp.ledger.journal_entry_reversed.v1",
	"com.example.erp.ledger.parked_journal_entry_changed.v1",
	"com.example.erp.ledger.period_closed.v1",
	"com.example.erp.ledger.period_locked.v1",
	"com.example.erp.ledger.period_opened.v1",
	"com.example.erp.ledger.period_unlocked.v1",
	"com.example.erp.ledger.profit_center_changed.v1",
	"com.example.erp.ledger.segment_changed.v1",
	"com.example.erp.partner.partner_blocked.v1",
	"com.example.erp.partner.partner_change_cancelled.v1",
	"com.example.erp.partner.partner_change_rejected.v1",
	"com.example.erp.partner.partner_unblocked.v1",
	"com.example.erp.partner.supplier_approved.v1",
	"com.example.erp.partner.tax_number_scheme_changed.v1",
	"com.example.erp.payables.down_payment_request_cancelled.v1",
	"com.example.erp.payables.down_payment_request_paid.v1",
	"com.example.erp.payables.down_payment_requested.v1",
	"com.example.erp.payables.down_payments_cleared.v1",
	"com.example.erp.payables.invoice_held.v1",
	"com.example.erp.payables.invoice_hold_released.v1",
	"com.example.erp.payables.supplier_invoice_cancelled.v1",
	"com.example.erp.payables.supplier_invoice_captured.v1",
	"com.example.erp.payables.supplier_invoice_matched.v1",
	"com.example.erp.payables.supplier_invoice_posted.v1",
	"com.example.erp.payables.supplier_invoice_rejected.v1",
	"com.example.erp.payables.supplier_invoice_reversed.v1",
	"com.example.erp.payments.bank_file_acknowledged.v1",
	"com.example.erp.payments.bank_file_created.v1",
	"com.example.erp.payments.bank_file_rejected.v1",
	"com.example.erp.payments.bank_file_transmitted.v1",
	"com.example.erp.payments.payment_excluded.v1",
	"com.example.erp.payments.payment_run_failed.v1",
	"com.example.erp.payments.payment_run_proposed.v1",
	"com.example.erp.payments.payment_run_rejected.v1",
	"com.example.erp.payments.payment_run_released.v1",
	"com.example.erp.procurement.catalog_item_changed.v1",
	"com.example.erp.procurement.contract_activated.v1",
	"com.example.erp.procurement.contract_cancelled.v1",
	"com.example.erp.procurement.contract_expired.v2",
	"com.example.erp.procurement.contract_expiring.v2",
	"com.example.erp.procurement.contract_terminated.v1",
	"com.example.erp.procurement.goods_receipt_reversed.v1",
	"com.example.erp.procurement.goods_received.v1",
	"com.example.erp.procurement.goods_returned.v1",
	"com.example.erp.procurement.gr_ir_cleared.v1",
	"com.example.erp.procurement.purchase_order_cancelled.v1",
	"com.example.erp.procurement.purchase_order_changed.v1",
	"com.example.erp.procurement.purchase_order_closed.v1",
	"com.example.erp.procurement.purchase_order_released.v1",
	"com.example.erp.procurement.requisition_approved.v1",
	"com.example.erp.procurement.requisition_cancelled.v1",
	"com.example.erp.procurement.requisition_ordered.v1",
	"com.example.erp.procurement.requisition_rejected.v1",
	"com.example.erp.procurement.requisition_reopened.v1",
	"com.example.erp.procurement.requisition_submitted.v1",
	"com.example.erp.procurement.stock_transport_order_cancelled.v1",
	"com.example.erp.receivables.customer_down_payment_changed.v1",
	"com.example.erp.receivables.customer_invoice_changed.v1",
	"com.example.erp.receivables.customer_invoice_posted.v1",
	"com.example.erp.receivables.customer_invoice_reversed.v1",
	"com.example.erp.receivables.customer_refund_changed.v1",
	"com.example.erp.receivables.incoming_payment_applied.v1",
	"com.example.erp.receivables.incoming_payment_on_account_applied.v1",
	"com.example.erp.receivables.incoming_payment_reset.v1",
	"com.example.erp.revenue.revenue_contract_changed.v1",
	"com.example.erp.sales.billing_document_changed.v1",
	"com.example.erp.sales.billing_document_posted.v1",
	"com.example.erp.sales.customer_sales_data_changed.v1",
	"com.example.erp.sales.quotation_changed.v1",
	"com.example.erp.sales.sales_order_changed.v1",
	"com.example.erp.sales.sales_order_credit_blocked.v1",
	"com.example.erp.sales.sales_order_credit_released.v1",
	"com.example.erp.sales.sales_order_delivered.v1",
	"com.example.erp.sales.sales_order_delivery_reversed.v1",
	"com.example.erp.sales.sales_price_changed.v1",
	"com.example.erp.tax.tax_audit_file_generated.v1",
	"com.example.erp.tax.tax_return_approved.v1",
	"com.example.erp.tax.tax_return_filed.v1",
	"com.example.erp.tax.tax_return_prepared.v1",
	"com.example.erp.tax.tax_return_rejected.v1",
	"com.example.erp.tax.tax_return_withdrawn.v1",
	"com.example.erp.tenancy.legal_entity_activated.v1",
	"com.example.erp.tenancy.legal_entity_blocked.v1",
	"com.example.erp.tenancy.legal_entity_created.v1",
	"com.example.erp.tenancy.legal_entity_unblocked.v1",
	"com.example.erp.tenancy.org_unit_activated.v1",
	"com.example.erp.tenancy.org_unit_blocked.v1",
	"com.example.erp.tenancy.org_unit_created.v1",
	"com.example.erp.tenancy.org_unit_unblocked.v1",
	"com.example.erp.workflow.approval_completed.v1",
	"com.example.erp.workflow.approval_escalated.v1",
	"com.example.erp.workflow.approval_requested.v1",
}

// hookEventPrefix begins every event type: com.example.erp.<context>.
const hookEventPrefix = "com.example.erp."

// hookContextOf is the context an event type belongs to, "" for a type
// of no context the form knows.
func hookContextOf(eventType string) string {
	rest, ok := strings.CutPrefix(eventType, hookEventPrefix)
	if !ok {
		return ""
	}
	context, _, _ := strings.Cut(rest, ".")
	return context
}

// hookGroups are the event types offered by context, in order, those
// chosen marked; a context is chosen whole by `<context>.*`. others are
// the chosen ones the form does not offer (a type the contract added
// since), kept as they are so a change does not drop them.
func hookGroups(chosen []string) (groups []ui.HookEventGroup, others []string) {
	for _, t := range hookEventTypes {
		context := hookContextOf(t)
		if len(groups) == 0 || groups[len(groups)-1].Context != context {
			groups = append(groups, ui.HookEventGroup{Context: context, All: slices.Contains(chosen, context+".*")})
		}
		g := &groups[len(groups)-1]
		g.Types = append(g.Types, ui.HookEventChoice{Type: t, Chosen: slices.Contains(chosen, t)})
	}
	for _, c := range chosen {
		context, wildcard := strings.CutSuffix(c, ".*")
		known := slices.Contains(hookEventTypes, c) || wildcard && slices.ContainsFunc(groups, func(g ui.HookEventGroup) bool {
			return g.Context == context
		})
		if !known {
			others = append(others, c)
		}
	}
	return groups, others
}
