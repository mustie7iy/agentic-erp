package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of the cash forms (PO 2026-12-22: a screen for every
// operation without one; ADR-0052 As built 2026-12-16: the form ledger):
// a snapshot taken and exported to a treasury channel, the variance
// commented on and the forecast agent's proposed comments decided, and
// memo records entered, changed, uploaded, realised, cancelled and the
// agent's proposals decided, each form filled in as its page draws it,
// sent wrong once (where a person can get it wrong) and then right, its
// result read on its page, on its list and through the API. The agent's
// proposals are written as its session would leave them: proposing is
// the agent's call, never a person's form.

// liquidity is the stack of a tenant whose approver works company 2000's
// liquidity: its liquidity items, a daily snapshot of 13 April (the one
// a variance of the week from 20 April compares with at a lag of 7
// days), a statement with a receipt of EUR 300.00 on 21 April, and a
// treasury channel exporting the company.
type liquidity struct {
	stack
	f         fixture.Env
	statement uuid.UUID
	channel   uuid.UUID
	snapshot  uuid.UUID
}

func newLiquidity(t *testing.T) liquidity {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.CashItems, "tenancy.org.read", "cash.position.read", "cash.forecast.read", "cash.snapshot.take",
		"cash.export.read", "cash.export.send", "cash.variance.comment", "cash.memo.read", "cash.memo.write", "payments.statement.read",
		"integration.connector.read")
	l := liquidity{f: f}
	l.snapshot = f.Snapshot(t, f.DE, "daily", "2026-04-13",
		fixture.SnapshotLine{ValueDate: "2026-04-21", Source: "memo", Certainty: "expected", Item: "OP_SUPPLIERS", Amount: -10000})
	l.statement = f.Statement(t, f.DE, fixture.StatementLine{ValueDate: "2026-04-21", Amount: 30000})
	l.channel = uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'treasury_export', 'Treasury SFTP', '{"host": "127.0.0.1", "port": 22, "user": "erp", "host_key": "none", "directory": "/cash",
			"format": "jsonl", "companies": ["2000"]}', 'vault:treasury', 'active', $3, $3)`, f.Tenant.ID, l.channel, f.Tenant.Human.ID)
	l.stack = stackFor(t, f.Tenant, f.Approver)
	return l
}

// company is the query that names company 2000.
func (l liquidity) company() string { return "?legal_entity_id=" + l.f.DE.String() }

// TestRoundTripsOfCashSnapshots: a snapshot taken on demand (refused
// first without a name) and exported to the company's treasury channel
// (refused first with no channel chosen). Taking it queues its export to
// the channel naming its company, so the one asked for is the second.
func TestRoundTripsOfCashSnapshots(t *testing.T) {
	endToEnd(t)
	l := newLiquidity(t)
	v := visiting(t, l.stack)
	snapshots := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, s := range apiItems(t, l.stack, l.f.Approver, "/v1/cash-snapshots"+l.company()) {
			out = append(out, fmt.Sprintf("%v %v", s["kind"], s["name"]))
		}
		return strings.Join(out, ", ")
	}
	roundTrip(t, v, trip{route: "POST /cash/snapshots/new", page: "/cash/snapshots/new", form: "snapshot-form",
		wrong: map[string]string{"legal_entity_id": l.f.DE.String(), "name": ""}, field: "name", right: map[string]string{"name": "Before the board meeting"},
		read: snapshots, want: "on_demand Before the board meeting, daily <nil>", done: "The snapshot is taken.",
		shown: []string{"Before the board meeting"}, list: "/cash/snapshots" + l.company()})
	exports := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, x := range apiItems(t, l.stack, l.f.Approver, "/v1/cash-exports"+l.company()) {
			out = append(out, fmt.Sprintf("%v %v", x["status"], x["connector_id"] == l.channel.String()))
		}
		return strings.Join(out, ", ")
	}
	page := "/cash/snapshots/" + l.snapshot.String()
	roundTrip(t, v, trip{route: "POST /cash/snapshots/{id}/export", page: page, form: "export-form",
		wrong: map[string]string{"connector_id": ""}, field: "connector_id", right: map[string]string{"connector_id": l.channel.String()},
		read: exports, want: "pending true, pending true", done: "The export is queued.", shown: []string{"Treasury SFTP", "Pending"},
		list: "/cash/exports" + l.company(), listed: []string{"Treasury SFTP"}})
}

