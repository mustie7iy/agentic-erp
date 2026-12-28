package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// asMigrator sets the transaction's role to the one 06 §6.4 guards
// against: a migrating login that does not bypass row-level security
// (neither superuser nor BYPASSRLS), a member of erp_owner, with usage and
// create on every schema, as the schemas' owner has. The role is made in
// the transaction and goes with it; its name is random, since roles are
// the cluster's and other runs make theirs alongside.
func asMigrator(tx pgx.Tx) error {
	role := pgx.Identifier{"erp_test_migrator_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	rows, _ := tx.Query(context.Background(), `SELECT nspname FROM pg_namespace
		WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema' ORDER BY nspname`)
	schemas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for i, s := range schemas {
		schemas[i] = pgx.Identifier{s}.Sanitize()
	}
	return all(tx, step(`CREATE ROLE `+role+` NOLOGIN NOSUPERUSER NOBYPASSRLS IN ROLE erp_owner`),
		step(`GRANT USAGE, CREATE ON SCHEMA `+strings.Join(schemas, ", ")+` TO `+role), step(`SET LOCAL ROLE `+role))
}

// downRefused asserts that a down migration refuses the rows written in
// the tenant (rather than dropping them, 06 §6.4): as a migrating role
// held to row-level security its guard fails on that security, not on
// seeing no rows, and as the owner it refuses naming want. Nothing is
// kept: the transaction is rolled back. Down tests written before it
// (000471, 000473, 000475) keep their own steps.
func downRefused(t *testing.T, down string, tenant uuid.UUID, rows []stmt, want string) {
	t.Helper()
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	written := append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String())}, rows...)
	if err := all(tx, append(written, step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), want)
}

