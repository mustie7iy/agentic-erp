# ADR-0079: Retention, archiving and personal data

**Status:** accepted (T99a, 2026-11-13; decided by default under ADR-0053 d,
accepted once `go-reviewer` had no blocking finding). It decides the records
management context and the slices T99a, T99b and T100a to T100c
(`docs/design/plan-breadth-week3.md`, Lane C), each of which records what
it built under "As built". T99a builds §1 to §4; §5 states the security
posture the product owner gave, which the later slices build to; T99b
builds §6 to §8, T100a §9 and §10, T100b §11, T100c §12; V494 (product
owner, 2026-12-02) adds §13, and V493 the packs' periods of §2.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's area Archiving and data retention has the placeholders Retention
rules and Archiving runs, and the privacy area the personal data
inventory, blocking and deletion. `plan-breadth-week3.md` details them as
T99a (retention rules and status), T99b (an archiving run), T100a (the
personal data inventory), T100b (personal data blocked) and T100c (a
deletion run) in a new context `records`, and asks T99a to write this
ADR.

What the design already settles:

- A leaf context reads others through ports and nothing imports it
  (ADR-0051 §2); the plan names `records` as one: "it reads the ledger and
  blanks a partner's data through a port the partner context publishes;
  the retention rules themselves are a section of the configuration
  document".
- The configuration document, its validation, tiers, change requests and
  approval (`internal/config`, `internal/configuration`), as dunning
  levels (ADR-0065 §2) and pricing (ADR-0067 §11) use them.
- The ledger and the audit trail are append-only (ADR-0006, ADR-0011).
- The company's date in its time zone (`config.Config.CompanyDay`,
  product owner 2026-10-31).
- The plan's default 12: retention rules ship empty; archiving writes a
  file and deletes nothing; a deletion run blanks a blocked partner's
  master data, touches no audit event and removes no row, and finds
  nothing without a rule the tenant set.
- The product owner's answers of 2026-11-12 to the plan's questions 2 and
  3 (§5).

Nothing settles where a fiscal year's retention is counted from, how a
year ending on 29 February is counted, what tier a rule's change is, or
how the status is read. This ADR decides them.

## Decision

### 1. A leaf context `records`

A new bounded context `records` (package `internal/records`). It is a
leaf (`internal/layout`): no context imports it. It reads, through ports
it declares with the types their published APIs give, tenancy's legal
entities (`LegalEntities`, `tenancy.Directory`), the active configuration
(`Settings`, `configuration.Settings`) and the ledger's set-up fiscal
years (`Calendar`, `ledger.Calendar.Years`), wired by `app.Records`. In
T99a it had no schema and stored nothing: the rules are configuration,
and the status is computed on read. Its schema, with its outbox, came
with the first table it needs, T99b's archiving runs (§6), with two more
ports: the ledger's journal (`Journal`, `ledger.Archive`) and whether a
requester may still act (`Requesters`, `identity.Actors`), and the
object store (ADR-0016).

### 2. Retention rules in the configuration

A company's retention rules are the list `companies[].retention[]` of
the configuration document, each a `kind` and `years`:

