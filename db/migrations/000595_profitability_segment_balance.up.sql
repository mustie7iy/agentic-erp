-- Balances by profitability segment (V157; ADR-0075 As built V157): per
-- ledger, company, account, profitability segment, year, period and
-- transaction currency, the local currency totals of the lines that carry
-- a segment (V158, 000590), beside period_balance as trading_partner_balance
-- is (000219). The segment margin report reads them, with the lines not
-- projected yet, per segment and account. Only local currency is kept:
-- the report is in the company's currency, as the margin report is.
CREATE TABLE ledger.profitability_segment_balance (
  tenant_id                uuid NOT NULL,
  ledger_id                uuid NOT NULL,
  legal_entity_id          uuid NOT NULL,
  account_id               uuid NOT NULL,
  profitability_segment_id uuid NOT NULL,
  fiscal_year              smallint NOT NULL,
  fiscal_period            smallint NOT NULL,
  currency_tc              char(3) NOT NULL REFERENCES ref.currency,
  debit_lc                 bigint NOT NULL DEFAULT 0 CHECK (debit_lc >= 0),
  credit_lc                bigint NOT NULL DEFAULT 0 CHECK (credit_lc >= 0),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id, fiscal_year, fiscal_period, currency_tc),
  CONSTRAINT profitability_segment_balance_segment_fkey FOREIGN KEY (tenant_id, profitability_segment_id)
    REFERENCES ledger.profitability_segment (tenant_id, id)
);
-- A company's balances of a year through a range of periods (the
-- report's read), whatever the account and segment.
CREATE INDEX profitability_segment_balance_company ON ledger.profitability_segment_balance
  (tenant_id, legal_entity_id, ledger_id, fiscal_year, fiscal_period);
SELECT platform.secure_table('ledger.profitability_segment_balance');
-- Only the projection writes balances.
REVOKE INSERT ON ledger.profitability_segment_balance FROM erp_app;
GRANT SELECT, INSERT, UPDATE ON ledger.profitability_segment_balance TO erp_projector;

-- Marking a batch of entries projected adds their lines with a segment
-- here in the same statement, as 000219's trigger adds the lines with a
-- trading partner: counted exactly once, in the projector's transaction.
-- Only an entry's first projection counts; a row still unprojected is
-- left to the read, which adds it. Balances are taken in key order, so
-- replicas projecting side by side wait for each other, never deadlock.
CREATE FUNCTION ledger.project_profitability_segment_balance() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO ledger.profitability_segment_balance AS sb (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id,
    fiscal_year, fiscal_period, currency_tc, debit_lc, credit_lc)
  SELECT l.tenant_id, l.ledger_id, l.legal_entity_id, l.account_id, l.profitability_segment_id, l.fiscal_year, l.fiscal_period, e.currency_tc,
    sum(greatest(l.amount_lc, 0)), sum(greatest(-l.amount_lc, 0))
  FROM projected n
  JOIN unprojected o ON o.tenant_id = n.tenant_id AND o.event_id = n.event_id
  JOIN ledger.journal_entry e ON e.tenant_id = n.tenant_id AND e.fiscal_year = n.fiscal_year AND e.id = n.journal_entry_id
  JOIN ledger.journal_line l ON l.tenant_id = n.tenant_id AND l.fiscal_year = n.fiscal_year AND l.journal_entry_id = n.journal_entry_id
  WHERE o.projected_at IS NULL AND n.projected_at IS NOT NULL AND l.profitability_segment_id IS NOT NULL
  GROUP BY 1, 2, 3, 4, 5, 6, 7, 8 ORDER BY 1, 2, 3, 4, 5, 6, 7, 8
  ON CONFLICT (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id, fiscal_year, fiscal_period, currency_tc) DO UPDATE SET
    debit_lc = sb.debit_lc + EXCLUDED.debit_lc, credit_lc = sb.credit_lc + EXCLUDED.credit_lc, updated_at = now();
  RETURN NULL;
END $$;
CREATE TRIGGER balance_projection_profitability_segment AFTER UPDATE ON ledger.balance_projection
  REFERENCING OLD TABLE AS unprojected NEW TABLE AS projected FOR EACH STATEMENT EXECUTE FUNCTION ledger.project_profitability_segment_balance();

-- The lines that carry a segment and were projected before the trigger
-- (000590 may have been applied in an earlier release) are added once
-- here. Creating the trigger locked balance_projection against updates
-- until this migration commits, so a projection either finished before
-- this statement, which then sees it, or comes after and is the trigger's.
INSERT INTO ledger.profitability_segment_balance (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id,
  fiscal_year, fiscal_period, currency_tc, debit_lc, credit_lc)
SELECT l.tenant_id, l.ledger_id, l.legal_entity_id, l.account_id, l.profitability_segment_id, l.fiscal_year, l.fiscal_period, e.currency_tc,
  sum(greatest(l.amount_lc, 0)), sum(greatest(-l.amount_lc, 0))
FROM ledger.balance_projection n
JOIN ledger.journal_entry e ON e.tenant_id = n.tenant_id AND e.fiscal_year = n.fiscal_year AND e.id = n.journal_entry_id
JOIN ledger.journal_line l ON l.tenant_id = n.tenant_id AND l.fiscal_year = n.fiscal_year AND l.journal_entry_id = n.journal_entry_id
WHERE n.projected_at IS NOT NULL AND l.profitability_segment_id IS NOT NULL
GROUP BY 1, 2, 3, 4, 5, 6, 7, 8;
