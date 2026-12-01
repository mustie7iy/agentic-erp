-- Internal order types (T60q; ADR-0064 As built T60q): an order names the
-- type it was created as, one of its company's configured
-- companies[].internal_order_types (the configuration's, a document: no
-- foreign key), whose number range numbered or checked its code. An order
-- created without a type, every order before this migration among them,
-- has none. The type is kept for good, as the company and code are: the
-- code was drawn from or checked against the type's range.
--
-- Expand only: a nullable column the previous version neither reads nor
-- writes, its check added NOT VALID and validated by 000528 (06 §6.4);
-- the trigger function holds the type unchanged on an update, which the
-- previous version never makes.
ALTER TABLE controlling.internal_order
  ADD COLUMN order_type text,
  ADD CONSTRAINT internal_order_type_check CHECK (order_type ~ '^[0-9A-Z_]{1,10}$') NOT VALID;

CREATE OR REPLACE FUNCTION controlling.check_internal_order() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'created' THEN
      RAISE EXCEPTION 'internal order % starts as created', NEW.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_starts_created';
    END IF;
    RETURN NEW;
  END IF;
  IF (NEW.legal_entity_id, NEW.code, NEW.order_type) IS DISTINCT FROM (OLD.legal_entity_id, OLD.code, OLD.order_type) THEN
    RAISE EXCEPTION 'internal order % keeps its company, code and type', OLD.id USING ERRCODE = 'check_violation', CONSTRAINT = 'internal_order_identity_kept';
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