- `kind`: the kind of document the rule is for. The first version knows
  `journal_entry` (the company's journal entries) and `personal_data`
  (the personal data it holds, for T100c). Another is refused when the
  document is validated.
- `years`: the whole years a document is kept after the end of the
  fiscal year it belongs to, from 0 to 99. A rule without `years` is
  refused rather than read as zero, which would put every ended year past
  retention.

A kind has one rule per company (a second is refused). The list is keyed
by kind, so a change names `companies[3000].retention[journal_entry].years`.
A change of the rules is tier 3, with two approvers (the process owner
and the controller) after the simulation and regression evidence tier 3
asks for: a rule posts nothing, but it decides which years a later run
may archive or erase, and an erasure cannot be undone (product owner,
2026-11-13, security posture; T99a first built tier 2). The
rules change only through a change request and its approval, as every
setting does. No rule was shipped for any jurisdiction in the first
version (the product owner's answer to question 3, 2026-11-12). V493
(product owner's list, 2026-12-02) supersedes that for country packs: a
pack may suggest a period per kind with the law it rests on
(`retention.yaml`, each rule's `source`), shipped unsigned until a legal
specialist confirms it, and applying the pack through its change request
takes the period as the company's rule where the company has none of its
own for the kind; one it set itself is kept, with a note for the
reviewers (ADR-0048's three-way merge). The rule then changes as any
rule does, longer or shorter, at tier 3. Nothing is defaulted outside a
pack's application: a company without a rule for a kind has nothing of
that kind past retention. No pack suggests a period for `personal_data`,
whose deletion runs only under a rule the tenant set (§5).

### 3. The retention status

For a company and a kind, each fiscal year set up for the company (the
ledger's regular periods of its fiscal calendar, the earliest year
first) is read with:

- its first and last day: the first day of its first regular period and
  the last day of its last;
- the day its retention ends: its last day plus the rule's years, the
  same day of the month that many years later, or the last day of
  February when the last day is 29 February and the later year has none;
- whether it is past retention: the company's date today, in its time
  zone, is after that day.

A document is kept through the day its retention ends, so a year is past
retention from the day after; under a rule of zero years, a fiscal year
is past retention once it has ended. Without a rule no day is given and
nothing is past. The status names the active configuration version the
rule was read from and the totals of the years listed and of those past
retention. It changes nothing: past retention says only that a later
step may archive (T99b) or erase (T100c) the year's documents of the
kind.

### 4. The API and its permission

`GET /v1/retention-status` with `legal_entity_id` and `document_kind`
gives the status of §3 (422 `request.validation_failed` naming
`document_kind` for a kind the first version does not know; 409
`config.not_bootstrapped` for a tenant without a configuration; 404 for
a legal entity the caller cannot act in, as for one that does not
exist). It needs `records.retention.read`, not an approval permission,
and is an agent tool as any read is. The years are not paged: a company
has one fiscal year a year.

### 5. Security posture of archiving and deletion

The product owner answered question 2 on 2026-11-12 as recommended:
archiving deletes nothing from the database; a deletion run blanks the
master data of blocked partners, keeps every ledger document and touches
no audit event, and is irreversible; it runs behind a retention rule the
tenant must set. The coordinator read "as recommended" as permission to
build deletion before a privacy lawyer has read this ADR, and asked once
more without blocking (product owner, 2026-11-12). T99b, T100b and T100c
record what they build under this section in "As built".

### 6. Archiving runs (T99b)

An archiving run archives one company's documents of one kind and one
fiscal year; the first version archives journal entries. It is asked for
by a person with `records.archive.run` and is accepted only when:

- the year is past retention under the company's rule in the active
  configuration, as §3 reads it on the company's date (422
  `records.year_not_past_retention`; a year not set up, or a company
  without a rule, is not past retention);
- the year is closed: it has posting periods and none of them, regular
  or special, in any of the company's ledgers is open (422
  `records.year_not_closed`). Postings go only into open periods, so the
  year's entries cannot change while it stays closed. The check holds the
  year's period rows `FOR SHARE` to the end of its transaction
  (`ledger.Archive.YearClosed`, in the carry-forward's order: by year,
  period, the leading ledger first, then by code), so a reopening, which
  takes its period `FOR UPDATE`, waits for the archiver's transaction and
  no entry is posted between the check and the read of the entries
  (ADR-0008). The archiver locks its run row first and the periods
  after; reopening locks periods only, so the two do not deadlock. A year-end close's
  sign-off locks every period (ADR-0060 §8), which closes the year in this
  sense; a year whose periods were closed by other means is closed too.

The run is queued (`records.archiving_run`, `queued`) in the request's
transaction with the rule's years and the configuration version, and
audited. A company, kind and year has one run that is queued or
completed: a second request answers it (200), whoever asks, before the
checks above, so a completed run is answered after the rule or the
periods changed; a failed run leaves room for another. The archiver (`records.Archiver`), a worker of
every replica as the cash exporter is (ADR-0051 §14), claims a tenant's
queued runs in order (`FOR UPDATE SKIP LOCKED`) and, in that one
transaction: refuses a requester blocked or deprovisioned since the
request (`identity.principal_blocked`, product owner 2026-11-03), and a
year opened since (`records.year_not_closed`); builds the file and its
manifest (§7) from the ledger's one read of the year (`ledger.Archive`,
one statement, so the entries are those of one moment); writes both to
object storage under the run's id; and completes the run with the file's
SHA-256 and size, the manifest's SHA-256 and the counts and debit total,
audited and published as ArchivingRunCompleted. A refusal fails the run
with its problem code, audited; the store not answering leaves it queued
for the next round; as for the cash exporter, a run that keeps failing so
(a year too large for the statement timeout) stays queued and is
claimed first each round, which a later size bound or failure count
addresses (Later). Objects are written once (ADR-0016): a round run again
after a commit whose acknowledgement was lost finds the same bytes under
the run's keys and takes them as written, so a run has one file and one
event; other bytes there fail the run (`records.archive_changed`). No row
of the ledger, the audit trail or any other context is changed or removed
(§5).

### 7. The archive file and its manifest

The file is JSON Lines (`application/x-ndjson`), named `<run id>.jsonl`
under the tenant's prefix (`tenants/<tenant>/archives/`): one journal
entry of the year per line, of every ledger, by posting date and then id,
each an object with `entry_id`, `ledger` (its code), `document_type`,
`document_number`, `fiscal_year`, `fiscal_period`, `document_date`,
`posting_date` (dates `YYYY-MM-DD`), `currency`, `local_currency`,
`group_currency`, `rate_to_local`, `rate_to_group` (decimal strings as
stored), `reference`, `header_text`, `source_context`,
`source_document_id`, `reversal_of_id`, `reversal_of_year`, `posted_at`
(RFC 3339, UTC), `posted_by` and `lines`; each line has `line_no`,
`account` (its number), `amount`, `amount_local`, `amount_group` (decimal
strings in their currency's digits, a debit positive and a credit
negative), `partner_id`, `tax_code`, `quantity`, `unit` and `text`. A
value the entry does not have is `null`. The manifest,
`<run id>.manifest.json` beside it, states the format
(`agentic-erp.records.journal_entry.v1`), the run, the company, the kind,
the year, the rule's years, the configuration version, who asked and when,
the file's name, SHA-256 and size, the counts of entries and lines and the
sum of the lines' debits in the company's currency (`debit_total`,
`currency`). Every value of the manifest is the run's or the file's, so a
run written again writes the same bytes. The API gives the manifest's figures and
its SHA-256 on the run; the manifest itself stays in object storage
beside the file.

The archiver writes the file a part at a time (review:batch75; As built
"Archive files in parts"): a year of more than 50,000 entries or 32 MiB
is kept as its parts, `<run id>.part-1.jsonl`, `…part-2.jsonl`, each
entries whole, whose content in order is the file; the manifest and the
run list them (`parts`: number, name, SHA-256, size, entries) while the
file's SHA-256 and size stay the whole file's. A year within one part is
one object, `<run id>.jsonl`, as before.

### 8. The API and its permission

`POST /v1/archiving-runs` (201 queued, 200 for the run there already; 503
while the server has no object storage), `GET /v1/archiving-runs`
(filtered by company, kind, fiscal year and status, newest first),
`GET /v1/archiving-runs/{id}` (each run with its requester's id and name,
read from the identity context) and `GET /v1/archiving-runs/{id}/file` (the
file, checked against the run's SHA-256 before it is handed out, 409
`records.archive_changed`; 409 `records.archive_not_completed` before the
run completes; 503 without object storage). All need
`records.archive.run`; the file holds every entry of the year whole, so it
also needs `ledger.entry.read`. Starting a run and reading the file are
human-only (`x-agent: false`). The retention status gives each year's
`archived`: whether a completed run holds it.

### 9. The personal data inventory (T100a)

The inventory is a declared list in `internal/records`
(`records.Inventory`), shipped with the product rather than configured:
each entry is a column of the database that holds personal data, by
schema, table and column, with its category (`name`, `address`,
`contact`, `bank_details`, `identifier`, `network_address`,
`free_text`), why it is kept, and, per kind of data subject
(`business_partner`, `principal`), the column of its table that names the
subject. It covers the business partner's name, address and bank
details, a principal's name, e-mail and identity at the provider, the
names of people a document keeps as it was decided (a credit release, a
year sign-off), the audit trail's client addresses (ADR-0026 keeps
personal data out of the audit details, not this column), a proposed
partner change's payload, output messages' recipients and subjects and
bank statement lines' counterparties, and a partner's tax identifier (a
sole trader's social insurance number). Its tests hold it to the database:
every entry and link is a column; every column whose name is of a known
personal kind (names, addresses and contacts, bank details, subjects,
client addresses, encrypted values and their fingerprints and last four
characters) is named by the inventory or set aside with why (an
account's or a cost center's name, the company's own house bank), so a
migration adding one fails until it is; every schema has an entry or
says why it holds none (`records.SchemasWithout`). Free text a person
types (descriptions, comments, references), event payloads and object
storage are not inventoried in the first version (plan, "Later").

### 10. Where a subject's data is held

`GET /v1/personal-data-inventory` lists the entries (`records.privacy.read`).
`GET /v1/personal-data-inventory/subjects/{kind}/{id}` counts, for each
entry naming the kind of subject, the rows that name the subject and hold
a value in the column, one statement per table, in the request's
transaction under RLS. It returns counts, never a value. The counts are
of every company of the tenant, so the caller needs access to all
companies (403 `records.all_companies_required`); a subject the tenant
does not have is 404. Both are closed to agents (`x-agent: false`). The
records context reads these tables by SQL rather than through ports: the
inventory is about where data is stored, the columns are its own
declaration and the identifiers are sanitised; it reads no value and
writes nothing. The audit trail is counted by actor without an index of
its own: 200,000 changes of one person read in about 0.1 s
(`TestPersonalDataSubjectBudget`).

### 11. Personal data blocked (T100b)

The privacy officer, with `partner.privacy.block`, blocks a business
partner's personal data (`POST /v1/business-partners/{id}:blockPersonalData`)
once nothing is open for it:

- no open item in the ledger of any company, on a supplier or customer
  reconciliation account of the leading ledger, neither cleared nor
  reversed, down payments included (409 `partner.open_items`, naming the
  companies; read through the partner context's port `OpenItems`,
  `ledger.OpenItems.OpenCompanies`). Open orders and unposted documents
  are the person's to check in the first version;
- no pending partner change (409 `partner.change_pending`), and the
  partner `active` or `blocked` (409 `partner.invalid_status`).

Blocking sets `personal_data_blocked_at`, blocks the partner (status
`blocked`, as `blockBusinessPartner` does, so entering and posting
documents for it are refused by the checks in place), records an applied
change of kind `block`, is audited and publishes BusinessPartnerUpdated
naming `personal_data_blocked_at` (and PartnerBlocked when the partner was
active). While the block lasts, no change of the partner is requested (an
update, a bank account added or ended, an unblock: 409
`partner.personal_data_blocked`); the request holds the partner `FOR NO
KEY UPDATE` (not `FOR SHARE`: a change applied at once takes it `FOR
UPDATE` in the same transaction, and two share locks would deadlock) and
the block takes it `FOR UPDATE` and refuses a pending change, so of the
two the later finds the earlier. A posting does not lock the partner: one
that passed its partner check before the block committed may still post
after it, leaving an item open on a blocked partner. The window is
accepted (the posting checks are read unlocked in every context, and
locking them would add a lock to every posting); a deletion run skips a
partner with an open item (§12), so no data is blanked while an item is
open. Lifting the block
(`:unblockPersonalData`, the same permission) reads the data in full again
and leaves the partner blocked: unblocking it is its approved change.

Masking is at the source only. To a caller without
`partner.privacy.read_blocked` (authz.MayUse, read only when a blocked
partner is in the answer), the partner context answers the partner's
name, legal name, addresses' lines, city, postal code and region and tax
identifiers' last four characters as `[blocked]` (`XXXX` for the last
four), its bank accounts' holder and last four likewise with no bank
identifiers, a change's payload with every name, address and bank value
masked, a possible duplicate naming it by number with its name masked; a
search by name finds it not, and a list ordered by name orders it, and
writes its page token, by the masked name. The names other contexts take from the
partner (`partner.Payees.Names`, `partner.Payees.BankAccounts`, the
ledger's `expand=partners`) answer it masked to such a caller too, and
the analytics extract copies it masked from the next run on (its readers
hold no permission to read it). Not masked, and listed so: a name a
context stored on its own document (a sales order's or an invoice's
copy), and events, exports, archive files and analytics snapshots written
before. The ETag of a bank account
is of the account as stored, whoever reads it. Both operations are
human-only.

### 12. Deletion runs (T100c)

The privacy officer, with `records.privacy.delete` and access to all
companies (the partners are the tenant's, 403
`records.all_companies_required`), previews
(`GET /v1/personal-data-deletion-preview`) and starts
(`POST /v1/personal-data-deletion-runs`) a deletion run. Its subjects are
the business partners whose personal data is blocked (§11) and not
deleted, that have supplier or customer data in at least one company, and
whose block has lasted, in every such company, the whole years of the
company's rule for `personal_data` (§2) in the active configuration,
counted from the block's day on the company's date: retention of personal
data runs from the block, the end of the purpose, not from a fiscal
year's end, and a rule of zero years makes a partner eligible on the day
of its block. A company without a rule keeps its partners, so without a
rule nothing is eligible; a partner in no company is not eligible. The
partners are read through the partner context's port `Privacy`
(`partner.Privacy.Blocked`); the preview and the run list the same
subjects, by id and number, never by name; the preview is paged by
number (computed whole, then paged, `pagination.InMemory`) with the count
of all. None eligible is refused (422 `records.nothing_to_delete`). A run
reads with its counts of pending, blanked and skipped subjects; its
subjects are listed a page at a time
(`GET /v1/personal-data-deletion-runs/{id}/subjects`, by status). Company
access is checked before a queued run is answered.

The run is queued in the request's transaction
(`records.deletion_run`, with its subjects in
`records.deletion_run_subject` and the configuration version) and
audited; one run is queued per tenant, and a second request answers it
(200). The deleter (`records.Deleter`), a worker of every replica as the
archiver is, takes one step per transaction: it claims the tenant's
queued run (`FOR UPDATE SKIP LOCKED`), refuses a requester blocked or
deprovisioned since (the run fails, `identity.principal_blocked`), takes
the next pending subject by number `FOR UPDATE`, and blanks it through
`partner.Privacy.Blank`, which holds the partner `FOR UPDATE` (as a block
and its lifting do) and blanks it only if its personal data is still
blocked since the moment the run saw and it has no open item (§11):
otherwise the subject is `skipped`, with the reason Blank gives
(`skip_reason`: `already_deleted`, `block_lifted`, `blocked_again` or
`open_item`), kept on the subject, listed with it and in its audit
record (`records.deletion_run.skip`).
A blanked subject is audited (`records.deletion_run.blank`) and published
as PersonalDataDeleted, by ids only; with no subject pending the run
completes. A step run again after a commit whose acknowledgement was lost
finds its subject settled and goes on, so each subject is blanked and
published once. Lock order: the run, then its subject, then the partner;
nothing in the partner context locks a records row.

Blanking replaces each field of the inventory (§9) of the partner by a
fixed marker, in one transaction per subject, and is not reversible:
its name and legal name, its addresses' lines, city, postal code and
region (`[deleted]`; a value it had not stays absent), its tax
identifiers (the marker sealed and fingerprinted, last four `XXXX`), its
bank accounts (holder `[deleted]`, last four `XXXX`, no BIC, a Canadian
account's institution and transit numbers zeros, which their check
requires, the marker sealed in place of the account, and the account
ended today, or the day after it starts), the payloads of its own changes
(every personal value the marker, sealed values and fingerprints left
out) and its name where another change lists it as a possible duplicate.
It sets `personal_data_deleted_at`; from then on the partner is not
unblocked or renamed and its block is not lifted
(`business_partner_personal_data_deleted_fixed`), and its markers are
read by everyone, unmasked. The database lets the application write an
address's or a bank account's personal columns only to the markers
(`address_personal_fixed`, `bank_account_personal_fixed`) and only of a
partner whose personal data is deleted (`personal_data_not_deleted`; the
run sets `personal_data_deleted_at` first, in the same transaction), and
such a change alone passes the validity trigger
(`platform.end_validity`), which holds every other change as before. No row is removed; journal entries,
invoices and other documents keep the partner's id and read it by number
(the ledger's `expand=partners` gives `[deleted]`); no audit event is
touched, so the audit schema and `audit.event_immutable` do not change.

### 13. Legal holds (V494)

A legal hold stops the deletion and the archiving of what it covers while
it stands (product owner's list of good-to-have items, 2026-12-02, V494).
It covers the narrowest set a run already selects, so that a run can
tell what it may not touch without a new kind of selection:

- `business_partner`: a partner, the unit a deletion run selects (§12).
  The deletion run takes a held partner and skips it with the skip reason
  `legal_hold`, audited as every skip is, so a hold is never silent: the
  preview marks the partner (`legal_hold`) and counts it (`held_count`).
  Placing one needs access to all companies, as a deletion run does.
- `fiscal_year`: a company's fiscal year, the unit an archiving run
  selects (§6). Requesting a run for a held year is refused (409
  `records.legal_hold`); a run queued before the hold fails at the
  archiver with that code, and another may be asked for once the hold is
  released. The retention status marks the year (`legal_hold`). Placing
  one needs access to the company; the year must be set up in its
  calendar.

A hold has a reason, who placed it and when; it is released once, by a
person, with a reason, at the version read (`If-Match`), and its scope,
target and reason never change (`legal_hold_released_once`, column
grants). Placing and releasing need `records.legal_hold.manage`, the one
new permission, and are human-only, as are reading holds
(`records.retention.read`), since a reason may name a dispute. Placing a
hold locks the pending deletion subjects or the queued archiving runs it
covers, and the workers read holds after taking their own locks, so a run
never acts on something a committed hold covers. A partner's hold does
not stop archiving, which deletes nothing; a document-level hold is not
built, since no run selects documents one by one. Audit events are never
deleted (`audit.event_immutable`), so no hold covers them. A leaving
tenant's erasure at offboarding (ADR-0021) is refused while any hold of
the tenant stands (product owner 2026-12-04, A007; As built A007), and so
is the tenant's offboarding itself, after which no hold could be released
(product owner 2026-12-05, A010; As built A010).

## Alternatives

- **Retention per document type or per account.** SAP's retention is per
  object and may differ by document type; the plan's first version is per
  company and document kind, and a finer rule comes later with the legal
  source for it.
- **Retention counted from the document's date.** A fiscal year is what
  the ledger closes and what an archiving run archives as a whole, so
  counting from the year's end lets a year be archived at once. Which
  date a jurisdiction counts from is a legal fact not stated here
  (question 3); another starting date comes later with its source.
- **Rules in a table of the context, changed through its own API.** The
  plan places them in the configuration so that they are versioned,
  approved and compared as every setting is, and a country pack can ship
  them later with their legal source.
- **Tier 2 for a change of the rules**, as T99a first built it: a rule
  posts nothing and a shorter rule only lets a later step act, itself
  behind its own permission, so the process owner's approval alone was
  taken to suffice. The product owner chose tier 3 (2026-11-13): a
  shorter rule leads to erasure, which cannot be undone, so it takes two
  approvers.

## Consequences

- A records administrator reads, per company and kind, which fiscal years
  may be archived or erased, and why (the rule and its configuration
  version).
- A tenant that sets no rule keeps everything: nothing is ever past
  retention, and the later archiving and deletion runs find nothing.
- A rule changed to fewer years puts years past retention at once; the
  change is a governed change with its approver and audit record.

## Defaults chosen (for the product owner's digest)

1. Retention is counted from the fiscal year's last day (the last day of
   its last regular period); a year is past retention from the day after
   its retention ends, on the company's date.
2. A year ending on 29 February keeps its documents until 28 February of
   a later year without one.
3. A change of the retention rules is tier 3, with two approvers
   (product owner, 2026-11-13, replacing tier 2).
4. A rule's years are 0 to 99 and must be given; zero keeps documents
   until the fiscal year ends.
5. The status lists every fiscal year set up for the company, past and
   future, without paging.

## Defaults chosen in T99b (for the product owner's digest)

6. A year is closed for archiving when none of its posting periods,
   regular or special, in any ledger of the company is open; a signed-off
   year close is not required.
7. A second request for a company, kind and year answers the run queued
   or completed, whoever asks; a failed run may be asked for again.
8. The archive holds every entry of the year of every ledger, in JSON
   Lines with amounts as decimal strings; its manifest's debit total is
   in the company's currency.
9. Listing and reading runs needs `records.archive.run`; the file needs
   `ledger.entry.read` besides; starting a run and reading the file are
   human-only.
10. The archive files are not locked in object storage (no retention
    lock): destroying an archive at the end of its retention is "Later",
    and the tenant's erasure (ADR-0021) erases them with its other
    objects.

## Defaults chosen in T100a (for the product owner's digest)

11. The inventory is declared with the product and refuses an unnamed
    column of a known personal kind; free text, event payloads and object
    storage are outside the first version.
12. A subject read counts across every company and needs access to all
    of them; it reads the other contexts' tables by SQL, counts only.
13. Names a document kept as decided (a credit release, a year
    sign-off) and the proposed partner changes are inventoried as
    personal data of the principal or partner they name.

## Defaults chosen in T100b (for the product owner's digest)

14. Blocking needs no open item in any company, down payments included,
    and no pending partner change; open orders and unposted documents are
    the person's to check.
15. Lifting the block (`unblockPersonalData`) needs the same permission
    and no approval, and leaves the partner blocked; a partner is not
    changed or unblocked while its personal data is blocked.
16. Masked values read `[blocked]`, the last four characters `XXXX`; tax
    identifiers' last four characters are masked with the name, address
    and bank details, the inventory listing them as personal data.
17. A search by name does not find a blocked partner for a caller who
    reads it masked; a list ordered by name orders it by its masked name.
18. `partner_change.possible_duplicates` (T89a's copied names) is in the
    inventory and treated as the partner's data: masked while the partner
    named is blocked (coordinator's default, 2026-11-15).

## Defaults chosen in T100c (for the product owner's digest)

19. Retention of personal data is counted from the day of the block, on
    each company's date, in whole years; a rule of zero years makes a
    partner eligible on the day of its block, and the longest rule of the
    companies it has data in holds; a partner in no company is not
    eligible.
20. One deletion run is queued per tenant; a second request answers it;
    none eligible is refused (422 `records.nothing_to_delete`).
21. A subject whose block was lifted, or lifted and set again, since the
    run was asked for, or that has an open item, is skipped, not blanked;
    the window in which a posting may leave an item open on a blocked
    partner is accepted (§11).
22. Blanking writes `[deleted]`, `XXXX` for last four characters, zeros
    for a Canadian account's institution and transit numbers, seals the
    marker in place of an account or tax identifier, and ends bank
    accounts today (or the day after one that starts later); a blanked
    partner reads unmasked to everyone.
23. Previewing, starting and reading a run need `records.privacy.delete`
    and access to all companies, and are human-only; a run needs a
    reason, kept in its audit record.

## Defaults chosen in V493 (for the product owner's digest)

27. The packs suggest a period for journal entries only: Canada six
    years (Income Tax Act s. 230(4)(b), (4.1); Excise Tax Act s. 286(3)),
    the UAE seven (Corporate Tax Decree-Law Article 56(1), the longest
    general period, which applies notwithstanding the Tax Procedures
    Law's five); none for personal data.
28. A pack's period becomes a company's rule only when the pack is
    applied through its change request, where the company has no rule of
    its own for the kind, and carries its source; nothing is read from a
    pack at run time.
29. Canada 2026.14 and UAE 2026.12 ship unsigned (LEGAL-PENDING-V493.md
    in each pack directory); 2026.13 and 2026.10 stay the latest signed
    versions.

## Defaults chosen in V494 (for the product owner's digest)

24. A hold covers a partner or a company's fiscal year, the units the
    deletion and the archiving runs select; a partner's hold does not stop
    archiving, and no hold covers a single document.
25. A held partner is taken by a deletion run and skipped as
    `legal_hold`; a held year is refused archiving (409), and a run
    queued before the hold fails at the archiver.
26. Reading holds needs `records.retention.read`; placing and releasing
    need `records.legal_hold.manage`; all three are human-only, and a
    partner's hold needs access to all companies.

## Defaults chosen in A007 (for the product owner's digest)

30. The erasure is refused with its own problem, 409
    `tenancy.legal_hold`, whose detail names how many holds stand and
    nothing of what they cover or why; the refusal is audited
    (`tenancy.tenant.erase`, outcome `refused`) and publishes no event.
31. The worker's erasure of a held tenant waits as any failed erasure
    did (ADR-0021: tried again every round), while the round goes on
    with the other tenants; its refusal is audited once while the
    tenant's latest audit entry is that refusal for as many holds, an
    operator's at every request.
32. A restored cell's erasure again (ADR-0040) is refused the same way
    and listed among the reconciliation's problems.

## Defaults chosen in A010 (for the product owner's digest)

33. Offboarding refused while a hold stands answers with the erasure's
    problem code, 409 `tenancy.legal_hold`, not a new one: the same
    condition, the same remedy (release the holds), one code for the
    operator's tooling.
34. A restored cell's offboarding again (ADR-0040) is refused the same
    way and listed among the reconciliation's problems; the restored
    tenant keeps the status the restore gave it. Its hold (one released
    after the restore point comes back active) cannot be released through
    the API either, since the directory keeps the tenant `offboarded` and
    the router refuses its requests: the reconciliation reports it on
    every run, and resolving it is by hand (ADR-0021 As built A010).
35. A hold whose placing waited for an offboarding that then committed
    is refused 403 `tenancy.tenant_inactive`, the door's answer to an
    offboarded tenant's requests; a suspension meanwhile does not refuse
    it.

## Questions

None for the product owner from T99a: questions 2 and 3 of the plan were
answered on 2026-11-12. Which periods Canadian and UAE law require stays a
question for the legal specialists before any period is shipped (plan,
"Later").

From V493: the periods wait for a legal specialist (the questions in
`packs/ca/LEGAL-PENDING-V493.md` and `packs/ae/LEGAL-PENDING-V493.md`),
among them whether a Canadian corporation's general ledger must be kept
until two years after its dissolution (Income Tax Regulations
s. 5800(1)(a)), which a period in whole years cannot state.

From V494: a tenant's erasure at offboarding (ADR-0021) did not wait for
a legal hold. Answered by the product owner on 2026-12-04 (A007, "proceed
as recommended"): the erasure is refused while a hold stands, with no
override (As built A007).

From A007, for the product owner (security posture): an offboarded
tenant's requests are refused at the door (ADR-0015), so a hold that
stands when the tenant is offboarded can no longer be released through
the API, and the tenant then waits unerased with no end. Who may release
it then (the tenant's records administrator through a reopened door, an
operator, or nobody, the hold outliving the tenant's other data) is
not decided here. Answered by the product owner on 2026-12-05 (A010,
option (a)): the tenant's offboarding is refused while a hold stands; no
operator power to release a tenant's hold and no override (As built A010).

## As built

### T99a Retention rules and status (migration 000316)

- `internal/config`: `companies[].retention[]` (`RetentionRule`,
  `retention.go`), its validation, its tier and its list key, and
  `config.RetentionEnds`.
- `internal/ledger`: `Calendar.Years`, a legal entity's set-up fiscal
  years with their first and last days, published for the port.
- `internal/records`: the leaf context with `StatusOf` and the handler of
  `GET /v1/retention-status`; `app.Records` wires it.
- Migration 000316: the permission `records.retention.read`
  (`db/records_test.go`).
- Walkthrough `step_retention` (step 90): Rhea, the records
  administrator, reads that Maple has no rule and nothing past
  retention; Ada sets ten years for journal entries through a tier 3
  change, replayed and approved by Priya and Carla, and the migrated prior year is kept until
  ten years after its last day; a rule of zero years, activated the same
  way, puts the prior year past retention and leaves the current year
  within it; personal data has no rule, and an unknown kind is refused.
- Decided by default while building: the defaults 1 to 5 above.
- Tier 3 (product owner, 2026-11-13, po:2026-11-13): the rule of
  `internal/config` `diff.go` makes every change of
  `companies[].retention[]` tier 3, so a change waits for the
  simulation and regression evidence and two approvers; T99a had built
  it tier 2 (`TestRetentionTier`, the walkthrough's `retention_rule`).

### T99b Archiving runs (migration 000317)

- Migration 000317: the schema `records` with its outbox and inbox, the
  table `records.archiving_run` (§6; its checks, the partial unique index
  `archiving_run_once`, the trigger `archiving_run_settled_fixed` and the
  column grants, `db/records_test.go`) and the permission
  `records.archive.run`.
- `internal/ledger`: `Archive`, the port's `YearClosed` and `Entries` (one
  statement over the year's entries and lines).
- `internal/records`: `RequestRun`, `Run`, `Runs`, `File` and their
  handlers (`archive.go`, `archive_api.go`); the file and manifest
  (`archive_file.go`); the worker `Archiver` (`archiver.go`), started by
  `erp-server` on every replica with object storage; `archived` in the
  status. `blobstore.KindArchives`. ArchivingRunCompleted in
  `api/asyncapi.yaml` (not a webhook event).
- Walkthrough `step_retention` (step 90, `retention_archive`): under the
  zero-year rule Rhea archives the prior year, closed by step 42's
  sign-off; the archiver completes the run, the file downloaded matches the
  run's SHA-256 and has one line per entry, as many as the ledger lists
  for the year; a second request answers the run; the year reads as
  archived; the current year is refused as not past retention.
- Decided by default while building: the defaults 6 to 10 above.
- Security posture (§5, product owner 2026-11-12): archiving deletes
  nothing; the run writes two objects and one row of its own.

### T100a Personal data inventory (migration 000318)

- `internal/records`: `Inventory` and `SchemasWithout` (`inventory.go`),
  `Subject` and the handlers of `GET /v1/personal-data-inventory` and
  `GET /v1/personal-data-inventory/subjects/{kind}/{id}`;
  `TestInventoryCoversTheDatabase`, `TestPersonalDataSubjectBudget`
  (p95 0.1 s for a principal with 200,000 audit events).
- Migration 000318: the permission `records.privacy.read`
  (`db/records_test.go`).
- Walkthrough `step_privacy` (step 91): Petra, the privacy officer, reads
  the inventory (the partner's name and bank details, the audit trail's
  client addresses among it) and Tyrell's rows per entry, counts and no
  value; her own name is counted once; an unknown kind is refused.
- Decided by default while building: the defaults 11 to 13 above.

### T100b Personal data blocked (migration 000336)

- Migration 000336: `partner.business_partner.personal_data_blocked_at`
  with `business_partner_personal_data_blocked_check`, and the
  permissions `partner.privacy.block` and `partner.privacy.read_blocked`
  (`db/partner_privacy_test.go`).
- `internal/ledger`: `OpenItems.OpenCompanies`, the companies with an
  open item of a partner, read company by company through
  `journal_line_partner`.
- `internal/partner`: `BlockPersonalData`, `UnblockPersonalData` and
  their handlers, the masking of the partner's reads, bank accounts,
  changes and possible duplicates, `Payees.Names` and
  `Payees.BankAccounts` (`privacy.go`), the refusal of changes while the
  data is blocked; `app.go` wires the port `OpenItems`.
- `internal/records`: `partner.partner_change.possible_duplicates` in the
  inventory (category `name`, no subject link: the partners it names are
  not the change's own).
- `internal/analytics/extract`: the partners snapshot copies a blocked
  partner's name masked.
- BusinessPartnerUpdated gains `personal_data_blocked_at` within v1.
- Walkthrough `step_privacy` (step 91, `privacy_block`): Petra, given the
  privacy officer's role, is refused blocking Tyrell, who has open items;
  Alex's consultant Ivy Moreau, whose invoice is posted and reversed, is
  blocked; Ben reads her name, address, bank account and the ledger's
  name for her masked, Petra in full; a new invoice for her is refused
  (`payables.supplier_not_usable`).
- Decided by default while building: the defaults 14 to 18 above.

### T100c Deletion runs (migration 000337)

- Migration 000337: `partner.business_partner.personal_data_deleted_at`
  with `business_partner_personal_data_deleted_check` and the trigger
  `business_partner_personal_data_deleted_fixed`; the triggers
  `address_personal_fixed` and `bank_account_personal_fixed` with the
  column grants for blanking, and `address_end` and `bank_account_end`
  recreated with a `WHEN` clause letting blanking alone through
  (`partner.address_blanked`, `partner.bank_account_blanked`); the tables
  `records.deletion_run` and `records.deletion_run_subject` (their checks,
  the guard `personal_data_not_deleted`,
  `deletion_run_one_queued`, the settled-fixed triggers and the column
  grants); the permission `records.privacy.delete`
  (`db/personal_data_deletion_test.go`).
- `internal/partner`: `Privacy.Blocked` and `Privacy.Blank`
  (`deletion.go`); `personal_data_deleted_at` on the partner, unmasked;
  `unblockPersonalData` refused once deleted
  (`partner.personal_data_deleted`).
- `internal/platform/pagination`: `InMemory`, a page of rows read whole.
- `internal/records`: `Eligible`, `Preview`, `RequestDeletion`,
  `DeletionRun`, `Subjects` and their handlers (`deletion.go`, `deletion_api.go`), the worker `Deleter`
  (`deleter.go`), started by `erp-server` on every replica;
  `app.Records` wires `partner.Privacy`. `records` now imports the
  partner context's published types (`internal/layout`).
  PersonalDataDeleted in `api/asyncapi.yaml` (not a webhook event).
- Walkthrough `step_privacy` (step 91, `privacy_delete`): Ada sets a
  personal data rule of zero years through a tier 3 change; Petra's
  preview lists Ivy Moreau by number; the run is started, the deleter
  blanks her; her name and bank account read `[deleted]`, the account is
  ended, her invoice still reads and the ledger names her by number; her
  block can no longer be lifted.
- Decided by default while building: the defaults 19 to 23 above.

### Skip reasons (migration 000344, review:batch74)

- Migration 000344: `records.deletion_run_subject.skip_reason`, one of
  four (`deletion_run_subject_skip_reason_check`), on a skipped subject
  only (`deletion_run_subject_skip_reason_skipped_check`), fixed with the
  rest of a settled subject; expand-only, so a subject skipped before it
  has none (`db/personal_data_deletion_test.go`).
- `partner.Privacy.Blank` returns why it left a partner (`Skip*`
  constants, "" for blanked) instead of a boolean; the deleter keeps it
  on the subject and in the skip's audit detail; `skip_reason` on
  `PersonalDataDeletionSubject` (open enumeration). Walkthrough
  `privacy_delete` lists it with a skipped subject's status.

### Archive files in parts (migration 000345, review:batch75)

- The archiver no longer builds a year in memory: it encodes entries
  through `internal/platform/jsonl` into parts of at most 50,000 entries
  or 32 MiB (`records.ArchivePartEntries`, `ArchivePartBytes`), hashing
  the whole file as it goes, and holds the first part until a second
  shows the file needs parts, so at most two parts are in memory. A year
  within one part is written whole under `<run id>.jsonl`, as before; a
  larger one as `<run id>.part-<n>.jsonl`, each kept write-once (the same
  bytes again are taken as written, a run again after a lost commit).
- Migration 000345: `records.archiving_run.parts` (jsonb, two or more,
  only on a run with a file, `archiving_run_parts_check`;
  `db/records_test.go`); `object_key` names the first part.
- API: `ArchiveFile.parts` (`ArchiveFilePart`: part, name, SHA-256, size,
  entries) and `part` on `GET /v1/archiving-runs/{id}/file`, each part
  checked against its SHA-256; a file in parts is not handed out whole
  (409 `records.archive_in_parts`), since a response is held whole until
  its transaction ends; a part it does not have is 404. A file within one
  part is its part 1.
- Decided by default: the parts are the stored form, not a transport (the
  manifest names them, so an auditor checks each part and the whole);
  the format stays `agentic-erp.records.journal_entry.v1`, a manifest of a
  file in parts adding `parts`.

### A010 Offboarding refused while a hold stands (no migration)

- The product owner's answer of 2026-12-05 to A007's question (option
  (a), security posture): a tenant is not offboarded while any legal hold
  of it stands, so none is left that nobody can release. No operator
  power to release a tenant's hold and no override are built.
- `controlplane.Service.Transition`, the only writer of the status
  `offboarded` (the operator's `:offboard`, `erp tenants offboard`, a
  restored cell's offboarding again), counts the active holds through
  `records.TenantHolds` (port `offboarding.Holds`) in its own
  transaction, after the status check and before the change: 409
  `tenancy.legal_hold` naming how many holds stand, audited as
  `tenancy.tenant.offboard` refused; nothing else changes. A control
  plane without the reader wired refuses to offboard.
- `PlaceHold` checks, after taking the hold lock shared, that the tenant
  was not offboarded while it waited (403 `tenancy.tenant_inactive`).
- The erasure's refusal (A007) stays the backstop for a tenant offboarded
  with a standing hold, which the product can no longer produce and of
  which main had none on 2026-12-05 (no holds there yet);
  resolving one is by hand and not built (ADR-0021 As built A010).
- API: the description of `offboardTenant` and of the Conflict response
  (api/control.yaml); no new operation, code or migration.
- Tests: `TestOffboardingRefusedWhileHeld`, `TestOffboardingHeldFailures`
  (controlplane), `TestLegalHoldAfterTheOffboarding` (records), the held
  tenant offboarded again in `TestReconcileDirectory` (drverify);
  walkthrough `step_retention` (retention_offboarding: a hold placed,
  the offboarding refused, the hold released, the tenant offboarded,
  exported and erased).
- Decided by default: 33 to 35 above.

### A007 A leaving tenant's erasure refused while a hold stands (no migration)

- The product owner's answer of 2026-12-04 to V494's question: erasure
  is refused while a hold stands. No override ("erase anyway") is built,
  deliberately: one would be the product owner's decision; nor holds that
  outlive the tenant or a partial erasure around held data.
- `records.TenantHolds.Active` counts the tenant's active holds in the
  caller's transaction (the application role in the tenant's scope:
  row-level security on, no new grant) after taking the tenant's advisory
  lock `records.legal_hold` exclusively; `PlaceHold` takes it shared
  before it writes. A hold being placed when the erasure counts commits
  first and is counted; one placed after waits until the erasure ends.
  The offboarding worker reads it through its port `offboarding.Holds`,
  which the composition root wires (records is a leaf).
- The erasure itself (ADR-0021 As built A007) counts in the transaction
  that deletes the objects and the rows, before either.
- API: 409 `tenancy.legal_hold` on `eraseTenant` (api/control.yaml); no
  new operation.
- Tests: `TestErasureRefusedWhileHeld` (operator twice, the worker's
  rounds twice, a hold released, every hold released),
  `TestErasureHeldFailures` (offboarding), `TestLegalHoldBeforeTheErasure`
  (both orders), `TestTenantHoldsFailures` (records), the hold placed
  between the read and the erasure in
  `TestTenantsLifecycleThroughTheControlPlane` (controlplane), a held
  tenant in `TestReconcileDirectory` (drverify); walkthrough
  `step_retention` (retention_offboarding: two leaving tenants, one hold
  released and erased, one held and refused).
- Decided by default: 30 to 32 above.

### V494 Legal holds (migration 000574)

- Migration 000574: `records.legal_hold` (scope `business_partner` with
  partner id and number, or `fiscal_year` with company and year,
  `legal_hold_target_check`; reason; release with when, by whom and why
  together, `legal_hold_released_check`; released once,
  `legal_hold_released_once`; the application updates only the release
  columns, and deletes none); `legal_hold` added to
  `deletion_run_subject_skip_reason_check`; the permission
  `records.legal_hold.manage`. The down refuses while any hold, active or
  released, or a subject skipped for one exists (`legal_holds_kept`,
  review round 1) (`db/legal_hold_test.go`).
- API: `GET/POST /v1/legal-holds`, `GET /v1/legal-holds/{id}`,
  `POST /v1/legal-holds/{id}:release` (four operations, human-only);
  `legal_hold` on `RetentionYear` and `PersonalDataDeletionSubject`,
  `held_count` on `PersonalDataDeletionPreview`, `records.legal_hold` on
  `createArchivingRun` and as an archiving run's `failure_code`.
- Code: `internal/records/legalhold.go`, `legalhold_api.go`; the
  deleter's `blank`, the archiver's and `archivable`'s `yearHeld`; the
  port `Partners` (`partner.Payees`) names a held partner.
- Tests: `TestLegalHolds`, `TestLegalHoldRefusals`,
  `TestLegalHoldStopsArchiving`, `TestLegalHoldStopsDeletion`,
  `TestLegalHoldBeforeTheDeleter`, `TestLegalHoldBeforeTheArchiver`,
  `TestLegalHoldDatabaseFailures`; walkthrough `step_retention`
  (retention_hold) and `privacy_delete`.
- Decided by default: 24 to 26 above.

### V493 Retention periods in the country packs (no migration)

- `config.RetentionRule.source` (optional, more than white space, at
  most 1,000 characters; `config.CheckRetentionRules`, shared with the
  packs); a change of it is tier 3 as the rule is.
- `countrypack`: the optional file `retention.yaml` (`Pack.Retention`),
  each period checked as a rule is and refused without its source or
  for personal data (review round 1);
  `Apply` merges the periods into `companies[].retention[]` by kind
  (`merge3`), the merged rules owning their years (`ownYears`).
- Packs `ca/2026.14` (6 years) and `ae/2026.12` (7 years; 2026.11 is
  V005's, batch 113F's integration): the previous version plus
  `retention.yaml` and the sources, unsigned;
  `LEGAL-PENDING-V493.md` beside each country's versions.
- API: `retention` and `contents.retention_rules` on `CountryPack`
  (`CountryPackRetention`), `source` on `RetentionStatus`; no new
  operation.
- Tests: `TestRetentionPacks`, `TestRetentionApplied`,
  `TestRetentionValidated` (countrypack), `TestCountryPackRetention`
  (configuration), `TestRetentionStatusSource` (records),
  `TestRetentionRuleString` and the source cases of
  `TestRetentionRulesValid` (config); walkthrough `step_retention`
  (retention_pack) and `step_uae`.
- Decided by default: 27 to 29 above.

### V231 Customers' contact persons under §9 to §12 (migration 000656)

A customer's contact persons (ADR-0063 As built V231) take the partner's
treatment, with no new posture: their name, function, department,
e-mail address and telephone number are inventoried (§9) with the
partner as subject (§10); while the partner's personal data is blocked
(§11) they are masked to a caller without `partner.privacy.read_blocked`
and neither added nor changed; a deletion run (§12) blanks them with the
partner's other rows (`blankContacts`), and the database then admits no
other change (`contact_person_personal_data_deleted`). Audit records
name fields, never values, and no event carries them. Blocking or erasing
one contact person while the customer stays is not built ("later":
blocking of contact persons).
