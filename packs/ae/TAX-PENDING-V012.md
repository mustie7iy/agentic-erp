# UAE pack: the VAT of a customer's payment difference written off, pending the tax adviser (V012)

`2026.16` is `2026.15` plus `tax_settings.payment_differences`: what a
customer's incoming payment leaves unpaid and the reason given writes off
reduces the output tax, or not, by the kind of the reason (ADR-0063 As
built V012). The rule is the product owner's decision of 2026-12-21
("approved ... proceed with all seven recommendations"), on the
coordinator's recommendation; the articles it rests on were cited from
memory and were **not read** for this version. Every point below is to be
confirmed by the tax adviser, so 2026.16 carries no `sign_off`: production
refuses to apply it, and 2026.10 stays the latest signed-off version.

| Point | As built | Source | Status |
|---|---|---|---|
| A cash discount the customer takes within its terms, written off with a reason of kind `cash_discount` | `credit_memo`: a tax credit note (a customer credit memo naming the invoice) credits the invoice by the amount, each item's share of its VAT given back in its emirate, so the VAT 201 reports the reduced tax | Federal Decree-Law No. 8 of 2017 Art. 61 and 62 (adjustment of output tax; tax credit notes), cited from memory | to be confirmed by the tax adviser |
| A price reduced after the invoice, written off with a reason of kind `price_reduction` | `credit_memo`, as above | Art. 61 and 62, cited from memory | to be confirmed by the tax adviser |
| A difference let go within the payment tolerance, or written off with a reason of kind `tolerance` | `none`: no tax reduction; the output tax stays as invoiced | the product owner's decision (no change of the consideration agreed) | to be confirmed by the tax adviser |
| A bad debt written off (reason of kind `bad_debt`, or a dispute case's write-off) | `none` at the write-off; the output tax is recovered by bad debt relief, its own step with its own conditions (ADR-0049 As built batch 90) | Art. 64, cited from memory | to be confirmed by the tax adviser |
| The terms-based cash discount (`items[].cash_discount`, the product owner's answer of 2026-11-22) | unchanged: the clearing entry reduces the output tax by its share, **no** tax credit note | the product owner, 2026-11-22 | open question: the decision of 2026-12-21 says a UAE cash discount reduces the tax by a tax credit note; whether the terms-based discount should issue one too is asked of the product owner, not built |

What the credit memo is: the invoice's items credited in proportion to
their gross amounts, each with its tax code, emirate and the share of the
VAT it bore (the rule a dispute case's credit memo follows), its net on the
reason's account; it is dated the payment's posting date and sent as the
UAE e-invoice of a tax credit note as every customer credit memo is.

Questions for the tax adviser:

1. Does a cash discount the customer takes within the payment terms, not
   stated on the tax invoice, reduce the output tax only through a tax
   credit note (Art. 61, 62), or may the supplier reduce it in its return
   without one (as the terms-based cash discount does since 2026-11-22)?
2. Is a price reduction agreed after the invoice and taken by the customer
   as a short payment correctly a tax credit note dated the day it is
   accepted (the payment's posting date)?
3. Is a small difference let go (within the tolerance) rightly no
   adjustment of the output tax?
