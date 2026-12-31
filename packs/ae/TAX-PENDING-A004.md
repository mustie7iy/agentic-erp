# UAE pack: the output reverse-charge code pending the tax adviser (A004)

`2026.13` is `2026.12` plus `DRS`, the supplier's output tax code of a supply
under the domestic reverse charge. It is a tax rule, so 2026.13 carries no
`sign_off` and production refuses to apply it until the tax adviser confirms
what this file lists; the confirmation is a later version carrying
`sign_off` (the newest UAE version then, which also holds 2026.11's and
2026.12's pending content), or with what the adviser corrects. 2026.10 stays
the latest signed-off version and the one the pilot uses; nothing makes
2026.13 a default (a pack is applied only by naming its version). A tenant
cannot add DRS, or any output reverse-charge code, to a UAE company by a
governed change either until the version the company adopted carries one
and is signed off (product owner, 2026-12-06; ADR-0049 As built A012).

Sources, each read on 2026-12-05 in the publication named (the English texts
are the Ministry of Finance's and the FTA's unofficial translations; the
Arabic text in the Official Gazette governs; uaelegislation.gov.ae refused
automated reading):

- Federal Decree-Law No. 8 of 2017 and its amendments, FTA consolidation of
  28 Nov 2025: Art. 48(3), (4), (5)-(6), (8).
- Executive Regulation, Cabinet Decision No. 52 of 2017 and its amendments,
  MoF consolidation of Oct 2026: Art. 59(1)(l), Art. 59(5).
- Cabinet Decision No. 91 of 2023 (electronic devices; in force 30 Oct
  2023), No. 127 of 2024 (precious metals and stones; from 26 Feb 2025,
  repealing No. 25 of 2018), No. 153 of 2025 (metal scrap; from 14 Jan
  2026): Art. 2 of each.
- FTA public clarifications VATP034 (electronic devices, 6 Oct 2023) pp. 5-8,
  VATP043 (precious metals and stones, 1 May 2025) pp. 5-8, VATP047 (metal
  scrap, Oct 2026) pp. 4-7; FTA VAT Returns User Guide (Aug 2021) pp. 14-15,
  22; FTA Requirements Document for Tax Accounting Software (Oct 2017).
- OpenPeppol PINT AE Billing 1.0.4 (PDK 1.4.4): rules IBR-006-AE,
  IBR-166-AE, IBR-174-AE, IBR-103-AE, ALIGNED-IBRP-AE-01-AE, -05-AE,
  -08-AE, -09-AE, IBR-162-AE; code lists AE-GoodsType and ICD (0160 GTIN);
  BIS §3.2.1, §4.3.1.

| Point | As built | Source | Status |
|---|---|---|---|
| The supplier charges no VAT | `DRS`: output, kind `reverse_charge`, category AE, one component `vat` at 0% on 2300; it posts no tax | Art. 48(3)(a); CD 91/2023, 127/2024, 153/2025 Art. 2(1)(a): the supplier "shall not be responsible for accounting for Tax" | primary text |
| The recipient must be a registrant | posting refused (`receivables.reverse_charge_recipient_unregistered`) unless the customer holds a UAE TRN (a tax identifier of scheme `AE_VAT_TRN`, the buyer's TRN the e-invoice names) | Art. 48(3), 48(4)(b); each decision's Art. 2 | primary text; the ERP checks only that a number is held, not that the FTA's TRN check passed (VATP034 p. 8, VATP043 p. 5) |
| The recipient's written declarations (intent to resell or use in production, and registration) before the date of supply | not held: the person who chooses `DRS` confirms them outside the ERP | Art. 48(4)(a)-(b); each decision's Art. 2 | not built; for the adviser and the product owner |
| The VAT 201 | `DRS` is on no box: returns.yaml is 2026.12's (2026.10's) unchanged | VATP047 p. 4 (scrap): the supplier "must not report such supplies and the related VAT in its Tax Return"; VATP034 p. 5: "shall not report any Due Tax" | primary guidance for scrap; inferred for the others |
| The FTA Audit File | `DRS` lines carry Appendix 3 code `RC` | Requirements Document for Tax Accounting Software, Appendix 3 (as the ERP's audit file reads p. 21) | the appendix describes RC as "import of goods and services by registered recipient"; to confirm |
| The tax invoice's statement | the e-invoice's AE subtotal states that the recipient is required to account for the tax under Art. 48 (IBT-120) | Exec. Reg. Art. 59(1)(l); CD 153/2025 Art. 2(3)(b)(3) (an explicit statement) | primary text; the wording is the ERP's |
| No simplified invoice | a reverse-charge item is always on a full tax invoice (380/381) | Exec. Reg. Art. 59(5) | primary text |
| The e-invoice's goods type (BTAE-09) | entered on the invoice item from AE-GoodsType: DL8.48.3.1-3 (Art. 48(3)), DL8.48.8.1 gold and diamonds, DL8.48.8.2 electronic devices | PINT AE 1.0.4 AE-GoodsType, IBR-006-AE, IBR-166-AE | the list names no code for metal scrap or for silver, platinum, palladium and the other precious stones of CD 127/2024 |
| The item identifier (IBT-157) | the item's GTIN (scheme 0160), GS1 check digit checked | IBR-174-AE; ICD list | primary rule; a supply without a GTIN (scrap, oil) cannot be sent |
| An advance (down payment) for such a supply | refused: a customer down payment under a reverse-charge supply code is refused at entry (`receivables.down_payment_reverse_charge`), so no advance is taxed or untaxed under it (batch 113F's integration, decided by default; V005 taxes an advance at receipt under another code, TAX-PENDING-V005.md) | Art. 25(7) and Exec. Reg. Art. 19 (date of supply of an advance); Art. 48(3) | not built; for the adviser |
| The line's VAT rate | 0, as DRS charges none | ALIGNED-IBRP-AE-05-AE (a rate is stated); BIS §4.3.1's example (AE at 0%) | to confirm |

Questions for the tax adviser:

1. Is a domestic reverse-charge supply reported nowhere in the supplier's VAT 201 for electronic devices, precious metals and stones and hydrocarbons as VATP047 says for scrap, or in box 1 with no VAT?
2. Which Appendix 3 code does the FTA Audit File want for such a supply (RC, or another)?
3. Should the e-invoice line state 0% or 5% for category AE?
4. Which goods type code (BTAE-09) is used for metal scrap and for the precious metals and stones CD 127/2024 adds beyond gold and diamonds, which AE-GoodsType does not list?
5. What may the IBT-157 identifier be for goods without a GTIN (scrap, crude oil, gas)?
6. Must the ERP hold the recipient's two written declarations (per supply or standing) and the evidence of the FTA TRN check before it posts?
7. Which reference does the Art. 59(1)(l) statement cite: Art. 48(3) for hydrocarbons and Art. 48(8) with the Cabinet Decision for the others?
8. Should hydrocarbons the FTA's 2021 guide lists as zero-rated (crude oil, natural gas: box 4) stay on Z0, with DRS only for refined oil, processed gas and pure hydrocarbons?
9. Does joint liability (Art. 48(5)-(6)) apply under the Cabinet Decisions, which are silent on it?
10. When a registered customer pays an advance for a domestic reverse-charge supply, does the supplier account for no VAT at receipt (the recipient accounting for it on the advance, Art. 25(7) with Art. 48(3)), and may the ERP then accept the down payment under DRS once the customer's UAE TRN is checked as on the invoice? Until answered, such a down payment is refused.
