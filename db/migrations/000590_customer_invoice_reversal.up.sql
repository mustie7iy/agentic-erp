-- A customer invoice reversed (V001; ADR-0063 As built V001; 03-data-model
-- §3.26): a posted invoice a person entered is reversed as a credit memo
-- or debit memo is (T75k, migration 000381), once, naming the ledger's
-- reversal of its entry, the date and the reason. An invoice another
-- context entered from its own document (sales' billing document, an
-- intercompany billing) is still corrected there, and only a dunning
-- notice's debit memo among sourced documents is reversed (T76i,
-- migration 000401). The columns, the grant and the trigger admitting
-- posted -> reversed are 000381's and do not change.
--
-- Expand only (06 §6.4): one check widened, added NOT VALID so it reads no
-- row under the lock (every row satisfies it: it admits more than the
-- check it replaces), which 000591 validates. The previous version never
-- reverses an invoice.
ALTER TABLE receivables.customer_invoice
  DROP CONSTRAINT customer_invoice_reversed,
  ADD CONSTRAINT customer_invoice_reversed CHECK (
    (status = 'reversed') = (reversal_entry_id IS NOT NULL)
    AND (reversal_entry_id IS NULL) = (reversal_entry_year IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_date IS NULL)
    AND (reversal_entry_id IS NULL) = (reversal_reason IS NULL)
    AND (reversal_reason IS NULL OR (length(reversal_reason) BETWEEN 1 AND 200 AND btrim(reversal_reason) <> ''))
    AND (status <> 'reversed' OR ((source_document_id IS NULL OR kind = 'debit_memo') AND reversal_date >= posting_date))) NOT VALID;
