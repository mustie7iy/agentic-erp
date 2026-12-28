package ui

import (
	"maps"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// liquidityComponents are the screens of lane scrcash (PO 2026-12-22) and
// their parts, with the variants their branches need: cashComponents
// takes them in, so TestComponentsRender runs every one.
func liquidityComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for _, part := range []map[string]templ.Component{actualsComponents(), snapshotComponents(), varianceComponents(), commentComponents(),
		memoComponents()} {
		maps.Copy(out, part)
	}
	return out
}

// actualsComponents are the actuals, their lines and the group forecast.
func actualsComponents() map[string]templ.Component {
	r := refusal()
	usd := func(a string) Money { return Money{Amount: a, Currency: "USD"} }
	full := ActualsCurrency{Currency: "AED", Inflow: aed("500.00"), Outflow: aed("-250.50"), Total: aed("249.50"), Count: 3, Unclassified: aed("-10.00"),
		UnclassifiedCount: 1, Periods: []ActualsPeriod{{Start: day, End: day.AddDate(0, 0, 6), Inflow: aed("500.00"), Outflow: aed("-250.50"),
			Total: aed("249.50"), Count: 3}},
		Banks: []ActualsBank{{Code: "MAIN", Active: true, Total: aed("249.50"), Count: 3, Lines: "/l"}, {Code: "OLD", Total: aed("0.00")}},
		Items: []ActualsItem{{Code: "OPS", Name: "Operating", Total: aed("259.50"), Lines: "/l"}, {Total: aed("-10.00")}}}
	actuals := &Actuals{ReadDate: day, TimeZone: "UTC", From: day, To: day, Currencies: []ActualsCurrency{full}}
	lines := &ActualLineList{Total: aed("238.00"), Count: 2, More: "/more", Rows: []ActualLineRow{
		{Date: day, Bank: "MAIN", Reference: "REF / 1", Statement: "/s", Status: Label{Key: i18n.CashLineMatched}, Match: Label{Key: i18n.CashMatchPayment},
			Amount: aed("238.00"), Share: aed("238.00"), Shares: []ActualShare{{Item: "OPS", Amount: aed("200.00")}, {Amount: aed("38.00")}},
			Suppliers: []string{"100482 Gulf Star"}},
		{Date: day, Bank: "MAIN", Status: Label{Raw: "odd"}, Match: Label{Key: i18n.CashMatchUnmatched}, Unclassified: true, Amount: aed("0.00"),
			Share: aed("0.00")}}}
	converted := GroupConverted{Opening: usd("10.00"), Total: usd("20.00"), Beyond: usd("0.00"), Incomplete: []string{"EUR"},
		Periods: []ForecastPeriod{{Start: day, End: day, Net: usd("20.00"), Closing: usd("30.00")}}}
	group := &GroupForecast{ReadDate: day, Currency: "USD", Converted: converted, Currencies: []ForecastCurrency{{Currency: "AED", Total: aed("1.00")}},
		Companies: []GroupCompany{{Code: "3000", Name: "Acme", Forecast: "/f", ReadDate: day, TimeZone: "Asia/Dubai", Incomplete: []string{"EUR"},
			Rates: []GroupRate{{Currency: "AED", RateType: "M", Rate: "0.27", ValidFrom: day, Stale: true}, {Currency: "SAR", Rate: "0.26"}}},
			{Code: "4000", ReadDate: day, TimeZone: "UTC"}}}
	return map[string]templ.Component{
		"CashActuals":        CashActuals(signedIn(), ActualsPage{Tabs: CashTabs{Actuals: CashActualsPath}, Lines: "/lines", Actuals: actuals}),
		"actuals to choose":  actualsPage(ActualsPage{}),
		"actuals refused":    actualsPage(ActualsPage{CashState: CashState{Refusal: &r}}),
		"actuals wrong date": actualsPage(ActualsPage{Filters: ActualsFilters{From: "x", FromError: i18n.FilterDateInvalid}}),
		"actuals empty":      actualsPage(ActualsPage{Actuals: &Actuals{ReadDate: day, TimeZone: "UTC"}}),
		"CashActualLines": CashActualLines(signedIn(), ActualLinesPage{Actuals: CashActualsPath, Lines: lines,
			Filters: ActualLinesFilters{CashLists: cashLists(), Currency: "AED", HouseBank: "b", Unclassified: true}}),
		"lines to choose": actualLinesPage(ActualLinesPage{}),
		"lines refused":   actualLinesPage(ActualLinesPage{CashState: CashState{Refusal: &r}}),
		"lines none":      actualLinesPage(ActualLinesPage{Lines: &ActualLineList{}}),
		"CashGroup":       CashGroup(signedIn(), GroupPage{Tabs: CashTabs{Group: CashGroupPath}, Forecast: group}),
		"group plain": groupPage(GroupPage{Forecast: &GroupForecast{ReadDate: day, Currency: "USD", Converted: GroupConverted{Opening: usd("0.00"),
			Total: usd("0.00"), Beyond: usd("0.00")}, Companies: []GroupCompany{{Code: "3000"}}}}),
		"group none":    groupPage(GroupPage{Forecast: &GroupForecast{ReadDate: day, Currency: "USD"}}),
		"group refused": groupPage(GroupPage{CashState: CashState{Refusal: &r}}),
	}
}

