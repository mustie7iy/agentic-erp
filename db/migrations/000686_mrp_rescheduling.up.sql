-- Rescheduling proposals (V462; ADR-0084 As built V462; 03-data-model
-- §3.37): a planning run proposes, for each open receipt of a planned
-- material that carries a date (a purchase order item, a requisition a
-- person took over), bringing it forward to the day the plant needs it
-- when it is due after that day, and pushing it out to that day when it
-- is due before it by more than the plan's tolerance in calendar days
-- (SAP's rescheduling exception messages and its tolerance value for
-- postponing, from memory). A proposal informs a buyer; no document is
-- changed by it.
--
-- material_plan.push_out_tolerance_days is the tolerance, 1 to 999 days
-- or none; a run line keeps the days it proposed by. run_line_reschedule
-- keeps each proposal of a line, numbered in the order the run counted
-- the receipts: the document (a purchase order with its item, or a
-- requisition, which has one day for its items), what it still brings in
-- the line's unit, the day it is due now, the day proposed, and the kind
-- of the requirement due that day that sets it. Insert-only, as the
-- run's lines are.
--
-- Expand only (06 §6.4): nullable columns and a table the release before
-- neither writes nor reads. During a rolling upgrade a worker of that
-- release plans as before and writes no proposal; the next run of the new
-- release does.
ALTER TABLE mrp.material_plan
  ADD COLUMN push_out_tolerance_days integer
    CONSTRAINT material_plan_push_out_tolerance_days_check CHECK (push_out_tolerance_days BETWEEN 1 AND 999);
ALTER TABLE mrp.run_line
  ADD COLUMN push_out_tolerance_days integer
    CONSTRAINT run_line_push_out_tolerance_days_check CHECK (push_out_tolerance_days BETWEEN 1 AND 999);

CREATE TABLE mrp.run_line_reschedule (
  tenant_id        uuid NOT NULL,
  run_id           uuid NOT NULL,
  material_id      uuid NOT NULL,
  proposal_no      integer NOT NULL CONSTRAINT run_line_reschedule_no_check CHECK (proposal_no >= 1),
  action           text NOT NULL CONSTRAINT run_line_reschedule_action_check CHECK (action IN ('bring_forward', 'push_out')),
  receipt_kind     text NOT NULL CONSTRAINT run_line_reschedule_receipt_kind_check CHECK (receipt_kind IN ('purchase_order', 'requisition')),
  document_id      uuid NOT NULL,
  document_number  text NOT NULL CONSTRAINT run_line_reschedule_document_number_check CHECK (document_number <> ''),
  item_no          integer,
  quantity         numeric(20,6) NOT NULL CONSTRAINT run_line_reschedule_quantity_check CHECK (quantity > 0),
  present_date     date NOT NULL,
  proposed_date    date NOT NULL,
  requirement_kind text NOT NULL CONSTRAINT run_line_reschedule_requirement_kind_check
    CHECK (requirement_kind IN ('sales_order', 'intercompany_order', 'stock_transport_order', 'sop_plan', 'stock')),
  PRIMARY KEY (tenant_id, run_id, material_id, proposal_no),
  CONSTRAINT run_line_reschedule_line_fkey FOREIGN KEY (tenant_id, run_id, material_id) REFERENCES mrp.run_line (tenant_id, run_id, material_id),
  -- A purchase order's receipt is one of its items; a requisition has one day for all of its.
  CONSTRAINT run_line_reschedule_item CHECK ((item_no IS NOT NULL) = (receipt_kind = 'purchase_order') AND item_no >= 1),
  -- A receipt is brought forward to an earlier day and pushed out to a later one.
  CONSTRAINT run_line_reschedule_dates CHECK (CASE action WHEN 'bring_forward' THEN proposed_date < present_date ELSE proposed_date > present_date END),
  -- A document is proposed for once per line.
  CONSTRAINT run_line_reschedule_once UNIQUE NULLS NOT DISTINCT (tenant_id, run_id, material_id, document_id, item_no)
);
CREATE TRIGGER run_line_reschedule_immutable BEFORE UPDATE OR DELETE ON mrp.run_line_reschedule
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('mrp.run_line_reschedule'::regclass);
