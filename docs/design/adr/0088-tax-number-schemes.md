# ADR-0088: The tax number schemes, a list each tenant keeps

**Status:** accepted once `go-reviewer` had no blocking finding (lane
tns). The product owner gave the ten schemes and the eight rules on
2026-12-30. **The content is unsigned**: no tax adviser has confirmed the
schemes, their patterns or the rules, and no signed country pack is
changed by this decision or holds any of it.

## Context

A partner's tax number was given under a scheme that was any text of the
form `CC_NAME` (`TaxIdentifier.scheme`). Nothing defined the schemes of a
country, so the field was the last of the pick lists still typed
(ADR-0087 As built, batch 154), a number was checked against nothing, and
the same number could be recorded under two spellings.

The product owner, 2026-12-30: "Replace the typed tax number scheme field
with a list, filtered by the country that issued the number", with the
schemes as seed data and eight rules; and for the UAE's excise tax, "that
is missing add it".

## Decision

### 1. The list is reference data of the tenant

`partner.tax_number_scheme` (migration 000712): a code (`CA_QST`), the
country that issues the number, a region when a region does (`QC`), a
name, whether a form offers it first for its country, the pattern a
number must match and what a mismatch is (`error` or `warning`). It is
the tenant's own, under row-level security: an administrator adds a
scheme, changes it or takes it out of use, and never deletes one, since
numbers name it. A code and its country are fixed once given. At most one
active scheme of a country is its default; a second is refused (409
`partner.tax_scheme_default_taken`), not moved silently.

Every tenant, existing and new, starts with these ten, as the product
owner gave them:

| Code | Region | Name | Default | Pattern | Mismatch |
|---|---|---|---|---|---|
| `AE_VAT_TRN` | | VAT TRN | yes | `^\d{15}$` | error |
| `AE_TIN` | | TIN (e-invoicing) | | `^\d{10}$` | error |
| `AE_CT_TRN` | | Corporate Tax TRN | | `^\d{15}$` | error |
| `AE_EXCISE_TRN` | | Excise Tax TRN | | none given | error |
| `CA_GST_HST` | | GST/HST number | yes | `^\d{9}RT\d{4}$` | error |
| `CA_QST` | QC | QST number | | `^(\d{10}TQ\d{4}\|NR\d{8}\|\d{9})$` | warning |
| `CA_PST_BC` | BC | PST number (British Columbia) | | `^PST\d{8}$` | error |
| `CA_PST_SK` | SK | PST number (Saskatchewan) | | `^\d{7}$` | warning |
| `CA_RST_MB` | MB | RST number (Manitoba) | | `^(\d{7}\|\d{9}MT\d{4})$` | warning |
| `CA_BN` | | Business Number | | `^\d{9}$` | error |

Nothing else is listed. A country without a scheme here has none until an
administrator adds it.

**Not configuration.** The configuration document changes through a
change request, simulation and two approvals; a scheme changes no
posting. So the list is a table with operations of its own:
`listTaxNumberSchemes` and `getTaxNumberScheme` under
`config.version.read`, the administrators' read, and
`createTaxNumberScheme` and `updateTaxNumberScheme` under a **new
permission, `partner.tax_scheme.manage`**: no existing one fits, as the
configuration's are the parts of its dual control and the partner ones
belong to clerks. It is granted to each tenant's active `tenant_admin`
role, by the migration and, for a new tenant, with every other
permission. Agents may not write the list. Each write is audited and
publishes `tax_number_scheme_changed`; the seed is neither.

Provisioning seeds a new tenant through `partner.SeedTaxNumberSchemes`:
the context provisioning imports partner's published API, a new allowed
import. The database function `partner.seed_tax_number_schemes` holds the
ten rows once for both ways.

### 2. A number is checked under its scheme

