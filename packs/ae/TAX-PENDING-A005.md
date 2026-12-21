# UAE pack: the tax invoice of a customer's advance pending the tax adviser (A005)

`2026.14` is `2026.13` plus `tax_settings.down_payments.tax_invoice`: an
advance taxed when received (2026.11's rule, TAX-PENDING-V005.md) is issued
a tax invoice, and the final invoice shows the advances cleared against it
as `final_invoice` says (`balance`, built; `paid_amount`, the other
reading). The rule is tax content, so 2026.14 carries no `sign_off` and
production refuses to apply it until the tax adviser confirms what this
file lists; the confirmation is a later version carrying `sign_off` (the
newest UAE version then, which also holds 2026.11's to 2026.13's pending
content), or with what the adviser corrects. 2026.10 stays the latest
signed-off version and the one the pilot uses; nothing makes 2026.14 a
default (a pack is applied only by naming its version), and on 2026.11 to
2026.13 nothing changes: no tax invoice is issued for an advance and the
final invoice states the whole supply, as before.

Sources, each read on 2026-12-20 in the publication named (the English
texts of the law are the Ministry of Finance's and the FTA's unofficial
translations; the Arabic text in the Official Gazette governs):

- Federal Decree-Law No. 8 of 2017 and its amendments, FTA consolidation of
  28 Nov 2025: Art. 25(7), 65(1), 65(5), 67(1)-(2).
- Executive Regulation, Cabinet Decision No. 52 of 2017 and its amendments,
  MoF consolidation of Oct 2026: Art. 19, Art. 59(1), 59(13), 59(16).
- UAE Ministry of Finance, UAE Electronic Invoicing Guidelines, Version 2.1,
  25 Nov 2026 (mof.gov.ae/wp-content/uploads/2026/10/UAE-Electronic-Invoicing-Guidelines_En.pdf):
  §12.2 items 9-10 and its example on p. 34 (paid amount); Appendix 5
  §17.1 and §17.1.1 (pp. 51-53). Version 1.1 of 1 June 2026 says the same
  in §12.2 and §17.1 and has no §17.1.1.

| Point | As built | Source | Status |
|---|---|---|---|
| A tax invoice is due for an advance | a received down payment taxed at receipt is rendered as a PINT AE tax invoice (380; a commercial invoice 480 for an advance under an exempt or out-of-scope code, as for any document of such lines only) on request (`createOutgoingEInvoice` with the down payment's id), refused while the company's rule names no tax invoice | Decree-Law Art. 25(7) (date of supply: the earliest of, among others, "the date of receipt of payment"), Art. 65(1) (a registrant making a taxable supply issues a tax invoice), Art. 67(1); MoF Guidelines v2.1 §17.1: "a tax invoice must be issued at the time of receipt" | primary text (law and Ministry guidance) |
| When: the 14 days | the tax invoice is dated the receipt's posting date (the date of supply); the advance joins the e-invoice transmission worklist (`listEInvoiceTransmissionDeadlines`, kind `down_payment`) with every e-invoice's deadline, 14 business days of the company after that date (ADR-0061 As built E3) | Decree-Law Art. 67(1) and Exec. Reg. Art. 59(13): "within 14 (fourteen) days from the date of the supply provided for in Article 25 or 26"; Guidelines §17.1: "at the time of receipt" | the law's 14 days are calendar days, the worklist's business days (E3's rule for e-invoices): to confirm which governs an e-invoiced advance |
| What the advance's tax invoice shows | one line, the advance's amount net of tax under its tax code and rate, its VAT, the gross as payable (the Guidelines' example ADV-001: payable 1,050.00, no paid amount); its number the down payment's (AD range), unique in the company | Guidelines §17.1 example (pp. 51-52); Exec. Reg. Art. 59(1)(d) ("a sequential Tax Invoice number or a unique number") | the example is the Ministry's; the AD number as the tax invoice's number is the ERP's choice, to confirm |
| What the final invoice shows (built: `balance`) | the final e-invoice states only what the advances cleared against the invoice left: each line of the advance's tax code reduced by its share of the cleared base and VAT (shared by the lines' net amounts), the totals and VAT breakdown likewise, no paid amount, and each advance's tax invoice cited (IBG-03: number and date) | Guidelines §17.1: "it should cover only the remaining balance amount, and not the full value", "cbc:PrepaidAmount field may be left blank", a reference under IBT-25 and IBT-26; §17.1.1: "the final eInvoice shall reflect only the outstanding amount after deduction of the previously invoiced advance payment", allocated to the lines it relates to, "reasonable, consistently applied", "shall not alter the applicable VAT treatment" | Ministry guidance; the allocation by net amount within the advance's tax code is the ERP's reasonable rule, to confirm |
| The other reading (`paid_amount`) | the whole supply on the final e-invoice, the advances cleared as its paid amount (IBT-113), the payable amount the gross less it, the advances' tax invoices cited | Guidelines §12.2 item 9: "the adjustment amounts for these advance payments should be included in the 'Paid Amount' field", item 10, and the example on p. 34 | the Guidelines say both; v2.1's Appendix 5 is the later, more specific text, so `balance` is built |
| An advance on a tax code no line of the final invoice has | the final e-invoice is invalid (`einvoicing.pint_ae.advance`), as the advance cannot be allocated without changing a line's VAT treatment | Guidelines §17.1.1 (the allocation "shall not alter the applicable VAT treatment") | inference |
| An advance cleared after the final e-invoice is rendered | refused, and so is reversing a clearing then (409 `receivables.einvoice_final`): the e-invoice is final and states what was cleared when rendered | (none: the ERP's guard so the e-invoice, the ledger and the return agree) | the ERP's rule; a correction after it needs a tax credit note, not built |
| A received advance reversed after its tax invoice | not refused; no tax credit note is issued for it | Exec. Reg. Art. 60; Decree-Law Art. 62 | gap: for the adviser (a credit note 381 citing the advance's tax invoice) |
| An advance not in AED | its tax invoice states its VAT in AED from the receipt's posting (IBT-111, BTAE-08, BTAE-04 at the receipt's rate); the final invoice's VAT in AED is reduced by the cleared advances' VAT in AED as their clearings posted it (at the advance's booked rate) | Decree-Law Art. 69; Exec. Reg. Art. 59(1)(k) | inference |
| A zero-rated or exempt advance | rendered as for a standard-rated one, its category's line and no VAT | Exec. Reg. Art. 59(3) (a wholly zero-rated supply may need no tax invoice) | to confirm whether one is issued at all |

Questions for the tax adviser:

1. Is a tax invoice due for every advance taxed when received (Art. 25(7) with Art. 67(1)), as the MoF Guidelines v2.1 §17.1 say, and is the down payment's own number (AD…) acceptable as its unique number?
2. Which deadline governs an e-invoiced advance: the law's 14 calendar days from the receipt (Art. 67(1), Exec. Reg. Art. 59(13)) or the e-invoicing system's transmission deadline the worklist uses (14 business days)?
3. Final invoice after an advance: only the remaining balance, its lines reduced (Guidelines Appendix 5 §17.1-§17.1.1; built), or the whole supply with the advance as the paid amount IBT-113 (§12.2 item 9; the setting's `paid_amount`)?
4. Where an advance relates to the whole transaction, is sharing it over the final invoice's lines of the same tax code by their net amounts an acceptable "reasonable" allocation (§17.1.1)?
5. Does a received advance reversed after its tax invoice need a tax credit note (381) citing it, and with which BTAE-03 reason?
6. Does a wholly zero-rated advance need a tax invoice (Exec. Reg. Art. 59(3))?
