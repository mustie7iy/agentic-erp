package configuration_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/countrypack"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/packs"
)

// reverseChargePacks are the UAE packs the guard of A012 reads: 2026.10
// (signed off, no reverse-charge code), 2026.11 (2026.10 with customer
// down payments, V005, unsigned, no reverse-charge code), 2026.13 (DRS,
// unsigned) and, for these tests alone, 2026.14: 2026.13 signed off, the
// version the tax adviser's sign-off will one day release.
func reverseChargePacks(t *testing.T) fstest.MapFS {
	t.Helper()
	dir := t.TempDir()
	copyPack := func(from, to string, edit func(name string, b []byte) []byte) {
		err := fs.WalkDir(packs.FS, "ae/"+from, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(packs.FS, p)
			if err != nil {
				return err
			}
			out := filepath.Join(dir, "ae", to, filepath.Base(p))
			if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
				return err
			}
			return os.WriteFile(out, edit(filepath.Base(p), b), 0o600)
		})
		if err != nil {
			t.Fatalf("copy the UAE pack %s as %s: %v", from, to, err)
		}
	}
	same := func(_ string, b []byte) []byte { return b }
	copyPack("2026.10", "2026.10", same)
	copyPack("2026.11", "2026.11", same)
	copyPack("2026.13", "2026.13", same)
	copyPack("2026.13", "2026.14", func(name string, b []byte) []byte {
		switch name {
		case "pack.yaml":
			s := strings.Replace(string(b), `version: "2026.13"`, `version: "2026.14"`, 1)
			return []byte(s + "sign_off: {tax_specialist: \"A. Adviser (test)\", date: 2026-12-06}\n")
		case "tax.yaml": // a signed version holds no rule pending sign-off
			return []byte(strings.ReplaceAll(string(b), "pending_sign_off: true", "pending_sign_off: false"))
		}
		return b
	})
	return apitest.Packs(t, dir)
}

// rcEnv is a tenant whose company 1000 is a UAE company (AED) on a UAE
// pack version (newRCEnv: the signed 2026.10), bootstrapped outside
// production, and an API serving reverseChargePacks, refusing unsigned
// packs when production.
type rcEnv struct {
	env
	lib *countrypack.Library
	fs  fstest.MapFS
}

func newRCEnv(t *testing.T, production bool) rcEnv {
	t.Helper()
	return newRCEnvOn(t, production, "2026.10")
}

// newRCEnvOn is newRCEnv's tenant with company 1000 on the UAE version
// given.
func newRCEnvOn(t *testing.T, production bool, version string) rcEnv {
	t.Helper()
	ten := pgtest.NewTenant(t, perms...)
	ten.AllCompanies(t, ten.Human)
	e := rcEnv{env: env{Client: apitest.Client{T: t, Tenant: ten, As: ten.Human}, ten: ten, le: uuid.Must(uuid.NewV7())}, fs: reverseChargePacks(t)}
	lib, err := countrypack.LoadAll(e.fs)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	e.lib = lib
	e.serve(t, production)
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, '1000', 'Maple Gulf Trading', 'AE', 'AED', gen_random_uuid(), 'active', $3, $3),
		($1, gen_random_uuid(), '2000', 'Acme GmbH', 'DE', 'EUR', gen_random_uuid(), 'active', $3, $3)`, ten.ID, e.le, ten.Human.ID)
	doc := e.adopted(t, version)
	for _, r := range doc.RoleNames() {
		pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), $2, $2, 'active', $3, $3)`,
			ten.ID, r, ten.Human.ID)
	}
	if err := e.bootstrapWith(t, lib, false, doc); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return e
}

// serve gives the tenant an API refusing unsigned packs when production.
func (e *rcEnv) serve(t *testing.T, production bool) {
	t.Helper()
	e.API = apitest.NewWith(t, func(c *app.Config) { c.Packs, c.RefuseUnsignedPacks = e.fs, production })
}

