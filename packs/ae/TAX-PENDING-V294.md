# UAE pack: the tax date of a billing document pending the tax adviser (V294)

`2026.17` is `2026.16` (V012, itself unsigned: TAX-PENDING-V012.md) plus `tax_settings.tax_date`: a billing document's
tax date (the date of supply) is the earlier of the first goods issue or
delivery of what it bills and its billing date, the customer invoice it
posts as takes that date as its tax date (the rates applied and the VAT
return period), and a billing date more than 14 days after the supply is
warned of. The rule is the product owner's decision of 2026-12-21 and tax
content, so 2026.17 carries no `sign_off` and production refuses to apply
it until the tax adviser confirms what this file lists; 2026.10 stays the
latest signed-off version. Nothing makes 2026.17 a default: on 2026.10 to
2026.16 the billing date stays the tax date, as before.

The legal references below were given by the coordinator from memory and
were not read again for V294; Art. 67(1) and Executive Regulation Art.
59(13) were read for A005 on 2026-12-20 (TAX-PENDING-A005.md). Every one is
to be confirmed by the tax adviser.

| Point | As built | Source | Status |
|---|---|---|---|
| The tax date of a billing document | the earlier of the billing date and the first goods issue or delivery (not reversed) of the quantities it bills, taken first in, first billed per order item | Decree-Law No. 8 of 2017 Art. 25 (date of supply: the earliest of the transfer or completion, the receipt of payment and the issue of the tax invoice) | to be confirmed by the tax adviser |
| Service completion | a service's completion is its confirmed delivery (`confirmSalesDelivery`); a service billed as ordered (V287) with no delivery confirmed has none, so its tax date is the billing date | (none: what the product records) | to confirm: whether a service billed before it is completed needs another date |
| Payment received | not taken into the billing document's tax date: a payment received before the invoice is a customer advance, taxed at its own receipt (2026.11, TAX-PENDING-V005.md), and no other payment reaches a sales order before its invoice | Decree-Law Art. 25(7), Art. 26(1)(c) | to be confirmed by the tax adviser |
| The 14 days | a warning on the billing document (`tax_date_warnings`, `invoice_late`) when its billing date is more than 14 calendar days after the supply; the document is never refused | Decree-Law Art. 67(1); Executive Regulation Art. 59(13) (read for A005) | to be confirmed by the tax adviser |
| Several deliveries on one document | one tax date, the earliest supply's, for the whole document | (none: one tax date per document, as the ledger keeps one per entry) | inference: to confirm, or bill each delivery apart |
| A tax date in a period whose VAT return is filed | the invoice's tax is that period's late item, for its amendment or the next return (ADR-0049 P7), as any invoice's | ADR-0049 P7 | to be confirmed by the tax adviser |
| The e-invoice | its lines' categories and rates are the tax date's; the tax point date (PINT AE IBT-007) is not stated | (none) | gap: whether IBT-007 must be sent when the tax date differs from the issue date |

Questions for the tax adviser:

1. Is a billing document's date of supply the earlier of the first goods issue or delivery and the invoice date (Art. 25), one date for the whole document?
2. Is the 14-day limit of Art. 67(1) counted in calendar days from that date, and is a warning (not a refusal) the right treatment of a late invoice?
3. A service billed before its completion: is the invoice date its date of supply?
4. Must the e-invoice state the tax point date (IBT-007) when it differs from the issue date?
5. Payment received: a payment on account received before the invoice and not recorded as an advance (the customer's payment cleared later against the invoice) is not taken into the date of supply. Must it be, and from which record of the payment?
6. A foreign-currency invoice: is its VAT converted to AED at the rate of the date of supply or of the posting date? It is converted at the posting date's rate now.
