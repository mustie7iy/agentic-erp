# ADR-0078: Controls and risks

**Status:** accepted (T98a, 2026-11-12; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T98a's and T98b's last commit;
§10-§13 added by T98c, 2026-11-13; §14 added by T98d, 2026-12-01,
decided by default in the depth phase; its permission changed by T98e,
2026-12-02, as the product owner decided on 2026-12-01; §15 by T98f,
2026-12-02). It decides
the governance, risk and compliance context and the slices T98a to T98c
(`docs/design/plan-breadth-week3.md`, Lane C), each of which records what
it built under "As built". The defaults taken and the questions left are
listed at the end for the product owner's digest.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's area GRC and security has the placeholders Control library, SOX
control mapping and Risk register. `plan-breadth-week3.md` details them
as the slices T98a (a control library with test results), T98b (the
control matrix) and T98c (the risk register) in a new context `grc`, and
asks T98a to write this ADR.

What the design already settles:

- A leaf context reads others through ports and nothing imports it
  (ADR-0051 §2); the plan names `grc` as one: "it reads identity
  (permissions, SoD rules) and the configuration through ports; it posts
  nothing".
- ADR-0003 (RLS), ADR-0007 (outbox), ADR-0008 (changes with the caller's
  version), ADR-0010 (permissions, agents), ADR-0011 (audit), ADR-0053
  (slices, headless first).
- 04 §4.3: there are no hard deletes and no `DELETE`; a state changes
  through a custom method, a document's fields through `PATCH`.
- The plan's default 11: the control library, the control matrix and the
  risk register ship empty; framework references are the tenant's free
  text.
- Week 3's rules (product owner, 2026-11-12): no segregation-of-duties
  rule is added by a slice; events go to the context's outbox and none is
  offered as a webhook event until a consumer asks.

Nothing settles what a control and a test hold, what "the last test" is,
or what is closed to agents beyond the plan's "recording a test is closed
to agents". This ADR decides them at the level the slices need.

## Decision

### 1. A leaf context `grc`

A new bounded context `grc` (schema `grc`, package `internal/grc`) with
its own outbox and inbox, registered in `outbox.Contexts`. It is a leaf
(`internal/layout`): no context imports it, and it imports no other
context. What it reads of another context it reads through a port it
declares in types of its own, which the composition root wires
(`app.GRC`, `internal/app/grc.go`): principals' names, kinds and statuses
from identity (`People`) and, from T98b, the permission catalog and the
tenant's segregation-of-duties rules (`Access`) and the active
configuration version (`Settings`, §8). It posts nothing and changes nothing outside
its schema. Its data is the tenant's, not a company's: controls per
company come later.

### 2. A control

A control (`grc.control`) is one row of the tenant's control library:

- `code`: the tenant's own code, 1 to 40 letters, digits, dots, dashes
  and underscores, starting with a letter or digit. It is unique in the
  tenant whatever its case (`control_code_once`, 409
  `grc.control_code_taken`) and never changes: tests, links and events
  name the control by it.
- `objective`: what the control is to achieve, a text of up to 1,000
  characters.
- `process`: the process it belongs to, in the tenant's own words, up to
  100 characters without white space around it. It is free text, not a
  list: the product has no process catalogue to refer to, and the
  library is filtered by its exact text.
- `owner_id`: a person of the tenant who is active when named (422
  `grc.invalid_owner` for an agent, a service or a person not active).
  The owner is checked when a control is recorded and when a change
  names another owner, not later: a control whose owner has left stays
  readable and changeable, and shows the owner's name as it is.
- `frequency`: `continuous`, `daily`, `weekly`, `monthly`, `quarterly`,
  `yearly` or `ad_hoc`, an open enumeration.
- `nature`: `manual` (a person performs it) or `automated` (the system
  does).
- `status`: `active`, or `retired` for good.

`POST /v1/controls` records it active. `PATCH /v1/controls/{id}` changes
its objective, process, owner, frequency or nature at once with the
caller's version (ADR-0008): the row is read under a lock, the version
compared, and a change that leaves it as it is refused (422
`grc.nothing_to_change`). There is no approval of a change in the first
version. `POST /v1/controls/{id}:retire` retires it once (409
`grc.control_retired` after): a retired control changes no more, takes no
test, keeps its code, and is still read with its tests. The database
holds the rules that do not depend on another context: the checks on
each column, the unique code, the update grant without `code`, no delete
grant, and a trigger that refuses any change of a retired row
(`control_retired_fixed`).

No control is shipped: a tenant's library starts empty (the plan's
default 11).

### 3. A test

A test (`grc.control_test`) is the result of testing a control once:
`tested_on` (a date), `result` (`passed` or `failed`), `note` (what was
seen and where the evidence is kept, up to 2,000 characters) and
`tested_by`, the caller. It is insert-only (`platform.forbid_mutation`,
no update or delete grant): a correction is another test.

- `POST /v1/controls/{id}/tests` records one on an active control. The
  control's row is locked, so a test and a retirement never pass each
  other; the control's version does not move, since nothing the control
  says changed. The version, and the ETag it is, guard what the control
  says, not its last test: a conditional read of a control, should one
  be built, must not answer "not modified" by the version alone.