// snapshotComponents are the snapshots, their lines and exports.
func snapshotComponents() map[string]templ.Component {
	r := refusal()
	tomorrow := day.AddDate(0, 0, 1)
	yes, no := true, false
	export := &ExportForm{Action: "/x", CSRF: "c", Key: "k", Channels: []Option{{Value: "c1", Text: "Kyriba"}}, Channel: "c1",
		Error: i18n.CashProblemChannel, Refusal: &r}
	sp := SnapshotPage{Date: day, Kind: Label{Key: i18n.CashSnapshotDaily}, Name: "Board", Company: "3000", TakenAt: day, TimeZone: "UTC",
		Horizon: day, DocumentLevel: day, ConfigVersion: 3, Exports: "/e", Export: export, Done: i18n.CashSnapshotTaken,
		Currencies: []SnapshotCurrency{{Currency: "AED", Total: aed("1.00"), Blocked: aed("0.00"), BlockedReceipts: aed("0.00"), Lines: 2, Flows: "/f"}}}
	flows := &SnapshotFlowList{Total: aed("5.00"), Count: 2, More: "/m", Rows: []SnapshotFlowRow{
		{Line: 1, Date: day, Source: Label{Key: i18n.CashSourcePayable}, Certainty: Label{Key: i18n.CashCertaintyExpected}, Item: "OPS", Bank: "MAIN",
			Partner: "100482 Gulf Star", Document: Label{Key: i18n.CashDocJournalEntry}, Number: "190", Flows: 1, Amount: aed("2.00")},
		{Line: 2, Date: day, End: tomorrow, Source: Label{Raw: "odd"}, Certainty: Label{Raw: "hoped"}, Late: true, Flows: 4, Amount: aed("3.00")}}}
	return map[string]templ.Component{
		"CashSnapshots": CashSnapshots(signedIn(), SnapshotList{New: NewCashSnapshotPath, Exports: CashExportsPath, More: "/m",
			Rows: []SnapshotRow{{Path: "/s", Date: day, Kind: Label{Key: i18n.CashSnapshotOnDemand}, Name: "Board", Company: "3000", TakenAt: day,
				Horizon: day, Totals: []Money{aed("1.00"), aed("2.00")}}, {Path: "/t", Date: day, Kind: Label{Raw: "odd"}}}}),
		"snapshots plain":   snapshotsPage(SnapshotList{}),
		"snapshots refused": snapshotsPage(SnapshotList{CashState: CashState{Refusal: &r}}),
		"NewCashSnapshot": NewCashSnapshot(signedIn(), SnapshotForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "a", Text: "Acme"}},
			Values: map[string]string{FieldCompany: "a", FieldName: ""}, Errors: map[string]FormSaid{FieldName: {Key: i18n.CashSnapshotNameNeeded}},
			Refusal: &r}),
		"snapshot form plain":  snapshotFormPage(SnapshotForm{}),
		"snapshot form barred": snapshotFormPage(SnapshotForm{Barred: true}),
		"CashSnapshot":         CashSnapshot(signedIn(), sp),
		"snapshot typed":       snapshotDocument(SnapshotPage{Date: day, Export: &ExportForm{Action: "/x"}}),
		"snapshot plain":       snapshotDocument(SnapshotPage{Date: day}),
		"CashSnapshotFlows": CashSnapshotFlows(signedIn(), SnapshotFlowsPage{Snapshot: "/s", Action: "/s/flows", Date: day, Flows: flows,
			Filters: SnapshotFlowFilters{CashLists: cashLists(), Currency: "AED", Unclassified: true}}),
		"snapflows to choose": snapshotFlowsPage(SnapshotFlowsPage{}),
		"snapflows refused":   snapshotFlowsPage(SnapshotFlowsPage{CashState: CashState{Refusal: &r}}),
		"snapflows none":      snapshotFlowsPage(SnapshotFlowsPage{Flows: &SnapshotFlowList{}}),
		"CashExports": CashExports(signedIn(), ExportList{Snapshot: "s", More: "/m", Rows: []ExportRow{
			{Path: "/x", Requested: day, Company: "3000", SnapshotDate: day, Snapshot: "/s", Channel: "Kyriba", Format: "csv",
				Status: Label{Key: i18n.CashExportDelivered}, Attempts: 1, Delivered: &day},
			{Path: "/y", Status: Label{Key: i18n.CashExportFailed}}, {Path: "/z", Status: Label{Key: i18n.CashExportPending}},
			{Path: "/w", Status: Label{Raw: "odd"}}}}),
		"exports plain":   exportsPage(ExportList{}),
		"exports refused": exportsPage(ExportList{CashState: CashState{Refusal: &r}}),
		"CashExport": CashExport(signedIn(), ExportPage{Requested: day, Status: Label{Key: i18n.CashExportDelivered}, Company: "3000",
			SnapshotDate: day, Snapshot: "/s", Channel: "Kyriba", Format: "csv", Attempts: 2, NextAttempt: &day, Delivered: &day, File: "f.csv",
			SHA256: "ab", LastError: "e", Resend: &yes, Done: i18n.CashExportQueued}),
		"export resent": exportDocument(ExportPage{Resend: &no}),
		"export plain":  exportDocument(ExportPage{}),
	}
}