// TestDownsRevert (batch 95S): on a database holding nothing the guards
// refuse, the downs of 000486 (lot sizing) and of 000485 and 000484
// (material descriptions), batch 96S's of 000490 (recounts), 000491
// (goods issue lines), 000493 and 000492 (lead times), batch 97S's of
// 000494 (S&OP approval), 000495 (units' measures) and 000496 (indicators
// taken off, ABC analyses applied), batch 98F's of 000498 and 000497
// (the house bank code per account), 000499 (opening items) and 000501 and
// 000500 (the forecast's receipts, T53l1), and batch 98S's of 000503 and
// 000502 (returns to the supplier) and of 000505 and 000504 (customer
// returns into stock), batch 99S's of 000506 (period lot sizes),
// batch 100S's of 000507 (movement reasons) and 000508 (partial goods
// issues), batch 100F's of 000510 (settlement runs), batch 101S's of
// 000511 (receipts due late), batch 101F's of 000512 (annual order
// budgets), batch 102S's of 000514 and 000513 (stock types), 000515
// (proofs of delivery) and 000516 (later confirmation), batch 103S's of
// 000517 (under-delivery tolerances), 000518 (reasons on count
// differences) and 000519 (a material's status at a plant), batch 102F's
// of 000520 (a settlement run's reversal, reverted with 000510 too,
// whose table its outcomes reference), batch 104S's of 000521 (a period
// lot's date) and 000522 (similar duplicates), batch 103F's of 000526
// and 000525 (a budget change's kinds and fiscal year), batch 106S's
// of 000527 (planned delivery times), 000529 and 000528 (a delivery
// closed short) and 000531 and 000530 (receipts into quality
// inspection), batch 107S's of 000533 (a count's reason named at
// posting) and 000534 (a reversal's own reason), batch 105F's of
// 000536 and 000535 (an internal order's type), 000537 (collector
// assignments) and 000539 and 000538 (a credit block's record), batch
// 108S's of 000540 (the S&OP plan as a run's demand) and 000541 (an
// item's rest rejected), batch 106F's of 000542 (control sign-offs) and
// of 000544 and 000543 (budget transfers between internal orders), batch
// 109S's of 000545 (batches in transit), 000546 (recount documents) and
// 000548 and 000547 (a delivery cancelled), batch 110S's of 000549 (a
// catalog item's prices), 000550 (a rejection withdrawn) and 000551 (a
// quotation revised), batch 107F's of 000553 and 000552 (residual
// ratings of risks), batch 108F's of 000556 (a metric watcher paused
// and snoozed) and 000558 and 000557 (contact outcomes from
// configuration), batch 111S's of 000559 (serial numbers in transit)
// and 000560 (a shortfall's reason) and batch 112F's of 000566 and 000565
// (cycles by actual values), of 000569 and 000567 (cycles of several
// senders and segments; 000568's index goes with the column it names) and
// of 000571 and 000570 (exports and commercial e-invoices), batch
// 113F's of 000574 (legal holds), 000575 (partners' legal
// registrations) and 000577 (items' goods types and GTINs), batch
// 113S's of 000579 and 000578 (an invoice difference's posting date),
// batch 114F's of 000580 (a lease contract corrected) and of 000582 and
// 000581 (plan lines without a center), bidcurrency's of 000583 (a
// quotation's own currency) and matstatus's of 000584 (the tenant's own
// units of measure; its foreign keys' exact return is
// TestTenantUnitDownRestoresForeignKeys's), askrun's of 000587 (agent
// runs), askrun2's of 000588 (agent runs claimed and settled),
// askrun3's of 000589 (agent runs' leases), qstock's of 000591 and
// 000590 (scrapping out of quality inspection or blocked stock) and of
// 000593 and 000592 (counts by stock type), procure's of 000594 (a
// schedule line changed or deleted) and of 000596 and 000595 (an order
// item's catalog item), uaemust's of 000598 and 000597 (what an
// e-invoice's customer document is), profseg's of 000600 and
// 000599 (profitability segments on journal lines), 000601 (a customer
// invoice item's key) and 000602 (cost of sales characteristics), each
// with 000603 (their checks validated), and of 000604 (balances by
// profitability segment), and margin's of 000606 and 000605 (a segment's
// further characteristics; 000607's and 000608's indexes are built and
// dropped concurrently, outside a transaction, and go with the columns
// they name), pricing's of 000609 (fixed amounts), 000610 (header
// conditions) and 000611 (pricing dates), prices2's of 000612 (a rejected
// rest's conditions) and 000613 (converted prices), and prices3's of
// 000614 (price batches), prices4's of 000635 (batches taken over from
// SAP), picking's of 000639 (batches named at picking) and of 000641 and
// 000640 (serial numbers named at picking), billing's of 000643 and
// 000642 (an item billed as ordered), and retval's of 000625 and
// 000624 (a return
// receipt reversed) and of 000626 (an order item set delivery completed
// by hand), expenses' of 000649 and 000648 (reports employees submit) and
// of 000651 and 000650 (their approval), and taxdate's of 000654 and
// 000653 (a billing document's and a customer invoice's tax date), and
// partners' of 000656 (customers' contact persons), 000657 (customers'
// partner functions) and 000658 (sales orders' parties), and sapord's of
// 000659 (an order's SAP number), and nrv's of 000660 (net realisable
// values and write-down runs) and of 000662 and 000661 (write-down runs
// posted and reversed), matmaster's of 000664 (mass changes of
// materials) and 000665 (CM and MM; 000663's index is built
// concurrently, outside a transaction), and ecl's of 000667 (credit loss
// runs posted and reversed) and of 000667 and 000666 (the provision
// matrix and its runs), and memoreq's of 000669 and 000668 (a credit
// memo request cancelled), 000671 and 000670 (one without a billing
// document) and 000673 and 000672 (its kind), and payer's of 000683 and
// 000682 (a billing document's bill-to party and payer), and
// mrpresched's of 000686 (push-out tolerances and rescheduling
// proposals), and finexp's of 000687 (an expense line paid in another
// currency) and of 000688 (receipt proposals), and v008b's of 000689 (the
// assistant's receipt proposals), and v115b's of 000690 (an expense
// line's supply and receipt tax), and lka's of 000691 (the lookup
// permissions), and lkb's of 000696 and 000697 (a material's and an
// asset's number and description in capitals, with their prefix indexes,
// which go with the columns) revert
// what their ups added (000504's after retval's 000623, a return receipt
// naming its delivery, whose table refers to its costs, itself after
// 000624, which replaces its trigger's function),
// so that each up applies again after its down (06 §6.4: a down reverts
// its up, and TestMigrationsRevertCleanly, reverting the whole chain,
// would not see one that left its columns behind).
func TestDownsRevert(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		names                 []string // the migrations reverted, latest first
		schema, table, column string   // a column the first up added
		// check, for an up that adds no column, is true while what it
		// changed is still there; schema, table and column then only name
		// the case in a failure.
		check string
	}{
		{[]string{"000546_count_recount_documents"}, "inventory", "count_item", "recount_document_id", ""},
		{[]string{"000521_mrp_period_lot_date"}, "mrp", "material_plan", "period_lot_date", ""},
		{[]string{"000527_planned_delivery_time"}, "materials", "plant_data", "planned_delivery_days", ""},
		{[]string{"000522_material_similar_duplicates"}, "materials", "material_change", "duplicate_confirmation_required", ""},
		{[]string{"000511_mrp_receipts_late"}, "mrp", "run_line", "receipts_late", ""},
		{[]string{"000506_mrp_period_lots"}, "mrp", "run_line_lot", "needed_by", ""},
		{[]string{"000496_cycle_count_removal"}, "inventory", "cycle_count_material", "status", ""},
		{[]string{"000495_material_measures"}, "materials", "unit_measure", "gtin", ""},
		{[]string{"000494_sop_plan_approval"}, "mrp", "sop_plan", "approval_request_id", ""},
		{[]string{"000486_mrp_lot_sizing"}, "mrp", "material_plan", "lot_size", ""},
		{[]string{"000490_count_recounts"}, "inventory", "count_item", "recounts", ""},
		{[]string{"000491_delivery_issue_tracking"}, "shipping", "outbound_delivery_issue_line", "batch_id", ""},
		{[]string{"000639_delivery_pick_lines"}, "shipping", "outbound_delivery_item", "pick_no", ""},
		{[]string{"000641_validate_delivery_pick_serials", "000640_delivery_pick_serials"}, "shipping", "outbound_delivery_pick_line", "serial_numbers",
			""},
		{[]string{"000493_sales_lead_time"}, "sales", "sales_order_item", "lead_time_quantity", ""},
		{[]string{"000492_mrp_lead_time"}, "mrp", "material_plan", "replenishment_lead_time_days", ""},
		{[]string{"000485_validate_material_descriptions", "000484_material_descriptions"}, "materials", "material", "description_language", ""},
		{names: []string{"000498_house_bank_code_per_account_validate", "000497_house_bank_code_per_account"}, schema: "payments", table: "house_bank", column: "code",
			check: `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'payments.house_bank'::regclass AND conname = 'house_bank_code_check'
				AND pg_get_constraintdef(oid) LIKE '%{1,10}%')`},
		{[]string{"000499_opening_item"}, "integration", "opening_item", "external_key", ""},
		{[]string{"000501_validate_cash_receipts", "000500_cash_receipts"}, "cash", "snapshot_flow", "customer_id", ""},
		{names: []string{"000503_validate_supplier_returns", "000502_supplier_returns"}, schema: "inventory", table: "material_document", column: "movement_type",
			check: `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'inventory.material_document'::regclass
				AND conname = 'material_document_movement_type_check' AND pg_get_constraintdef(oid) LIKE '%''122''%')`},
		{[]string{"000625_validate_return_receipt_reversal", "000624_return_receipt_reversal", "000623_return_receipt_names_delivery",
			"000505_validate_customer_return_stock", "000504_customer_return_stock"}, "sales",
			"return_receipt_posting", "receipt_id", ""},
		{[]string{"000507_movement_reasons"}, "inventory", "movement", "reason_code", ""},
		{[]string{"000515_proof_of_delivery"}, "shipping", "outbound_delivery_proof", "received_date", ""},
		{[]string{"000508_partial_goods_issue"}, "shipping", "outbound_delivery_partial_issue", "issue_no", ""},
		{[]string{"000514_validate_stock_types", "000513_stock_types"}, "inventory", "movement", "stock_type", ""},
		{[]string{"000516_sales_later_confirmation"}, "sales", "sales_order_item", "lead_time_later", ""},
		{[]string{"000520_settlement_run_reversal", "000510_settlement_run"}, "controlling", "settlement_run", "selected_order_ids", ""},
		{[]string{"000520_settlement_run_reversal"}, "controlling", "settlement_run", "reversal_status", ""},
		{[]string{"000512_order_budget_years"}, "controlling", "order_budget_year", "amount", ""},
		{[]string{"000517_under_delivery_tolerance"}, "procurement", "purchase_order_item", "under_delivery_pct", ""},
		{[]string{"000518_count_difference_reasons"}, "inventory", "count_item", "reason_code", ""},
		{[]string{"000518_count_difference_reasons"}, "inventory", "count_item_recount", "reason_code", ""},
		{[]string{"000519_material_plant_status"}, "materials", "plant_data", "status", ""},
		{[]string{"000526_validate_order_budget_change_kinds", "000525_order_budget_change_kinds"}, "controlling", "order_budget_change", "fiscal_year", ""},
		{[]string{"000542_control_sign_off"}, "grc", "control_sign_off", "conclusion", ""},
		{[]string{"000544_validate_order_budget_transfers", "000543_order_budget_transfers"}, "controlling", "order_budget_change", "transfer_id", ""},
		{[]string{"000529_validate_delivery_closed_short", "000528_delivery_closed_short"}, "shipping", "outbound_delivery", "closed_short_date", ""},
		{[]string{"000531_validate_receipt_stock_type", "000530_receipts_into_quality_inspection"}, "materials", "plant_data", "receipts_to_quality_inspection", ""},
		{[]string{"000531_validate_receipt_stock_type", "000530_receipts_into_quality_inspection"}, "procurement", "goods_movement_item", "stock_type", ""},
		{names: []string{"000533_count_reason_at_posting"}, schema: "inventory", table: "count_item", column: "reason_code",
			check: `SELECT prosrc LIKE '%d.status = ''counted''%' FROM pg_proc WHERE oid = 'inventory.count_item_once'::regproc`},
		{[]string{"000534_material_document_reason"}, "inventory", "material_document", "reason_code", ""},
		{[]string{"000536_validate_internal_order_type", "000535_internal_order_type"}, "controlling", "internal_order", "order_type", ""},
		{[]string{"000537_collector_assignment"}, "collections", "collector_assignment", "collector_id", ""},
		{[]string{"000539_validate_sales_credit_block_worklist", "000538_sales_credit_block_worklist"}, "sales", "sales_order", "credit_blocked_at", ""},
		{[]string{"000540_mrp_sop_plan_demand"}, "mrp", "run", "sop_plan_demand", ""},
		{[]string{"000545_transport_batches"}, "inventory", "transit_batch_stock", "quantity", ""},
		{[]string{"000548_validate_delivery_cancellation", "000547_delivery_cancellation"}, "shipping", "outbound_delivery", "cancelled_date", ""},
		{[]string{"000549_catalog_item_price"}, "procurement", "catalog_item_price", "valid_from", ""},
		{[]string{"000550_sales_order_item_rejection_withdrawal", "000541_sales_order_item_rejection"}, "sales", "sales_order_item", "rejected_in_change", ""},
		{[]string{"000550_sales_order_item_rejection_withdrawal"}, "sales", "sales_order_item", "rejection_withdrawn_in_change", ""},
		{[]string{"000551_sales_quotation_revision"}, "sales", "quotation", "revision", ""},
		{[]string{"000553_validate_risk_residual_rating", "000552_risk_residual_rating"}, "grc", "risk", "residual_likelihood", ""},
		{[]string{"000553_validate_risk_residual_rating", "000552_risk_residual_rating"}, "grc", "risk_rating", "kind", ""},
		{[]string{"000556_metric_watcher_pause"}, "analytics", "metric_watcher", "snoozed_until", ""},
		{[]string{"000558_validate_contact_outcomes", "000557_contact_outcomes"}, "collections", "customer_contact", "outcome_name", ""},
		{[]string{"000559_transport_serials"}, "inventory", "serial", "in_transit", ""},
		{[]string{"000559_transport_serials"}, "inventory", "movement_serial", "via_transit", ""},
		{[]string{"000560_delivery_shortfall_reason"}, "shipping", "outbound_delivery", "shortfall_reason_code", ""},
		{[]string{"000566_allocation_actual_values_validate", "000565_allocation_actual_values"}, "controlling", "allocation_cycle", "basis_account_ids", ""},
		{[]string{"000569_allocation_segments_validate", "000567_allocation_segments"}, "controlling", "allocation_receiver", "segment", ""},
		{[]string{"000571_validate_outgoing_einvoice_export", "000570_outgoing_einvoice_export"}, "einvoicing", "outgoing_einvoice", "transaction_type", ""},
		{[]string{"000574_records_legal_hold"}, "records", "legal_hold", "release_reason", ""},
		{[]string{"000575_partner_legal_registration"}, "partner", "legal_registration", "type", ""},
		{[]string{"000577_customer_invoice_item_reverse_charge"}, "receivables", "customer_invoice_item", "goods_type", ""},
		{[]string{"000579_validate_invoice_difference_posting_date", "000578_invoice_difference_posting_date"}, "inventory", "invoice_difference", "posting_date", ""},
		{[]string{"000580_lease_contract_correction"}, "leases", "payment", "revision", ""},
		{names: []string{"000582_validate_plan_line_account_level", "000581_plan_line_account_level"}, schema: "controlling", table: "plan_line",
			column: "cost_center_id", check: `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'controlling.plan_line'::regclass
				AND conname = 'plan_line_at_most_one_center')`},
		{[]string{"000583_supplier_quotation_currency"}, "procurement", "supplier_quotation", "currency", ""},
		{[]string{"000584_tenant_units_of_measure"}, "materials", "unit_of_measure", "code", ""},
		{[]string{"000587_agent_runs"}, "agents", "run", "agent", ""},
		{[]string{"000588_agent_run_claims"}, "agents", "run", "claimed_by", ""},
		{[]string{"000589_agent_run_leases"}, "agents", "run", "lease_until", ""},
		{names: []string{"000591_validate_scrapping_from_stock_types", "000590_scrapping_from_stock_types"}, schema: "inventory", table: "material_document",
			column: "movement_type", check: `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'inventory.material_document'::regclass
				AND conname = 'material_document_movement_type_check' AND pg_get_constraintdef(oid) LIKE '%''553''%')`},
		{[]string{"000625_validate_return_receipt_reversal", "000624_return_receipt_reversal"}, "sales", "return_receipt_reversal", "reversal_date", ""},
		{[]string{"000626_order_item_delivery_completed"}, "procurement", "purchase_order_item_completion", "completed", ""},
		{names: []string{"000593_validate_count_stock_types", "000592_count_stock_types"}, schema: "inventory", table: "count_item",
			column: "stock_type", check: `SELECT EXISTS (SELECT FROM pg_indexes WHERE schemaname = 'inventory' AND indexname = 'count_item_one_open'
				AND indexdef LIKE '%stock_type%')`},
		{[]string{"000594_schedule_line_change"}, "procurement", "schedule_line", "is_deleted", ""},
		{[]string{"000596_purchase_order_item_catalog_item_valid", "000595_purchase_order_item_catalog_item"}, "procurement", "purchase_order_item",
			"catalog_item_id", ""},
		{[]string{"000598_validate_outgoing_einvoice_customer_document", "000597_outgoing_einvoice_customer_document"}, "einvoicing", "outgoing_einvoice",
			"customer_document", ""},
		{[]string{"000604_profitability_segment_balance", "000600_validate_profitability_segment", "000599_profitability_segment"}, "ledger", "journal_line", "profitability_segment_id", ""},
		{[]string{"000603_validate_item_key_checks", "000601_customer_invoice_item_key"}, "receivables", "customer_invoice_item", "item_key", ""},
		{[]string{"000603_validate_item_key_checks", "000602_cost_of_sales_segments"}, "inventory", "movement", "customer_id", ""},
		{[]string{"000603_validate_item_key_checks", "000602_cost_of_sales_segments"}, "shipping", "outbound_delivery_item", "item_key", ""},
		{[]string{"000604_profitability_segment_balance"}, "ledger", "profitability_segment_balance", "debit_lc", ""},
		{[]string{"000606_validate_profitability_characteristics", "000605_profitability_characteristics"}, "ledger", "profitability_segment", "region", ""},
		{[]string{"000609_sales_price_fixed_amount"}, "sales", "price", "amount", ""},
		{[]string{"000610_sales_header_conditions"}, "sales", "quotation", "header_conditions", ""},
		{[]string{"000610_sales_header_conditions"}, "sales", "sales_order", "header_conditions", ""},
		{names: []string{"000612_sales_rejected_rest_conditions"}, check: `SELECT EXISTS (SELECT FROM pg_proc WHERE proname = 'conditions_shared')`},
		{[]string{"000611_sales_pricing_date"}, "sales", "quotation", "pricing_date", ""},
		{[]string{"000611_sales_pricing_date"}, "sales", "sales_order", "pricing_date", ""},
		{[]string{"000613_sales_price_conversion"}, "sales", "quotation_item", "price_conversion", ""},
		{[]string{"000613_sales_price_conversion"}, "sales", "sales_order_item", "price_conversion", ""},
		{[]string{"000614_sales_price_batch"}, "sales", "price", "batch_id", ""},
		{names: []string{"000635_sales_price_batch_sap"}, schema: "sales", table: "price_batch", column: "origin",
			check: `SELECT pg_get_constraintdef(oid) LIKE '%sap%' FROM pg_constraint WHERE conrelid = 'sales.price_batch'::regclass
				AND conname = 'price_batch_origin_check'`},
		{[]string{"000643_validate_sales_billing_basis", "000642_sales_billing_basis"}, "sales", "sales_order_item", "billing_basis", ""},
		{[]string{"000643_validate_sales_billing_basis", "000642_sales_billing_basis"}, "sales", "quotation_item", "billing_basis", ""},
		{[]string{"000649_validate_expense_submission", "000648_expense_submission"}, "payables", "expense_report", "submitted_by_employee", ""},
		{[]string{"000651_validate_expense_approval", "000650_expense_approval"}, "payables", "expense_report", "workflow_request_id", ""},
		{[]string{"000654_validate_billing_tax_date", "000653_billing_tax_date"}, "sales", "billing_document", "tax_date", ""},
		{[]string{"000654_validate_billing_tax_date", "000653_billing_tax_date"}, "receivables", "customer_invoice", "tax_date", ""},
		{[]string{"000656_partner_contact_person"}, "partner", "contact_person", "name", ""},
		{[]string{"000657_sales_customer_partner_function"}, "sales", "customer_partner_function", "partner_id", ""},
		{[]string{"000658_sales_order_parties"}, "sales", "sales_order", "ship_to_id", ""},
		{[]string{"000659_sales_order_source_number"}, "sales", "sales_order", "source_document_number", ""},
		{[]string{"000660_net_realizable_value"}, "inventory", "nrv_run_line", "write_down", ""},
		{[]string{"000662_validate_nrv_posting", "000661_nrv_posting"}, "inventory", "nrv_run", "reversed_by_run_id", ""},
		{names: []string{"000662_validate_nrv_posting", "000661_nrv_posting"},
			check: `SELECT NOT has_table_privilege('erp_app', 'inventory.nrv_run', 'UPDATE')`},
		// The up's column grant on status, which the table grant would hide from has_column_privilege.
		{names: []string{"000662_validate_nrv_posting", "000661_nrv_posting"}, check: `SELECT EXISTS (SELECT FROM pg_attribute a, aclexplode(a.attacl) x
			WHERE a.attrelid = 'inventory.nrv_run'::regclass AND a.attname = 'status' AND x.privilege_type = 'UPDATE')`},
		{[]string{"000664_material_mass_change"}, "materials", "material_change", "mass_change_id", ""},
		{names: []string{"000665_standard_units_of_length"}, schema: "ref", table: "unit_of_measure", column: "CM",
			check: `SELECT EXISTS (SELECT FROM ref.unit_of_measure WHERE code IN ('CM', 'MM'))`},
		{[]string{"000667_credit_loss_posting", "000666_credit_loss_matrix"}, "receivables", "credit_loss_matrix", "aging_days", ""},
		{[]string{"000667_credit_loss_posting"}, "receivables", "credit_loss_posting", "run_id", ""},
		{[]string{"000669_credit_memo_request_cancel_validate", "000668_credit_memo_request_cancel"}, "sales", "credit_memo_request", "cancellation_reason", ""},
		{[]string{"000671_credit_memo_request_free_validate", "000670_credit_memo_request_free"}, "sales", "credit_memo_request_item", "account_id", ""},
		{[]string{"000673_credit_memo_request_debit_validate", "000672_credit_memo_request_debit"}, "sales", "credit_memo_request", "kind", ""},
		{[]string{"000683_billing_parties_validate", "000682_billing_parties"}, "sales", "billing_document", "payer_id", ""},
		{[]string{"000683_billing_parties_validate", "000682_billing_parties"}, "receivables", "customer_invoice", "sold_to_id", ""},
		{[]string{"000686_mrp_rescheduling"}, "mrp", "material_plan", "push_out_tolerance_days", ""},
		{[]string{"000686_mrp_rescheduling"}, "mrp", "run_line", "push_out_tolerance_days", ""},
		{[]string{"000686_mrp_rescheduling"}, "mrp", "run_line_reschedule", "proposal_no", ""},
		{[]string{"000687_expense_line_paid_currency"}, "payables", "expense_report_line", "paid_currency", ""},
		{[]string{"000688_receipt_proposals"}, "receivables", "receipt_proposal", "signature", ""},
		{[]string{"000689_receipt_proposal_assistant"}, "receivables", "receipt_proposal", "session_id", ""},
		{names: []string{"000689_receipt_proposal_assistant"}, schema: "ref", table: "permission", column: "receivables.receipt.propose",
			check: `SELECT EXISTS (SELECT FROM ref.permission WHERE code = 'receivables.receipt.propose')`},
		{[]string{"000690_expense_line_supply"}, "payables", "expense_report_line", "supply_country", ""},
		{names: []string{"000691_lookup_permissions"}, schema: "ref", table: "permission", column: "lookup.code.read",
			check: `SELECT EXISTS (SELECT FROM ref.permission WHERE code LIKE 'lookup.%')`},
		{[]string{"000696_material_search_columns"}, "materials", "material", "description_norm", ""},
		{[]string{"000697_asset_search_columns"}, "assets", "asset", "asset_number_norm", ""},
	} {
		t.Run(c.names[len(c.names)-1], func(t *testing.T) {
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			for _, name := range c.names {
				if err := exec(tx, migrationNamed(t, name).Down); err != nil {
					t.Fatalf("the down of %s: got %v, want it to pass", name, err)
				}
			}
			query, args := `SELECT EXISTS (SELECT FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2
				AND column_name = $3)`, []any{c.schema, c.table, c.column}
			if c.check != "" {
				query, args = c.check, nil
			}
			var left bool
			if err := tx.QueryRow(ctx, query, args...).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left {
				t.Errorf("%s.%s: got the up's change still there, want the down to revert it", c.table, c.column)
			}
			for i := len(c.names) - 1; i >= 0; i-- {
				if err := exec(tx, migrationNamed(t, c.names[i]).Up); err != nil {
					t.Errorf("the up of %s again: got %v, want it to apply", c.names[i], err)
				}
			}
		})
	}
}
