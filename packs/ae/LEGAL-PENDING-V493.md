# UAE pack 2026.12: retention periods waiting for the legal specialist (V493)

`2026.12/retention.yaml` suggests one retention period (ADR-0079 §2):
journal entries kept **7 years** after the end of their fiscal year.
2026.12 (2026.11 plus this file) carries no `sign_off`, so production
refuses to apply it until a legal specialist has confirmed what this file
lists and the tax specialist has confirmed 2026.11's down payment rule
(TAX-PENDING-V005.md); the confirmation is a later version carrying
`sign_off`: the newest UAE version then, or with what the specialists
correct. 2026.10 stays the latest signed-off version. A period decides
only which years an archiving run may archive; archiving deletes nothing
(ADR-0079 §5). Personal data gets no period: its deletion runs only
under a rule the tenant set.

Each fact was read in December 2026 in the Ministry of Finance's or the
FTA's English text, unless marked otherwise (uaelegislation.gov.ae
refused automated reading). Nothing is stated from memory without being
marked.

| Fact | Source | Read from the primary text |
|---|---|---|
| A Taxable Person keeps all records and documents for seven years following the end of the Tax Period they relate to, notwithstanding the Tax Procedures Law | Federal Decree-Law No. 47 of 2022 (Corporate Tax), Article 56(1) | yes, the 2022 text (MoF translation, read 2026-12-03); its later amendments were not read |
| The Tax Period is the financial year | Federal Decree-Law No. 47 of 2022, Article 57 | yes, the 2022 text |
| Records kept five years following the tax period; real estate seven years; extensions of up to four years or until a dispute is settled | Cabinet Decision No. 74 of 2023 (Executive Regulation of the Tax Procedures Law), Article 3(1)(a), (c) and 3(2) | yes |
| The Tax Procedures Law sets no period itself | Federal Decree-Law No. 28 of 2022, Article 4 | yes |
| The VAT Law sets no period; it defers to the Executive Regulation | Federal Decree-Law No. 8 of 2017, Article 78 | yes |
| VAT records kept as the Tax Procedures Law requires; real estate fifteen years after the end of the tax period | Cabinet Decision No. 52 of 2017, Article 71(1), (2) | yes (not shipped: no record kind for real estate) |
| Commercial books kept at least five years from the end of the book | Federal Decree-Law No. 50 of 2022 (Commercial Transactions), Article 29(2) | no: a commercial publisher's translation only |
| A company's accounting records kept at least five years from the end of the fiscal year | Federal Decree-Law No. 32 of 2021 (Commercial Companies), Article 26(2) | no: a free zone authority's translation only |
| Ten years for some records | Federal Law No. 18 of 1993 | no: from memory, not read; not relied on |

Questions for the specialist:

1. Is seven years (Corporate Tax Article 56(1)) the right general period
   for a company's journal entries, given that it applies
   "notwithstanding" the Tax Procedures Law's five years, and that the
   Executive Regulation's extensions (Article 3(2)) may lengthen it?
2. Was Article 56 changed by an amendment after 2022?
3. Real estate: fifteen years under the VAT Executive Regulation Article
   71(2) or seven under the Tax Procedures regulation Article 3(1)(c)?
   The pack ships no period for it.
4. Do the Commercial Transactions and Commercial Companies periods (five
   years, not confirmed) ever exceed seven?
