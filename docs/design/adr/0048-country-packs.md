# ADR-0048: Country packs

**Status:** accepted (T62, product owner 2026-10-20); amended by T61a
(tax codes with components and all dated rates)

## Context
A company in a new country needs a chart of accounts, tax codes, a holiday
calendar, number ranges and payment terms that follow that country's law
and practice before it can post. SAP ships these as country versions
(localization), maintained by SAP and copied into customizing. Keying them
by hand for every tenant repeats the same research, invites mistakes in tax
rates, and leaves no record of which legal source a setting came from.
Tenants also change what they adopt, so a later version of the country's
settings cannot simply overwrite their document.

## Decision
- **A pack is a versioned YAML bundle** under `packs/<cc>/<version>/`: a
  `pack.yaml` manifest (country, version `YYYY.N`, `valid_from`, the legal
  `sources` each setting rests on, and the tax specialist's `sign_off`) and
  `accounts.yaml` (accounts and account determination), `tax.yaml` (tax
  codes, each with effective-dated rates), `calendar.yaml` (holidays),
  `numbering.yaml` (number range templates by document type) and
  `payments.yaml` (payment terms). The bundles are embedded with `go:embed`
  in the tiny `packs` package at the module root; `internal/countrypack`
  (pure Go, importing only `config`, the shared kernel and, for return
  definitions, the platform's CEL engine `platform/rules`) loads, validates
  and applies them, as `delivery/sapconfig` generates a draft from SAP.
- **Validation** refuses a pack with a rate outside 0-100% or with more than
  three decimals, overlapping effective dates of one tax code, an account
  reference (account determination, tax code account) not in the pack's
  accounts, no sources, duplicate keys, or a directory that does not match
  the manifest. A pack without a tax specialist's sign-off loads with a
  warning: **each pack is signed off before the pilot** (pilot gate).
- **Released versions are immutable.** `packs/released.sha256` lists the
  hash of every pack directory; loading refuses a pack whose hash is missing
  or differs and a listed pack that is gone. A change is a new version. The
  packs are not signed on their own: they ship inside the signed image
  (ADR-0032).
- **Applying a pack creates an ordinary configuration change request**: the
  applier produces a draft document and notes for the reviewers, which go
  through approval tiers and simulation like any other change (03 §3.5).
- **The API** (T62d): `GET /v1/country-packs` lists the packs in the image
  (country, version, the hash they were released with, the sign-off, the
  sources and how many settings of each kind), the same for every tenant,
  paged in country and version order (`config.change.read`).
  `POST /v1/country-pack-applications` (`applyCountryPack`, `x-autonomy:
  propose` like `createChangeRequest`, so an agent that may propose a change
  may apply a pack, and `config.change.propose`) takes the pack version, the
  company, the date of application and the fiscal year, locks the active
  version, applies the pack to its document and stores the draft as a
  change request in status `draft` based on it, as `createChangeRequest`
  does (Idempotency-Key, audit `config.change_request.create` with the
  pack, no event). The notes are stored on the change request
  (`config.change_request.notes`, the `notes` of `ChangeRequest`), where
  reviewers read them; they are not updated when the proposal is edited.
  Nothing is activated: submission, evidence, approval and activation are
  the change request's, and its tier is the draft's. The company must be
  the code of a legal entity the caller has company access to (422
  `config.unknown_company` otherwise, the two alike), and that legal entity
  active (422 `config.legal_entity_not_active`, as postings refuse it); a
  pack for another country is 422 `config.pack_not_applicable`, an older
  version than the adopted one 409 `config.pack_downgrade`. **In production
  a pack without its tax specialist's sign-off is refused** (409
  `config.pack_not_signed_off`, the server's production switch that also
  refuses EBICS, product owner 2026-10-20); elsewhere it is applied with a
  note, so a pack can be tried in test and staging before it is signed off.
- **Upgrades are a three-way merge**: base = the pack version the company
  adopted (empty on first adoption), the tenant's current document, and the
  new pack version, matched by account number, tax code, number range
  key, payment term key, account determination field and holiday date. A
  change only in the pack is taken; a change only in the tenant's document
  is kept; a change in both is kept as the tenant has it, with a conflict
  note (unless both made the same change); an item the new pack removed is
  kept, with a note.
- **Provenance**: the document's `packs` section records, per company, the
  country, the pack version and the date it was applied on; the next
  upgrade reads its base from there.
- **Holidays** live in the document's `calendars` section, one calendar
  per company of the document (`calendars[company].holidays[date]`), each
  holiday a `YYYY-MM-DD` date once, with a name (T62c). Applying a pack
  merges its `calendar.yaml` into the company's calendar by date, in date
  order. Holidays post nothing but move what falls due on business days
  (due dates, payment runs), as payment terms' days do, so a change is
  operational (tier 2) and a holiday's name cosmetic (tier 1). The section
  stays in the document, which owns no table for it: other contexts read
  it from the active document with `config.Config.Holiday(company, date)`.
  Which weekdays are a company's weekend is not in the section yet; the
  first context that counts business days decides it (see Consequences).
- **Tax rates** (amended by T61a, ADR-0049 §3): `tax.yaml` holds the tax
  codes in the configuration's own schema (`config.TaxCode`): direction,
  kind, UN/CEFACT category and components (key, jurisdiction, account key,
  recoverable share, account), each with **all** its dated rates, future
  ones included. Validation is the configuration's (`config.CheckTaxCodes`)
  against the pack's accounts, and a pack's code always has components (the
  undated single-rate form is not a pack's). The applier writes the codes
  as they are, whatever the date of application, and the ledger sets up
  every rate ahead; the earlier "rate in force, later rates noted, apply
  again" behaviour is gone.
- **Returns** (T61h, ADR-0049 §11): an optional `returns.yaml` holds the
  country's tax return definitions (each return type's boxes: selections
  of tax items or expressions over earlier boxes, and the prior-period
  threshold), validated (`countrypack.Validate`, the expressions compiled
  by the CEL engine of ADR-0046) and hashed with the pack like every file;
  packs released before have none. Applying a pack writes nothing of it:
  a draft return reads the definition from the pack version the company
  adopted (`packs`). **Unreleased packs** for a demonstration or a test
  are served from a directory (`ERP_PACKS_DIR`, `Library.AddUnreleased`:
  hashed but not checked against the hash list, logged as not released, a
  released directory refused), and production refuses the setting at
  start, so it applies only released packs; the walkthrough serves a copy
  of the latest Canada pack with an illustrative return through it.
- **Scope**: tax calculation and returns are T61, e-invoicing T65 and the
  regulatory agent that proposes new pack versions T71. Steps: T62a schema,
  loader and validation; T62b apply and merge with provenance; T62c the
  `calendars` section (company → holidays); T62d the API; T62e the Canada
  pack; T62f the UAE pack.

- **The Canada pack** (`packs/ca/2026.1`, T62e) has a starter chart of
  accounts with every account determination key (and the QST receivable
  and non-recoverable PST accounts its taxes will need), number ranges for
  every document type the ERP numbers, four net payment terms and the
  Canada Labour Code's general holidays of 2026 and 2027. Its tax codes
  wait for the tax code model of ADR-0049 (T61a): the GST/HST, QST and PST
  codes and rates sourced for it are in `packs/ca/TAX-PENDING-T61a.md`,
  outside the pack directory, which holds only the pack's files. It
  carries no sign-off, so production refuses to apply it until the tax
  specialist has confirmed the tax codes once written, and the day
  observed when a holiday falls on a weekend; which provincial holidays a
  company observes is open (the pack, per country, has the federal ones). A payment term with a cash discount is left out: the
  document's payment terms are shared by its companies, and a discount
  term would require a cash discount account in each of them.
- **As built (T62g): Canada 2026.4** is the version before it, 2026.3
  (accounts, holidays, number ranges, payment terms, `cash.yaml`, the tax
  settings of `tax.yaml` and the sources, SOR/91-45 among them; batch 33
  rebased T62g's version from 2026.2 onto it) plus the ten purchase codes
  of `packs/ca/TAX-PENDING-T61a.md` in `tax.yaml`: G5 (GST), HON, HNB,
  HNL, HNS, HPE (HST), QST and PBC, PMB, PSK (provincial sales taxes), each
  input, standard, category S, one component (`gst`, `hst`, `qst`,
  `pst_bc`, `rst_mb`, `pst_sk`) with its ISO 3166-2 jurisdiction and every
  dated rate of the file, the ended ones included (`valid_to` the day before
  the next rate). Decided by default: the recovery is the file's proposal,
  GST and HST to 1300, QST to 1310, wholly recoverable; PST
  `non_deductible` with no account, so it is expensed on the purchase's own
  line (ADR-0049 §3, §6), not on 6400, which the file proposed and a
  component cannot name (6400 stays in the chart); the QST and PST rates
  start on 2026-01-01, the conservative start the file states, as their
  earlier starts were not fetched from an authority; no combined GST+PST or
  GST+QST code, as the file has none. `TestCanadaPackTaxCodes` reads the
  file's table and the pack and fails on any difference in codes, rates,
  dates, recovery (account and recoverable share) or jurisdiction (the
  province the Tax column names), and checks that every source the file cites is in the
  manifest. The earlier versions stay released as they were.
  **Sign-off is a separate step.** 2026.4 carries no `sign_off`, so
  production refuses to apply it (409 `config.pack_not_signed_off`) and
  elsewhere it applies with a note. A released version never changes, so
  the specialist's sign-off is a later version (2026.4 plus `sign_off`, or
  with what the specialist corrects), its own tracker leaf split from T62g.
  For the specialist: the recovery accounts above (proposals); PST expensed
  on the item rather than 6400; the QST and PST start dates (reported
  elsewhere, not fetched: QST 9.975% from 2013-01-01, BC PST 7% from
  2013-04-01, MB RST 7% from 2019-07-01, SK PST 6% from 2017-03-23);
  whether combined codes are wanted for purchases in BC, MB, SK and QC,
  which carry GST and a provincial tax together; the holiday items above.
- **As built (T62h): Canada 2026.5** is 2026.4 signed off. The product
  owner reported on 2026-11-02 that the tax specialist, **Musto Ibrahim**,
  approved the items put to them, signed 2026-11-02; the approval covers
  what exists as written and builds nothing new. So 2026.5's files are
  2026.4's, byte for byte, but `pack.yaml`, which gains `sign_off:
  {tax_specialist: "Musto Ibrahim", date: 2026-11-02}`, its version and its
  header comment (`TestCanadaPack2026_5`); production applies it, and
  2026.4 stays released, unsigned. Confirmed as written: the ten codes and
  their rates; the recovery accounts above (no longer proposals); PST
  expensed on the purchase's own line; the QST and PST rates from
  2026-01-01, the start the pack states (the earlier starts reported
  elsewhere were among the items confirmed but are not in the pack: a
  later version, if a document dated before 2026 needs them); no combined
  codes for purchases in BC, MB, SK and QC, as built; and 2026.3's tax
  settings (ADR-0049 §6, §8 As built). The remarks in `tax.yaml` calling
  these proposals or pending stay, as the file is 2026.4's. **Still open**,
  as questions the approval of what exists does not answer: the day
  observed when a holiday falls on a weekend (the pack lists each holiday
  on its own date) and which provincial holidays a company observes (the
  tenant adds them). **Decided by default:** nothing pins a pack version
  (the API lists every released version and a change request names the
  one it applies), so new companies take 2026.5 by being offered it as the
  newest Canada version, and companies on 2026.4 move by applying 2026.5,
  an ordinary upgrade; the walkthrough's illustrative copy of the latest
  pack drops the `sign_off`, since the specialist reviewed the released
  pack, not the walkthrough's illustrative return.
- **As built (T61j): Canada 2026.6** is 2026.5 plus `returns.yaml`, the
  GST/HST return (ADR-0049 §11 As built, T61j): every other file is
  2026.5's byte for byte and the manifest gains the CRA's instructions for
  the return as its first source and drops the `sign_off`
  (`TestCanadaPack2026_6`), so production refuses to apply it until the
  tax specialist confirms the lines and their mapping
  (`packs/ca/TAX-PENDING-T61j.md`, `TestCanadaPackGST34`), and 2026.5
  stays the signed-off version. **Decided by default**, as for 2026.4: a
  version with content the specialist has not seen is released unsigned
  and signed off as the next version. It is the newest Canada version, so
  the API lists it first by version and a tenant in production applies
  2026.5 until the signed version exists. The walkthrough applies it
  instead of an unreleased copy with an illustrative return.
- **As built (T61j sign-off): Canada 2026.7** is 2026.6 signed off. The
  product owner reported on 2026-11-09 that the tax specialist, **Musto
  Ibrahim**, signed off the GST/HST return as written; 2026.7's files are
  2026.6's byte for byte but `pack.yaml`, which gains `sign_off:
  {tax_specialist: "Musto Ibrahim", date: 2026-11-09}`, its version and
  header comment (`TestCanadaPack2026_7`). Production applies it; 2026.6
  stays released, unsigned. What was confirmed is in ADR-0049 §11 As
  built (T61j: Signed off). It is the newest Canada version, which the
  walkthrough's step 2 applies, without the note an unsigned pack brings.
- **As built (labels resolved, po:2026-11-09): Canada 2026.8** is 2026.7
  with the GST/HST return's line labels no longer marked: the product
  owner approved on 2026-11-09 a labels-only version under the same
  sign-off (Musto Ibrahim, 2026-11-09), which drops "its sum is from
  memory, pending the tax specialist" from 112, 113A, 113B and 113C and
  "(from memory, pending the tax specialist)" from 114 and 115. Only the
  label strings of `returns.yaml` differ: every other line of it, and
  every file but `pack.yaml` (its version and header comment), is
  2026.7's byte for byte, and the parsed pack with the labels set aside is
  2026.7's (`TestCanadaPack2026_8`, `labelsOnly`). The remarks in
  `returns.yaml` and `tax.yaml` that call items pending stay as released,
  describing the unsigned versions. It is the newest Canada version, which
  the walkthrough's step 2 applies and step 11 shows line 112's label
  without a marker; 2026.7 stays released.
- **As built (T62f): the UAE pack, 2026.1** (`packs/ae/2026.1`): a starter
  chart with every account determination key (1300 VAT recoverable, 2300
  VAT payable), the Canada pack's number ranges and net payment terms (the
  same keys and terms, so a document holding both merges them without a
  conflict), no holidays and no `returns.yaml` (the VAT 201 is T61k). Its
  `tax.yaml` holds nine VAT codes in ADR-0049's component schema, every
  component of AE with one rate from 2026-01-01: purchases V5 (5%, wholly
  recovered), VB5 (5%, blocked: recovering 0), RC5 (reverse charge on
  imported services and goods without a customs declaration), DR5 (the
  domestic reverse charge) and IM5 (import VAT from a customs declaration),
  each self-assessed pair owed on 2300 and recovered on 1300; sales S5 (5%,
  one code levying the emirate each line names, ADR-0049 §7 As built), Z0,
  E0 and OS (zero-rated, exempt and out of scope, rate 0); and the tax
  settings of ADR-0049 §6 As built (above AED 10,000 the supplier's TRN,
  `pending_sign_off: true`), `rate_type: average` and `rounding: document`.
  Each fact's basis is in `packs/ae/TAX-PENDING-T62f.md` as ADR-0049
  records it, nothing fetched again and nothing from memory;
  `TestUAEPackTaxCodes` compares its table with the pack and its links with
  the manifest's sources. The manifest lists the sources ADR-0049 links (the
  Ministry of Finance on the 2026 amendments, the FTA's Designated Zones
  guide and its clarification on electronic devices, the two secondary
  VAT 201 summaries); the VAT Law and its Executive Regulation, which
  ADR-0049 names without a link, are cited in the pending file alone. It
  carries no `sign_off`, so production refuses to apply it (409
  `config.pack_not_signed_off`) and elsewhere it applies with a note; the
  sign-off is a later version, its own tracker leaf split from T62f.
  **Decided by default:** every rate starts on the pack's `valid_from`,
  2026-01-01, as Canada's QST and PST did, the earlier start not being
  recorded; the pack holds sales codes, unlike Canada's (whose sourced file
  had purchase codes only), since ADR-0049 records the UAE's output
  categories, §7 As built designed the emirate-levying code and T61k's boxes
  select them; recovery wholly on 1300, blocked input a fixed share of 0
  (P8); a self-assessed code keys its owed part `vat_due` and its claim
  `vat`, the key of the ordinary component, as Canada's return mapping keys
  a claim; IM5 carries no UN/CEFACT category (ADR-0049 records none for an
  import); the rate type and rounding as Canada's, both pending (VAT Law
  Art. 69 is cited from memory in ADR-0049, no rounding rule is recorded);
  no holidays, as no source is recorded (several follow the Hijri calendar)
  and the company's weekend has no place yet (Consequences). The
  walkthrough's step 41 creates the UAE company (5000, AED, Asia/Dubai),
  adds it to the configuration with a house bank and the accounts its
  account determination needs (the cash discount account among them, as
  the document's terms grant discounts), named as the pack names them,
  applies the pack (two tier 4 changes), records an illustrative AED/CAD
  rate (the ledger converts into the tenant's currency) and posts a
  supplier invoice of AED 12,600.00 without the supplier's TRN (warned)
  and one of AED 4,200.00 (none).
- **As built (T61k): UAE 2026.2** is 2026.1 plus `returns.yaml`, the VAT
  201 (ADR-0049 §11 As built, T61k): every other file is 2026.1's byte for
  byte, and the manifest's two VAT 201 sources (the secondary summaries
  ADR-0049 cites) name the boxes they now back (`TestUAEPack2026_2`). It
  carries no `sign_off`, as 2026.1 does not, so production refuses both
  until the specialist confirms T62f's items and the boxes and mapping of
  `packs/ae/TAX-PENDING-T61k.md` (`TestUAEPackVAT201`); the sign-off is one
  later version for both. **Decided by default**, as T61j did for Canada:
  the return is a new version rather than a change to 2026.1, which is
  released. It is the newest UAE version; the walkthrough's step 41
  applies it.
- **As built (the emirate guard, review:T61k): UAE 2026.3** is 2026.2 with
  S5's component, which levies the emirate each sales line names, listing
  the seven emirates it accepts (`subdivisions: [AE-AZ, AE-DU, AE-SH,
  AE-AJ, AE-UQ, AE-RK, AE-FU]`, the ISO 3166-2 codes the tax specialist
  confirmed, product owner 2026-11-09), so the ledger refuses a line naming
  another (ADR-0049 §7 As built, the emirate guard). Every file but
  `pack.yaml` and `tax.yaml` is 2026.2's byte for byte, and the manifest
  differs only in its version and header comment (`TestUAEPack2026_3`);
  `returns.yaml`'s labels calling the codes pending stay, as the file is
  2026.2's. It carries no `sign_off`, as 2026.2 does not: the sign-off of
  T62f's items and the VAT 201 is the next version. **Decided by
  default**, as for 2026.2: the guard is a new version rather than a change
  to a released one. The walkthrough's step 41 shows a sale naming a
  mistyped emirate (AE-DB) refused, on 2026.4, which carries the guard.
- **As built (T62f and T61k sign-offs): UAE 2026.4** is 2026.3 signed off.
  The product owner reported on 2026-11-09 that the tax specialist,
  **Musto Ibrahim**, signed off the UAE pack and the VAT 201, as written;
  one version carries both, as the VAT 201's leaf says. `pack.yaml` gains
  `sign_off: {tax_specialist: "Musto Ibrahim", date: 2026-11-09}` (the
  model's `SignOff`: the specialist's name and the date), its version and
  header comment; `tax.yaml` drops the documentary tier's
  `pending_sign_off` (a signed-off pack holds no pending tier, the
  validator refuses one) and that remark; every other file is 2026.3's
  byte for byte (`TestUAEPack2026_4`). Production applies it; 2026.1-2026.3
  stay released, unsigned. What was confirmed and what stays open is in
  ADR-0049 (Sources, As built: sign-off of the UAE pack; §6 As built).
  **Decided by default**, as for Canada 2026.5: the remarks in `tax.yaml`
  and `returns.yaml`, and the VAT 201's box labels, that call items
  pending the tax specialist or written from memory stay as 2026.3 has
  them, since the sign-off freezes the content as it is (a label without
  the marker is a later version, for the product owner); a tenant on an
  earlier version moves by applying 2026.4, an ordinary upgrade. The
  walkthrough's step 41 applies 2026.4: no note, the tier not pending.
- **As built (labels resolved, po:2026-11-09): UAE 2026.5** is 2026.4
  with the VAT 201's box labels no longer marked: the product owner
  approved on 2026-11-09 a labels-only version under the same sign-off
  (Musto Ibrahim, 2026-11-09), which drops "(its ISO code pending the tax
  specialist)" from boxes 1a-1g, "(column pending the tax specialist)"
  from 2-7 and "(from memory, pending the tax specialist)" from the totals
  8, 11, 12 and 13. Each box 1 label already named the ISO 3166-2 code
  of the emirate its box selects, the codes confirmed on 2026-11-09
  (AE-AZ, AE-DU, AE-SH, AE-AJ, AE-UQ, AE-RK, AE-FU), so no label's code
  changed; a test holds each label to its box's emirate. Only the label
  strings of `returns.yaml` differ: every other line of it, and every file
  but `pack.yaml` (its version and header comment), is 2026.4's byte for
  byte, and the parsed pack with the labels set aside is 2026.4's
  (`TestUAEPack2026_5`). The remarks in `returns.yaml` and `tax.yaml`
  that call items pending stay as released. **Decided by default:** a
  label-only change is a new version under the earlier sign-off, not a
  new sign-off, as the specialist confirmed what the markers flagged. The
  walkthrough's step 41 applies 2026.5 and shows boxes 1b and 8's VAT
  labels without a marker; 2026.4 stays released.
- **As built (number ranges of the newer documents, po:2026-11-12):
  Canada 2026.9 and UAE 2026.6** are 2026.8 and 2026.5 plus nine number
  ranges, the ones the documents built after the first packs ask for:
  `rfq` (RQ), `quotation` (QT), `sales_order` (SO), `billing_document`
  (BD), `customer_invoice` (CI, which numbers customer credit memos too),
  `incoming_payment` (IP) and the journal ranges of the entries
  receivables posts, `journal_dr` (DR, invoices), `journal_dg` (DG, credit
  memos) and `journal_dz` (DZ, incoming payments), each from 1 to 9999999
  like the packs' other ranges. **How they were numbered before:** no
  pack had these ranges and nothing falls back: a company activated from
  2026.8 or 2026.5 alone answered 422 `config.no_number_range` on its
  first customer invoice, incoming payment, quotation, sales order,
  billing document or RFQ, and on posting a customer invoice or credit
  memo. The walkthrough's pilot company has them from the pack (step 2
  applies 2026.9; its own settings no longer add them, so they are not
  defined twice), and tests from the fixture. Only `numbering.yaml` and
  `pack.yaml` (version, header comment) differ: `tax.yaml`, `returns.yaml`
  and every other file are the previous version's byte for byte, and the
  parsed tax codes, tax settings and returns are equal
  (`TestCanadaPack2026_9`, `TestUAEPack2026_6`, `numberingOnly`). A
  company on the previous version moves by applying the new one, the
  ordinary upgrade: the merge adds the nine ranges for the fiscal year and
  changes nothing else; a range the company already set up is kept as it
  is with a conflict note (`adoptsAddedRanges`). **Sign-off:** a sign-off
  is recorded per version (`sign_off` in its `pack.yaml`). The lane
  released both versions unsigned, the sign-off of 2026-11-09 having been
  given for 2026.7 and 2026.4; the product owner then answered
  (2026-11-13) that it covers these numbering-only versions, whose tax
  content is the content signed off. Both therefore carry
  `sign_off: {tax_specialist: "Musto Ibrahim", date: 2026-11-09}`, as
  2026.8 and 2026.5 do, set in batch 71's integration before either
  reached main, so no released version changed (their hashes in
  `released.sha256` were set again with it). Production applies them, and
  the walkthrough's steps 2 and 41 apply 2026.9 and 2026.6, the latest
  signed-off versions. **Not decided
  here:** whether a customer invoice's range must be gapless (no source
  in the packs says so; the invoice is the accounting record, not the
  legal tax invoice, ADR-0063 §2) and the ranges of asset accounting
  (`asset`, `journal_aa`, `journal_af`), which the decision does not name.
- **As built (the debit memos' journal range, po:2026-11-18): Canada
  2026.10 and UAE 2026.7** are 2026.9 and 2026.6 plus one range,
  `journal_dd` (DD, 1 to 9999999, not gapless), which customer debit
  memos' entries draw from (ADR-0063 As built T75j). A company activated
  from 2026.9 or 2026.6 alone answered 422 `config.no_number_range` on
  posting a debit memo; the walkthrough's pilot added the range in its
  own settings until this version. Only `numbering.yaml` and `pack.yaml`
  (version, header comment) differ, the tax content byte for byte the
  previous version's (`TestCanadaPack2026_10`, `TestUAEPack2026_7`;
  `numberingOnly` and `adoptsAddedRanges` now take the ranges a version
  adds, and the latest version is checked by its own test, 2026.10 after
  2026.9 by number). **Sign-off:** the product owner answered on
  2026-11-18 that the sign-off of 2026-11-09 carries to these
  numbering-only versions, as it did to 2026.9 and 2026.6 on 2026-11-13,
  so both carry `sign_off: {tax_specialist: "Musto Ibrahim", date:
  2026-11-09}` from their release. The walkthrough's step 2 applies Canada
  2026.10 (23 ranges, signed off) and step 41 UAE 2026.7. **Decided by
  default:** a future numbering-only version carries the sign-off the same
  way (the product owner's rule of 2026-11-18); any change of tax content
  still needs a sign-off. The other ranges the pilot's settings still add
  (`returns_order`, `credit_memo_request`, `lease_contract`,
  `expense_report`, `material`, `material_document`, `journal_wa`,
  `journal_pr`) stay out of the packs: no decision names them.
- **As built (the pilot's ranges, po:2026-11-19): Canada 2026.11 and UAE
  2026.8** are 2026.10 and 2026.7 plus seven of the ranges the pilot's
  settings added themselves: `returns_order` (RO), `credit_memo_request`
  (CR), `lease_contract` (LC), `expense_report` (ER), each 1 to 999999,
  and `material_document` (MD), `journal_wa` (WA), `journal_pr` (PR),
  each 1 to 9999999, none gapless, the pilot's prefixes and limits kept
  so a company's numbers do not change with the version (PR is the
  requisitions' prefix too, as in the pilot's settings: the two number
  different records). Only `numbering.yaml` and `pack.yaml` differ
  (`TestCanadaPack2026_11`, `TestUAEPack2026_8`, `pilotRanges`), and both
  carry the sign-off of 2026-11-09 (product owner, 2026-11-19, under the
  rule of 2026-11-18). The walkthrough's step 2 applies Canada 2026.11
  (30 ranges, signed off) and step 41 UAE 2026.8; the pilot's settings
  no longer add those seven. **Decided by default:** the eighth range the
  decision names, `material`, stays out of the packs. Material numbers
  are unique in the tenant (`config.NumberedPerTenant`, ADR-0082 §6), so
  a pack's one prefix for every company would repeat across them: the
  second company of a tenant to adopt the pack, as the walkthrough's UAE
  company does in step 41, would have its change refused
  (`config.RangeRepeats`). Each company sets its own material range, with
  a prefix of its own (the pilot's settings keep Maple's `MA`), and the
  pack's validation refuses a range of a type numbered across the tenant
  (`numberRanges`), so a later version cannot ship one; a pack that
  templates the prefix by company is not built (listed for the digest).
- **As built (count documents and deliveries, batch 84): Canada 2026.12
  and UAE 2026.9** are 2026.11 and 2026.8 plus the two ranges the
  pilot's settings still added themselves, which batch 83's physical
  inventory (S2c, ADR-0082) and outbound deliveries (S2a, ADR-0083)
  number from: `physical_inventory` (PI) and `outbound_delivery` (OD),
  each 1 to 9999999, neither gapless, the pilot's prefixes and limits; a
  company activated from 2026.11 or 2026.8 got 422
  `config.no_number_range` for a count document or a delivery. Only
  `numbering.yaml` and `pack.yaml` differ (`TestCanadaPack2026_12`,
  `TestUAEPack2026_9`, `stockRanges`), and both carry the sign-off of
  2026-11-09 under the product owner's rule of 2026-11-18 (a
  numbering-only version carries it). The walkthrough's step 2 applies
  Canada 2026.12 (32 ranges, signed off) and step 41 UAE 2026.9; the
  pilot's settings add only Maple's material range. The cost of goods sold
  (5016) and inventory differences (5198) accounts stay in the pilot's
  settings: accounts are not numbering, and the packs' charts change
  only with a version that is not numbering-only.
- **As built (the discount keys, batch 92): Canada 2026.13 and UAE
  2026.10** are 2026.12 and 2026.9 plus two accounts and the account
  determination keys batch 92 split off (ADR-0063 and ADR-0061 As built
  batch 92): `6800` "Cash discounts granted", an expense, as
  `cash_discount_granted` (SAP SKT), and `4830` "Supplier rebates
  received", a revenue beside `4800`, as `supplier_rebate`. Only
  `accounts.yaml` and `pack.yaml` differ (`TestCanadaPack2026_13`,
  `TestUAEPack2026_10`, `discountKeysOnly`): tax, returns, numbering and
  every other file are the previous version's byte for byte. Both carry
  the sign-off of 2026-11-09, **decided by default** (batch 92, for the
  product owner's review): the rule of 2026-11-18 names numbering-only
  versions, and its reason, that the tax content is the content signed
  off, holds for a version whose only change is two accounts no tax code
  posts to; without it production would refuse the versions that carry
  the keys. A company upgrading gains the accounts and keys unless it
  named the key itself (a conflict note). The walkthrough's step 2
  applies Canada 2026.13 and step 41 UAE 2026.10.
- **As built (customer down payments, V005, po:2026-12-02): UAE
  2026.11** is 2026.10 plus account `2400` "Down payments received from
  customers", a liability that reconciles customers, as
  `customer_down_payment`; the number range `customer_down_payment` (AD);
  and the tax setting `down_payments` (`config.DownPaymentTax`): an
  advance bears its output tax when it is received, citing Federal
  Decree-Law No. 8 of 2017 Art. 25(7) and 26(1)(c) and the Executive
  Regulation Art. 19 (ADR-0037 As built V005), `pending_sign_off: true`.
  The rule is tax content, so 2026.11 carries **no sign-off**
  (`packs/ae/TAX-PENDING-V005.md`): production applies 2026.10 until the
  tax specialist signs it; a signed pack may hold no pending down payment
  rule (`countrypack.Validate`). Only `pack.yaml`, `accounts.yaml`,
  `numbering.yaml` and `tax.yaml` differ (`TestUAEPack2026_11`).
  **Decided by default**: Canada gets no version: under ETA s.168(9) a
  deposit is no consideration until applied, and the pilot company in
  Canada takes no advances (the product owner's answer of 2026-12-02
  names the UAE company); a Canadian company without the rule may name a
  code or not. The walkthrough's step 41 lists 2026.11 unsigned and keeps
  the pilot on 2026.10; step 156 adds the pack's account, range and rule
  to the UAE company by a governed change.
- **As built (keys a configuration stops naming, batch 93; tracker leaf
  src review:batch92).** `ledger.Setup` only inserted and updated the
  account determination keys a document names, so a company whose
  document stopped naming `cash_discount_granted` or `supplier_rebate`
  kept posting there instead of falling back. Activating a document now
  removes every key the ledger writes that the company no longer names,
  a valuation class's included (`applyDetermination`); the keys it never
  writes (`ar_reconciliation`, `output_tax`, `rounding`) are left alone.
  **Decided by default** (for the product owner's review):
  1. *How a key goes.* The application deletes from no tenant table (06
     §6.4), so a removal is a record: migration 000464's
     `ledger.account_determination_removal`, insert-only, holds the key,
     the account it named, `removed_at` and `removed_by`, and its trigger
     deletes the row naming that very account, as the owner (the pattern
     of 000364's clearing reset). The alternatives, a nullable account or
     an "ended" flag on the row, would have the previous version, during
     a rolling release, read a removed key as an error or as still set; a
     deleted row is a key it reads as not determined, as before it was
     set. A key named again is inserted again. Reverse: drop the
     removal in `applyDetermination`; the records stay.
  2. *Which keys stay.* A posted document's reversal mirrors its lines and
     needs no key again, with three exceptions, each refused: `gr_ir` and
     `down_payment` (their lines and their reversals live on the account:
     `checkActivated`, 000054 and 000078, and now the removal record's
     `account_determination_removal_kept`), `price_difference` while
     `gr_ir` is set (a GR/IR reversal's rounding adjustment posts to it;
     validation requires it with `gr_ir`, which stays), and every key of a
     valuation class whose stock account, or the key's own account, has
     postings in the legal entity: a material document's reversal is a
     movement posted through its class's accounts again
     (`inventory.Reverse`), its price difference account too when the
     stock's value moved since, though the original posted nothing there.
     Nor does a class's stock account with postings change: the class's
     stock is its balance, which would stay behind on the old account,
     and the stock account a class names must hold every posting the
     class made, across activations, for the rule to see them. Check
     reports each on submission and the activation is refused with 409
     `ledger.determination_key_posted`; the class's other accounts may
     change. The accounts are read as they stood before the activation.
     Any line counts, a manual one too: the ledger cannot tell which
     lines a class's documents posted, so the rule errs on keeping the
     key. The alternative, a port asking inventory whether a class has
     material documents, would add a dependency the ledger does not have;
     reverse by relaxing `movedStock` and `removedDetermination`. `retained_earnings` stays as ADR-0060 §4 decided. A movement
     in flight while the activation runs holds the determination lock, so
     the activation waits for it and its checks see its postings (As built
     finfix, below).
  3. *What a removal does to postings.* A key with a fallback
     (`ledger.determinationFallbacks`) posts to the fallback's account
     again; one without is not determined, and what needs it is refused
     as before it was set (e.g. 422 `inventory.no_inventory_account`).
     That includes a running balance's next run, with no warning on
     submission: a lease key removed while leases are active refuses the
     next lease run (422 `leases.no_lease_accounts`), and
     `contract_asset` or `contract_liability` removed with open revenue
     contracts the next recognition run (422
     `revenue.no_contract_accounts`); naming the key again resumes them.
  Tests: `TestDeterminationKeysRemoved`, `TestDeterminationKeyPostedKept`
  (internal/ledger), `TestAccountDeterminationRemovalRules`,
  `TestAccountDeterminationRemovalDown` (db).
- **As built (the determination lock, finfix; tracker leaf src
  review:batch93).** A goods movement read its account determination key
  with no lock, so a movement posting while an activation changed a
  valuation class's stock account could post to the replaced account after
  the change committed, and an activation whose `movedStock` check ran
  before a class's first movement committed could move a stock account
  that then had postings. `Accounts.Determination` now holds the tenant's
  account determination lock shared to the end of its transaction, and
  `Setup.Apply` takes it exclusively before any row of the ledger's
  (`database.LockTenantShared`, `database.LockTenant`, key
  `ledger.account_determination:<tenant>`, ADR-0008): an activation waits
  for the postings under way and then checks them, and a posting waits for
  an activation under way and reads the keys it left
  (`TestDeterminationAndActivationSerialize`, both orders, two
  transactions). **Decided by default** (for the product owner's review):
  one advisory lock per tenant rather than the leaf's row lock `FOR SHARE`
  on each key read. A posting reads several keys in an order of its own (a
  movement's stock account, then its offsetting one, `gr_ir`), so row
  locks against an activation changing two of them in key order could
  wait on each other in a cycle; shared holders of one lock never wait for
  each other, and the activation takes it before its checks, which a row
  lock taken by its upsert would come after. Activations are rare and
  short; every posting of the tenant waits for one under way. Per legal
  entity would let other companies post meanwhile, at the price of an
  ordering rule for a posting reading two companies' keys; reverse by
  passing the legal entity as the lock's part in both places. An activation's
  number ranges (`configuration.applyRanges`, before any section) lock
  only the ranges it inserts or raises: an `INSERT ... ON CONFLICT DO
  UPDATE ... WHERE` locked every existing range the document lists, so a
  posting that had read a key and then drew its number waited on any
  activation as the activation waited for it (found in review); now a
  range is inserted only when the activation's snapshot has none (an
  `ON CONFLICT` probe alone waits for a posting that drew from the
  existing range) and a raised one updated where its last number differs
  (`TestApplyRangesLocksOnlyChanged`, the posting holding a drawn number).
  Left as it is: once an activation has raised a range, a posting that
  already read a key and then draws from a range the activation raised
  waits in a cycle PostgreSQL breaks (40P01, nothing written), as does a
  transaction drawing from an earlier range and then a raised one, which
  the base's activation had too; a posting draws its numbers before or after
  its keys depending on its path, so no order of the two locks avoids it.
  And while an activation waits for the lock, PostgreSQL queues the
  postings that ask for it after, so one long transaction holding it
  shared (a revenue run, a payment proposal) holds the tenant's postings
  until it ends or their lock timeout, an activation being rare. Reads of
  determination rows outside `Accounts.Determination` (GR/IR order reads,
  the price difference join) take no lock; they are listed for a later
  fix.
- **As built (SAP T030 SKT and BO1, batch 93; the acctkeys backlog).**
  `erp config generate` (internal/delivery/sapconfig) takes a company's
  T030 SKT row as `cash_discount_granted` and its BO1 row as
  `supplier_rebate`, the first row of each, a later one naming another
  account noted (`TestDiscountKeysFromT030`); both were reported as gaps.
  SKT as the cash discount granted to customers (an expense) and BO1 as
  the revenue of a supplier's subsequent settlement (its rebates) are
  **from memory**, for the SAP specialist; the generated draft is
  validated and reviewed before it is activated.
- **As built (V493): retention periods.** An optional `retention.yaml`
  (`Pack.Retention`) holds the periods the country's law requires a
  company to keep its documents of a kind, each with its `source`
  (ADR-0079 §2), validated as a company's retention rules are and refused
  without a source. Applying a pack merges them into
  `companies[].retention[]` by kind, three-way like every keyed list: a
  rule the company set itself is kept with a note. Canada 2026.14 and UAE
  2026.12 are 2026.13 and 2026.11 (V005's, itself unsigned) plus the file
  and its sources, unsigned (`packs/<cc>/LEGAL-PENDING-V493.md`), so
  production refuses them until a legal specialist confirms the periods
  (and, for the UAE, the tax specialist V005's rule) and the signed
  versions stay 2026.13 and 2026.10. `listCountryPacks` lists the periods
  (`retention`, `contents.retention_rules`). The lane built the UAE's as
  2026.11 on 2026.10; batch 113F's integration renumbered it 2026.12 on
  uaeadvance's 2026.11, a version number being taken once.
- **As built (A005, the tax invoice of an advance): UAE 2026.14** is
  2026.13 plus `tax_settings.down_payments.tax_invoice` (its
  `final_invoice`, `balance`, and its source), unsigned
  (`packs/ae/TAX-PENDING-A005.md`): production refuses it until the tax
  adviser confirms the reading, and 2026.10 stays the latest signed
  version; only `pack.yaml` and `tax.yaml` differ (`TestUAEPack2026_14`).
  The setting changes nothing in 2026.10 to 2026.13 (ADR-0061 As built
  A005).
- **As built (A013, purchase lines without a tax code): UAE 2026.15** is
  2026.14 plus `tax_settings.audit_file.untaxed_purchases` (`list` under
  `NT`, its source the FTA's requirements document), unsigned
  (`packs/ae/TAX-PENDING-A013.md`): production refuses it until the tax
  adviser confirms the reading, and 2026.10 stays the latest signed
  version; only `pack.yaml` and `tax.yaml` differ (`TestUAEPack2026_15`).
  The setting changes nothing in 2026.10 to 2026.14 (ADR-0061 As built
  A013).
- **As built (V012, the tax of a payment difference written off): UAE
  2026.16 and Canada 2026.15** are 2026.15 and 2026.14 plus
  `tax_settings.payment_differences`: per reason kind (`cash_discount`,
  `price_reduction`, `tolerance`, `bad_debt`) whether a credit memo
  reduces the output tax (`credit_memo`) or nothing does (`none`), with
  its source, as the product owner decided on 2026-12-21. Both unsigned
  (`packs/<cc>/TAX-PENDING-V012.md`): every rule but Canada's cash
  discount (s. 161, which the tax specialist confirmed on 2026-11-21)
  holds `pending_sign_off` and a source "to be confirmed by the tax
  adviser"; a signed-off pack holding `pending_sign_off` there is refused.
  Production refuses both until the adviser confirms; only `pack.yaml`
  and `tax.yaml` differ (`TestDifferenceTaxPacks`). No earlier version
  has the rules, so a company on one writes every difference off as
  before (ADR-0063 As built V012).
- **As built (V294, the tax date of a billing document): UAE 2026.17 and
  Canada 2026.16** are 2026.16 and 2026.15 (V012, above) plus
  `tax_settings.tax_date` (the UAE's `earliest_supply` with an invoice
  late after 14 days, Canada's `invoice_date` with one late after the end
  of the following month; product owner 2026-12-21), unsigned
  (`packs/*/TAX-PENDING-V294.md`; the legal references to be confirmed by
  the tax adviser): production refuses them until the adviser signs, and
  2026.10 and 2026.13 stay the latest signed versions; only `pack.yaml`
  and `tax.yaml` differ (`TestTaxDatePacks`). Without the setting the
  billing date stays the tax date (ADR-0067 As built V294). V012 and V294
  were built in parallel, each as UAE 2026.16 and Canada 2026.15; batch
  144's integration kept V012's under those numbers and released V294's
  as the next version of each country, built on V012's content, so that
  a version is one release and a released version never changes (a pack
  directory's hash in `released.sha256`).

## Consequences
- A pack upgrade never silently overwrites a tenant's decision; reviewers
  see each conflict as a note in the change request.
- Adding or correcting a pack is a release, reviewed and signed with the
  image; there is no runtime download of packs.
- A known future rate is in the pack and set up once, ahead (T61a); a rate
  change not yet in the pack is a new pack version.
- The base of an upgrade must still be in the image, so released versions
  are never removed (the hash list enforces it).
- Holidays are dated, not recurring: a pack lists them year by year, and a
  new version that stops listing a past year's holidays leaves them in the
  calendar with a note each, so a pack keeps the years it listed.
- Applying a pack is open to anyone who may propose a configuration
  change, and to agents at the propose level; what it changes still needs
  the approvals of its tier, and the company access check keeps a person
  to the companies they work in.
- A business day needs the company's weekend as well as its holidays
  (the UAE's differs from Canada's); it is added to the calendar, with
  its tier, by the first step that schedules by business days.
