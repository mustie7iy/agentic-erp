package extract

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/parquet-go/parquet-go"
	"gopkg.in/yaml.v3"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
)

// TestColumnsAreTheContract: each dataset's Parquet columns are exactly its
// contract file's, in its order (ADR-0044: datasets are a contract).
func TestColumnsAreTheContract(t *testing.T) {
	for name, row := range map[string]any{
		"gl_lines": glLine{}, "po_lines": poLine{}, "ap_invoices": apInvoice{},
		"open_items": openItem{}, "accounts": accountRow{}, "partners": partnerRow{}, "sales_lines": salesLine{}, "spend_lines": spendLine{},
		"cost_centers": costCenterRow{}, "profit_centers": profitCenterRow{}, "segments": segmentRow{},
		"plan_lines": planLineRow{}, "stock_values": stockValue{}, "stock_quantities": stockQuantity{},
		"stock_movement_values": movementValue{}, "stock_movement_quantities": movementQuantity{}, "open_orders": openOrderRow{},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("../../../analytics/datasets/v1/" + name + ".yaml")
			if err != nil {
				t.Fatal(err)
			}
			var contract struct {
				Columns []struct {
					Name     string `yaml:"name"`
					Nullable bool   `yaml:"nullable"`
				} `yaml:"columns"`
			}
			if err := yaml.Unmarshal(b, &contract); err != nil {
				t.Fatal(err)
			}
			var want, got []string
			for _, c := range contract.Columns {
				want = append(want, c.Name)
			}
			for _, f := range parquet.SchemaOf(row).Fields() {
				got = append(got, f.Name())
				i := slices.Index(want, f.Name())
				if i >= 0 && f.Optional() != contract.Columns[i].Nullable {
					t.Errorf("column %s: optional %v, want %v", f.Name(), f.Optional(), contract.Columns[i].Nullable)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("columns: got %v, want %v", got, want)
			}
		})
	}
}

func TestXIDRefusesText(t *testing.T) {
	var x xid
	if err := x.ScanText(pgtype.Text{String: "x", Valid: true}); err == nil {
		t.Error("scan of x: got nil error, want an error")
	}
}

// getFails is a store whose Get fails.
type getFails struct{ blobstore.Store }

func (getFails) Get(context.Context, string) ([]byte, string, error) {
	return nil, "", blobstore.ErrNotFound
}

// TestWritesOnce: a key written before holds the same content or the run
// stops; it is never overwritten.
func TestWritesOnce(t *testing.T) {
	ctx := context.Background()
	store := blobstoretest.New(t).Store()
	x := Extractor{Store: store}
	stored := time.Date(2026, 10, 19, 8, 0, 0, 0, time.UTC)
	tenant := uuid.New()
	// runAt is a run with cutoff whose manifest lists one file, as of asOf.
	runAt := func(cutoff uint64, asOf time.Time) *run {
		r := &run{tenant: tenant, cutoff: cutoff, asOf: asOf, m: Manifest{TenantID: tenant, Datasets: map[string]Dataset{}}}
		r.m.add(glLinesDataset, Dataset{Rows: 1, Files: []File{{Key: "k"}}}, r)
		return r
	}
	// plant stores content under the key of the manifest of run r.
	plant := func(r *run, content []byte) {
		if err := store.Put(ctx, ManifestKey(tenant, r.cutoff, digestOf(r.m)), content, blobstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Put(ctx, "file", []byte("abc"), blobstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	first := runAt(1, stored)
	b, _ := json.Marshal(first.m) // a Manifest always marshals
	plant(first, b)
	t.Run("same manifest", func(t *testing.T) {
		// A repeated run's manifest is the stored one but for its later
		// as_of, and the run takes the stored as_of.
		again := runAt(1, stored.Add(time.Minute))
		if _, err := x.putManifest(ctx, again); err != nil || !again.m.asOf().Equal(stored) {
			t.Errorf("got as_of %v, %v, want the stored as_of %v", again.m.asOf(), err, stored)
		}
	})
	t.Run("same file", func(t *testing.T) {
		if err := x.putOnce(ctx, "file", []byte("abc"), ""); err != nil {
			t.Errorf("got %v, want nil", err)
		}
	})
	other, broken := runAt(2, stored), runAt(3, stored)
	plant(other, []byte(`{"tenant_id": "`+uuid.NewString()+`"}`))
	plant(broken, []byte("{"))
	errOf := func(_ string, err error) error { return err }
	for name, err := range map[string]error{
		"other file":             x.putOnce(ctx, "file", []byte("abd"), ""),
		"file unreadable":        Extractor{Store: getFails{store}}.putOnce(ctx, "file", []byte("abc"), ""),
		"other manifest":         errOf(x.putManifest(ctx, other)),
		"manifest unreadable":    errOf(Extractor{Store: getFails{store}}.putManifest(ctx, runAt(1, stored))),
		"stored manifest broken": errOf(x.putManifest(ctx, broken)),
	} {
		t.Run(name, func(t *testing.T) {
			if err == nil {
				t.Error("got nil error, want an error")
			}
		})
	}
}

// TestCompanyDays: the extract judges an open order past due by the
// company's date in its time zone at the run's as_of, as the database path
// does: at 22:00 UTC on 3 March it is 4 March in Dubai and 3 March in
// Toronto, so a day due on 3 March is past due in Dubai and due today, not
// past due, in Toronto; a company the configuration lacks, or one that
// sets no zone, takes UTC's date; a stored zone that cannot be loaded
// fails; without companies the tenant has no configuration.
func TestCompanyDays(t *testing.T) {
	asOf := time.Date(2026, 3, 3, 22, 0, 0, 0, time.UTC)
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	pastDue := companyDays([]config.Company{{Code: "AE", TimeZone: "Asia/Dubai"}, {Code: "CA", TimeZone: "America/Toronto"}, {Code: "NZ"},
		{Code: "XX", TimeZone: "Mars/Olympus"}}, asOf)
	for name, c := range map[string]struct {
		company, due string
		want         bool
	}{
		"Dubai, due 3 March":            {"AE", "2026-03-03", true},
		"Dubai, due 4 March":            {"AE", "2026-03-04", false},
		"Toronto, due 3 March":          {"CA", "2026-03-03", false},
		"Toronto, due 2 March":          {"CA", "2026-03-02", true},
		"no zone, UTC's 3 March":        {"NZ", "2026-03-03", false},
		"not configured, UTC's 3 March": {"ZZ", "2026-03-03", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pastDue(c.company, day(c.due))
			if err != nil || got != c.want {
				t.Errorf("past due: got %v, %v; want %v", got, err, c.want)
			}
		})
	}
	if _, err := pastDue("XX", day("2026-03-03")); err == nil || !strings.Contains(err.Error(), "Mars/Olympus") {
		t.Errorf("a zone not loadable: got %v, want it refused", err)
	}
	if _, err := companyDays(nil, asOf)("AE", day("2026-03-03")); !errors.Is(err, errNotBootstrapped) {
		t.Errorf("no configuration: got %v, want errNotBootstrapped", err)
	}
}
