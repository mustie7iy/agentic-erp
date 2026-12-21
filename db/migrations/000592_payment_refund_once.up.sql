-- migrate:no-transaction
-- One payment per customer refund and run (V011, 000590), built
-- concurrently (06 §6.4); led by the refund, so the run paying a refund is
-- found by it.
CREATE UNIQUE INDEX CONCURRENTLY payment_refund_once ON payments.payment (tenant_id, customer_refund_id, payment_run_id) WHERE kind = 'refund';
