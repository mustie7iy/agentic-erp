package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// taxing is the stack of a configured tenant whose company 3000, Maple
// Inc, adopted Canada's country pack and files its return quarterly with
// the CRA from January 2026, set in the configuration as a tenant sets it;
// its fiscal periods of the first quarter are closed, so that the
// quarter's return can be prepared. The accountant prepares and files;
// the tenant's approvers approve. With prepared, the first quarter's
// return is prepared and approved.
type taxing struct {
	stack
	f            fixture.Env
	registration uuid.UUID
	ret          string // the prepared return, with prepared
}

func newTaxing(t *testing.T, prepared bool) taxing {
	t.Helper()
	f := fixture.NewWith(t, []fixture.Company{fixture.MapleCompany}, func(doc *config.Config) {
		fixture.Maple(doc)
		doc.Company("3000").TaxRegistrations = []config.TaxRegistration{{Code: "GSTHST", Authority: "CRA", Number: "123456782 RT 0001", ReturnType: "GST34",
			Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"}}
		doc.Packs = append(doc.Packs, config.PackAdoption{Company: "3000", Country: "CA", Version: "2026.6", AppliedOn: "2026-01-01"})
	}, "tenancy.org.read", "tax.registration.read", "tax.return.read", "tax.return.prepare", "tax.return.file")
	s := taxing{f: f}
	pgtest.Scan(t, `SELECT id FROM tax.registration WHERE tenant_id = $1 AND code = 'GSTHST'`, []any{f.Tenant.ID}, &s.registration)
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1
		AND legal_entity_id = (SELECT id FROM tenancy.legal_entity WHERE tenant_id = $1 AND code = '3000') AND fiscal_year = 2026 AND period BETWEEN 1 AND 3`, f.Tenant.ID)
	accountant := f.Person(t, "accountant")
	if prepared {
		ret, _ := f.As(accountant).Must(201, "POST", "/v1/tax-registrations/"+s.registration.String()+"/returns", `{"period_start": "2026-01-01"}`, "")
		s.ret = ret["id"].(string)
		f.Approve(t, s.ret)
	}
	s.stack = stackFor(t, f.Tenant, accountant)
	return s
}

func (s taxing) registrationPage() string { return "/tax/registrations/" + s.registration.String() }

// checkTaxPages checks the registrations, a registration with its periods
// and returns, the second quarter's draft and the approved return with
// its forms, in
// the languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkTaxPages(t *testing.T, s taxing, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/tax", s.registrationPage(), s.registrationPage() + "/draft?period_start=2026-04-01", "/tax/returns/" + s.ret}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestTaxInTheBrowser: the tax pages in English and French.
func TestTaxInTheBrowser(t *testing.T) {
	checkTaxPages(t, newTaxing(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestTaxInPseudoLocalesInTheBrowser: the tax pages in both
// pseudo-locales.
func TestTaxInPseudoLocalesInTheBrowser(t *testing.T) {
	checkTaxPages(t, newTaxing(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestTaxJobsInTheBrowser: the accountant's job as they do it, each state
// checked by axe. At a phone's width they open the registration from the
// list, the first quarter's draft from its periods, and prepare the
// return, which waits for its approval. The approvers approve it in the
// approvals inbox. At a desktop's width the accountant records the filing with
// the authority's confirmation number, after which the return offers no
// decision.
func TestTaxJobsInTheBrowser(t *testing.T) {
	s := newTaxing(t, false)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "", 390)
	draft := s.registrationPage() + "/draft?period_start=2026-01-01"
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/tax"),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+s.registrationPage()+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+s.registrationPage()+`"]`)),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+draft+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+draft+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#tax-prepare-button")),
	); err != nil {
		t.Fatal(err)
	}
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Click(chromedp.CSS("#tax-prepare-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=prepared", "The return is prepared and waits for its approval.")
	audit(t, phone, src, "en", "ltr", 390)
	var ret uuid.UUID
	pgtest.Scan(t, `SELECT id FROM tax.tax_return WHERE tenant_id = $1 AND registration_id = $2`, []any{s.f.Tenant.ID, s.registration}, &ret)
	cc := s.approve(t, src, ret)

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/tax/returns/"+ret.String()),
		chromedp.WaitVisible(chromedp.CSS("#tax-file-button")),
		chromedp.SendKeys(chromedp.CSS("#tax-file-number"), "CRA-2026-0420-00042"),
		chromedp.SetValue(chromedp.CSS("#tax-file-date"), "2026-04-20"),
		chromedp.Click(chromedp.CSS("#tax-file-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=filed", "The return is recorded as filed.")
	audit(t, desk, src, "en", "ltr", 1280)
	var status string
	pgtest.Scan(t, `SELECT status FROM tax.tax_return WHERE id = $1`, []any{ret}, &status)
	if status != "filed" {
		t.Errorf("the return after the filing: got %s, want filed", status)
	}
	for _, e := range append(append(pc.errors(), dc.errors()...), cc...) {
		t.Errorf("browser: %s", e)
	}
}

// approve approves the return's request in the approvals inbox, as the
// tenant's approvers in turn until it no longer waits, and returns what
// their browsers' consoles reported.
func (s taxing) approve(t *testing.T, src string, ret uuid.UUID) []string {
	t.Helper()
	var request uuid.UUID
	pgtest.Scan(t, `SELECT approval_request_id FROM tax.tax_return WHERE id = $1`, []any{ret}, &request)
	var errs []string
	for _, a := range []pgtest.Actor{s.f.Approver, s.f.Approver2} {
		var status string
		pgtest.Scan(t, `SELECT status FROM tax.tax_return WHERE id = $1`, []any{ret}, &status)
		if status != "prepared" {
			break
		}
		approver := browse(t)
		s.signInAs(a)
		signIn(t, approver, s.stack)
		ctx, c := tab(t, approver, "", 1280)
		if err := chromedp.Do(ctx,
			chromedp.Navigate(s.url+"/approvals/"+request.String()),
			chromedp.WaitVisible(chromedp.CSS("#approve-comment")),
		); err != nil {
			t.Fatal(err)
		}
		audit(t, ctx, src, "en", "ltr", 1280)
		if err := chromedp.Do(ctx,
			chromedp.SendKeys(chromedp.CSS("#approve-comment"), "Agreed with the ledger"),
			chromedp.Click(chromedp.CSS(`form[action$="/approve"] button`)),
		); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/approvals?done=approved", "You approved the request.")
		errs = append(errs, c.errors()...)
	}
	return errs
}
