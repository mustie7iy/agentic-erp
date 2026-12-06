package controlling_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
)

// Loading a plan from a file (V175; ADR-0050 §8 As built "Load a plan
// from a file").

// upload posts the file as company 2000's 2026 plan of the category under
// the key and returns the status and body.
func (p plan) upload(t *testing.T, category, key, file string) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, f := range [][2]string{{"plan_category_id", category}, {"legal_entity_id", p.DE.String()}, {"fiscal_year", "2026"}, {"batch_key", key},
		{"file", file}} {
		if err := w.WriteField(f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := p.API.Do(apitest.Req{Method: "POST", Path: "/v1/plan-uploads", Body: body.String(), Tenant: p.Tenant.ID, As: p.Client.As, Key: apitest.NewKey(),
		Header: http.Header{"Content-Type": {w.FormDataContentType()}}})
	return r.Code, apitest.JSON(t, r)
}

// uploaded loads the file and returns the batch.
func (p plan) uploaded(t *testing.T, category, key, file string) map[string]any {
	t.Helper()
	code, b := p.upload(t, category, key, file)
	if code != 200 {
		t.Fatalf("upload: got %d %v, want 200", code, b)
	}
	return b
}

// refused loads the file, wanting it refused with the status and code,
// and returns the fields it names with their messages.
func (p plan) refused(t *testing.T, category, key, file string, status int, code string) []string {
	t.Helper()
	got, b := p.upload(t, category, key, file)
	if got != status || b["code"] != code {
		t.Fatalf("upload: got %d %v, want %d %s", got, b, status, code)
	}
	var out []string
	errs, _ := b["errors"].([]any) // a conflict names no field
	for _, e := range errs {
		f := e.(map[string]any)
		out = append(out, fmt.Sprint(f["field"], ": ", f["message"]))
	}
	return out
}

const planHeader = "fiscal_period,account,cost_center,profit_center,amount,currency,quantity,unit\n"

// TestUploadPlanLines: a file's rows are a batch's lines, by the
// accounts' numbers and the centers' codes, in any column order, an
// amount with fewer decimals than the currency's read as it; the same rows
// again, in another order, change nothing; the key with other rows is
// refused; the batch is audited and published.
func TestUploadPlanLines(t *testing.T) {
	p := setup(t)
	cat := p.category(t, "PLAN")
	p.batch(t, cat, "earlier", line(p.c.Admin, p.office, 4, "9.00"), line(p.c.Sales, p.office, 4, "8.00"))
	rows := []string{"1,520000,1000,,100,EUR,2,H", "1,400000,,,-500.5,EUR,,", "2,400000,,PC1,-70.00,EUR,,"}
	file := planHeader + strings.Join(rows, "\n") + "\n"
	b := p.uploaded(t, cat, "budget-v2", file)
	want(t, "batch", fmt.Sprint(b["batch_key"], " ", b["line_count"], " ", b["replaced_count"], " ", b["replayed"]), "budget-v2 3 1 false")
	wantList(t, "plan", sorted(p.lines(t, "")), []string{"-/400000/1 -500.50", "1000/520000/1 100.00 2 H", "2000/520000/4 8.00",
		"PC1/400000/2 -70.00"})

	again := "currency,amount,account,fiscal_period,profit_center,cost_center\r\nEUR,-70,400000,2,PC1,\r\n" +
		"EUR,-500.50,400000,1,,\r\n"
	t.Run("the same rows again, in another order", func(t *testing.T) {
		code, _ := p.in(t).upload(t, cat, "budget-v2", "\xEF\xBB\xBF"+planHeader+rows[2]+"\n"+rows[0]+"\n"+rows[1]+"\n")
		want(t, "status", code, 200)
		want(t, "replayed", p.in(t).uploaded(t, cat, "budget-v2", file)["replayed"], any(true))
	})
	t.Run("the key with other rows", func(t *testing.T) {
		p.in(t).refused(t, cat, "budget-v2", again, 409, "controlling.plan_batch_reused")
	})
	wantList(t, "plan after the same rows and the refusal", sorted(p.lines(t, "")), []string{"-/400000/1 -500.50", "1000/520000/1 100.00 2 H",
		"2000/520000/4 8.00", "PC1/400000/2 -70.00"})
	var keys []string
	for _, ev := range p.events(t, "plan_batch_applied") {
		keys = append(keys, fmt.Sprint(ev["batch_key"], " ", ev["line_count"], " ", ev["account_plan"]))
	}
	wantList(t, "events", keys, []string{"earlier 2 false", "budget-v2 3 true"})
	want(t, "audit", p.audited(t), "controlling.plan_category.create controlling.plan_batch.apply controlling.plan_batch.apply")
}

// TestUploadPlanLinesRefusals: a file with wrong rows is refused as a
// whole, naming every wrong field of every row by its line in the file,
// those the ledger refuses with the others; a file the reader cannot
// read names the file; a locked center or category is refused as a
// batch is.
func TestUploadPlanLinesRefusals(t *testing.T) {
	p := setup(t)
	cat := p.category(t, "PLAN")
	rows := []string{
		"1,999999,1000,,1.00,EUR,,",                 // 2: no such account
		"1,520000,XX,,1.00,EUR,,",                   // 3: no such cost center
		"1,400000,,PCX,1.00,EUR,,",                  // 4: no such profit center
		"1,520000,1000,PC1,1.00,EUR,,",              // 5: both centers
		"17,520000,1000,,1.00,EUR,,",                // 6: no such period
		"1,520000,2000,,1.234,EUR,,",                // 7: more decimals than EUR has
		`4,520000,2000,,"1,000",EUR,,`,              // 8: a thousands separator
		"2,520000,2000,,1.00,USD,,",                 // 9: not the local currency
		"2,100000,,,1.00,EUR,,",                     // 10: a balance sheet account
		"2,400000,,,1.00,EUR,,",                     // 11: right
		"2,400000,,,2.00,EUR,,",                     // 12: the account and period again without a center
		"3,520000,2000,,1.00,EUR,2,",                // 13: a quantity without its unit
		"3,520000,1000,,1.00,EUR,,",                 // 14: right
		"4,520000,1000,,99999999999999999999,EUR,,", // 15: beyond what an amount holds
	}
	got := p.refused(t, cat, "bad", planHeader+strings.Join(rows, "\n")+"\n", 422, "controlling.plan_upload_invalid")
	wantList(t, "findings", got, []string{
		"rows[2].account: the number of an account set up in the legal entity",
		"rows[3].cost_center: the code of a cost center of the legal entity",
		"rows[4].profit_center: the code of a profit center",
		"rows[5].cost_center: a cost center or a profit center, not both",
		"rows[6].fiscal_period: a period, 1 to 16",
		"rows[7].amount: a decimal of at most 2 decimals after a point, without a thousands separator, that an amount can hold",
		"rows[8].amount: a decimal of at most 2 decimals after a point, without a thousands separator, that an amount can hold",
		"rows[9].currency: the legal entity's local currency, EUR",
		"rows[10].account: a profit and loss account set up in the legal entity",
		"rows[12].account: the center, account and period once in the batch; line 11 has them",
		"rows[13].quantity: a quantity and its unit, or neither",
		"rows[15].amount: a decimal of at most 2 decimals after a point, without a thousands separator, that an amount can hold",
	})
	wantList(t, "plan after the refusal", p.lines(t, ""), nil)

	for name, c := range map[string]struct{ file, want string }{
		"an unknown column":   {"fiscal_period,account,amount,currency,center\n", `file: column "center" is unknown or repeated`},
		"a required column":   {"fiscal_period,account,amount\n", `file: column "currency" is required`},
		"not UTF-8":           {planHeader + "1,520000,1000,,1.00,\xff,,\n", "file: a UTF-8 CSV file of at most 1 MB"},
		"no row":              {planHeader, "file: at least one row, as a batch has at least one line"},
		"more than 5000 rows": {planHeader + strings.Repeat("1,520000,1000,,1.00,EUR,,\n", 5001), "file: at most 5000 rows"},
	} {
		t.Run(name, func(t *testing.T) {
			wantList(t, "findings", p.in(t).refused(t, cat, "file", c.file, 422, "controlling.plan_upload_invalid"), []string{c.want})
		})
	}
	t.Run("only rows the ledger refuses", func(t *testing.T) {
		got := p.in(t).refused(t, cat, "ledger", planHeader+"1,100000,1000,,1.00,EUR,,\n", 422, "controlling.plan_upload_invalid")
		wantList(t, "findings", got, []string{"rows[2].account: a profit and loss account set up in the legal entity"})
	})
	t.Run("a cost center locked for planning", func(t *testing.T) {
		p := p.in(t)
		p.Approve(t, p.requestPlanLock(t, p.c.Admin, "2026-03-01", "2026-04-01")["id"].(string))
		got := p.refused(t, cat, "locked", planHeader+"2,520000,1000,,1.00,EUR,,\n3,520000,1000,,1.00,EUR,,\n", 422, "controlling.cost_center_plan_locked")
		wantList(t, "findings", got, []string{"rows[3].cost_center: a cost center not locked for planning in the period"})
	})
	t.Run("a locked category", func(t *testing.T) {
		p := p.in(t)
		locked := p.category(t, "LOCKED")
		p.Must(200, "POST", "/v1/plan-categories/"+locked+":lock", "", `"1"`)
		p.refused(t, locked, "k", planHeader+"1,400000,,,1.00,EUR,,\n", 409, "controlling.plan_category_locked")
	})
}
