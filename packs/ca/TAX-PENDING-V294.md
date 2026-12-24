# Canada pack: the late invoice warning of a billing document pending the tax adviser (V294)

`2026.16` is `2026.15` (V012, itself unsigned: TAX-PENDING-V012.md) plus `tax_settings.tax_date`: a billing document's
tax date stays its billing date (the invoice date, ADR-0049 §4), and a
billing document billed after the end of the month following the month of
the first goods issue or delivery of what it bills is warned of. The rule
is the product owner's decision of 2026-12-21 and tax content, so 2026.16
carries no `sign_off` and production refuses to apply it until the tax
adviser confirms what this file lists; 2026.13 stays the latest
signed-off version.

The legal reference below was given by the coordinator from memory and was
not read for V294: it is to be confirmed by the tax adviser.

| Point | As built | Source | Status |
|---|---|---|---|
| The tax date | the billing date (the invoice date) | Excise Tax Act s. 168 (from memory) | to be confirmed by the tax adviser |
| The late invoice | a warning (`tax_date_warnings`, `invoice_late`) when the billing date is after the last day of the month following the month of the first goods issue or delivery billed; never a refusal, and the tax date is not moved | Excise Tax Act s. 168 (from memory) | to be confirmed by the tax adviser |

Questions for the tax adviser:

1. When goods are delivered and the invoice is issued after the end of the following month, does GST/HST become payable on that last day, so the tax belongs to that reporting period rather than the invoice's (s. 168)? If so, should the tax date move to that day instead of a warning only?
2. Does the same rule apply to services, and from which date?
