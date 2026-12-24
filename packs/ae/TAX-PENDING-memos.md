# UAE VAT on sales credit and debit memo requests: pending the tax adviser

Pack: `ae/2026.18` (`tax.yaml`, `tax_settings.memos`). Unsigned: the product owner's direction of
2026-12-23, several points marked by him as his own reading, to be confirmed by the tax adviser. No legal
text was read for these rules and none is cited; the pack carries no new source. ADR-0067 As built V307b,
V303b and V302b say what the ERP does with them.

| # | Point (product owner, 2026-12-23) | What the ERP does | Setting |
|---|---|---|---|
| 1 | Cancelling a posted credit raises output tax again: a new tax invoice, reported in the period of the cancellation | Cancelling a credit memo request whose credit memo bore tax and was issued or reported posts an additional tax invoice (a customer debit memo, document type DD) naming the credit memo, the credit's items and tax one for one, dated on the cancellation | `memos` present |
| 1a | Already issued: never delete or edit the credit; tax invoice at the credit's original rate | The credit memo stays posted and unchanged; the tax invoice gives back exactly the tax it bore. "Issued" = a valid e-invoice was rendered for it, or the canceller says it was given to the customer (`issued_to_customer`). "Reported" = a tax return prepared, approved or filed claims its tax | - |
| 1b | Never issued nor reported: an internal reversal with an audit trail | The credit memo is reversed (V307) with its audit record | - |
| 1c | No VAT on the credit: reverse it without a tax document | Reversed | - |
| 2 | A goodwill credit without an invoice has no VAT effect | A request without a billing document posts a credit memo without tax to the goodwill expense account (key `goodwill_expense`) | `price_reduction: mandatory` |
| 2a | Exception: a reduction of the price of an identified taxable supply names the invoice and is a tax credit note within 14 days of the event | A request naming a billing document is a tax credit note; one posted more than 14 days after its event date is posted with a warning, never refused | `credit_note_days: 14` |
| 3a | A debit's rate: the original supply's date for an increase or undercharge on an earlier supply; a new supply its own date; the return period is the period the increase is identified | A debit memo request naming its billing document records `original_supply_date` (the billing document's date) and takes its rate on it (`tax_rate_date`); one naming none is a new supply on its own date; `tax_reporting_period` is the posting date's period | `increase_rate_date: original_supply` |
| 3b | A debit adding VAT is an additional tax invoice referencing the original, an e-invoice where in scope; none for a debit without VAT; aim for 14 days | A posted debit memo naming the invoice it corrects renders as a PINT AE tax invoice (380) citing it (IBT-025); without tax no tax document; the 14-day warning as in 2a | `additional_document: tax_invoice` |
| 4 | Agent rule: tax down, tax credit note; up, tax invoice; unchanged, non-tax memo; always linked; unlinked adjustments to manual review | No agent creates, posts or cancels a memo (every memo operation is `x-agent: false`); the collections agent's Never list names them | - |

## Recorded only, not enforced

- E-invoicing mandatory dates (product owner's reading of the guidelines): revenue of AED 50M or more from
  1 January 2027; under AED 50M from 1 July 2027; government entities from 1 October 2027. The ERP has no
  in-scope date; rendering stays a person's action.
- B2C sales (to individuals not acting in business) fall outside e-invoicing; normal VAT invoice rules
  still apply. The ERP does not tell B2C from B2B for this.
- A purely financial debit without VAT (a compensatory penalty) may need a commercial e-invoice: not
  decided.

## Questions for the tax adviser

1. Is the tax invoice for a cancelled credit reported in the period of the cancellation, at the credit's
   rate, when the rate changed in between? (The ledger refuses a tax amount off the rate on its date, so
   such a cancellation is refused today.)
2. Is a credit note given to the customer outside the e-invoicing system "issued" for point 1?
3. Is a debit memo request's own cancellation (an additional tax invoice already issued) a tax credit note?
   Today it is reversed as V307 built it.
