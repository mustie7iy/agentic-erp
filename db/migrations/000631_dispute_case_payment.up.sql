-- A dispute case opened from a customer's short payment names the payment
-- (V078, ADR-0065 As built V078): its id and document number, both or
-- neither. Nullable columns no earlier version writes (expand only, 06
-- §6.4). The payment is receivables' (receivables.incoming_payment), so no
-- foreign key crosses the contexts; the number is kept as the case keeps
-- its customer's. erp_app may update only the columns granted by 000324,
-- so these are fixed once the case is opened.
ALTER TABLE collections.dispute_case
  ADD COLUMN incoming_payment_id uuid,      -- receivables context
  ADD COLUMN incoming_payment_number text CONSTRAINT dispute_case_payment_number_check CHECK (length(incoming_payment_number) BETWEEN 1 AND 40),
  ADD CONSTRAINT dispute_case_payment_check CHECK ((incoming_payment_id IS NULL) = (incoming_payment_number IS NULL));
