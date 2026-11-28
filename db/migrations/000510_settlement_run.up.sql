-- Settlement runs (ADR-0064 As built, settlement run; SAP's collective
-- settlement CO88, from memory for the specialist): a person settles the
-- released internal orders of a company up to a fiscal period in one run,
-- carried out as a long-running job that settles each order through the
-- single order's settlement and records per order what became of it.
-- Expand only: two new tables, which the previous version neither reads
-- nor writes.
--
-- The run: its company and period, the orders a person named (none: every
-- released order of the company), its Operation, and once planned the
-- orders it selected, in the order their locks are taken (by id), which
-- its batches take in slices. A run's company has one run queued or
-- running at a time; a run that ended changes no more.
CREATE TABLE controlling.settlement_run (
  tenant_id          uuid NOT NULL,
  id                 uuid NOT NULL,
  legal_entity_id    uuid NOT NULL,     -- tenancy context
  fiscal_year        smallint NOT NULL CONSTRAINT settlement_run_year_check CHECK (fiscal_year BETWEEN 1900 AND 2999),
  fiscal_period      smallint NOT NULL CONSTRAINT settlement_run_period_check CHECK (fiscal_period BETWEEN 1 AND 16),
  posting_date       date NOT NULL,     -- the period's last day, its settlements' posting date
  named_order_ids    uuid[] CONSTRAINT settlement_run_named_check CHECK (cardinality(named_order_ids) BETWEEN 1 AND 500),
  operation_id       uuid NOT NULL,     -- operations context: the run's Operation
  status             text NOT NULL DEFAULT 'queued'
    CONSTRAINT settlement_run_status_check CHECK (status IN ('queued', 'running', 'completed', 'failed')),
  selected_order_ids uuid[],
  error              jsonb,
  version            integer NOT NULL DEFAULT 1 CONSTRAINT settlement_run_version_check CHECK (version >= 1),
  created_at         timestamptz NOT NULL DEFAULT now(),
  created_by         uuid NOT NULL,
  updated_at         timestamptz NOT NULL DEFAULT now(),
  updated_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A queued run has selected nothing yet; a running or completed one
  -- has; a failed one names its problem, and only it.
  CONSTRAINT settlement_run_outcome CHECK ((status = 'queued') = (selected_order_ids IS NULL) OR status = 'failed'),
  CONSTRAINT settlement_run_error CHECK ((status = 'failed') = (error IS NOT NULL))
);
CREATE UNIQUE INDEX settlement_run_one_at_a_time ON controlling.settlement_run (tenant_id, legal_entity_id) WHERE status IN ('queued', 'running');
CREATE INDEX settlement_run_by_created_at ON controlling.settlement_run (tenant_id, created_at, id);
CREATE TRIGGER settlement_run_touch BEFORE UPDATE ON controlling.settlement_run FOR EACH ROW EXECUTE FUNCTION platform.touch();
CREATE FUNCTION controlling.settlement_run_open() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status IN ('completed', 'failed') THEN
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
  RETURN NEW;
END $$;
ALTER FUNCTION controlling.settlement_run_open() OWNER TO erp_owner;
CREATE TRIGGER settlement_run_ended_fixed BEFORE UPDATE ON controlling.settlement_run FOR EACH ROW EXECUTE FUNCTION controlling.settlement_run_open();
SELECT platform.secure_table('controlling.settlement_run'::regclass);

-- What became of an order the run selected, once its batch ran: settled
-- (its settlement, whose entry, amount and receiver it names), nothing to
-- settle, or refused with the problem the order's settlement was refused
-- with. Once per order and run; insert-only (no version, so no UPDATE is
-- granted, and never a DELETE).
CREATE TABLE controlling.settlement_run_order (
  tenant_id          uuid NOT NULL,
  run_id             uuid NOT NULL,
  internal_order_id  uuid NOT NULL,
  outcome            text NOT NULL CONSTRAINT settlement_run_order_outcome_check CHECK (outcome IN ('settled', 'nothing_to_settle', 'refused')),
  settlement_id      uuid,
  refusal_code       text CONSTRAINT settlement_run_order_code_check CHECK (refusal_code <> ''),
  refusal_detail     text CONSTRAINT settlement_run_order_detail_check CHECK (refusal_detail <> ''),
  created_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, run_id, internal_order_id),
  CONSTRAINT settlement_run_order_run FOREIGN KEY (tenant_id, run_id) REFERENCES controlling.settlement_run (tenant_id, id),
  CONSTRAINT settlement_run_order_order FOREIGN KEY (tenant_id, internal_order_id) REFERENCES controlling.internal_order (tenant_id, id),
  CONSTRAINT settlement_run_order_settlement FOREIGN KEY (tenant_id, settlement_id) REFERENCES controlling.order_settlement (tenant_id, id),
  -- A settled order names its settlement and a refused one its problem;
  -- nothing else names either.
  CONSTRAINT settlement_run_order_shape CHECK ((outcome = 'settled') = (settlement_id IS NOT NULL)
    AND (outcome = 'refused') = (refusal_code IS NOT NULL) AND (outcome = 'refused') = (refusal_detail IS NOT NULL)),
  -- A settlement is one run's.
  CONSTRAINT settlement_run_order_settlement_once UNIQUE (tenant_id, settlement_id)
);
SELECT platform.secure_table('controlling.settlement_run_order'::regclass);
