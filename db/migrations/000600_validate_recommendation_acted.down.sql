-- A validated constraint cannot be marked unvalidated again; the down
-- restores 000599's state by adding it back NOT VALID.
ALTER TABLE agents.recommendation
  DROP CONSTRAINT recommendation_acted,
  ADD CONSTRAINT recommendation_acted CHECK ((acted_object_type IS NULL) = (acted_object_id IS NULL)
    AND (acted_object_type IS NULL OR outcome IS NOT DISTINCT FROM 'accepted')) NOT VALID;
