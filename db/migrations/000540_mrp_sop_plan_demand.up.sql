-- The approved S&OP plan as a planning run's demand (ADR-0084 As built, the
-- S&OP plan as demand; 03-data-model §3.37; product owner 2026-11-30): a
-- run started with sop_plan_demand counts the company's S&OP plan version
-- fixed last, the approved consensus, as planned independent demand beside
-- the plant's orders (SAP's planned independent requirements consumed by
-- customer requirements, strategy 40, from memory).
--
-- A version's consensus is by material group, unit and month for the
-- company; a run plans materials at a plant. A review therefore keeps, per
-- line, the forecast it counted of each material at each plant
-- (sop_plan_split): a run splits the line's consensus by those shares
-- (evenly where the line's forecast is nothing). The materials, plants and
-- legal entities are the materials and tenancy contexts', by id: no foreign
-- key leaves the schema (02 §2.1).
--
-- Expand only (06 §6.4): a table, nullable columns and a column with a
-- default the release before neither writes nor reads, a unique key the
-- run's foreign key names, and a trigger.

-- A version's line's forecast of one material at one plant, in the line's
-- unit, as the review counted it (S2m's rule in months), each kept to six
-- decimals, so their sum over the line's materials and plants may differ
-- from the line's forecast in the last decimal: a run takes each share of
-- that sum, not of the line's forecast.
-- Written with its draft version, by the review that writes the lines, and
-- never changed or deleted.
CREATE TABLE mrp.sop_plan_split (
  tenant_id       uuid NOT NULL,
  plan_id         uuid NOT NULL,
  material_group  text NOT NULL,
  uom_code        text NOT NULL,
  month           date NOT NULL,
  plant_id        uuid NOT NULL,    -- tenancy context: the plant
  material_id     uuid NOT NULL,    -- materials context: the material
  forecast        numeric(20,6) NOT NULL CONSTRAINT sop_plan_split_forecast_check CHECK (forecast >= 0),
  PRIMARY KEY (tenant_id, plan_id, plant_id, material_id, month),
  CONSTRAINT sop_plan_split_line_fkey FOREIGN KEY (tenant_id, plan_id, material_group, uom_code, month)
    REFERENCES mrp.sop_plan_line (tenant_id, plan_id, material_group, uom_code, month)
);
-- A line's splits, which a run adds up for its shares.
CREATE INDEX sop_plan_split_by_line ON mrp.sop_plan_split (tenant_id, plan_id, material_group, uom_code, month);
CREATE FUNCTION mrp.sop_plan_split_written() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE st text;
BEGIN
  IF TG_OP <> 'INSERT' THEN
    RAISE EXCEPTION 'S&OP plan split of material %: a split is never changed or deleted', OLD.material_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sop_plan_split_written';
  END IF;
  SELECT status INTO st FROM mrp.sop_plan WHERE tenant_id = NEW.tenant_id AND id = NEW.plan_id;
  IF st IS DISTINCT FROM 'draft' THEN
    RAISE EXCEPTION 'S&OP plan split of material %: its plan version is %, so it changes no more', NEW.material_id, coalesce(st, 'not readable')
      USING ERRCODE = 'check_violation', CONSTRAINT = 'sop_plan_split_written';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION mrp.sop_plan_split_written() OWNER TO erp_owner;
CREATE TRIGGER sop_plan_split_written BEFORE INSERT OR UPDATE OR DELETE ON mrp.sop_plan_split FOR EACH ROW
  EXECUTE FUNCTION mrp.sop_plan_split_written();
SELECT platform.secure_table('mrp.sop_plan_split'::regclass);

-- A run names the version it reads by its company too, so it reads only
-- its own company's plan.
ALTER TABLE mrp.sop_plan ADD CONSTRAINT sop_plan_company_key UNIQUE (tenant_id, legal_entity_id, id);

-- A run started with sop_plan_demand names the version fixed last in its
-- company when it was started, or none when the company had none (it then
-- plans by its orders alone); one started without it names none. Both are
-- written as the run is queued and do not change.
ALTER TABLE mrp.run
  ADD COLUMN sop_plan_demand boolean NOT NULL DEFAULT false,
  ADD COLUMN sop_plan_id uuid,
  ADD CONSTRAINT run_sop_plan_fkey FOREIGN KEY (tenant_id, legal_entity_id, sop_plan_id) REFERENCES mrp.sop_plan (tenant_id, legal_entity_id, id),
  ADD CONSTRAINT run_sop_plan_demand CHECK (sop_plan_id IS NULL OR sop_plan_demand);
CREATE FUNCTION mrp.run_sop_plan() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE st text;
BEGIN
  IF TG_OP = 'UPDATE' AND (NEW.sop_plan_demand, NEW.sop_plan_id) IS DISTINCT FROM (OLD.sop_plan_demand, OLD.sop_plan_id) THEN
    RAISE EXCEPTION 'planning run %: the S&OP plan it reads does not change', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'run_sop_plan';
  END IF;
  IF TG_OP = 'INSERT' AND NEW.sop_plan_id IS NOT NULL THEN
    SELECT status INTO st FROM mrp.sop_plan WHERE tenant_id = NEW.tenant_id AND id = NEW.sop_plan_id;
    IF st IS DISTINCT FROM 'fixed' THEN
      RAISE EXCEPTION 'planning run %: S&OP plan % is %, not an approved (fixed) version', NEW.id, NEW.sop_plan_id, coalesce(st, 'not readable')
        USING ERRCODE = 'check_violation', CONSTRAINT = 'run_sop_plan';
    END IF;
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION mrp.run_sop_plan() OWNER TO erp_owner;
CREATE TRIGGER run_sop_plan BEFORE INSERT OR UPDATE ON mrp.run FOR EACH ROW EXECUTE FUNCTION mrp.run_sop_plan();

-- A line of a run that read a plan says what the plan gave the material in
-- the months the run counted (plan_quantity) and what of it the run counted
-- as demand after the orders and goods issues of each month consumed it
-- (plan_demand, part of demand); both null on the other lines.
ALTER TABLE mrp.run_line
  ADD COLUMN plan_quantity numeric(20,6),
  ADD COLUMN plan_demand numeric(20,6),
  ADD CONSTRAINT run_line_plan_demand CHECK ((plan_quantity IS NULL) = (plan_demand IS NULL)
    AND plan_demand >= 0 AND plan_demand <= plan_quantity AND plan_demand <= demand);
