-- 000599's rule, validated apart so its scan takes no lock that blocks
-- writes (06 §6.4).
ALTER TABLE agents.recommendation VALIDATE CONSTRAINT recommendation_acted;
