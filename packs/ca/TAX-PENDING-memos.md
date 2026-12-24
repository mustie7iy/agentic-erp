# GST/HST on sales credit and debit memo requests: pending the tax adviser

Pack: `ca/2026.15` (`tax.yaml`, `tax_settings.memos`). Unsigned: the product owner's direction of
2026-12-23 (federal GST/HST, supplier side), several points marked by him as his own reading, to be
confirmed by the tax adviser. No legal text was read for these rules and none is cited; the pack carries no
new source. ADR-0067 As built V307b, V303b and V302b say what the ERP does with them. In Canadian documents
and wording the supplier's document for a price increase is an "additional invoice", never a "debit note"
(under GST/HST the recipient issues a debit note).

| # | Point (product owner, 2026-12-23) | What the ERP does | Setting |
|---|---|---|---|
| B1 | Cancelling a posted credit: re-bill with an invoice linked to the credit, the credit note kept, tax at the original rate | Cancelling a credit memo request whose credit memo bore tax and was issued or reported posts an additional invoice (a customer debit memo, document type DD) naming the credit memo, the credit's items and tax one for one. "Issued" = the canceller says it was given to the customer (`issued_to_customer`); "reported" = a GST/HST return prepared, approved or filed claims its tax | `memos` present |
| B1a | Never issued: an internal reversal | The credit memo is reversed (V307) with its audit record | - |
| B2 | A goodwill credit without an invoice has no GST/HST effect | A request without a billing document posts a credit memo without tax to the goodwill expense account (key `goodwill_expense`) | - |
| B2a | Linked to an invoice: adjusting the tax is the supplier's choice ("credit with tax / without tax") | A request naming a billing document carries `credit_tax`: `with_tax` credits the tax share, `without_tax` credits the net amount alone; the default for an unlinked goodwill credit is without tax | `price_reduction: optional` |
| B2b | A credit note follows within a reasonable time | No day count and no warning (the pack sets none) | no `credit_note_days` |
| B3a | Credit or price reduction, and tax undercharged: the original supply's rate; price increase: the rate when the extra amount is paid or due, whichever is earlier | Credits take the credited invoice's tax as before; a debit memo request records `original_supply_date` (the billing document's date) and takes its rate on its own document date (`tax_rate_date`), the earlier of paid and due, since its due date is never before it and payment is unknown when it posts | `increase_rate_date: paid_or_due` |
| B3b | An invoice showing the GST/HST, not an e-invoice | A posted debit memo is an additional invoice; no e-invoice is rendered for a Canadian company | `additional_document: additional_invoice` |
| B4 | Quebec's QST and the provincial sales taxes of British Columbia, Saskatchewan and Manitoba: not applied automatically | Where the rules would decide the tax (cancelling a credit note issued or reported, a linked debit, a credit without tax), a request taxed in CA-QC, CA-BC, CA-SK or CA-MB (by an item's jurisdiction or a component of its code) is refused for a person to handle by hand (409 `sales.memo_tax_manual_review`); one never issued nor reported is still reversed, as before | `manual_review` |
| B5 | Place of supply decides the province's rate | The existing tax determination, unchanged | - |

## Recorded only, not enforced

- Time limits: two years for tax charged in excess, or four years from the end of the reporting period in
  which the price was reduced. The ERP neither warns nor refuses on them.
- Federal government customers may have their own invoicing requirements.
- A recipient's debit note (the customer reducing its input tax credits) is not handled.

## Questions for the tax adviser

1. Is a debit's document date the right reading of "paid or due, whichever is earlier" when the invoice is
   paid in advance of its date?
2. A credit issued by mistake: restore tax at the original rate in every case (his reading)?
3. Is a debit memo request's own cancellation (an additional invoice already issued) a credit note? Today
   it is reversed as V307 built it.
