-- A revenue recognition run reversed (V047; ADR-0068 As built V047;
-- 03-data-model §3.30): the company's latest run in force is reversed as
-- a whole, each of its postings' entries reversed on the run's posting
-- date, and the run kept, marked reversed with who reversed it, when and
-- why. The runs before it stand, so the next run of the company, for the
-- reversed run's period too, takes off what they posted.
--
-- Expand only (06 §6.4): three nullable columns, a version that is 1
-- until the run is reversed (its ETag, which a reversal names) and a
-- check on them, a new table, the update grant reversing needs, a trigger keeping the rest
-- of a run as it was, and the run's rules read over the runs in force.
-- The previous version neither reads nor writes the new columns or table
-- and reverses no run, but it would read a run this version reversed as
-- in force and take off what it posted, which its reversal took off
-- already, posting the next run short with no error. So it fails closed
-- in a rolling release: this version marks each run it keeps
-- reads_in_force, and a run without it, the previous version's, is
-- refused while the company has a reversed run, as a serialization
-- failure, which the previous version answers 503 to be retried with the
-- same Idempotency-Key and the retry may land on this version (a later
-- release drops the column once no previous version runs). The new
-- check is added NOT VALID and 000620 validates it.
ALTER TABLE revenue.recognition_run
  ADD COLUMN reversed_at timestamptz,
  ADD COLUMN reversed_by uuid,
  ADD COLUMN reversal_reason text,
  ADD COLUMN version integer NOT NULL DEFAULT 1,
  ADD COLUMN reads_in_force boolean NOT NULL DEFAULT false,
  -- All three or none, version 2 with them and 1 without; a reason of 1
  -- to 200 characters, not white space alone.
  ADD CONSTRAINT recognition_run_reversed CHECK (
    version = CASE WHEN reversed_at IS NULL THEN 1 ELSE 2 END
    AND (reversed_at IS NULL) = (reversed_by IS NULL)
    AND (reversed_at IS NULL) = (reversal_reason IS NULL)
    AND (reversal_reason IS NULL OR (length(reversal_reason) BETWEEN 1 AND 200 AND btrim(reversal_reason) <> ''))) NOT VALID;

-- One run in force per company and period (ADR-0068 §9): a reversed run's
-- period is run again.
ALTER TABLE revenue.recognition_run DROP CONSTRAINT recognition_run_once;
CREATE UNIQUE INDEX recognition_run_once ON revenue.recognition_run (tenant_id, legal_entity_id, fiscal_year, fiscal_period)
  WHERE reversed_at IS NULL;

-- A company's runs in force follow one another, as before; a reversed
-- run is not among them.
CREATE OR REPLACE FUNCTION revenue.check_recognition_run() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('revenue.recognition:' || NEW.tenant_id::text || ':' || NEW.legal_entity_id::text, 0));
  IF EXISTS (SELECT FROM revenue.recognition_run r WHERE r.tenant_id = NEW.tenant_id AND r.legal_entity_id = NEW.legal_entity_id
      AND r.reversed_at IS NULL AND r.posting_date >= NEW.posting_date AND (r.fiscal_year, r.fiscal_period) <> (NEW.fiscal_year, NEW.fiscal_period)) THEN
    RAISE EXCEPTION 'revenue recognition run of % for %/%: the company has a run for this day or a later one', NEW.legal_entity_id, NEW.fiscal_year, NEW.fiscal_period
      USING ERRCODE = 'check_violation', CONSTRAINT = 'recognition_run_in_order';
  END IF;
  IF NOT NEW.reads_in_force AND EXISTS (SELECT FROM revenue.recognition_run r WHERE r.tenant_id = NEW.tenant_id
      AND r.legal_entity_id = NEW.legal_entity_id AND r.reversed_at IS NOT NULL) THEN
    RAISE EXCEPTION 'revenue recognition run of % for %/%: the company has a reversed run, which a version that does not read it as reversed would take off again',
        NEW.legal_entity_id, NEW.fiscal_year, NEW.fiscal_period
      USING ERRCODE = 'serialization_failure', CONSTRAINT = 'recognition_run_reads_in_force';
  END IF;
  RETURN NEW;
END $$;

-- A run is reversed once, its version raised by one, keeping everything
-- else, and only while no
-- later run of the company is in force, under the company's lock: the
-- runs after it took off what it posted.
CREATE FUNCTION revenue.check_recognition_run_reversal() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('revenue.recognition:' || NEW.tenant_id::text || ':' || NEW.legal_entity_id::text, 0));
  IF OLD.reversed_at IS NULL AND NEW.reversed_at IS NOT NULL AND NEW.version = OLD.version + 1
      AND (NEW.reads_in_force, NEW.tenant_id, NEW.id, NEW.legal_entity_id, NEW.fiscal_year, NEW.fiscal_period, NEW.posting_date, NEW.currency, NEW.contract_count,
        NEW.posting_count, NEW.recognized_amount, NEW.billed_amount, NEW.contract_asset_amount, NEW.contract_liability_amount, NEW.revenue_amount,
        NEW.created_at, NEW.created_by)
      IS NOT DISTINCT FROM (OLD.reads_in_force, OLD.tenant_id, OLD.id, OLD.legal_entity_id, OLD.fiscal_year, OLD.fiscal_period, OLD.posting_date, OLD.currency,
        OLD.contract_count, OLD.posting_count, OLD.recognized_amount, OLD.billed_amount, OLD.contract_asset_amount, OLD.contract_liability_amount,
        OLD.revenue_amount, OLD.created_at, OLD.created_by)
      AND NOT EXISTS (SELECT FROM revenue.recognition_run r WHERE r.tenant_id = NEW.tenant_id AND r.legal_entity_id = NEW.legal_entity_id
        AND r.reversed_at IS NULL AND r.posting_date > NEW.posting_date) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'revenue recognition run %: only the company''s latest run in force is reversed, once, and nothing else of a run changes', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'recognition_run_reversed_once';
END $$;
ALTER FUNCTION revenue.check_recognition_run_reversal() OWNER TO erp_owner;
CREATE TRIGGER recognition_run_reversed_once BEFORE UPDATE ON revenue.recognition_run
  FOR EACH ROW EXECUTE FUNCTION revenue.check_recognition_run_reversal();
GRANT UPDATE (reversed_at, reversed_by, reversal_reason, version) ON revenue.recognition_run TO erp_app;

-- The reversal of a run's posting: the entry reversing the posting's,
-- once per posting and per entry. journal_entry_id is the ledger
-- context's (02 §2.1).
CREATE TABLE revenue.recognition_posting_reversal (
  tenant_id           uuid NOT NULL,
  run_id              uuid NOT NULL,
  contract_id         uuid NOT NULL,
  journal_entry_id    uuid NOT NULL,    -- ledger context
  journal_entry_year  smallint NOT NULL,
  document_number     text NOT NULL CONSTRAINT recognition_posting_reversal_document_number_check CHECK (length(document_number) BETWEEN 1 AND 40),
  PRIMARY KEY (tenant_id, run_id, contract_id),
  FOREIGN KEY (tenant_id, run_id, contract_id) REFERENCES revenue.recognition_posting (tenant_id, run_id, contract_id),
  CONSTRAINT recognition_posting_reversal_entry_once UNIQUE (tenant_id, journal_entry_id)
);
SELECT platform.secure_table('revenue.recognition_posting_reversal'::regclass);
REVOKE UPDATE, DELETE ON revenue.recognition_posting_reversal FROM erp_app;
