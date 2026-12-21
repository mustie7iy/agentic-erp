# UAE pack: purchase lines without a tax code in the FTA VAT Audit File pending the tax adviser (A013)

`2026.15` is `2026.14` plus `tax_settings.audit_file.untaxed_purchases`:
a supplier document's line that names no tax code (bank charges, rent,
a fee posted without VAT) no longer refuses the whole audit file (FAF).
The audit file's specification names no treatment for such a line, so
the pack names one (`list` under `NT`, built; `omit` and `list` under
`OS`, the other readings, are the setting's other values) and the file
is produced with it, the line marked by its code. It is a reading of the
specification, not a rule the specification states, so 2026.15 carries no
`sign_off` and production refuses to apply it until the tax adviser
confirms what this file lists; the confirmation is a later version
carrying `sign_off`, or with what the adviser corrects. 2026.10 stays the
latest signed-off version and the one the pilot uses; nothing makes
2026.15 a default, and on 2026.10 to 2026.14 nothing changes: such a line
still refuses the file (`tax.audit_file_tax_code_unmapped`).

Source, read on 2026-12-20: Federal Tax Authority, *Requirements Document
for Tax Accounting Software* (October 2017; FAF version FAFv1.0.0),
tax.gov.ae/DataFolder/Files/Pdf/requirement-document-for-tax-accounting-software.pdf
(SHA-256 6794d03272860fd639f8ac73fbd7425af6ef8c916b52d51f232ccee5e3259905;
pages of this copy). ADR-0061 As built A003 cites the product owner's
copy of 2026-11-30 (SHA-256 7b6ef0a4…99d2), another file, whose pages may
differ.

What the specification says, and does not:

- Appendix 3 (pp. 20-25) classifies supplies into six types and
  purchases into three: standard-rated SR, reverse charge RC and
  amendments IA (pp. 24-25). Each code is given as an "Example of tax
  code". Nothing is given for a purchase that bears no VAT.
- Appendix 5, Purchase Listing Table (p. 29): "one row, or multiple rows", each with LineNo, the "Number of Invoice Line", read as one row per line;
  TaxCode is String[2], its default "Refer to Appendix 2" (Appendix 2 is
  the excise data elements: a cross-reference that names no code).
- The table's footer (p. 30): PurchaseTotalAED, VATTotalAED and
  TransactionCountTotal are the sums and count over "this table": every
  row listed counts.
- The notes (p. 34): "For data of type String, the default value will be
  an empty string".
- Nothing says whether a purchase that bears no VAT is listed or left out.

| Point | As built | Source | Status |
|---|---|---|---|
| A purchase line without a tax code is in the audit file | listed (`treatment: list`), one row as any line, its value in AED as posted, VAT 0.00, counted in PurchaseTotalAED and TransactionCountTotal; the listing then adds up to the expense and input VAT accounts of the file's own general ledger table | Appendix 5 p. 29 (LineNo per row, read as one row per line), p. 30 (totals over the table) | reading: the specification does not say; `omit` (left out of the listing and its totals) is the setting's other value |
| Its code | `NT`, "no VAT charged: a purchase line posted without a tax code", the product's own code, described in the contract (`generateTaxAuditFile`), as the audit file did for `OS` (A003) | Appendix 3 pp. 20-25 (codes as examples); ADR-0061 As built A003 | reading; `OS` (out of scope) is a third value: such lines are often exempt (residential rent, some bank charges) rather than out of scope, so `OS` is not built |
| A supply line without a tax code | still refuses the file | (none: the reading is of purchases) | unchanged |
| A document in another currency with such a line, listed | still refuses (`tax.audit_file_aed_unknown`): its AED value is in no tax item of its entry | (the ERP's data) | gap, decided by default; omitted, it does not refuse |

Questions for the tax adviser:

1. Is a purchase line posted without VAT (bank charges, rent) listed in the FAF's Purchase Listing Table under a code of the product's own (`NT`, built), under `OS`, with an empty TaxCode, or left out of the file (`omit`)?
2. Which copy of the Requirements Document is current: the FTA's of 2026-12-20 (SHA-256 6794d032…, codes given as "Example of tax code" only) or the product owner's of 2026-11-30 (7b6ef0a4…, which ADR-0061 A003 quotes as allowing a vendor's own code when described)?
3. If listed, is it right that it counts in PurchaseTotalAED and TransactionCountTotal, so the listing adds up to the books?
