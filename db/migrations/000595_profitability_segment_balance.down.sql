-- The balances are a projection of the journal lines, which keep their
-- segments: dropping them loses nothing the lines do not hold (06 §6.4).
DROP TRIGGER balance_projection_profitability_segment ON ledger.balance_projection;
DROP FUNCTION ledger.project_profitability_segment_balance();
DROP TABLE ledger.profitability_segment_balance;
