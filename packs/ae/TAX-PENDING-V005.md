# UAE pack: customer down payments pending the tax specialist (V005)

`2026.11` is `2026.10` plus customer down payments: account 2400 *Down
payments received from customers* as `customer_down_payment`, the number
range `customer_down_payment` (AD) and `tax_settings.down_payments`. The
rule is tax content, so 2026.11 carries no `sign_off` and production refuses
to apply it until the tax specialist confirms what this file lists; the
confirmation is a later version carrying `sign_off`: the newest UAE
version then (2026.12 adds V493's retention period, which waits for a
legal specialist: LEGAL-PENDING-V493.md), or with what the specialist
corrects.

What the ERP does, and the text it rests on (read 2026-12-03 in the
Ministry of Finance's consolidation of the Decree-Law, an unofficial
translation, and the FTA's consolidation of the Executive Regulation):

| Point | As built | Source | Status |
|---|---|---|---|
| An advance bears VAT when received | `tax_at_receipt: true`: every down payment names an output tax code; its VAT is posted on the receipt's date | Decree-Law Art. 25 clause 7 (date of supply: the earlier of receipt of payment and issue of the tax invoice), Art. 26(1)(c); Executive Regulation Art. 19 (tax due to the extent of the payment) | primary text |
| No deposit exception | none built: the texts name none | (absence in Art. 25-26 and ER Art. 19) | to confirm |
| The VAT an advance includes | amount × rate / (100 + rate), half away from zero, to the fils | Decree-Law Art. 34(1) (value is the consideration less the tax); Executive Regulation Art. 61 (nearest fils) | the formula is derived, not stated |
| The return | the advance's VAT and value in Box 1a-1g by the emirate given | FTA VAT Returns User Guide (Aug 2021), Box 1: "deposits received as part payment" | guide, not law |
| The final invoice | the advance's VAT is taken back by the clearing, in the clearing's period, so the return shows the VAT once | Executive Regulation Art. 19 (the remainder is due at the later date) | how the tax invoice presents it is not confirmed |
| A part of the advance cleared | the VAT taken back is the VAT left × the part / the gross left, half away from zero; the last part takes all the VAT left, so the parts add up | (none: an apportionment the ERP chose) | to confirm |
| A tax invoice for the advance within 14 days | not built: no document is issued for the advance | Decree-Law Art. 65, 67(1); Executive Regulation Art. 59(13) | whether the duty attaches to an advance is inference |
