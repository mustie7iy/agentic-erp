# Canadian pack: the GST/HST of a customer's payment difference written off, pending the tax adviser (V012)

`2026.15` is `2026.14` plus `tax_settings.payment_differences`: what a
customer's incoming payment leaves unpaid and the reason given writes off
reduces the tax collectible, or not, by the kind of the reason (ADR-0063
As built V012). The rule is the product owner's decision of 2026-12-21,
on the coordinator's recommendation; the sections it rests on were cited
from memory and were **not read** for this version, but for the cash
discount, which the tax specialist confirmed on 2026-11-21. 2026.15
carries no `sign_off`: production refuses to apply it, and 2026.13 stays
the latest signed-off version.

| Point | As built | Source | Status |
|---|---|---|---|
| A cash discount the customer takes within its terms (reason of kind `cash_discount`) | `none`: no GST/HST adjustment; written off without tax, as the terms-based cash discount is refused in Canada | Excise Tax Act s. 161 | confirmed by the tax specialist, 2026-11-21 |
| A price reduced after the invoice (reason of kind `price_reduction`) | `credit_memo`: a credit note (a customer credit memo naming the invoice) credits the invoice by the amount, each item's share of its GST/HST (and QST/PST where the code levies it) given back, so the return reports the reduced tax | Excise Tax Act s. 232, cited from memory | to be confirmed by the tax adviser |
| A difference let go within the tolerance (reason of kind `tolerance`) | `none` | the product owner's decision | to be confirmed by the tax adviser |
| A bad debt written off (reason of kind `bad_debt`) | `none`; no bad debt relief (s. 231) is built | Excise Tax Act s. 231, cited from memory | to be confirmed by the tax adviser; relief not built |

Questions for the tax adviser:

1. Is a price reduction taken by the customer as a short payment, which
   the supplier accepts, correctly adjusted by a credit note under s. 232,
   dated the day it is accepted, and does the same hold for the QST and a
   provincial sales tax the invoice levied?
2. Is a small difference let go (within the tolerance) rightly no
   adjustment?
