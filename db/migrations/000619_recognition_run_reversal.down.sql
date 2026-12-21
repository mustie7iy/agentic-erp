-- The revert is refused while a run is reversed: its reversal entries are
-- posted in the ledger, and the previous version would read the reversed
-- run as in force and take off what it posted, which the reversal took
-- off already.
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM revenue.recognition_run WHERE reversed_at IS NOT NULL) THEN
    RAISE EXCEPTION 'revenue.recognition_run holds reversed runs whose reversal entries are posted: reverting would take their postings off twice'
      USING ERRCODE = 'check_violation';
  END IF;
END $$;
DROP TABLE revenue.recognition_posting_reversal;
REVOKE UPDATE (reversed_at, reversed_by, reversal_reason, version) ON revenue.recognition_run FROM erp_app;
DROP TRIGGER recognition_run_reversed_once ON revenue.recognition_run;
DROP FUNCTION revenue.check_recognition_run_reversal();
CREATE OR REPLACE FUNCTION revenue.check_recognition_run() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('revenue.recognition:' || NEW.tenant_id::text || ':' || NEW.legal_entity_id::text, 0));
  IF EXISTS (SELECT FROM revenue.recognition_run r WHERE r.tenant_id = NEW.tenant_id AND r.legal_entity_id = NEW.legal_entity_id
      AND r.posting_date >= NEW.posting_date AND (r.fiscal_year, r.fiscal_period) <> (NEW.fiscal_year, NEW.fiscal_period)) THEN
    RAISE EXCEPTION 'revenue recognition run of % for %/%: the company has a run for this day or a later one', NEW.legal_entity_id, NEW.fiscal_year, NEW.fiscal_period
      USING ERRCODE = 'check_violation', CONSTRAINT = 'recognition_run_in_order';
  END IF;
  RETURN NEW;
END $$;
DROP INDEX revenue.recognition_run_once;
ALTER TABLE revenue.recognition_run ADD CONSTRAINT recognition_run_once UNIQUE (tenant_id, legal_entity_id, fiscal_year, fiscal_period);
ALTER TABLE revenue.recognition_run DROP CONSTRAINT recognition_run_reversed,
  DROP COLUMN reads_in_force, DROP COLUMN version, DROP COLUMN reversal_reason, DROP COLUMN reversed_by, DROP COLUMN reversed_at;