// TestRoundTripsOfVarianceComments: a person's comment on the supplier
// payments' row of the week from 20 April (refused first without text),
// and two of the forecast agent's proposals decided: one accepted in the
// person's own words (refused first for words too long), the other
// rejected with the person's reason (refused first without one).
func TestRoundTripsOfVarianceComments(t *testing.T) {
	endToEnd(t)
	l := newLiquidity(t)
	v := visiting(t, l.stack)
	row := "legal_entity_id=" + l.f.DE.String() + "&from=2026-04-20&to=2026-04-26&lag=7&liquidity_item=OP_SUPPLIERS"
	comments := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, l.stack, l.f.Approver, "/v1/liquidity-forecast-variance/comments"+l.company()) {
			out = append(out, fmt.Sprintf("%v %v", c["status"], c["text"]))
		}
		return strings.Join(out, ", ")
	}
	roundTrip(t, v, trip{route: "POST /cash/variance/comments/new", page: "/cash/variance/comments/new?" + row, form: "comment-form",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Kurier Express paid a week late"},
		read: comments, want: "accepted Kurier Express paid a week late", done: "The comment is saved.",
		shown: []string{"Kurier Express paid a week late"}, list: "/cash/variance/comments" + l.company()})
	accept, reject := l.proposedComment(t, "The rent was paid early"), l.proposedComment(t, "The tax instalment moved")
	one := func(id uuid.UUID) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, l.stack, l.f.Approver, "/v1/liquidity-forecast-variance/comments/"+id.String(), "status", "text", "proposed_text", "decision_reason")
		}
	}
	page := "/cash/variance/comments/" + accept.String()
	roundTrip(t, v, trip{route: "POST /cash/variance/comments/{id}/{verb}", page: page, form: "comment-accept",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "The rent for May was paid early"},
		read: one(accept), want: "status=accepted text=The rent for May was paid early proposed_text=The rent was paid early decision_reason=<nil>",
		done: "The proposal is accepted.", shown: []string{"The rent for May was paid early"}, list: "/cash/variance/comments" + l.company()})
	page = "/cash/variance/comments/" + reject.String()
	roundTrip(t, v, trip{route: "POST /cash/variance/comments/{id}/{verb}", page: page, form: "comment-reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "No instalment was due that week"},
		read: one(reject), want: "status=rejected text=The tax instalment moved proposed_text=<nil> decision_reason=No instalment was due that week",
		done: "The proposal is rejected.", shown: []string{"No instalment was due that week"}, list: "/cash/variance/comments" + l.company(),
		listed: []string{"The tax instalment moved"}})
}

