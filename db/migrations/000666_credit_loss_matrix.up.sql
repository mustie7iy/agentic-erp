-- The allowance for expected credit losses on trade receivables, first
-- slice (V020; ADR-0063 As built V020; product owner 2026-12-21: IFRS 9's
-- simplified approach with a provision matrix): a company's matrix of
-- loss rates per ageing bucket, optionally per group of customers, that
-- the tenant sets (no rate is shipped), and the runs that compute the
-- allowance on a key date from the customer items open that day, one line
-- per customer and bucket. Posting a run and reversing it come with the
-- next slice.
--
-- Expand only (06 §6.4): new tables and a permission the previous version
-- neither reads nor writes. legal_entity_id is the tenancy context's and
-- customer_id the partner context's: no foreign key leaves the schema.

-- The buckets' last days, as GET /v1/receivables-aging takes them
-- (aging_days, ledger.AgingDays): one to six, each 1 to 3650 days
-- overdue, ascending.
CREATE FUNCTION receivables.loss_aging_days_valid(days integer[]) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT array_ndims(days) = 1 AND cardinality(days) BETWEEN 1 AND 6
    AND NOT EXISTS (SELECT FROM unnest(days) WITH ORDINALITY d(v, i)
                    WHERE v IS NULL OR v < 1 OR v > 3650 OR (i > 1 AND v <= days[i - 1]))
$$;

-- Loss rates in percent with three places, one per bucket in the aging's
-- order: not due, each overdue bucket to its last day, past the last day.
CREATE FUNCTION receivables.loss_rates_valid(rates numeric[]) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT array_ndims(rates) = 1 AND cardinality(rates) BETWEEN 2 AND 8
    AND NOT EXISTS (SELECT FROM unnest(rates) r WHERE r IS NULL OR r < 0 OR r > 100)
$$;

-- A company's provision matrix: its buckets and the rates of every
-- customer in no group. One per company; a change writes it again at the
-- next version, with its groups (credit_loss_group) at that version.
CREATE TABLE receivables.credit_loss_matrix (
  tenant_id        uuid NOT NULL,
  legal_entity_id  uuid NOT NULL,
  aging_days       integer[] NOT NULL CONSTRAINT credit_loss_matrix_aging_days_check CHECK (receivables.loss_aging_days_valid(aging_days)),
  rates            numeric(6,3)[] NOT NULL CONSTRAINT credit_loss_matrix_rates_check CHECK (receivables.loss_rates_valid(rates)),
  version          integer NOT NULL DEFAULT 1 CONSTRAINT credit_loss_matrix_version_check CHECK (version >= 1),
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, legal_entity_id),
  CONSTRAINT credit_loss_matrix_buckets CHECK (cardinality(rates) = cardinality(aging_days) + 2)
);
CREATE TRIGGER credit_loss_matrix_touch BEFORE UPDATE ON receivables.credit_loss_matrix FOR EACH ROW EXECUTE FUNCTION platform.touch();

-- A matrix is changed one version at a time and stays its company's; it
-- is never deleted (its groups at every version stay, and runs name the
-- version they used).
CREATE FUNCTION receivables.check_credit_loss_matrix_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' OR NEW.version <> OLD.version + 1 OR NEW.legal_entity_id <> OLD.legal_entity_id
     OR (NEW.created_at, NEW.created_by) IS DISTINCT FROM (OLD.created_at, OLD.created_by) THEN
    RAISE EXCEPTION 'the credit loss matrix of legal entity % changes one version at a time and is not deleted', OLD.legal_entity_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_matrix_versioned';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_matrix_change() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_matrix_change BEFORE UPDATE OR DELETE ON receivables.credit_loss_matrix
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_matrix_change();
SELECT platform.secure_table('receivables.credit_loss_matrix'::regclass);