// adopted is the prototype's document with company 1000 in the UAE on the
// UAE pack's version, applied as a first adoption.
func (e rcEnv) adopted(t *testing.T, version string) *config.Config {
	t.Helper()
	doc := document(t)
	co := doc.Company("1000")
	co.Country, co.Currency, co.TimeZone = "AE", "AED", "Asia/Dubai"
	co.ChartOfAccounts, co.AccountDetermination, co.TaxCodes = nil, config.AccountDetermination{}, nil
	for i := range co.PaymentMethods {
		for j := range co.PaymentMethods[i].Ranking {
			co.PaymentMethods[i].Ranking[j].Currency = "AED"
		}
	}
	out, _, err := countrypack.Apply(doc, e.lib.Get("AE", version), e.lib,
		countrypack.Options{Company: "1000", On: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), FiscalYear: 2026})
	if err != nil {
		t.Fatalf("apply AE %s: %v", version, err)
	}
	return out
}

func (e rcEnv) bootstrapWith(t *testing.T, lib *countrypack.Library, production bool, doc *config.Config) error {
	t.Helper()
	d := deps()
	d.Packs, d.RefuseUnsignedPacks = lib, production
	return apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		_, err := configuration.Bootstrap(ctx, d, json.RawMessage(jsonOf(t, doc)), "configuration")
		return err
	})
}

// drs is UAE pack 2026.13's output reverse-charge code.
func (e rcEnv) drs(t *testing.T) config.TaxCode {
	t.Helper()
	codes := e.lib.Get("AE", "2026.13").Tax.TaxCodes
	at := slices.IndexFunc(codes, func(c config.TaxCode) bool { return config.ReverseChargeSupply(c.Direction, c.Kind) })
	if at < 0 {
		t.Fatal("UAE 2026.13: got no output reverse-charge code, want DRS")
	}
	return codes[at]
}

// active is the tenant's active document.
func (e rcEnv) active(t *testing.T) (*config.Config, int) {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/config-versions?is_active=true", "", "")
	v := apitest.List(t, page, "items")[0].(map[string]any)
	raw, err := json.Marshal(v["document"])
	if err != nil {
		t.Fatal(err)
	}
	doc, err := config.Parse(raw)
	if err != nil {
		t.Fatalf("the active document: %v", err)
	}
	return doc, int(v["number"].(float64))
}

// applyPack applies the UAE version to company 1000 through a change
// request moved on as its approvers would, wants DRS among the company's
// active codes afterwards and returns the active document.
func (e rcEnv) applyPack(t *testing.T, version string) *config.Config {
	t.Helper()
	cr, _ := e.Must(201, "POST", "/v1/country-pack-applications", `{"country": "AE", "version": "`+version+
		`", "company": "1000", "applied_on": "2026-12-06", "fiscal_year": 2026}`, "")
	id := cr["id"].(string)
	e.Must(200, "POST", "/v1/change-requests/"+id+":submit", "", `"1"`)
	e.approved(t, id)
	if got, _ := e.Must(200, "POST", "/v1/change-requests/"+id+":activate", "", "*"); got["status"] != "active" {
		t.Fatalf("status: got %v, want active", got["status"])
	}
	doc, _ := e.active(t)
	if !slices.ContainsFunc(doc.Company("1000").TaxCodes, func(c config.TaxCode) bool { return c.Code == "DRS" }) {
		t.Errorf("the active codes: got %v, want DRS among them", doc.Company("1000").TaxCodes)
	}
	return doc
}

// approved moves the change request on as its approvers would (the
// approval flow is the workflow context's, tested there).
func (e rcEnv) approved(t *testing.T, id string) {
	t.Helper()
	pgtest.Exec(t, `UPDATE config.change_request SET status = 'approved', version = version + 1 WHERE id = $1`, uuid.MustParse(id))
}