// varianceComponents are the variance and its documents.
func varianceComponents() map[string]templ.Component {
	r := refusal()
	cell := VarianceCell{VarianceFigures: VarianceFigures{Forecast: aed("10.00"), Actual: aed("8.00"), Variance: aed("-2.00"), Percent: "20.00"},
		Timing: aed("-2.00"), Amount: aed("0.00"), New: aed("0.00"), Missing: aed("0.00"), Unclassified: aed("0.00")}
	plain := VarianceCell{VarianceFigures: VarianceFigures{Forecast: aed("0.00"), Actual: aed("0.00"), Variance: aed("0.00")}}
	beyond := VarianceFigures{Variance: aed("1.00"), Percent: "5.00"}
	v := &Variance{ReadDate: day, SnapshotDate: day, Snapshot: "/s", DocumentLevel: day, Beyond: &[2]time.Time{day, day},
		Currencies: []VarianceCurrency{{Currency: "AED", Total: cell, Beyond: &beyond,
			Periods: []VariancePeriod{{Start: day, End: day, VarianceCell: cell}, {Start: day, End: day.AddDate(0, 0, 6), VarianceCell: plain}},
			Items:   []VarianceItem{{Code: "OPS", Name: "Operating", Total: cell, Documents: "/d", Comment: "/c"}, {Total: plain, Documents: "/d"}}}}}
	docs := &VarianceDocList{SnapshotDate: day, DocumentLevel: day, Count: 2, More: "/m", Rows: []VarianceDocRow{
		{Side: Label{Key: i18n.CashSideForecast}, Attribution: Label{Key: i18n.CashAttrTiming}, Currency: "AED", Item: "OPS", Date: day, Bucket: day,
			Amount: aed("2.00"), Count: 3, Supplier: "100482 Gulf Star", Documents: []VarianceDocRef{{Kind: Label{Key: i18n.CashDocJournalEntry},
				Number: "190"}, {Kind: Label{Raw: "memo_record"}, Number: "M-1", Path: "/memo"}}},
		{Side: Label{Raw: "odd"}, Attribution: Label{Raw: "odd"}, Date: day, Bucket: day, Amount: aed("1.00")}}}
	return map[string]templ.Component{
		"CashVariance":       CashVariance(signedIn(), LiquidityVariancePage{Tabs: CashTabs{Variance: CashVariancePath}, Comments: "/c", Variance: v}),
		"variance to choose": lvPage(LiquidityVariancePage{}),
		"variance refused":   lvPage(LiquidityVariancePage{CashState: CashState{Refusal: &r}}),
		"variance wrong":     lvPage(LiquidityVariancePage{Filters: VarianceFilters{To: "x", ToError: i18n.FilterDateInvalid}}),
		"variance empty":     lvPage(LiquidityVariancePage{Variance: &Variance{ReadDate: day, SnapshotDate: day}}),
		"CashVarianceDocuments": CashVarianceDocuments(signedIn(), VarianceDocsPage{Variance: "/v", Docs: docs,
			Filters: VarianceDocFilters{CashLists: cashLists(), Item: "OPS", Unclassified: true, Side: "forecast", Attribution: "timing", Currency: "AED"}}),
		"vdocs to choose": lvDocsPage(VarianceDocsPage{}),
		"vdocs refused":   lvDocsPage(VarianceDocsPage{CashState: CashState{Refusal: &r}}),
		"vdocs none":      lvDocsPage(VarianceDocsPage{Docs: &VarianceDocList{}}),
	}
}