-- A group of customers with rates of its own, at a version of its
-- company's matrix: written with that version, never changed.
CREATE TABLE receivables.credit_loss_group (
  tenant_id        uuid NOT NULL,
  legal_entity_id  uuid NOT NULL,
  matrix_version   integer NOT NULL,
  code             text NOT NULL CONSTRAINT credit_loss_group_code_check CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name             text NOT NULL CONSTRAINT credit_loss_group_name_check CHECK (length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
  rates            numeric(6,3)[] NOT NULL CONSTRAINT credit_loss_group_rates_check CHECK (receivables.loss_rates_valid(rates)),
  PRIMARY KEY (tenant_id, legal_entity_id, matrix_version, code),
  CONSTRAINT credit_loss_group_matrix_fkey FOREIGN KEY (tenant_id, legal_entity_id) REFERENCES receivables.credit_loss_matrix (tenant_id, legal_entity_id)
);

-- A group is written at its matrix's current version, with a rate per
-- bucket of the matrix.
CREATE FUNCTION receivables.check_credit_loss_group() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE m receivables.credit_loss_matrix;
BEGIN
  SELECT * INTO m FROM receivables.credit_loss_matrix WHERE tenant_id = NEW.tenant_id AND legal_entity_id = NEW.legal_entity_id;
  IF m.version IS DISTINCT FROM NEW.matrix_version OR cardinality(NEW.rates) <> cardinality(m.aging_days) + 2 THEN
    RAISE EXCEPTION 'group % of the credit loss matrix of legal entity % is written at its current version, with a rate per bucket',
      NEW.code, NEW.legal_entity_id USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_group_current';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_group() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_group_current BEFORE INSERT ON receivables.credit_loss_group
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_group();
CREATE TRIGGER credit_loss_group_immutable BEFORE UPDATE OR DELETE ON receivables.credit_loss_group
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.credit_loss_group'::regclass);

-- A customer in a group, at most one group per matrix version.
CREATE TABLE receivables.credit_loss_group_customer (
  tenant_id        uuid NOT NULL,
  legal_entity_id  uuid NOT NULL,
  matrix_version   integer NOT NULL,
  customer_id      uuid NOT NULL,   -- partner context
  group_code       text NOT NULL,
  PRIMARY KEY (tenant_id, legal_entity_id, matrix_version, customer_id),
  CONSTRAINT credit_loss_group_customer_group_fkey FOREIGN KEY (tenant_id, legal_entity_id, matrix_version, group_code)
    REFERENCES receivables.credit_loss_group (tenant_id, legal_entity_id, matrix_version, code)
);
CREATE TRIGGER credit_loss_group_customer_immutable BEFORE UPDATE OR DELETE ON receivables.credit_loss_group_customer
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.credit_loss_group_customer'::regclass);

-- A run: the allowance of a company's customer items open on the key
-- date, by the matrix version it was computed with (its buckets kept with
-- it). Amounts are minor units of the company's currency, as the items
-- were booked: open_amount the debit items, credit_applied the credit
-- items set against them, base_amount what is left and the allowance what
-- the rates take of it, each the sum of the run's lines (deferred check
-- credit_loss_run_totals).
CREATE TABLE receivables.credit_loss_run (
  tenant_id        uuid NOT NULL,
  id               uuid NOT NULL,
  legal_entity_id  uuid NOT NULL,
  key_date         date NOT NULL,
  status           text NOT NULL CONSTRAINT credit_loss_run_status_check CHECK (status IN ('computed')),
  matrix_version   integer NOT NULL,
  aging_days       integer[] NOT NULL CONSTRAINT credit_loss_run_aging_days_check CHECK (receivables.loss_aging_days_valid(aging_days)),
  currency         char(3) NOT NULL REFERENCES ref.currency,
  customer_count   integer NOT NULL CONSTRAINT credit_loss_run_customer_count_check CHECK (customer_count >= 0),
  item_count       integer NOT NULL CONSTRAINT credit_loss_run_item_count_check CHECK (item_count >= 0),
  open_amount      bigint NOT NULL CONSTRAINT credit_loss_run_open_amount_check CHECK (open_amount >= 0),
  credit_applied   bigint NOT NULL CONSTRAINT credit_loss_run_credit_applied_check CHECK (credit_applied >= 0),
  base_amount      bigint NOT NULL,
  allowance        bigint NOT NULL,
  version          integer NOT NULL DEFAULT 1 CONSTRAINT credit_loss_run_version_check CHECK (version >= 1),
  created_at       timestamptz NOT NULL DEFAULT now(),
  created_by       uuid NOT NULL,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT credit_loss_run_amounts CHECK (base_amount = open_amount - credit_applied AND base_amount >= 0 AND allowance BETWEEN 0 AND base_amount)
);
CREATE INDEX credit_loss_run_by_company ON receivables.credit_loss_run (tenant_id, legal_entity_id, key_date, id);
CREATE TRIGGER credit_loss_run_touch BEFORE UPDATE ON receivables.credit_loss_run FOR EACH ROW EXECUTE FUNCTION platform.touch();

-- What a run computed is fixed once written: a later slice moves its
-- status, never its figures.
CREATE FUNCTION receivables.check_credit_loss_run_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' OR (to_jsonb(NEW) - ARRAY['status', 'version', 'updated_at', 'updated_by'])
                         <> (to_jsonb(OLD) - ARRAY['status', 'version', 'updated_at', 'updated_by']) THEN
    RAISE EXCEPTION 'credit loss run % keeps what it computed', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_run_fixed';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION receivables.check_credit_loss_run_change() OWNER TO erp_owner;
