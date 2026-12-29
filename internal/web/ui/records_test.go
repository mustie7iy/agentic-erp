package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// recordsComponents are the lane records' screens and their parts, with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func recordsComponents() map[string]templ.Component {
	r := refusal()
	f := RecordsForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme"}}, Values: map[string]string{FieldCompany: "c1",
		FieldRecordsScope: "fiscal_year"}, Errors: map[string]i18n.Key{FieldYear: i18n.RecordsYearInvalid}, Refusal: &r}
	return map[string]templ.Component{
		"Retention":                 Retention(signedIn(), retentionFixture()),
		"retention no rule":         retentionPage(RetentionView{Read: true, Kind: "personal_data", CompanyCode: "2000"}),
		"retention invalid":         retentionPage(RetentionView{Invalid: true}),
		"retention no company":      retentionPage(RetentionView{NoCompany: true}),
		"retention refused":         retentionPage(RetentionView{Refusal: &r, Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"LegalHolds":                LegalHolds(signedIn(), legalHoldsFixture()),
		"legal holds invalid":       legalHoldsPage(LegalHoldList{Invalid: true}),
		"legal holds refused":       legalHoldsPage(LegalHoldList{Refusal: &r}),
		"LegalHold":                 LegalHold(signedIn(), legalHoldFixture(true)),
		"legal hold released":       legalHoldDocument(legalHoldFixture(false)),
		"legal hold of a partner":   legalHoldDocument(LegalHoldPage{ID: "h2", Cover: LegalHoldCover{PartnerNumber: "BP1", PartnerName: "Ivy"}}),
		"legal hold of nothing":     legalHoldDocument(LegalHoldPage{ID: "h3", Status: "lifted", Refusal: &r}),
		"LegalHoldFormPage":         LegalHoldFormPage(signedIn(), f),
		"legal hold form barred":    legalHoldFormPage(RecordsForm{Barred: true}),
		"legal hold form picked":    legalHoldFormPage(laRecordsPicked(f)),
		"legal holds picked":        legalHoldsPage(laHoldsPicked()),
		"archiving run form picked": archivingRunFormPage(laRecordsPicked(f)),
		"archiving runs picked":     archivingRunsPage(laRunsPicked()),
		"legal hold form plain":     legalHoldFormPage(RecordsForm{Key: "k", Values: map[string]string{}}),
		"ArchivingRuns":             ArchivingRuns(signedIn(), archivingRunsFixture()),
		"archiving runs invalid":    archivingRunsPage(ArchivingRunList{Invalid: true}),
		"archiving runs refused":    archivingRunsPage(ArchivingRunList{Refusal: &r}),
		"ArchivingRun":              ArchivingRun(signedIn(), archivingRunFixture(false)),
		"archiving run parts":       archivingRunDocument(archivingRunFixture(true)),
		"archiving run queued":      archivingRunDocument(ArchivingRunPage{ID: "r1", Queued: true, Status: "queued", Done: i18n.RecordsDoneQueued}),
		"archiving run failed":      archivingRunDocument(ArchivingRunPage{ID: "r1", Status: "failed", Failure: &r, RetentionPath: RetentionPath}),
		"archiving run no reading":  archivingRunDocument(ArchivingRunPage{ID: "r1", Status: "completed", NoDownload: true, File: &ArchiveFile{Name: "f"}}),
		"ArchivingRunStatus":        ArchivingRunStatus(ArchivingRunPage{ID: "r1"}),
		"ArchivingRunFormPage":      ArchivingRunFormPage(signedIn(), f),
		"archiving run form barred": archivingRunFormPage(RecordsForm{Barred: true}),
		"archiving run form plain":  archivingRunFormPage(RecordsForm{Key: "k", Values: map[string]string{FieldRecordsKind: "journal_entry"}}),
	}
}

// retentionFixture is a company keeping journal entries for ten years:
// one year past retention that can be archived or held, one archived and
// held, one without the day its retention ends.
func retentionFixture() RetentionView {
	return RetentionView{Company: "c1", Kind: "journal_entry", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Read: true,
		CompanyCode: "2000", CompanyName: "Acme", HasRule: true, RuleYears: 10, Source: "HGB §257", Version: 7, AsOf: day, Count: 3, PastCnt: 2,
		Rows: []RetentionYear{
			{Year: 2014, Start: day, End: day, Ends: &day, Past: true, Archive: NewArchivingRunPath + "?fiscal_year=2014", Hold: NewLegalHoldPath + "?fiscal_year=2014"},
			{Year: 2015, Start: day, End: day, Ends: &day, Past: true, Archived: true, Held: true, Runs: ArchivingRunsPath, Holds: LegalHoldsPath},
			{Year: 2026, Start: day, End: day}}}
}

// legalHoldsFixture is a page of a year's hold and a partner's, with a
// next page, the filters chosen and the way to a new one.
func legalHoldsFixture() LegalHoldList {
	return LegalHoldList{Tabs: []StatusTab{{Label: i18n.RecordsHoldActive, Path: LegalHoldsPath, Current: true}}, New: NewLegalHoldPath,
		Filters: LegalHoldFilters{Scope: "fiscal_year", Company: "c1", Year: "2025", Status: "released"}, More: LegalHoldsPath + "?page=2",
		Companies: []Option{{Value: "c1", Text: "Acme"}}, Rows: []LegalHoldRow{
			{Path: LegalHoldPath("h1"), Cover: LegalHoldCover{Scope: Label{Key: i18n.RecordsScopeYear}, CompanyCode: "2000", CompanyName: "Acme", Year: 2025},
				Reason: "CRA audit", Status: "active", Placed: day, PlacedBy: "Rhea"},
			{Path: LegalHoldPath("h2"), Cover: LegalHoldCover{Scope: Label{Raw: "contract"}, PartnerNumber: "BP1", PartnerName: "Ivy"},
				Reason: "Dispute", Status: "released", Placed: day}}}
}

// legalHoldFixture is a year's hold: active with its release, or
// released.
func legalHoldFixture(active bool) LegalHoldPage {
	hp := LegalHoldPage{ID: "h1", Cover: LegalHoldCover{Scope: Label{Key: i18n.RecordsScopeYear}, CompanyCode: "2000", CompanyName: "Acme", Year: 2025},
		CompanyPath: CompanyPath("c1"), RetentionPath: RetentionPath, Reason: "CRA audit", Status: "active", Placed: day, PlacedBy: "Rhea",
		Audit: "/reports/audit?object_id=h1", Done: i18n.RecordsDonePlaced}
	if active {
		hp.Release = &LegalHoldRelease{Action: LegalHoldReleasePath("h1"), CSRF: "c", ETag: `"1"`, Key: "k", Text: " ", TextError: i18n.ActionReasonNeeded}
		return hp
	}
	hp.Status, hp.Released, hp.ReleasedBy, hp.ReleaseReason, hp.RetentionPath = "released", &day, "Petra", "Settled", ""
	return hp
}

// archivingRunsFixture is a page of a completed run and a queued one.
func archivingRunsFixture() ArchivingRunList {
	n := int32(41)
	return ArchivingRunList{Tabs: []StatusTab{{Label: i18n.RecordsTabAll, Path: ArchivingRunsPath, Current: true}}, New: NewArchivingRunPath,
		Filters: ArchivingRunFilters{Company: "c1", Year: "2025", Status: "completed"}, Companies: []Option{{Value: "c1", Text: "Acme"}},
		More: ArchivingRunsPath + "?page=2", Rows: []ArchivingRunRow{
			{Path: ArchivingRunPath("r1"), Company: "2000", Kind: Label{Key: i18n.RecordsKindJournal}, Status: "completed", Year: 2025, Requested: day,
				By: "Rhea", Entries: &n},
			{Path: ArchivingRunPath("r2"), Company: "2000", Kind: Label{Raw: "invoice"}, Status: "queued", Year: 2026, Requested: day}}}
}

// archivingRunFixture is a completed run, its file whole or in parts.
func archivingRunFixture(parts bool) ArchivingRunPage {
	f := ArchiveFile{Name: "r1.jsonl", SHA256: "4f2c", Manifest: "9b1d", Size: 48213, Entries: 41, Lines: 118,
		Debits: Money{Amount: "1840522.17", Currency: "CAD"}, Download: ArchivingRunFilePath("r1", 0)}
	if parts {
		f.Parts = []ArchivePart{{Part: 1, Name: "r1.part-1.jsonl", SHA256: "aa", Size: 10, Entries: 20, Download: ArchivingRunFilePath("r1", 1)}}
	}
	return ArchivingRunPage{ID: "r1", Company: "2000", CompanyPath: CompanyPath("c1"), Kind: Label{Key: i18n.RecordsKindJournal}, Year: 2025,
		Status: "completed", RetentionYears: 0, Version: 9, Requested: day, By: "Rhea", Completed: &day, File: &f, RetentionPath: RetentionPath,
		Done: i18n.RecordsDoneExisting}
}

// TestRecordsPaths: the lane's addresses.
func TestRecordsPaths(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ got, want string }{
		"retention":      {RetentionFor(url.Values{FieldCompany: {"c1"}}), "/retention?legal_entity_id=c1"},
		"holds":          {LegalHoldsFor(url.Values{FieldStatus: {"released"}}), "/legal-holds?status=released"},
		"new hold":       {NewLegalHoldFor(url.Values{FieldYear: {"2025"}}), "/legal-holds/new?fiscal_year=2025"},
		"hold":           {LegalHoldPath("h1"), "/legal-holds/h1"},
		"release":        {LegalHoldReleasePath("h1"), "/legal-holds/h1/release"},
		"runs":           {ArchivingRunsFor(url.Values{FieldYear: {"2025"}}), "/archiving-runs?fiscal_year=2025"},
		"new run":        {NewArchivingRunFor(url.Values{FieldYear: {"2025"}}), "/archiving-runs/new?fiscal_year=2025"},
		"run":            {ArchivingRunPath("r1"), "/archiving-runs/r1"},
		"run's status":   {ArchivingRunStatusPath("r1"), "/archiving-runs/r1?view=status"},
		"run's file":     {ArchivingRunFilePath("r1", 0), "/archiving-runs/r1/file"},
		"run's 2nd part": {ArchivingRunFilePath("r1", 2), "/archiving-runs/r1/file?part=2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestRecordsViews: the retention status shows the rule, the totals and
// a year's ways on; a hold's page offers its release while active, the
// dangerous kind with its reason; a run's file is offered for download
// whole or by part, and its debits carry their currency; a queued run's
// page asks for its status every two seconds.
func TestRecordsViews(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		page  templ.Component
		wants []string
	}{
		"retention": {Retention(signedIn(), retentionFixture()),
			[]string{"10 years after the fiscal year ends", "HGB §257", "Archive", "Place a hold", "Its archiving runs", "Its legal holds"}},
		"no rule": {retentionPage(RetentionView{Read: true, CompanyCode: "2000"}), []string{"No rule: nothing is past retention"}},
		"hold":    {LegalHold(signedIn(), legalHoldFixture(true)), []string{"Release the hold", "erp-btn--danger", `name="comment"`, "fiscal year 2025"}},
		"run":     {ArchivingRun(signedIn(), archivingRunFixture(false)), []string{"/archiving-runs/r1/file", "CAD", "48,213 bytes"}},
		"parts":   {archivingRunDocument(archivingRunFixture(true)), []string{"/archiving-runs/r1/file?part=1", "Download part 1"}},
		"queued":  {archivingRunDocument(ArchivingRunPage{ID: "r1", Queued: true}), []string{`hx-get="/archiving-runs/r1?view=status"`, "every 2s"}},
		"start":   {ArchivingRunFormPage(signedIn(), RecordsForm{Key: "k"}), []string{"erp-btn--danger", "Archive the year"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := markup(t, tc.page)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q", want)
				}
			}
		})
	}
	if got := markup(t, legalHoldDocument(legalHoldFixture(false))); strings.Contains(got, "Release the hold") {
		t.Error("a released hold: got its release")
	}
}
