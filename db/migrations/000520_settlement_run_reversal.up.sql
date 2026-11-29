-- A settlement run reversed as a whole (T60n; ADR-0064 As built T60n;
-- SAP's reversal of a collective settlement, KO88 or KO8G in reversal
-- mode, from memory for the specialist): a person asks for the reversal
-- of a completed run, carried out as a long-running job that reverses the
-- settlement of each order the run settled through the single
-- settlement's reversal and records per order what became of it.
-- Expand only: new nullable columns and a new table, which the previous
-- version neither reads nor writes, and the run's trigger widened to let
-- a completed run's reversal move on.
--
-- The run carries its reversal: its status, its Operation, who asked for
-- it and when, and the problem that failed it. Only a completed run is
-- reversed, once: the reversal's status moves queued, running, then
-- completed or failed, and a reversal that ended changes no more.
ALTER TABLE controlling.settlement_run
  ADD COLUMN reversal_status text CONSTRAINT settlement_run_reversal_status_check
    CHECK (reversal_status IN ('queued', 'running', 'completed', 'failed')),
  ADD COLUMN reversal_operation_id uuid, -- operations context: the reversal's Operation
  ADD COLUMN reversal_requested_by uuid,
  ADD COLUMN reversal_requested_at timestamptz,
  ADD COLUMN reversal_error jsonb,
  -- A reversal names its Operation, who asked for it and when; a run
  -- without one names none of them.
  ADD CONSTRAINT settlement_run_reversal_shape CHECK ((reversal_status IS NULL) = (reversal_operation_id IS NULL)
    AND (reversal_status IS NULL) = (reversal_requested_by IS NULL) AND (reversal_status IS NULL) = (reversal_requested_at IS NULL)),
  -- Only a completed run is reversed.
  ADD CONSTRAINT settlement_run_reversal_completed CHECK (reversal_status IS NULL OR status = 'completed'),
  -- A failed reversal names its problem, and only it.
  ADD CONSTRAINT settlement_run_reversal_error CHECK ((reversal_status IS NOT DISTINCT FROM 'failed') = (reversal_error IS NOT NULL));
-- The reversals still to carry out, which a cell's in-process runner asks
-- for every round.
CREATE INDEX settlement_run_reversal_unfinished ON controlling.settlement_run (tenant_id) WHERE reversal_status IN ('queued', 'running');

-- The run's trigger (000510) refused every change of a run that ended; a
-- completed run's reversal now moves on: its status forward only (none to
-- queued, queued to running or failed, running to completed or failed),
-- its Operation, requester and time fixed once set, and nothing else of
-- the run, whose own status, problem and orders stay as they ended.
CREATE OR REPLACE FUNCTION controlling.settlement_run_open() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'failed' OR (OLD.status = 'completed' AND (NEW.status <> OLD.status OR NEW.error IS DISTINCT FROM OLD.error)) THEN
    RAISE EXCEPTION 'settlement run %: it is %, so it changes no more', OLD.id, OLD.status
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_ended_fixed';
  END IF;
  IF NEW.legal_entity_id <> OLD.legal_entity_id OR NEW.fiscal_year <> OLD.fiscal_year OR NEW.fiscal_period <> OLD.fiscal_period
      OR NEW.posting_date <> OLD.posting_date
      OR NEW.operation_id <> OLD.operation_id OR NEW.named_order_ids IS DISTINCT FROM OLD.named_order_ids
      OR (OLD.selected_order_ids IS NOT NULL AND NEW.selected_order_ids IS DISTINCT FROM OLD.selected_order_ids) THEN
    RAISE EXCEPTION 'settlement run %: its company, period, operation and orders do not change', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_ended_fixed';
  END IF;
  -- coalesce: a comparison with no reversal is false, never null.
  IF NEW.reversal_status IS DISTINCT FROM OLD.reversal_status AND (coalesce(OLD.reversal_status, ''), coalesce(NEW.reversal_status, ''))
      NOT IN (('', 'queued'), ('queued', 'running'), ('queued', 'failed'), ('running', 'completed'), ('running', 'failed')) THEN
    RAISE EXCEPTION 'settlement run %: its reversal does not move from % to %', OLD.id, coalesce(OLD.reversal_status, 'none'), coalesce(NEW.reversal_status, 'none')
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_reversal_moves_on';
  END IF;
  IF coalesce(OLD.reversal_status IN ('completed', 'failed') AND NEW.reversal_error IS DISTINCT FROM OLD.reversal_error, false)
      OR OLD.reversal_status IS NOT NULL AND (NEW.reversal_operation_id IS DISTINCT FROM OLD.reversal_operation_id
        OR NEW.reversal_requested_by IS DISTINCT FROM OLD.reversal_requested_by OR NEW.reversal_requested_at IS DISTINCT FROM OLD.reversal_requested_at) THEN
    RAISE EXCEPTION 'settlement run %: its reversal''s operation, requester and problem do not change', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'settlement_run_reversal_moves_on';
  END IF;
  RETURN NEW;
END $$;

-- What became of an order's settlement in the run's reversal, once its
-- batch ran: reversed (the settlement's reversal is kept beside it,
-- controlling.order_settlement_reversal) or refused with the problem the
-- single settlement's reversal was refused with. Once per order the run
-- settled; insert-only.
CREATE TABLE controlling.settlement_run_reversal_order (
  tenant_id          uuid NOT NULL,
  run_id             uuid NOT NULL,
  internal_order_id  uuid NOT NULL,
  outcome            text NOT NULL CONSTRAINT settlement_run_reversal_order_outcome_check CHECK (outcome IN ('reversed', 'refused')),
  refusal_code       text CONSTRAINT settlement_run_reversal_order_code_check CHECK (refusal_code <> ''),
  refusal_detail     text CONSTRAINT settlement_run_reversal_order_detail_check CHECK (refusal_detail <> ''),
  created_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, run_id, internal_order_id),
  -- An order of the run, with its outcome there.
  CONSTRAINT settlement_run_reversal_order_run_order FOREIGN KEY (tenant_id, run_id, internal_order_id)
    REFERENCES controlling.settlement_run_order (tenant_id, run_id, internal_order_id),
  -- A refused order names its problem; a reversed one none.
  CONSTRAINT settlement_run_reversal_order_shape CHECK ((outcome = 'refused') = (refusal_code IS NOT NULL)
    AND (outcome = 'refused') = (refusal_detail IS NOT NULL))
);
CREATE TRIGGER settlement_run_reversal_order_immutable BEFORE UPDATE OR DELETE ON controlling.settlement_run_reversal_order
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('controlling.settlement_run_reversal_order'::regclass);