CREATE TRIGGER credit_loss_run_change BEFORE UPDATE OR DELETE ON receivables.credit_loss_run
  FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_change();
SELECT platform.secure_table('receivables.credit_loss_run'::regclass);

-- A line of a run: a customer's debit items in a bucket (bucket 0 not
-- due, k overdue past the (k-1)-th of the run's days), the customer's
-- credit items set against them (credit_applied), what is left
-- (base_amount), the rate of the customer's group, or of the matrix for a
-- customer in none (group_code null), and the allowance: the base times
-- the rate, rounded half away from zero to the minor unit. The divisor's
-- five places keep the quotient exact (numeric division keeps about 16
-- significant digits otherwise), so the check rounds as money.Scale does.
CREATE TABLE receivables.credit_loss_run_line (
  tenant_id       uuid NOT NULL,
  run_id          uuid NOT NULL,
  customer_id     uuid NOT NULL,   -- partner context
  bucket          smallint NOT NULL CONSTRAINT credit_loss_run_line_bucket_check CHECK (bucket BETWEEN 0 AND 7),
  group_code      text,
  item_count      integer NOT NULL CONSTRAINT credit_loss_run_line_item_count_check CHECK (item_count > 0),
  open_amount     bigint NOT NULL CONSTRAINT credit_loss_run_line_open_amount_check CHECK (open_amount > 0),
  credit_applied  bigint NOT NULL,
  base_amount     bigint NOT NULL,
  rate_percent    numeric(6,3) NOT NULL CONSTRAINT credit_loss_run_line_rate_check CHECK (rate_percent BETWEEN 0 AND 100),
  allowance       bigint NOT NULL,
  PRIMARY KEY (tenant_id, run_id, customer_id, bucket),
  CONSTRAINT credit_loss_run_line_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES receivables.credit_loss_run (tenant_id, id),
  CONSTRAINT credit_loss_run_line_amounts CHECK (credit_applied BETWEEN 0 AND open_amount AND base_amount = open_amount - credit_applied
    AND allowance = round(base_amount * rate_percent / 100.00000))
);
CREATE TRIGGER credit_loss_run_line_immutable BEFORE UPDATE OR DELETE ON receivables.credit_loss_run_line
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('receivables.credit_loss_run_line'::regclass);

-- A run's totals are its lines' sums, and each line's bucket one of the
-- run's, checked when the transaction that writes the run, or a line of
-- it, commits: a line added later is refused too. The row is the run's (id) or a line's (run_id).
CREATE FUNCTION receivables.check_credit_loss_run_totals() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  run uuid := coalesce(to_jsonb(NEW) ->> 'run_id', to_jsonb(NEW) ->> 'id')::uuid;
  r receivables.credit_loss_run;
  s record;
BEGIN
  SELECT * INTO r FROM receivables.credit_loss_run WHERE tenant_id = NEW.tenant_id AND id = run;
  SELECT count(DISTINCT customer_id) AS customers, coalesce(sum(item_count), 0) AS items, coalesce(sum(open_amount), 0) AS open,
         coalesce(sum(credit_applied), 0) AS credit, coalesce(sum(allowance), 0) AS allowance
    INTO s FROM receivables.credit_loss_run_line WHERE tenant_id = NEW.tenant_id AND run_id = run;
  IF (r.customer_count, r.item_count, r.open_amount, r.credit_applied, r.allowance) IS DISTINCT FROM
     (s.customers::integer, s.items::integer, s.open::bigint, s.credit::bigint, s.allowance::bigint)
     OR EXISTS (SELECT FROM receivables.credit_loss_run_line WHERE tenant_id = NEW.tenant_id AND run_id = run
                AND bucket >= cardinality(r.aging_days) + 2) THEN
    RAISE EXCEPTION 'credit loss run %: its totals are its lines'' sums', run
      USING ERRCODE = 'check_violation', CONSTRAINT = 'credit_loss_run_totals';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION receivables.check_credit_loss_run_totals() OWNER TO erp_owner;
CREATE CONSTRAINT TRIGGER credit_loss_run_totals AFTER INSERT ON receivables.credit_loss_run
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_totals();
CREATE CONSTRAINT TRIGGER credit_loss_run_line_totals AFTER INSERT ON receivables.credit_loss_run_line
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION receivables.check_credit_loss_run_totals();

-- Setting the matrix and computing runs is a permission of its own: the
-- rates are an accounting estimate the company owns (ADR-0063 As built
-- V020). Reading takes receivables.invoice.read, as the aging does.
INSERT INTO ref.permission (code, description, is_approval) VALUES
  ('receivables.credit_loss.write', 'Set the provision matrix for expected credit losses and compute allowance runs', false);