// refusals are the change request's audited refusals, in order: action,
// problem code, company and tax code.
func (e rcEnv) refusals(t *testing.T, id string) string {
	t.Helper()
	var out string
	pgtest.Scan(t, `SELECT coalesce(string_agg(action || ' ' || (detail->>'code') || ' ' || coalesce(detail->>'company', '-') || ' ' ||
		coalesce(detail->>'tax_code', '-'), '; ' ORDER BY seq), '') FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND outcome = 'refused'`,
		[]any{e.ten.ID, uuid.MustParse(id)}, &out)
	return out
}

// TestReverseChargeCodeOnASignedPackWithoutOne (A012; ADR-0049 As built
// A012): a governed change adding DRS to a UAE company on the signed
// 2026.10, which carries no reverse-charge code, is refused on submission
// naming the code and the reason, in production and outside it alike; the
// request stays a draft and the refusal is audited with the code.
func TestReverseChargeCodeOnASignedPackWithoutOne(t *testing.T) {
	for _, production := range []bool{true, false} {
		t.Run(map[bool]string{true: "production", false: "development"}[production], func(t *testing.T) {
			e := newRCEnv(t, production)
			doc, base := e.active(t)
			doc.Company("1000").TaxCodes = append(doc.Company("1000").TaxCodes, e.drs(t))
			cr := e.propose(t, base, doc)
			id := cr["id"].(string)
			p := e.Problem(409, "config.reverse_charge_not_signed_off", "POST", "/v1/change-requests/"+id+":submit", "", `"1"`)
			want := "Tax code DRS of company 1000 is an output reverse-charge code, the recipient accounting for the VAT; it is added only on a " +
				"country pack version that carries such a code and that a tax specialist signed off: the version it adopted, AE 2026.10, carries none."
			if got := p["detail"]; got != want {
				t.Errorf("detail: got %v, want %s", got, want)
			}
			if got, _ := e.Must(200, "GET", "/v1/change-requests/"+id, "", ""); got["status"] != "draft" {
				t.Errorf("status: got %v, want draft", got["status"])
			}
			if got, want := e.refusals(t, id), "config.change_request.submit config.reverse_charge_not_signed_off 1000 DRS"; got != want {
				t.Errorf("audited refusals: got %v, want %v", got, want)
			}
		})
	}
}

// TestReverseChargeCodeFromThePack (A012): applying the pack version that
// carries the code brings it in where that version may be applied: the
// unsigned 2026.13 outside production (as applying it is allowed there,
// ADR-0048), a signed version in production; production refuses applying
// 2026.13 itself (config.pack_not_signed_off).
func TestReverseChargeCodeFromThePack(t *testing.T) {
	for _, c := range []struct {
		name       string
		production bool
		version    string
	}{{"development, unsigned", false, "2026.13"}, {"production, signed", true, "2026.14"}} {
		t.Run(c.name, func(t *testing.T) {
			e := newRCEnv(t, c.production)
			e.applyPack(t, c.version)
		})
	}
	t.Run("production, unsigned", func(t *testing.T) {
		e := newRCEnv(t, true)
		e.Problem(409, "config.pack_not_signed_off", "POST", "/v1/country-pack-applications",
			`{"country": "AE", "version": "2026.13", "company": "1000", "applied_on": "2026-12-06", "fiscal_year": 2026}`, "")
	})
}

