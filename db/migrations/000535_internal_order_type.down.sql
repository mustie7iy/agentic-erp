-- Typed orders, which the previous version cannot hold, are refused rather
-- than their types dropped (06 §6.4: a down migration loses no data).
SET LOCAL row_security = off; -- the guard reads every tenant's rows: a role held to row-level security fails here, not on zero rows (06 §6.4)
DO $$
BEGIN
  IF EXISTS (SELECT FROM controlling.internal_order WHERE order_type IS NOT NULL) THEN
    RAISE EXCEPTION 'typed internal orders exist; the previous version cannot hold them' USING ERRCODE = 'check_violation';
  END IF;
END $$;
-- The trigger function as 000282 left it, then the column and its check.
CREATE OR REPLACE FUNCTION controlling.check_internal_order() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'created' THEN
      RAISE EXCEPTION 'internal order % starts as created', NEW.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_starts_created';
    END IF;
    RETURN NEW;
  END IF;
  IF (NEW.legal_entity_id, NEW.code) IS DISTINCT FROM (OLD.legal_entity_id, OLD.code) THEN
    RAISE EXCEPTION 'internal order % keeps its company and code', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_identity_kept';
  END IF;
  IF OLD.status = 'released' AND NEW.status NOT IN ('released', 'closed') THEN
    RAISE EXCEPTION 'internal order % stays released', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_stays_released';
  END IF;
  IF OLD.status = 'closed' AND NEW.status <> 'closed' THEN
    RAISE EXCEPTION 'internal order % stays closed', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_stays_closed';
  END IF;
  IF NEW.status = 'closed' AND OLD.status = 'created' THEN
    RAISE EXCEPTION 'internal order % is closed from released', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_closes_released';
  END IF;
  RETURN NEW;
END $$;
ALTER TABLE controlling.internal_order DROP COLUMN order_type;
