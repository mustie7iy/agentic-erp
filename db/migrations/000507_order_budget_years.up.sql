-- Annual budgets of an internal order (T60l; ADR-0064 As built T60l).
--
-- An order's budget may be given per fiscal year beside its overall
-- amount: the years' budgets together never exceed the overall budget, as
-- an order's overall and annual values relate in SAP (KO22, from memory).
-- A posting is then held to its fiscal year's budget as well as to the
-- overall one; an order without annual values is checked as before.
--
-- The annual values belong to a version of the budget: every change of a
-- budget with annual values (a PATCH, a supplement, a return) writes the
-- values in force after it under the version it made, the current ones
-- being those of the budget's version. So the table is insert-only, as
-- the change it hangs on is: the values a version had never move, a
-- PATCH that removes them writes none for its version, and the change
-- history shows each version's.
--
-- Expand only: a new table, which the previous version neither reads nor
-- writes.
CREATE TABLE controlling.order_budget_year (
  tenant_id          uuid NOT NULL,
  internal_order_id  uuid NOT NULL,
  budget_version     integer NOT NULL,               -- the budget's version whose annual values these are
  fiscal_year        smallint NOT NULL CONSTRAINT order_budget_year_fiscal_year CHECK (fiscal_year BETWEEN 1900 AND 2999),
  amount             bigint NOT NULL CONSTRAINT order_budget_year_not_negative CHECK (amount >= 0), -- minor units of the company's currency
  PRIMARY KEY (tenant_id, internal_order_id, budget_version, fiscal_year),
  CONSTRAINT order_budget_year_change FOREIGN KEY (tenant_id, internal_order_id, budget_version)
    REFERENCES controlling.order_budget_change (tenant_id, internal_order_id, budget_version)
);

-- A version's annual values together are at most its overall budget, the
-- change's budget_after. Checked after each statement that writes them:
-- the application writes a version's values in one statement, so the
-- check sees them all, and a writer adding a year in a later statement is
-- checked against every year of the version. The change and the values
-- are insert-only, so what is read here does not move.
CREATE FUNCTION controlling.check_order_budget_years() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
  IF (SELECT sum(y.amount) FROM controlling.order_budget_year y
      WHERE y.tenant_id = NEW.tenant_id AND y.internal_order_id = NEW.internal_order_id AND y.budget_version = NEW.budget_version)
     > (SELECT c.budget_after FROM controlling.order_budget_change c
        WHERE c.tenant_id = NEW.tenant_id AND c.internal_order_id = NEW.internal_order_id AND c.budget_version = NEW.budget_version) THEN
    RAISE EXCEPTION 'the annual budgets of version % of the budget of internal order % exceed its overall budget', NEW.budget_version, NEW.internal_order_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'order_budget_years_within_overall';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER order_budget_years_within_overall AFTER INSERT ON controlling.order_budget_year
  FOR EACH ROW EXECUTE FUNCTION controlling.check_order_budget_years();
CREATE TRIGGER order_budget_year_immutable BEFORE UPDATE OR DELETE ON controlling.order_budget_year
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('controlling.order_budget_year'::regclass);