- `tested_on` is the database's date today or earlier (422
  `grc.test_in_future`), the date identity judges a grant's validity by
  (`database.Today`). The library is the tenant's, not a company's, so
  no company's time zone applies.
- Recording a test is a person's: `x-agent: false` and a permission of
  its own, `grc.control.test`. A test states what a person saw; an
  agent's finding is a recommendation (T105f), which a person may then
  record as a test.

The control's **last test** is the test with the latest `tested_on` and,
among several of one date, the one recorded last (the latest id, a
UUIDv7). It is computed on read (`control_test_latest`), not stored on
the control: a test dated earlier than one already recorded never
becomes the last.

### 4. The library read

`GET /v1/controls` lists the tenant's controls by code in cursor pages,
each with its owner's name and its last test, filtered by `process`
(exact), `status`, `owner_id` and `last_result` (`passed`, `failed`, or
`none` for the controls never tested). Retired controls are listed
unless the status filter leaves them out. `GET /v1/controls/{id}` gives
one; `GET /v1/controls/{id}/tests` its tests, the last test first,
filtered by result.

### 5. Events and audit

Every change writes an audit record on the control
(`grc.control.create`, `.change` with the names of the fields changed,
`.retire`, `.test` with the test's id, date and result) and publishes
`ControlChanged` (`com.example.erp.grc.control_changed.v1`) through the
context's outbox in the same transaction, with `change` (`created`,
`changed`, `retired`, `tested`), the control's code, process, owner,
frequency, nature, status and version, and for a test its id, date,
result and tester. Neither carries the note, a person's free text that
may name people; people are named by id only. The event is not marked
`x-webhook` (week 3's rule).

### 6. Permissions and agents

`grc.control.read` (the library and the tests), `grc.control.write`
(record, change, retire), `grc.control.test` (record a test) and, since
T98e, `grc.control.sign_off` (sign off the controls one owns, §14). None is
an approval permission, and no segregation-of-duties rule is added
between them (product owner, 2026-11-12): the tenant's own rules apply.
The reads and the writes of a control are agent tools as any operation
is (an agent's writes within its autonomy level, 04 §4.13); recording a
test is closed to agents.

### 7. A link

A link (`grc.control_link`) says what enforces a control in the product.
It has a `kind` and a `target`:

- `permission`: a permission code of the platform's catalog
  (`ref.permission`), from which every operation's `x-permission` is
  taken (`api`'s `TestOperations` holds the contract to it). This is what
  "exists in the contract" means for a permission.
- `sod_rule`: the id of a segregation-of-duties rule of the tenant
  (`identity.sod_rule`).
- `configuration_path`: a path of the configuration, written as a
  configuration change names a setting (`config.Change.Path`):
  `companies[3000].release_dual_limit` for a setting,
  `companies[3000]` for a list item, `payments` for a section.

`POST /v1/controls/{id}/links` makes a link on an active control, with
exactly the field of its kind (422 `grc.invalid_link`). What it names
must be there when it is made: a permission of the catalog (422
`grc.unknown_permission`), a rule the tenant has (422
`request.reference_not_found`), a path the active configuration version
has a value at (422 `grc.configuration_path_without_value`). A rule that
is not in force yet, or has ended, can be linked: the tenant may link a
rule it has scheduled, and the matrix shows the link as broken until the
rule starts. A control has one active link to a target (409
`grc.control_link_exists`).

There is no `DELETE` in the API (04 §4.3, `TestOperations`), so the
plan's `DELETE /v1/controls/{id}/links/{link_id}` is built as
`POST /v1/controls/{id}/links/{link_id}:remove`: the link moves to
`removed` once, at the link's own version (`If-Match`), is kept, is left
out of the matrix, and its target can be linked again. Only a person or
an agent removes a link: one that no longer holds stays, shown as
broken. A link does not move its control's version; it has an audit
record on the control (`grc.control.link`, `.unlink`) and
`ControlChanged` (`linked`, `unlinked`, with the link's id, kind and
target). A retired control's links stay as they are.

No foreign key leaves the schema: what a link names may go (a permission
dropped by a later release, a rule ended, a setting removed by a
configuration change) and the link must outlive it to be shown as
broken.

### 8. The control matrix

`GET /v1/control-matrix` is the tenant's active controls by code, each
as `getControl` gives it (with its framework references and its last
test), with its active links and, for each link, whether it **holds** on
the database's date today (`as_of`):

| Kind | Holds while | Otherwise `broken_reason` |
|---|---|---|
| `permission` | the catalog holds the code | `permission_not_in_catalog` |
| `sod_rule` | the rule is in force: `valid_from` ≤ today < `valid_to`, as `authz` judges a rule | `sod_rule_not_started`, `sod_rule_ended`, `sod_rule_not_found` |
| `configuration_path` | the active configuration version has a value at the path or below it | `configuration_path_without_value` |

A value is there when the configuration document, flattened as a
configuration change's paths are (`config.Config.Present`), has a
non-empty setting at the path or below it; custom field definitions
(`extensions`) are not looked at, as `config.Diff` compares them apart.
A permission link shows the permission's description, a rule link the
rule's pair, description and validity, a path link the number of the
configuration version it was looked up in.

Each row has a `link_state`: `holding` (every link holds, and there is
one), `broken` (at least one does not) or `none`. The matrix is filtered
by `process`, by one `framework_reference` and by `link_state`, and
carries `totals` of the controls and links the filters select, over
every page. It is computed at the read and stores nothing: the links
selected are all judged first (identity and the configuration are each
asked once), then the page is read among the controls selected. It is a
report (`x-slo-class: report`, a budget of 3 s at p95) read from one
database state (`x-snapshot: true`).

The matrix shows segregation-of-duties rules and whether the
configuration has a value at a path, which are identity's and the
configuration's to show, so it and the two link operations also need
`identity.access.read` and `config.version.read` (`x-also-permissions`;
04 §4.4: an answer never crosses permissions).

The context reads identity through the port `Access` (the catalog's
descriptions, the tenant's rules) and the configuration through the port
`Settings` (the active version's number and which paths have a value),
both in types of its own, wired by `app.GRC` to `identity.Catalog` and
to `configuration.Settings` with `config.Config.Present`.

### 9. Framework references

`framework_references` on a control is a list of up to 50 texts of up to
200 characters each, the tenant's own references to a framework it
names, in the order it gives them, set when the control is recorded and
replaced as a whole by a change. No framework's text or numbering is
shipped and nothing checks a reference against one (the plan's default
11): a shipped mapping needs a compliance specialist and comes later.

### 10. A risk

A risk (`grc.risk`) is one row of the tenant's risk register:

- `title`: what the risk is, up to 200 characters without white space
  around it; the register is read by it after the score.
- `category`: the tenant's own word for the kind of risk, up to 100
  characters without white space around it, free text as a control's
  process is (§2), and the register is filtered by its exact text. The
  two are refused with 422 `grc.invalid_text` naming the field when
  they have white space around them.
- `owner_id`: a person of the tenant who is active when named, checked
  as a control's owner is (§2, 422 `grc.invalid_owner`).
- `likelihood` and `impact`: the latest rating's (§11), whole numbers
  from 1 to 5; `score` is their product, 1 to 25, generated by the
  database.
- `status`: `open`, or `closed` for good with the reason, when and by
  whom.

`POST /v1/risks` records it open with its first rating, by the caller,
and the controls that mitigate it (§12). `PATCH /v1/risks/{id}` changes
its title, category, owner or controls at once with the caller's version
(ADR-0008); a change that leaves it as it is is refused (422
`grc.nothing_to_change`). `POST /v1/risks/{id}:close` closes it once
with a reason (409 `grc.risk_closed` after), at its version: a closed
risk changes no more and takes no rating, and is still read and listed.
The database holds a closed row fixed (`risk_closed_fixed`) and grants
no delete. No risk is shipped: a tenant's register starts empty (the
plan's default 11).

### 11. A rating

A rating (`grc.risk_rating`) is a likelihood and an impact a person or
an agent gives a risk at a time, with who rated; it is insert-only, the
history of the risk's ratings. `POST /v1/risks/{id}/ratings` rates an
open risk again: the risk's row is locked, the rating recorded, and its
likelihood and impact become the risk's at the next version, so the
ETag a client holds no longer matches. Unlike a control's test (§3), a
rating changes what the risk says, its score and its place in the
register, so it moves the version; it takes no `If-Match`, since a
rating is the rater's judgment now, whatever changed before. A rating
equal to the risk's is recorded too: it says the risk was looked at
again. The latest rating is the one recorded last (the latest id, a
UUIDv7); a rating is not back-dated, so the latest is the one the risk
carries. `GET /v1/risks/{id}/ratings` lists them, the latest first.

### 12. The register, the controls of a risk, events and audit

A risk names the active controls of the library that mitigate it
(`grc.risk_control`), each once (422 `grc.invalid_control` for a
retired control or one named twice, 422 `request.reference_not_found`
for one the library does not have, each naming the entry of
`control_ids`). A change replaces the list as a whole: a control left
out is kept as `removed` with when and by whom, never deleted, and one
added is checked as on recording; a control the risk keeps is not
checked again, so a control retired after it was named stays, shown as
`retired`. The controls added are read `FOR SHARE` in the order of their
ids, after the risk's row is locked: a retirement locks the one control
it retires and no risk, so a risk naming a control and the control's
retirement wait for each other at most one way, and the risk then sees
the control retired.

`GET /v1/risks` lists the register by score, the highest first, then by
title and id, in cursor pages that continue after the last risk's score,
title and id, filtered by status, category, owner and a control the risk
names now. `GET /v1/risks/{id}` gives one, each with its owner's and
latest rater's names and its controls' codes and statuses.

Every change writes an audit record on the risk (`grc.risk.create`,
`.change` with the fields changed and the controls added and removed,
`.rate` with the rating, `.close`) and publishes `RiskChanged`
(`com.example.erp.grc.risk_changed.v1`) through the context's outbox in
the same transaction, with `change` (`created`, `changed`, `rated`,
`closed`), the risk's title, category, owner, likelihood, impact,
score, controls, status and version, and the rating recorded for
`created` and `rated`. Neither carries a closing's reason, a person's
free text. The event is not marked `x-webhook` (week 3's rule).

### 13. Permissions of the register

`grc.risk.read` (the register and the ratings) and `grc.risk.write`
(record, change, rate, close). Neither is an approval permission, and no
segregation-of-duties rule is added (product owner, 2026-11-12). Every
operation of the register is an agent tool as any operation is, within
its autonomy level (04 §4.13): a rating is a judgment of likelihood, not
a statement of evidence seen, as a control's test is (§6).

### 14. A sign-off by the control's owner

A sign-off (`grc.control_sign_off`, T98d) is the control's owner's
statement on whether the control worked in a period: a `conclusion`
(`effective`, `effective_with_exceptions` or `not_effective`) and a
`comment` (up to 2,000 characters), by the owner, when.

- **The period** is the one the control's frequency gives: a month for a
  control performed `continuous`, `daily`, `weekly` or `monthly`, a
  quarter for a `quarterly` one, a year for a `yearly` or `ad_hoc` one
  (`grc.sign_off_period_kind`, the one place the rule is written). The
  API writes it `2026-11`, `2026-Q4` or `2026` and gives its first and
  last day; a period of another kind is refused (422
  `grc.sign_off_period_mismatch`, naming the form expected). The
  periods are calendar ones by the database's date, as a test's date is
  (§3): the library is the tenant's, not a company's, so no fiscal year
  variant or time zone applies. The current period, or an earlier one,
  is signed off; one that has not started is refused (422
  `grc.sign_off_period_in_future`). The current period can be signed off
  before it ends: the owner decides when they have seen enough.
- **Who signs.** Only the person the control names as its owner now
  (403 `grc.not_control_owner`), with `grc.control.sign_off`, the
  sign-off's own permission (T98e, product owner 2026-12-01; until T98e
  `grc.control.write`, the library's write, restricted so): the
  permission is necessary, not sufficient, and the write neither gives
  it nor is needed. A sign-off is
  a person's statement, as a test is: `x-agent: false`, and the control
  monitoring and risk agents' never lists name both operations; an
  agent's monitoring result never signs a control off.
- **One per period.** One sign-off stands per control and period
  (`control_sign_off_once`, 409 `grc.control_signed_off`). It is
  replaced only by withdrawing it, at its version (`If-Match`), with a
  reason, by the control's owner now (`POST …/sign-offs/{id}:withdraw`):
  it is kept as `withdrawn` with the reason, who and when, and the period
  can be signed off again. A retired control is neither signed off nor
  has a sign-off withdrawn (409 `grc.control_retired`).
- **Locks.** Signing off and withdrawing lock the control's row first,
  as a test, a link, a change and a retirement do, then (to withdraw)
  the sign-off: a sign-off never passes a retirement or a change of
  owner. The control's version does not move.
- **Reads.** A control (`getControl`, `listControls`, the matrix's rows)
  gives its `current_period`, whether a sign-off stands for it
  (`current_period_signed_off`) and its `last_sign_off`, the standing one
  of the latest period. The library is filtered by
  `current_period_signed_off`: `false` lists the sign-offs still to
  come. `GET /v1/controls/{id}/sign-offs` lists a control's sign-offs,
  withdrawn ones too, the latest period first.
- **Audit and events.** `grc.control.sign_off` and
  `grc.control.withdraw_sign_off` on the control, with the sign-off's id,
  period and conclusion; `ControlChanged` (`signed_off`,
  `sign_off_withdrawn`) with `sign_off` (id, period, conclusion, status,
  signer). Neither carries the comment or the reason, a person's free
  text.
- **Not yet.** A sign-off is no condition of a period close (ADR-0058),
  and test plans, issues and evidence files do not feed it: each stays
  in the control library's later variants.

### 15. Inherent and residual ratings

A risk is rated twice on the register's one scale (§10, §11: a
likelihood and an impact from 1 to 5, their product the score): before
its controls, its inherent rating, and after them, its residual rating
(T98f, the depth phase's first item of the register's variants). A
rating says which it is (`kind`, `inherent` or `residual`; `inherent`
when a request names none, so a client of the first version rates as it
did). The risk's `likelihood`, `impact`, `score`, `rated_at` and
`rated_by` keep their names and are the inherent rating's: every risk and
rating recorded before T98f was rated before its controls in the
register's own words ("the controls that mitigate it" are named beside
the rating), so the existing rating becomes the inherent one, and its
ratings are inherent ones (migration 000552, expand only). The residual
rating (`residual_likelihood`, `residual_impact`, `residual_score`, with
who rated it and when) is absent until a person rates it; it is never
derived from the inherent rating or the controls' tests.

Controls lower a risk and never raise it, so the residual likelihood and
the residual impact are each at most the inherent one: the rule is the
database's (`risk_residual_within_inherent` on the risk's row, which
holds both), so it refuses a residual rating above the inherent one and
an inherent rating below the residual one alike, 422
`grc.residual_above_inherent`. Each scale is compared on its own rather
than the scores: a residual of 5 by 1 under an inherent 2 by 4 has a
lower score but a likelihood controls could not have raised. A residual
rating needs no control named on the risk: the plan asks for none
(plan-breadth-week3 §T98c, Later), and a risk may be lowered by what the
library does not hold.

The register is ordered by `order_by`: `score` (the inherent score, the
default, highest first) or `residual_score`, each `asc` or `desc`, then
by title and id; a risk not rated residually comes after every risk that
is, either way. It is filtered by a least inherent score (`score_min`)
and a least residual score (`residual_score_min`, which leaves out a
risk not rated residually). A rating's audit record keeps its kind and
the risk's rating of that kind before it (null for a first residual
rating) beside the new one; `RiskChanged` carries the residual
likelihood, impact and score (null until rated) and its `rating`'s
`kind`. Rating stays `grc.risk.write`'s (§13): no permission is added.

The risk agent (ADR-0072, T105g) reads both ratings and names on a
`rate_again`'s first line which one it proposes ("Rate inherent: …" or
"Rate residual: …"); its run refuses a proposal the register would
refuse (a residual above the inherent, an inherent below the residual).
Rating is still none of its tools (its `Never`).

## Alternatives

- **The last test stored on the control.** It makes the library's filter
  by last result an index read, but a test recorded for an earlier date
  would have to decide whether it replaces it, and the control's version
  would move with every test. Computed on read, one index reads it, and
  a library holds hundreds of controls, not millions.
- **A process list in the configuration.** It would make `process` a
  reference. Nothing else in the product names processes yet, so a list
  would be configuration with one reader; free text filters as well and
  ships nothing.
- **Tests that can be corrected.** A test is evidence: what was recorded
  stays, and the later test is the correction, as an audit event's is.
- **`grc` importing identity's types**, as `credit` imports the
  ledger's. The plan asks for ports; the context needs three fields of a
  principal, and owning their type keeps `internal/layout`'s table
  without a row for it.

- **A rating that does not move the risk's version**, as a test does
  not move a control's. The score is what the register is read by and
  what a reader of the risk acts on, so the version, and the ETag, say
  when it changed; storing the latest rating on the risk lets the
  register be read by an index on the score.
- **The controls of a risk as a list on its row.** A table with a
  foreign key holds that each control is the library's, keeps when a
  control was left out, and gives the filter by control an index.

## Consequences

- A tenant can state its controls and what testing them showed, and an
  agent or an auditor reads both through the API.
- The library says nothing about whether a control is effective beyond
  its last test: test plans, sign-off, issues and remediation come later.
- `process` being free text, two spellings are two processes; the
  filter is exact.
- A link's state is as good as what it names: a permission link says the
  permission exists, not who holds it; a path link says the setting has
  a value, not which.
- A person in a time zone ahead of UTC cannot date a test on their own
  today during the hours UTC is still on the day before; they date it
  the day before or record it later.

## Defaults chosen (for the product owner's digest)

1. A control's code is unique whatever its case and never changes; a
   retired control keeps it.
2. The process is free text; the frequency is one of seven values and
   the nature `manual` or `automated`.
3. The owner is an active person when named; an owner who leaves later
   stays on the control.
4. A control is changed at once by its permission, without approval;
   retired once, never deleted.
5. A test may be dated in the past, never after the database's date
   today; the last test is by test date, then by when it was recorded.
6. Recording a test has its own permission and is closed to agents;
   recording and changing controls is open to an agent with the
   permission and autonomy level 2.
7. `ControlChanged` is also published for a test, without the note; it
   is no webhook event.
8. Retired controls are listed unless filtered out.
9. A link is removed with `POST …/links/{link_id}:remove` and kept as
   removed, not with `DELETE` as the plan wrote it: the API has no
   `DELETE` (04 §4.3).
10. A link to a segregation-of-duties rule holds only while the rule is
    in force today; a rule that has not started is shown as broken
    (`sod_rule_not_started`), and can be linked.
11. A configuration path is written as a configuration change names a
    setting; it has a value when a setting at or below it is not the
    empty text, so a number or a switch always has one while its item
    exists. Custom field definitions are not looked at.
12. What a link names must be there when the link is made.
13. The matrix and the link operations also need `identity.access.read`
    and `config.version.read`.
14. The matrix lists active controls only, with totals of what its
    filters select; `ControlChanged` is also published for a link made
    or removed.

15. A risk's category is free text, filtered by its exact text, as a
    control's process is; its title and category have no white space
    around them.
16. The first rating is given when the risk is recorded and is the
    first of its ratings; a rating is a person's or an agent's, by
    `grc.risk.write`, and moves the risk's version without `If-Match`.
17. `GET /v1/risks/{id}/ratings` reads the ratings, the latest first,
    which the plan does not list: "each rating keeps who rated and
    when" needs a read.
18. A control left out of a risk is kept as removed; a control retired
    after it was named stays on the risk, shown as retired.
19. The register lists closed risks unless the status filter leaves
    them out; it pages by score, title and id without `order_by`.
20. `RiskChanged` carries the title and category but not a closing's
    reason; it is no webhook event.

21. A control is signed off by the month (continuous, daily, weekly,
    monthly), the quarter (quarterly) or the year (yearly, ad hoc),
    calendar periods by the database's date.
22. The current period may be signed off before it ends; a period not
    started may not; earlier periods may.
23. Only the control's owner signs, with `grc.control.write` (since
    T98e `grc.control.sign_off`, the product owner's answer below); the
    owner now, not the signer, withdraws a sign-off.
24. The comment is required whatever the conclusion; the withdrawal's
    reason is required.
25. A sign-off has a version of its own, which its withdrawal takes as
    `If-Match`; neither moves the control's version.
26. The latest sign-off shown on a control is the standing one of the
    latest period; a withdrawn one is listed, never shown as the latest.

27. The rating a risk carried before T98f, and every rating before it,
    is its inherent rating; the residual rating is empty until rated
    (the brief's rule; the register's text names the controls beside the
    rating).
28. Inherent and residual are rated on the register's one scale, both
    pairs of likelihood and impact; no other scale, threshold or
    appetite is added.
29. The residual likelihood and impact are each at most the inherent
    one, compared scale by scale, not by score; a database rule, refused
    whichever rating moves.
30. A residual rating needs no control named on the risk (the plan asks
    for none).
31. `kind` defaults to `inherent`, and the existing fields keep their
    names as the inherent rating's (an added field, not a rename: no
    breaking change).
32. The register's `order_by` takes `score` and `residual_score` in
    either direction (a field alone ascending, as `order_by` reads
    everywhere; the default stays `score desc`); a risk not rated
    residually comes last either way; the least-score filters are
    `score_min` and `residual_score_min`.
33. The risk agent's `rate_again` names the kind on its first line
    ("Rate inherent:" or "Rate residual:"); the first version's "Rate:"
    is refused, as it does not say which rating it means.

## Questions

From T98d, for the product owner: should signing off a control have a
permission of its own (say `grc.control.sign_off`), so that an owner
need not hold `grc.control.write`, which also lets them record, change
and retire any control? The slice uses the write permission restricted
to the owner, as the brief asked, and adds no permission (security
posture). Answered by the product owner on 1 December 2026: yes, as a
later slice (tracker leaf, src po:2026-12-01); built by T98e (As
built).

None for the product owner or a specialist from T98a or T98b. One fact
for the coordinator: the plan's walkthrough line for T98b ("linked ... to
the SoD rule of the walkthrough's tenant; the matrix shows both links as
holding") cannot be met on a tenant's first day. That tenant has no
`identity.sod_rule` row, and identity refuses a rule that a principal
would break on its first day while the administrator's role holds every
permission and a grant ends tomorrow at the earliest. The step shows the
rule's link as not started (As built, T98b); T105f's step meets the same
limit.

## As built

### T98a Control library with test results (migration 000304)

- Migration 000304: schema `grc` with its outbox and inbox;
  `grc.control` and `grc.control_test` as §2 and §3 describe them; the
  permissions `grc.control.read`, `.write` and `.test`. Schema tests in
  `db/grc_test.go`.
- `internal/grc`: `Record`, `Change`, `Retire` and `RecordTest` with the
  handlers of `POST /v1/controls`, `GET /v1/controls`,
  `GET /v1/controls/{id}`, `PATCH /v1/controls/{id}`,
  `POST /v1/controls/{id}:retire`, `POST /v1/controls/{id}/tests` and
  `GET /v1/controls/{id}/tests`. The port `People` is wired to
  `identity.People` by `app.GRC`.
- `ControlChanged` in `api/asyncapi.yaml` (channel `grc`).
- Refusals beyond §2 and §3: a process with white space around it is 422
  `grc.invalid_process`; a frequency, nature or result the contract does
  not list, and a text of white space alone, are 422
  `request.validation_failed` naming the field.
- Walkthrough `step_controls` (step 76): Olive, the compliance officer,
  records the control PAY-01 on the release of payment runs, owned by
  Tara; a second control with the code in another case is refused; she
  records a test as passed with a note; a test dated after today is
  refused; the library, filtered by process and last result, shows the
  control with its last test.
- Decided by default while building: the defaults 1 to 8 above.

### T98b Control matrix (migration 000305)

- Migration 000305: `framework_references` on `grc.control`
  (`grc.framework_references_valid`) and `grc.control_link` as §7
  describes it, with a trigger that refuses any change of a removed
  link. Schema tests in `db/grc_test.go`.
- `internal/grc`: `Link`, `Unlink` and the matrix (`selected`, `judged`)
  with the handlers of `POST /v1/controls/{id}/links`,
  `POST /v1/controls/{id}/links/{link_id}:remove` and
  `GET /v1/control-matrix`; `framework_references` on `createControl`,
  `updateControl` and every read of a control.
- Published by other contexts for the ports: `identity.Catalog`
  (`Permissions`, `SodRules`) and `config.Config.Present`.
- `ControlChanged` gains `link` and the changes `linked` and `unlinked`.
- `TestMatrixBudget`: 2,000 active controls with 6,000 links and 20,000
  tests, each read within 3 s at p95.
- Walkthrough `step_control_matrix` (step 77): Olive gives PAY-01 a
  framework reference and links it to the permission
  `payments.run.release` and to the setting
  `companies[3000].release_dual_limit`, both holding. The walkthrough's
  tenant has no segregation-of-duties rule: the rule that whoever
  proposes a payment run does not release it is built into payments, not
  a row of `identity.sod_rule`. Ada makes one (administering access
  against releasing payment runs): identity refuses a rule its
  administrator would break today, and a grant ends tomorrow at the
  earliest, so the rule starts tomorrow and its link is shown as broken
  (`sod_rule_not_started`) today. The matrix shows the three links, two
  holding and one broken, with the last test and the totals; a link made
  by mistake is removed at its version.
- Decided by default while building: the defaults 9 to 14 above.

### T98c Risk register (migration 000315)

- Migration 000315: `grc.risk`, `grc.risk_rating` and `grc.risk_control`
  as §10-§12 describe them; the permissions `grc.risk.read` and
  `.write`. Schema tests in `db/grc_test.go`, the triggers' at the
  tables' owner too.
- `internal/grc`: `RecordRisk`, `ChangeRisk`, `Rate` and `CloseRisk`
  with the handlers of `POST /v1/risks`, `GET /v1/risks`,
  `GET /v1/risks/{id}`, `PATCH /v1/risks/{id}`,
  `POST /v1/risks/{id}:close`, `POST /v1/risks/{id}/ratings` and
  `GET /v1/risks/{id}/ratings`. The lock order of §12 has its test
  (`TestRiskWaitsForARetirement`).
- `RiskChanged` in `api/asyncapi.yaml` (channel `grc`).
- Walkthrough `step_risks` (step 89): Tara, the treasury manager,
  records the risk of duplicate payments with step 76's control PAY-01,
  rated 2 by 4 (score 8); a control named twice and a likelihood of 6
  are refused; she rates it again 1 by 4 and the risk carries score 4
  at version 2, its ratings the latest first; a second risk rated 3 by
  5 lists first, is closed with a reason and takes no further rating;
  the open register shows the first risk with its score and control.
- Decided by default while building: the defaults 15 to 20 above.

### T98d A control signed off by its owner (migration 000542)

- Migration 000542: `grc.sign_off_period_kind` and
  `grc.control_sign_off` as §14 describes them, with a trigger that
  refuses any change of a withdrawn sign-off. Its down refuses, rather
  than drops, any sign-off (06 §6.4; added in batch 106F's integration).
  Schema tests in `db/grc_test.go` (`TestControlSignOffRules`,
  `TestControlSignOffWithdrawnFixedForTheOwner`, `TestSignOffPeriodKind`,
  `TestControlSignOffDownRefused`) and `TestDownsRevert`.
- `internal/grc`: `RecordSignOff` and `WithdrawSignOff`
  (`signoffs.go`) with the handlers of
  `POST /v1/controls/{id}/sign-offs`,
  `GET /v1/controls/{id}/sign-offs` and
  `POST /v1/controls/{id}/sign-offs/{sign_off_id}:withdraw`
  (`signoffs_api.go`); every read of a control gives its current period,
  whether it is signed off and its latest sign-off (`controlSelect`), and
  `listControls` takes `current_period_signed_off`. The lock order has
  its test (`TestSignOffWaitsForARetirement`).
- `ControlChanged` gains `sign_off` (null for every other change; not
  required in the schema, since an event changes only additively within
  v1, ADR-0041, `cmd/eventcompat`) and the changes `signed_off` and
  `sign_off_withdrawn`.
- `controlagent.Never` and `riskagent.Never` name `createControlSignOff`
  and `withdrawControlSignOff` (ADR-0072's table).
- The audit evidence export (ADR-0011, T101a) lists no controls, so it
  gains nothing: the sign-offs' audit records are among the audit events
  it exports. Evidence per control stays in T101a's Later.
- Walkthrough: `step_controls` (step 76): Tara, PAY-01's owner, signs it
  off for the current month as effective; Olive, who is not the owner,
  is refused; a second sign-off of the month is refused; Tara withdraws
  hers with a reason and signs the month off again, with exceptions; the
  library filtered by `current_period_signed_off=true` shows PAY-01 with
  its latest sign-off. `step_control_agent` (step 105): the library shows
  PAY-01 signed off for the current month and ORG-01 not, and the agent's
  sign-off of ORG-01 is refused (403 `identity.agent_not_allowed`).
- Decided by default while building: the defaults 21 to 26 above.

### T98e The sign-off's own permission (migration 000555)

The product owner's answer of 1 December 2026 to T98d's question.

- Contract: `createControlSignOff` and `withdrawControlSignOff` take
  `grc.control.sign_off` in place of `grc.control.write`; their
  descriptions say so. No handler changes: the operation's
  `x-permission` is the check (`internal/platform/authz`), before the
  owner rule in `signable`, so a caller without the permission is 403
  `identity.permission_missing` naming it, and one with it who is not
  the owner 403 `grc.not_control_owner` as before. Changing an
  operation's permission is not a change oasdiff reports (an extension,
  not the schema), so `api/breaking-accepted.txt` has no entry, as for
  T56f and the customer sales data (ADR-0067 As built, migration
  000394); this section and the operations' descriptions record it.
- Migration 000555 (expand, 06 §6.4, as 000394): the permission, no
  approval one; every role grant of `grc.control.write` in force today
  or from a later day, in every tenant, copied to `grc.control.sign_off`
  for the same days from today at the earliest, in the name of whoever
  made the grant it copies (row-level security off for the migration,
  the grants read under a SHARE lock so none made meanwhile is missed).
  No owner who signs today loses it. Every segregation-of-duties rule
  naming `grc.control.write` in force today or from a later day is
  copied the same way, `grc.control.sign_off` in the write's place
  beside the rule's other permission (the pair in its canonical order,
  the description and maker kept): a rule is judged on the operation's
  permission, so one left on the write alone would stop barring the
  sign-off it barred the day before (review round 1 of T98e). Nobody
  gains or loses access the day it ships. Down removes the grants, the
  segregation-of-duties rules naming the permission and the permission.
  Tests: `TestControlSignOffPermission`,
  `TestControlSignOffPermissionExpand`,
  `TestControlSignOffBarredAfterTheExpand` (db, through `authz.Require`
  and `authz.Effective`; batch 107F's integration), `TestGRCPermissions`,
  `TestSignOffPermission` (grc, a rule on the permission bars the
  owner: 403 `identity.sod_conflict`).
- No role template exists: a tenant's roles are its own (ADR-0010), and
  a new tenant's administrator holds every permission
  (`GrantEveryPermission`), this one with them. The access agent's
  review and the segregation-of-duties checks read the catalogue
  (`ref.permission`) and the contract, so they name the permission with
  no list to change; the matrix links a control to it as to any
  permission (§7).
- People only: both operations stay `x-agent: false`, in
  `controlagent.Never` and `riskagent.Never`; an agent holding the
  permission (the migration copies an agent role's write as any role's)
  is still refused (403 `identity.agent_not_allowed`). `TestNever`
  (controlagent) holds that the two are the only operations needing it.
- Walkthrough `step_controls` (step 76): `finance_staff` no longer holds
  `grc.control.sign_off`; Tara, PAY-01's owner, holding the write, is
  refused (403 `identity.permission_missing`); Ada creates the role
  `control_owner` holding it and gives it to Tara and Tom; Tom, not the
  owner, is refused (403 `grc.not_control_owner`); Tara signs.
- **Decided by default** (for the product owner's digest): (1) the
  expand copies the permission to every role holding the write,
  compliance roles included: a role's purpose is not recorded, so the
  migration cannot tell an owner's role from a compliance officer's;
  the contract half is the tenant's (`endRolePermission`). Product
  owner, 2026-12-04: accepted; the permission stays on the compliance
  roles that received it by the copy. (2) No new
  segregation-of-duties rule is seeded (rules are the tenant's,
  ADR-0010); only the tenant's own rules on the write are carried over,
  as above, unlike 000394, which carried none (a gap listed for the
  coordinator, review:T98e; the product owner, 2026-12-04: closed by
  migration 000576, ADR-0067 As built A006). (3) The copied grants write no audit record and
  publish no event, as no permission seed has. (4) A control's owner is
  still any active person (§2): holding the permission is not required
  of an owner when one is named (`authz.AssignableWith` not applied),
  since that would refuse controls owned today; the refusal comes when
  the owner signs.

### T98f Inherent and residual ratings (migrations 000552, 000553)

- Migration 000552: `grc.risk.residual_likelihood` and
  `.residual_impact` (nullable, 1 to 5, given together,
  `risk_residual_within_inherent`), `grc.risk_rating.kind` (`inherent`
  by default, so every earlier rating is inherent), the indexes
  `risk_by_residual_score` and `risk_rating_latest_of_kind`; checks added
  `NOT VALID` and validated by 000553. Its down refuses while a residual
  rating exists. Schema tests `TestRiskResidualRules`,
  `TestRiskRatingsBecomeInherent`, `TestRiskResidualDownRefused` and
  `TestDownsRevert`'s cases.
- `internal/grc`: `Rate` takes the kind; the risk read carries its
  residual rating (`ResidualRating`); the register's `order_by`,
  `score_min` and `residual_score_min`; the problem of
  `risk_residual_within_inherent`. `pagination.Sort.Parse` reads
  `order_by` for the keysets and the register alike. Tests
  `TestResidualRating`, `TestResidualAboveInherentRefused`,
  `TestRegisterByResidual`, `TestDatabaseFailures`' residual cases and
  `TestResidualColumnsWithoutARating` (a risk's residual columns without a
  residual rating are refused on read, not shown; batch 107F's integration).
- `internal/riskagent`: both ratings in the prompt and the kind on a
  `rate_again`'s first line; `evals/risk` and step 106 replay
  "Rate inherent: …".
- Walkthrough `step_risks` (step 89): Tara rates the two risks after
  their controls (1 by 3 and 1 by 2), a residual rating of 2 by 3 above
  the inherent 1 by 4 is refused, the register ordered by
  `residual_score desc` lists the risk of duplicate payments (residual
  3, inherent 4) before the bank details risk (residual 2, inherent 15),
  and `residual_score_min=3` keeps the first alone.
- Default 19's "without `order_by`" is superseded by default 32.
- `score desc` and `residual_score desc` read their indexes; the `asc`
  orders (title ascending under a key ascending) have none and sort the
  tenant's filtered register, which a register's size allows. A
  register page token issued before T98f (or by a server of the
  previous version during the rolling upgrade) is refused as
  `request.invalid_page_token`: its scope now names the order and the
  least scores.
- Decided by default while building: the defaults 27 to 33 above.
