-- Dated receipts (ADR-0084 As built, dated receipts; 03-data-model
-- §3.37): a planning run counts each open receipt from the day it is
-- due and covers a requirement only with the stock and the receipts due
-- on or before its day, so a receipt due later is left on order while the
-- run proposes for the earlier need. A run line reports such receipts:
-- receipts_late, what of its receipts is due after the first day the
-- stock and the receipts due by then do not cover the demand, which a
-- buyer could bring forward to it. A line that reports any has a
-- shortage (the uncovered demand is one) and reports no more than its
-- receipts. Null when none is late, and on every line of a server
-- before.
--
-- Expand only (06 §6.4): a nullable column the release before neither
-- writes nor reads. During a rolling upgrade a worker of that release
-- counts every receipt from the run's day, as it always did, and writes
-- no receipts_late; the next run of the new release dates them.
ALTER TABLE mrp.run_line
  ADD COLUMN receipts_late numeric(20,6),
  ADD CONSTRAINT run_line_receipts_late CHECK (receipts_late IS NULL OR receipts_late > 0 AND receipts_late <= receipts AND shortage > 0);