// commentComponents are the variance's comments.
func commentComponents() map[string]templ.Component {
	r := refusal()
	cp := CommentPage{Status: Label{Key: i18n.CashCommentProposed}, Company: "3000", From: day, To: day, Lag: 7, Item: "OPS", ItemName: "Operating",
		Snapshot: "/s", SnapshotDate: day, Text: "Late run", ProposedText: "Run late", Agent: true, CreatedAt: day, CreatedBy: "agent",
		DecidedBy: "p", DecidedAt: &day, Reason: "No", Variance: "/v", Done: i18n.CashCommentSaved, Refusal: &r,
		Citations: []VarianceDocRef{{Kind: Label{Key: i18n.CashDocJournalEntry}, Number: "id"}},
		Accept:    &AcceptCommentForm{Action: "/a", CSRF: "c", ETag: `"1"`, Key: "k", Text: "t", TextError: i18n.CashCommentOwnTextLong},
		Reject:    &RejectForm{Action: "/r", CSRF: "c", ETag: `"1"`, Key: "k", TextError: i18n.ActionReasonNeeded}}
	return map[string]templ.Component{
		"CashComments": CashComments(signedIn(), CommentList{Variance: "/v", More: "/m", Rows: []CommentRow{
			{Path: "/c", Created: day, Company: "3000", From: day, To: day, Lag: 7, Item: "OPS", Text: "t", Status: Label{Key: i18n.CashCommentAccepted}},
			{Path: "/d", Status: Label{Key: i18n.CashCommentRejected}}, {Path: "/e", Status: Label{Key: i18n.CashCommentProposed}},
			{Path: "/f", Status: Label{Raw: "odd"}}}}),
		"comments plain":   commentsPage(CommentList{}),
		"comments refused": commentsPage(CommentList{CashState: CashState{Refusal: &r}}),
		"NewCashComment": NewCashComment(signedIn(), CommentForm{CSRF: "c", Key: "k", Company: "a", CompanyName: "Acme", From: "2026-12-01",
			To: "2026-12-07", Lag: "7", Item: "OPS", Variance: "/v", TextError: i18n.CashCommentTextNeeded, Refusal: &r}),
		"comment form plain":  commentFormPage(CommentForm{Unclassified: true}),
		"comment form barred": commentFormPage(CommentForm{Barred: true}),
		"CashComment":         CashComment(signedIn(), cp),
		"comment plain":       commentDocument(CommentPage{Status: Label{Key: i18n.CashCommentAccepted}, CreatedBy: "p"}),
	}
}