// TestReverseChargeCodeCheckedOnActivation (A012): the check runs again
// where the change is applied, in its transaction. A request bringing
// 2026.13 and DRS, submitted outside production, is refused on activation
// by a production server, audited, and stays approved; outside production
// it activates. Production then keeps the code it holds (a change leaving
// DRS as it is passes) but refuses turning another code, a zero-rated
// one, into one, the adopted version not being signed off.
func TestReverseChargeCodeCheckedOnActivation(t *testing.T) {
	e := newRCEnv(t, false)
	cr, _ := e.Must(201, "POST", "/v1/country-pack-applications", `{"country": "AE", "version": "2026.13", "company": "1000", "applied_on": "2026-12-06", "fiscal_year": 2026}`, "")
	id := cr["id"].(string)
	e.Must(200, "POST", "/v1/change-requests/"+id+":submit", "", `"1"`)
	e.approved(t, id)
	e.serve(t, true)
	p := e.Problem(409, "config.reverse_charge_not_signed_off", "POST", "/v1/change-requests/"+id+":activate", "", "*")
	if got := p["detail"].(string); !strings.HasSuffix(got, "the version it adopted, AE 2026.13, is not signed off.") {
		t.Errorf("detail: got %s, want the unsigned version named", got)
	}
	if got, want := e.refusals(t, id), "config.change_request.activate config.reverse_charge_not_signed_off 1000 DRS"; got != want {
		t.Errorf("audited refusals: got %v, want %v", got, want)
	}
	if got, _ := e.Must(200, "GET", "/v1/change-requests/"+id, "", ""); got["status"] != "approved" {
		t.Errorf("status after the refusal: got %v, want approved", got["status"])
	}
	e.serve(t, false)
	e.Must(200, "POST", "/v1/change-requests/"+id+":activate", "", "*")

	e.serve(t, true)
	t.Run("held", func(t *testing.T) {
		doc, base := e.active(t)
		co := doc.Company("1000")
		co.TaxCodes[slices.IndexFunc(co.TaxCodes, func(c config.TaxCode) bool { return c.Code == "DRS" })].Description = "Reverse charge supply"
		held := e.propose(t, base, doc)
		e.Must(200, "POST", "/v1/change-requests/"+held["id"].(string)+":submit", "", `"1"`)
	})
	t.Run("turned into one", func(t *testing.T) {
		doc, base := e.active(t)
		co := doc.Company("1000")
		at := slices.IndexFunc(co.TaxCodes, func(c config.TaxCode) bool { return c.Direction == config.TaxOutput && c.Kind == config.TaxZero })
		co.TaxCodes[at].Kind = config.TaxReverseCharge
		turned := e.propose(t, base, doc)
		p := e.Problem(409, "config.reverse_charge_not_signed_off", "POST", "/v1/change-requests/"+turned["id"].(string)+":submit", "", `"1"`)
		if got, want := p["detail"].(string), "Tax code "+co.TaxCodes[at].Code+" of company 1000"; !strings.HasPrefix(got, want) {
			t.Errorf("detail: got %s, want it to start %q", got, want)
		}
	})
}

// TestReverseChargeCodeOnBootstrap (A012): a tenant's first configuration
// (provisioning, an imported document) is held to the rule too: DRS on
// the unsigned 2026.13 is refused in production and accepted outside it,
// and without the packs no version can be confirmed, so it is refused.
func TestReverseChargeCodeOnBootstrap(t *testing.T) {
	e := newRCEnv(t, true)
	fresh := func(t *testing.T) rcEnv {
		t.Helper()
		f := e
		f.ten = pgtest.NewTenant(t, perms...)
		pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
			VALUES ($1, gen_random_uuid(), '1000', 'Maple Gulf Trading', 'AE', 'AED', gen_random_uuid(), 'active', $2, $2),
			($1, gen_random_uuid(), '2000', 'Acme GmbH', 'DE', 'EUR', gen_random_uuid(), 'active', $2, $2)`, f.ten.ID, f.ten.Human.ID)
		for _, r := range document(t).RoleNames() {
			pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), $2, $2, 'active', $3, $3)`,
				f.ten.ID, r, f.ten.Human.ID)
		}
		return f
	}
	doc := e.adopted(t, "2026.13")
	for _, c := range []struct {
		name       string
		lib        *countrypack.Library
		production bool
		want       string // the problem's code, "" none
	}{
		{"production", e.lib, true, "config.reverse_charge_not_signed_off"},
		{"development", e.lib, false, ""},
		{"without the packs", nil, false, "config.reverse_charge_not_signed_off"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := fresh(t).bootstrapWith(t, c.lib, c.production, doc)
			got := ""
			if err != nil {
				got = problem.From(err).Code
			}
			if got != c.want {
				t.Errorf("bootstrap: got %q (%v), want %q", got, err, c.want)
			}
		})
	}
}
