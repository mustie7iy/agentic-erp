# Canada pack 2026.14: retention periods waiting for the legal specialist (V493)

`2026.14/retention.yaml` suggests one retention period (ADR-0079 §2):
journal entries kept **6 years** after the end of their fiscal year.
2026.14 carries no `sign_off`, so production refuses to apply it until a
legal specialist has confirmed what this file lists; the confirmation is
a later version (2026.14 plus `sign_off`, or with what the specialist
corrects). 2026.13 stays the latest signed-off version. A period decides
only which years an archiving run may archive; archiving deletes nothing
(ADR-0079 §5). Personal data gets no period: its deletion runs only under
a rule the tenant set.

Each fact was read on 2026-12-03 from the primary text, on the Justice
Laws website (consolidated, current to 2026-11-12), unless marked
otherwise. Nothing is stated from memory.

| Fact | Source | Read from the primary text |
|---|---|---|
| Records and books of account, with every account and voucher needed to verify them, kept until six years from the end of the last taxation year they relate to | Income Tax Act, R.S.C. 1985, c. 1 (5th Supp.), s. 230(4)(b) | yes |
| Records kept electronically are retained in an electronically readable format for the same period | Income Tax Act s. 230(4.1) | yes |
| GST/HST records kept until six years after the end of the year they relate to, or another prescribed period | Excise Tax Act, R.S.C. 1985, c. E-15, s. 286(3) | yes |
| A return filed late: six years from the day it was filed | Income Tax Act s. 230(5) | yes (in the lane's research; not shipped: the pack has no per-return period) |
| Records needed for an objection or appeal kept until it is disposed of | Income Tax Act s. 230(6) | yes (not shipped: a legal hold covers it, V494) |
| A corporation's general ledger, minutes and share registers kept until two years after its dissolution | Income Tax Regulations, C.R.C., c. 945, s. 5800(1)(a) | yes |
| CRA's guidance: six years from the end of the last tax year they relate to; permission may be asked to destroy them earlier | canada.ca, "Where to keep your records, for how long and how to request permission to destroy them early" | yes (an authority's publication, not law) |

Questions for the specialist:

1. Reg. 5800(1)(a) keeps a corporation's general ledger until two years
   after dissolution, longer than six years. Should the journal entry
   period of a corporation be "until dissolution plus two years" (which a
   period in whole years after the fiscal year cannot state), or is six
   years right for journal entries other than the general ledger itself?
2. Does a fiscal year align with the "taxation year" of s. 230(4)(b) for
   every company the pilot sets up (a corporation's taxation year is its
   fiscal period)?
3. Amalgamations and wind-ups: does the period run from the
   predecessor's last taxation year?