// proposedComment writes the forecast agent's proposed comment of the
// text on the supplier payments' row of the week from 20 April, as its
// session would leave it, and returns its id.
func (l liquidity) proposedComment(t *testing.T, text string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO cash.variance_comment (tenant_id, id, legal_entity_id, period_from, period_to, lag, liquidity_item, snapshot_id, text, status,
			created_by, session_id)
		VALUES ($1, $2, $3, '2026-04-20', '2026-04-26', 7, 'OP_SUPPLIERS', $4, $5, 'proposed', $6, gen_random_uuid())`,
		l.f.Tenant.ID, id, l.f.DE, l.snapshot, text, l.f.Tenant.Agent.ID)
	return id
}

// TestRoundTripsOfMemoRecords: a memo record entered (refused first for
// an amount that is none), changed (refused the same way), realised by
// the statement's receipt (refused first for a statement that is none);
// a batch uploaded (refused first for a batch key with a space) and its
// record cancelled (refused first for a comment too long); and two of the
// agent's proposals decided: one accepted (refused first for a comment
// too long), the other rejected (refused first without a reason).
func TestRoundTripsOfMemoRecords(t *testing.T) {
	endToEnd(t)
	l := newLiquidity(t)
	v := visiting(t, l.stack)
	list := "/cash/memo-records" + l.company()
	// The records are expected next month, so that they still count when the
	// test runs: a record past its expiry is closed.
	soon := time.Now().UTC().AddDate(0, 1, 0).Format(time.DateOnly)
	records := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, m := range apiItems(t, l.stack, l.f.Approver, "/v1/memo-records"+l.company()+"&page_size=100") {
			amount, _ := m["amount"].(map[string]any) // a record always has its amount
			out = append(out, fmt.Sprintf("%v %v %v %v", m["status"], m["origin"], amount["amount"], m["description"]))
		}
		return strings.Join(out, ", ")
	}
	roundTrip(t, v, trip{route: "POST /cash/memo-records/new", page: "/cash/memo-records/new" + l.company(), form: "memo-form",
		wrong: map[string]string{"legal_entity_id": l.f.DE.String(), "amount": "lots", "currency": "EUR", "liquidity_item": "REC_CUSTOMERS",
			"value_date": soon, "description": "Deposit returned"}, field: "amount", right: map[string]string{"amount": "250.00"},
		read: records, want: "active manual 250.00 Deposit returned", done: "The memo record is saved.", shown: []string{"Deposit returned", "250.00"},
		list: list})
	manual := l.recordOf(t, "manual")
	page := "/cash/memo-records/" + manual
	roundTrip(t, v, trip{route: "POST /cash/memo-records/{id}/edit", page: page + "/edit", form: "memo-form",
		wrong: map[string]string{"amount": "lots"}, field: "amount", right: map[string]string{"amount": "300.00", "description": "Rent deposit returned"},
		read: records, want: "active manual 300.00 Rent deposit returned", done: "The memo record is changed.",
		shown: []string{"Rent deposit returned", "300.00"}, list: list})
	roundTrip(t, v, trip{route: "POST /cash/memo-records/{id}/{verb}", page: page, form: "memo-realise",
		wrong: map[string]string{"statement_id": "the bank's", "line_no": "1"}, field: "statement_id",
		right: map[string]string{"statement_id": l.statement.String()}, read: records, want: "realised manual 300.00 Rent deposit returned",
		done: "The memo record is realised.", shown: []string{"Realised"}, list: list})
	file := "reference,value_date,amount,currency,liquidity_item,description\nINV-77," + soon + ",-120.00,EUR,OP_SUPPLIERS,Courier invoice\n"
	roundTrip(t, v, trip{route: "POST /cash/memo-records/upload", page: "/cash/memo-records/upload" + l.company(), form: "memo-upload-form",
		wrong: map[string]string{"legal_entity_id": l.f.DE.String(), "batch_key": "billing run"}, field: "batch_key",
		wrongFiles: map[string]upload{"file": {name: "memos.csv", contentType: "text/csv", content: []byte(file)}},
		right:      map[string]string{"batch_key": "billing-2026-05"}, files: map[string]upload{"file": {name: "memos.csv", contentType: "text/csv", content: []byte(file)}},
		read: records, want: "realised manual 300.00 Rent deposit returned, active upload -120.00 Courier invoice", answered: true,
		done: "Batch billing-2026-05 uploaded", list: list, listed: []string{"INV-77"}})
	page = "/cash/memo-records/" + l.recordOf(t, "upload")
	roundTrip(t, v, trip{route: "POST /cash/memo-records/{id}/{verb}", page: page, form: "memo-cancel",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "The courier was paid by card"},
		read: records, want: "realised manual 300.00 Rent deposit returned, cancelled upload -120.00 Courier invoice", done: "The memo record is cancelled.",
		shown: []string{"Cancelled"}, list: list})
	accept, reject := l.proposedMemo(t, "Quarterly tax instalment", -50000), l.proposedMemo(t, "Monthly rent", -80000)
	one := func(id uuid.UUID) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, l.stack, l.f.Approver, "/v1/memo-records/"+id.String(), "status", "comment")
		}
	}
	page = "/cash/memo-records/" + accept.String()
	roundTrip(t, v, trip{route: "POST /cash/memo-records/{id}/{verb}", page: page, form: "memo-accept",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "Checked against the tax calendar"},
		read: one(accept), want: "status=active comment=Checked against the tax calendar", done: "The proposal is accepted.",
		shown: []string{"Checked against the tax calendar"}, list: list, listed: []string{"Quarterly tax instalment"}})
	page = "/cash/memo-records/" + reject.String()
	roundTrip(t, v, trip{route: "POST /cash/memo-records/{id}/{verb}", page: page, form: "memo-reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The rent is paid by the parent"},
		read: one(reject), want: "status=rejected comment=The rent is paid by the parent", done: "The proposal is rejected.",
		shown: []string{"The rent is paid by the parent"}, list: list, listed: []string{"Monthly rent"}})
}

// recordOf is the id of company 2000's memo record of the origin, as the
// API lists it, or fails.
func (l liquidity) recordOf(t *testing.T, origin string) string {
	t.Helper()
	for _, m := range apiItems(t, l.stack, l.f.Approver, "/v1/memo-records"+l.company()+"&page_size=100") {
		if m["origin"] == origin {
			return fmt.Sprint(m["id"])
		}
	}
	t.Fatalf("no memo record of origin %s", origin)
	return ""
}

// proposedMemo writes the agent's proposed memo record of the description
// and amount in cents, a supplier payment due in 30 days, as its session would
// leave it, and returns its id.
func (l liquidity) proposedMemo(t *testing.T, description string, amount int64) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO cash.memo_record (tenant_id, id, legal_entity_id, currency, amount, value_date, expires_on, counts_until, certainty,
			liquidity_item, description, status, origin, session_id, reason, created_by, updated_by)
		VALUES ($1, $2, $3, 'EUR', $4, current_date + 30, current_date + 37, current_date + 37, 'expected', 'OP_SUPPLIERS', $5, 'proposed', 'agent', gen_random_uuid(),
			'Paid on the 15th in each of the last six months', $6, $6)`, l.f.Tenant.ID, id, l.f.DE, amount, description, l.f.Tenant.Agent.ID)
	return id
}