- One number a scheme and partner, as before (the table's key); a
  partner may hold several, and none is required.
- A number is normalised before it is checked and stored: spaces and
  hyphens (every dash of Unicode) removed, letters in capitals, leading
  zeros kept, as text.
- A scheme that is not an active one of the list is refused at the field
  (422 `partner.unknown_tax_scheme`).
- A number that does not match the pattern is refused at its field (422
  `partner.tax_number_mismatch`) in words made from the pattern ("A
  GST/HST number is 9 digits, RT and 4 digits, for example
  123456789RT0001."), or, for a scheme whose mismatch is a warning,
  recorded as given with that warning on the partner change, the existing
  shape (`PartnerChange.warnings`), which the approver reads. A pattern
  the words cannot tell is quoted. Letter case and separators never make a
  mismatch.
- **No number is made from another.** `AE_TIN` is never filled in from
  `AE_VAT_TRN`; the e-invoice's endpoint keeps reading the first ten
  digits of the TRN (ADR-0061 C6) and stores nothing.

### 3. A non-resident simplified registration

A `CA_GST_HST` number ending `RT9999` and a `CA_QST` number starting `NR`
are flagged (`TaxIdentifier.non_resident_registration`), derived when the
partner is read rather than stored: the number is the fact.

**Input tax is not claimed on them without a review.** The review is the
invoice's existing hold and release; no tax rule, code or rate is
changed. A supplier invoice or subsequent debit that claims input tax of
a supplier with such a number goes on hold as it is entered, by whatever way it
comes, its reason starting "Input tax review:". A person's release
(`payables.invoice.review`) is the review, recorded on the invoice
(`input_tax_reviewed_at`, `input_tax_reviewed_by`, migrations 000714 and
000715) and dropped when its tax or currency changes. Posting
one without it is refused (409 `payables.input_tax_review_required`),
which also holds an invoice entered before the number was. An agent's or
a service's release returns the invoice to parked and is no review. A
credit memo reduces a claim and an invoice without tax makes none, so
neither waits. A down payment request with a tax code for such a supplier
is refused with the same code: it has no hold to review it by. One
requested before the supplier's number was recorded is left out of a
payment run with the reason `input_tax_review_required` (migrations
000716 and 000717), a proposed run that pays it is refused at release (409
`payments.proposal_outdated`), and a resumed release drops it.

**What this holds back.** Only a document that claims the tax.

- *An invoice* is posted, and so becomes payable, once a person has
  released it: posting is what claims the tax. The hold is on the whole
  invoice, as every hold is. Payments ask nothing more of a posted one.
  An invoice whose codes recover none of its tax (a provincial sales tax,
  a blocked input tax) claims nothing and is not held.
- *A down payment request that states tax* and was open before the
  number was recorded is not paid: paying it posts its input tax in the
  same entry, so paying is claiming. It is cancelled and requested again
  without a tax code, and then paid. A proposed run that holds one is
  refused at release as a whole, as for any request that can no longer be
  paid, so its other payments wait until it is proposed again. The
  product owner kept this block on 30 December 2026.

**What passes unreviewed.** A down payment whose supplier's number is
recorded after its run's release began, and a journal entry a person
posts by hand with an input tax code: neither is checked.

### 4. The numbers recorded before the list

`AE_TRN`, the one scheme the system itself read by name, is `AE_VAT_TRN`:
the constant `partner.UAETaxRegistration` and every reader moved, and
migration 000713 renamed the numbers and those of pending partner
changes, unless the partner holds one under `AE_VAT_TRN` already, which
then stays as it is and is reported. No other scheme has a certain
counterpart, so none is mapped: `CA_TAX`, `EU_VAT` and the like stay on
their partner untouched. `listUnlistedTaxNumbers`, under
`partner.supplier.read`, reports them by partner, masked. Such a partner
is changed as any other; only a new number needs a listed scheme.

A migration run keeps loading what the source system names (`CA_TAX`,
`DE_VAT`) and the report lists it; a number it loads under a listed
scheme is checked as an entered one.

**Not a rolling change.** 000713 renames in place what 06 §6.4 asks to be
renamed over two releases, because the product owner asked for the
mapping now and nothing is deployed yet. The product owner approved this
exception on 30 December 2026, for this migration alone. These hold for a
server of the version before that still runs after the migrations:

- it finds no TRN under `AE_TRN`: a reverse-charge posting is refused, and
  a UAE tax audit file it builds lacks the customers' numbers;
- a number it records as `AE_TRN` is not moved: it is in the unlisted
  report, and the readers find it once it is entered under `AE_VAT_TRN`;
- a tenant it provisions has no schemes, so no number can be entered.

An installation with data therefore stops the previous version's servers
before it migrates.

### 5. The pick list and the screens

The kind `tax_number_scheme` (ADR-0087) serves the active schemes, those
of `country_code` when it is given; its entries carry the country, the
region and whether it is the country's default. On the forms of a new
supplier, a new customer and a partner's change, a tax number is a line:
the country that issued it, the scheme from that country's list with the
default chosen, and the number; a button asks for another line. The list
is kept under Administration, with the report of unlisted numbers.

## Consequences

- The two typed fields left by ADR-0087 are lists, and the guard's
  exceptions are none.
- A pattern is checked by RE2, whose matching time is linear, so an
  administrator's pattern cannot stall a server.
- The duplicate check compares normalised numbers. A number stored with
  hyphens before this decision is found only as it was stored.
- A number renamed to `AE_VAT_TRN` is not checked against the pattern
  until it is entered again.

## Open for the product owner and the tax adviser

1. The tax adviser's confirmation of the ten schemes, patterns and the
   eight rules.
2. The documentary requirement `supplier_tax_id` (ADR-0049) counts any
   scheme named after the company's country, so a PST number, a Business
   Number or a corporate tax TRN satisfies it as a GST/HST number does.
   Unchanged here; which schemes count is his decision.
3. Tax a company accounts for itself on a non-resident's supply (reverse
   charge) is not stopped for the review, as the invoice states no tax.
4. A down payment to such a supplier with a tax code is refused outright,
   and one open before stays unpaid (kept, section 4). Whether a review
   step of its own should one day let it through is open.

Not open: the pattern of `AE_EXCISE_TRN`. The product owner put it in the
backlog on 30 December 2026; until then the scheme has none and any
number is accepted.
