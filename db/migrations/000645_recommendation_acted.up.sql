-- What accepting a recommendation did (V466, ADR-0072 As built V466): a
-- replenishment agent's order accepted where the purchasing configuration
-- orders accepted proposals becomes a draft purchase order, which the
-- recommendation names (acted_object_type, acted_object_id; the
-- procurement context's document). Only an accepted recommendation names
-- one, and it names both or neither. Expand only (06 §6.4): new columns
-- every existing row leaves empty; the type's format check is added with
-- its column (it reads no row's value but NULL), the rule across columns
-- NOT VALID and validated by 000646.
ALTER TABLE agents.recommendation
  ADD COLUMN acted_object_type text CONSTRAINT recommendation_acted_object_type_check CHECK (acted_object_type ~ '^[a-z][a-z0-9_]{0,49}$'),
  ADD COLUMN acted_object_id uuid,
  ADD CONSTRAINT recommendation_acted CHECK ((acted_object_type IS NULL) = (acted_object_id IS NULL)
    AND (acted_object_type IS NULL OR outcome IS NOT DISTINCT FROM 'accepted')) NOT VALID;