// memoComponents are the memo records.
func memoComponents() map[string]templ.Component {
	r := refusal()
	decision := &MemoDecision{Key: "k", Text: "t", Occurrence: "x", Statement: "s", Line: "l", TextError: i18n.ActionReasonNeeded,
		OccurrenceError: i18n.CashMemoDateNeeded, StatementError: i18n.CashMemoStatementInvalid, LineError: i18n.CashMemoStatementInvalid}
	mp := MemoPage{Status: Label{Key: i18n.CashMemoActive}, Certainty: Label{Key: i18n.CashCertaintyExpected}, Origin: Label{Key: i18n.CashMemoAgent},
		Company: "3000", Bank: "MAIN", Item: "OPS", Amount: aed("100.00"), ValueDate: day, Expires: day, Description: "Rent", Reference: "R-1",
		Recurrence: Label{Key: i18n.CashMemoMonthly}, Until: &day, Count: 3, Series: "/m", Occurrence: &day, Batch: "b1", Reason: "seen",
		Comment: "ok", Evidence: []MemoLine{{Statement: "s", Path: "/s", Line: 2}}, RealisedBy: &MemoLine{Statement: "s", Line: 1},
		DecidedBy: "p", DecidedAt: &day, Edit: "/e", Done: i18n.CashMemoSaved, Refusal: &r,
		Forms: &MemoForms{Action: "/m", CSRF: "c", ETag: `"1"`, Series: true, Cancel: decision, Realise: decision, Accept: decision, Reject: decision}}
	values := map[string]string{FieldCompany: "a", FieldHouseBank: "b", FieldMemoCertainty: "planned", FieldMemoFrequency: "weekly"}
	return map[string]templ.Component{
		"CashMemos": CashMemos(signedIn(), MemoList{New: "/n", Upload: "/u", More: "/m", Rows: []MemoRow{
			{Path: "/m", ValueDate: day, Bank: "MAIN", Item: "OPS", Description: "Rent", Series: true, Certainty: Label{Key: i18n.CashCertaintyExpected},
				Origin: Label{Key: i18n.CashMemoManual}, Status: Label{Key: i18n.CashMemoActive}, Amount: aed("1.00")},
			{Path: "/n", Status: Label{Key: i18n.CashMemoProposed}}, {Path: "/o", Status: Label{Key: i18n.CashMemoRejected}},
			{Path: "/p", Status: Label{Key: i18n.CashMemoExpired}}}}),
		"memos plain":   memosPage(MemoList{}),
		"memos refused": memosPage(MemoList{CashState: CashState{Refusal: &r}}),
		"CashMemoForm": CashMemoForm(signedIn(), MemoForm{CashLists: cashLists(), Action: "/n", Back: "/m", CSRF: "c", Key: "k", Companies: []Option{{Value: "a", Text: "Acme"}},
			Banks: []Option{{Value: "b", Text: "MAIN · AED"}}, Values: values, Errors: map[string]FormSaid{FieldMemoAmount: {Key: i18n.EntryAmountNeeded}},
			Refusal: &r}),
		"memo form edit":   memoFormPage(MemoForm{Edit: true, ETag: `"1"`}),
		"memo form barred": memoFormPage(MemoForm{Barred: true}),
		"CashMemoUpload": CashMemoUpload(signedIn(), MemoUploadForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "a", Text: "Acme"}},
			Values: map[string]string{FieldCompany: "a"}, Errors: map[string]FormSaid{FieldFile: {Key: i18n.CashMemoFileNeeded}}, Refusal: &r,
			Result: &MemoUploadResult{Batch: "b1", List: "/m", Rows: 2, Created: 1, Changed: 1}}),
		"memo upload plain":  memoUploadPage(MemoUploadForm{}),
		"memo upload barred": memoUploadPage(MemoUploadForm{Barred: true}),
		"CashMemo":           CashMemo(signedIn(), mp),
		"memo plain":         memoDocument(MemoPage{Status: Label{Raw: "odd"}}),
		"memo once": memoDocument(MemoPage{Status: Label{Key: i18n.CashMemoRealised}, Recurrence: Label{Key: i18n.CashMemoWeekly},
			Forms: &MemoForms{Accept: &MemoDecision{}}}),
	}
}
