package web

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// form is a form's fields with the CSRF token, a key and a version.
func form(token string, kv ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"2"`}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

// sends checks a write's answer and the body the API was sent.
func sends(t *testing.T, ls *liqStub, what string, r response, wantStatus int, wantLocation, route string, wantBody ...string) {
	t.Helper()
	status(t, what, r, wantStatus)
	if wantLocation != "" && !strings.HasPrefix(r.location(), wantLocation) {
		t.Errorf("%s: went to %q, want %q", what, r.location(), wantLocation)
	}
	for _, w := range wantBody {
		if got := ls.sent(route); !strings.Contains(got, w) {
			t.Errorf("%s: sent %s, want it to hold %s", what, got, w)
		}
	}
}

// TestSnapshotWritesStubbed: a snapshot taken and an export queued go on
// to their pages; what the form can tell is wrong is said with no call;
// a refusal is said on the form with what was typed.
func TestSnapshotWritesStubbed(t *testing.T) {
	t.Parallel()
	ls, b, token := newLiqStub(t, allCash...)
	c, sn := ls.company.String(), ls.snapshot.String()
	sends(t, ls, "take", b.do("POST", "/cash/snapshots/new", form(token, "legal_entity_id", c, "name", " Board ")), http.StatusSeeOther,
		"/cash/snapshots/"+sn+"?done=taken", rTake, `"name":"Board"`, c)
	r := b.do("POST", "/cash/snapshots/new", form(token, "legal_entity_id", "x", "name", ""))
	status(t, "take wrong", r, http.StatusUnprocessableEntity)
	holds(t, "take wrong", r.page(t).mainText(), "Choose a company.", "Enter a name of at most 200 characters.")
	ls.set(rTake, answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"request.validation_failed","errors":[{"field":"name","code":"too_long","message":"wrong"}]}`))
	r = b.do("POST", "/cash/snapshots/new", form(token, "legal_entity_id", c, "name", "Board"))
	status(t, "take refused", r, http.StatusUnprocessableEntity)
	holds(t, "take refused", r.page(t).mainText(), "The snapshot was not taken", "Board")
	ls.set(rTake, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "take down", b.do("POST", "/cash/snapshots/new", form(token, "legal_entity_id", c, "name", "Board")), http.StatusServiceUnavailable)

	channel := uuid.NewString()
	sends(t, ls, "export", b.do("POST", "/cash/snapshots/"+sn+"/export", form(token, "connector_id", channel)), http.StatusSeeOther,
		"/cash/exports/"+ls.export.String()+"?done=queued", rExport, channel)
	for typed, want := range map[string]string{"": "Choose the treasury channel.", "x": "Enter the channel's id"} {
		r := b.do("POST", "/cash/snapshots/"+sn+"/export", form(token, "connector_id", typed))
		status(t, "export "+typed, r, http.StatusUnprocessableEntity)
		holds(t, "export "+typed, r.page(t).mainText(), want)
	}
	ls.set(rExport, answer(422, problemJSON(422, "cash.export_channel_invalid")))
	r = b.do("POST", "/cash/snapshots/"+sn+"/export", form(token, "connector_id", channel))
	status(t, "export refused", r, http.StatusUnprocessableEntity)
	holds(t, "export refused", r.page(t).mainText(), "The export was not queued", "not an active treasury export channel")
	ls.set(rExport, answer(409, problemJSON(409, "cash.export_outcome_unknown")))
	status(t, "export other", b.do("POST", "/cash/snapshots/"+sn+"/export", form(token, "connector_id", channel)), http.StatusConflict)
	ls.set(rExport, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "export down", b.do("POST", "/cash/snapshots/"+sn+"/export", form(token, "connector_id", channel)), http.StatusServiceUnavailable)
	status(t, "export no id", b.do("POST", "/cash/snapshots/x/export", form(token)), http.StatusNotFound)

	// Who may send but not read exports goes back to the snapshot, and
	// types the channel when they may not read the connectors.
	ls2, b2, token2 := newLiqStub(t, permReadCashForecast, permSendExport, permReadCompanies)
	sends(t, ls2, "export unread", b2.do("POST", "/cash/snapshots/"+ls2.snapshot.String()+"/export", form(token2, "connector_id", channel)),
		http.StatusSeeOther, "/cash/snapshots/"+ls2.snapshot.String()+"?done=exported", rExport)
	holds(t, "typed channel", b2.get("/cash/snapshots/"+ls2.snapshot.String()).page(t).mainText(), "The channel's id")
	ls3, b3, _ := newLiqStub(t, allCash...)
	ls3.set("GET /v1/connectors", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "channels down", b3.get("/cash/snapshots/"+ls3.snapshot.String()), http.StatusOK)
}

// TestCommentWritesStubbed: a person's comment on a row is saved and its
// page says so; the agent's proposal is accepted as it stands or with
// the person's text, or rejected with a reason, at the comment's ETag.
func TestCommentWritesStubbed(t *testing.T) {
	t.Parallel()
	ls, b, token := newLiqStub(t, allCash...)
	c, id := ls.company.String(), ls.comment.String()
	row := []string{"legal_entity_id", c, "from", "2026-12-10", "to", "2026-12-16", "lag", "7", "liquidity_item", "OPS", "unclassified", "false"}
	sends(t, ls, "comment", b.do("POST", "/cash/variance/comments/new", form(token, append(row, "comment", "Late run")...)), http.StatusSeeOther,
		"/cash/variance/comments/"+id+"?done=saved", rComment, `"text":"Late run"`, `"liquidity_item":"OPS"`, `"lag":7`)
	r := b.do("POST", "/cash/variance/comments/new", form(token, append(row, "comment", " ")...))
	status(t, "comment empty", r, http.StatusUnprocessableEntity)
	holds(t, "comment empty", r.page(t).mainText(), "Enter an explanation")
	status(t, "comment row", b.do("POST", "/cash/variance/comments/new", form(token, "legal_entity_id", c, "comment", "x")), http.StatusBadRequest)
	unclassified := []string{"legal_entity_id", c, "from", "2026-12-10", "to", "2026-12-16", "unclassified", "true", "comment", "Fees"}
	sends(t, ls, "comment unclassified", b.do("POST", "/cash/variance/comments/new", form(token, unclassified...)), http.StatusSeeOther, "", rComment,
		`"unclassified":true`)
	ls.set(rComment, answer(409, problemJSON(409, "cash.snapshot_not_taken")))
	r = b.do("POST", "/cash/variance/comments/new", form(token, append(row, "comment", "Late run")...))
	status(t, "comment refused", r, http.StatusConflict)
	holds(t, "comment refused", r.page(t).mainText(), "The comment was not saved", "No snapshot was taken", "Late run")
	ls.set(rComment, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "comment down", b.do("POST", "/cash/variance/comments/new", form(token, append(row, "comment", "x")...)), http.StatusServiceUnavailable)

	path := "/cash/variance/comments/" + id
	sends(t, ls, "accept", b.do("POST", path+"/accept", form(token)), http.StatusSeeOther, path+"?done=accepted", rDecide)
	if got := ls.header(rDecide, "If-Match"); got != `"2"` {
		t.Errorf("accept: If-Match %q, want the form's", got)
	}
	sends(t, ls, "accept own", b.do("POST", path+"/accept", form(token, "comment", "Released late")), http.StatusSeeOther, "", rDecide,
		`"text":"Released late"`)
	sends(t, ls, "reject", b.do("POST", path+"/reject", form(token, "comment", "Wrong run")), http.StatusSeeOther, path+"?done=rejected", rDecide,
		`"reason":"Wrong run"`)
	r = b.do("POST", path+"/reject", form(token))
	status(t, "reject no reason", r, http.StatusUnprocessableEntity)
	r = b.do("POST", path+"/accept", form(token, "comment", strings.Repeat("x", 2001)))
	status(t, "accept long", r, http.StatusUnprocessableEntity)
	holds(t, "accept long", r.page(t).mainText(), "Shorten your text")
	ls.set(rDecide, answer(409, problemJSON(409, "cash.variance_comment_not_proposed")))
	r = b.do("POST", path+"/reject", form(token, "comment", "Wrong run"))
	status(t, "reject refused", r, http.StatusConflict)
	holds(t, "reject refused", r.page(t).mainText(), "The proposal was decided meanwhile", "Wrong run")
	status(t, "accept refused", b.do("POST", path+"/accept", form(token, "comment", "Mine")), http.StatusConflict)
	ls.set(rDecide, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "decide down", b.do("POST", path+"/accept", form(token)), http.StatusServiceUnavailable)
	status(t, "decide verb", b.do("POST", path+"/maybe", form(token)), http.StatusNotFound)
	status(t, "decide id", b.do("POST", "/cash/variance/comments/x/accept", form(token)), http.StatusNotFound)
	ls.set("GET /v1/liquidity-forecast-variance/comments/", liqTagged(t, 200, ptr(ls.commentOf("rejected")), `"5"`))
	holds(t, "decided", b.get(path).page(t).mainText(), "Not so", "Late run")
}

// TestMemoWritesStubbed: a memo record entered, changed, uploaded,
// cancelled, realised, accepted and rejected goes on to its page or says
// what the upload did; what is wrong is said at its field, the API's
// refusal on the form with what was typed.
func TestMemoWritesStubbed(t *testing.T) {
	ls, b, token := newLiqStub(t, allCash...)
	c, id := ls.company.String(), ls.memo.String()
	typed := []string{"legal_entity_id", c, "house_bank_id", ls.bank.String(), "amount", "1500.00", "currency", "AED", "liquidity_item", "OPS",
		"certainty", "planned", "description", "Rent", "reference", "R-77", "value_date", "2026-12-10", "expires_on", "2026-12-20",
		"frequency", "monthly", "count", "12"}
	sends(t, ls, "create", b.do("POST", "/cash/memo-records/new", form(token, typed...)), http.StatusSeeOther, "/cash/memo-records/"+id+"?done=saved",
		rMemo, `"amount":"1500.00"`, `"frequency":"monthly"`, `"count":12`, ls.bank.String())
	wrong := []string{"legal_entity_id", "x", "house_bank_id", "x", "amount", "", "currency", "aed", "description", strings.Repeat("d", 501),
		"reference", strings.Repeat("r", 101), "value_date", "x", "expires_on", "x", "frequency", "weekly", "until", "x", "count", "0"}
	r := b.do("POST", "/cash/memo-records/new", form(token, wrong...))
	status(t, "create wrong", r, http.StatusUnprocessableEntity)
	holds(t, "create wrong", r.page(t).mainText(), "Choose a company.", "Enter the liquidity item's code.", "Enter a whole number of occurrences.")
	ls.set(rMemo, answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"cash.liquidity_item_invalid","errors":[{"field":"liquidity_item","code":"x","message":"wrong"}]}`))
	r = b.do("POST", "/cash/memo-records/new", form(token, typed...))
	status(t, "create refused", r, http.StatusUnprocessableEntity)
	holds(t, "create refused", r.page(t).mainText(), "The memo record was not saved", "not active")
	ls.set(rMemo, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "create down", b.do("POST", "/cash/memo-records/new", form(token, typed...)), http.StatusServiceUnavailable)

	edit := "/cash/memo-records/" + id + "/edit"
	sends(t, ls, "update", b.do("POST", edit, form(token, typed...)), http.StatusSeeOther, "/cash/memo-records/"+id+"?done=changed", rMemoEdit,
		`"description":"Rent"`)
	once := []string{"amount", "-20", "currency", "AED", "liquidity_item", "OPS", "value_date", "2026-12-10"}
	sends(t, ls, "update cleared", b.do("POST", edit, form(token, once...)), http.StatusSeeOther, "", rMemoEdit, `"house_bank_id":null`,
		`"description":null`, `"reference":null`)
	status(t, "update wrong", b.do("POST", edit, form(token, "amount", "x")), http.StatusUnprocessableEntity)
	ls.set(rMemoEdit, answer(412, problemJSON(412, "platform.version_mismatch")))
	status(t, "update refused", b.do("POST", edit, form(token, typed...)), http.StatusPreconditionFailed)
	ls.set(rMemoEdit, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "update down", b.do("POST", edit, form(token, typed...)), http.StatusServiceUnavailable)
	status(t, "update id", b.do("POST", "/cash/memo-records/x/edit", form(token)), http.StatusNotFound)

	path := "/cash/memo-records/" + id
	statement := uuid.NewString()
	for _, tc := range []struct {
		verb, done string
		kv         []string
		want       string
	}{
		{"cancel", "cancelled", []string{"occurrence_date", "2027-01-10", "comment", "Moved"}, `"occurrence_date":"2027-01-10"`},
		{"realise", "realised", []string{"statement_id", statement, "line_no", "4", "occurrence_date", "2026-12-10"}, `"line_no":4`},
		{"realise", "realised", []string{"occurrence_date", "2026-12-10"}, `"occurrence_date":"2026-12-10"`},
		{"accept", "accepted", []string{"comment", "Fine"}, `"comment":"Fine"`},
		{"reject", "rejected", []string{"comment", "No"}, `"reason":"No"`},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			sends(t, ls, tc.verb, b.do("POST", path+"/"+tc.verb, form(token, tc.kv...)), http.StatusSeeOther, path+"?done="+tc.done, rMemoDo, tc.want)
		})
	}
	// An occurrence of a series cancelled or realised is a new record:
	// the notice is on that record's page, not the series'.
	override := ls.memoOf("cancelled", false)
	override.ID = uuid.New()
	ls.set(rMemoDo, liqTagged(t, 201, &override, `"4"`))
	sends(t, ls, "cancel created", b.do("POST", path+"/cancel", form(token)), http.StatusSeeOther,
		"/cash/memo-records/"+override.ID.String()+"?done=cancelled", rMemoDo)
	for _, kv := range [][]string{{"occurrence_date", "x"}, {"statement_id", "x", "line_no", "0"}} {
		status(t, "realise wrong", b.do("POST", path+"/realise", form(token, kv...)), http.StatusUnprocessableEntity)
	}
	status(t, "reject no reason", b.do("POST", path+"/reject", form(token)), http.StatusUnprocessableEntity)
	ls.set(rMemoDo, answer(409, problemJSON(409, "cash.memo_record_closed")))
	r = b.do("POST", path+"/cancel", form(token, "comment", "Moved"))
	status(t, "cancel refused", r, http.StatusConflict)
	holds(t, "cancel refused", r.page(t).mainText(), "can no longer be changed", "Moved")
	ls.set(rMemoDo, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "cancel down", b.do("POST", path+"/cancel", form(token)), http.StatusServiceUnavailable)
	status(t, "verb", b.do("POST", path+"/burn", form(token)), http.StatusNotFound)
	status(t, "id", b.do("POST", "/cash/memo-records/x/cancel", form(token)), http.StatusNotFound)
	for _, st := range []string{"proposed", "realised", "active"} {
		ls.set("GET /v1/memo-records/", liqTagged(t, 200, ptr(ls.memoOf(st, false)), `"5"`))
		status(t, st, b.get(path), http.StatusOK)
	}
}

// TestMemoUploadStubbed: a batch uploaded says what the API did and links
// to the batch's records; a file too large, missing, or a batch key the
// API would refuse is said with no call; the API's refusal is said.
func TestMemoUploadStubbed(t *testing.T) {
	t.Parallel()
	ls, b, token := newLiqStub(t, allCash...)
	c := ls.company.String()
	csv := []byte("reference,value_date,amount,currency,liquidity_item\nR-1,2026-12-10,100.00,AED,OPS\n")
	upload := func(fields url.Values, data []byte) response {
		body, ctype := multipartOf(t, fields, data)
		return b.raw("POST", "/cash/memo-records/upload", body, ctype)
	}
	fields := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {c}, "batch_key": {"inv-12"}}
	r := upload(fields, csv)
	status(t, "upload", r, http.StatusOK)
	holds(t, "upload", r.page(t).mainText(), "Batch inv-12 uploaded", "3 rows: 2 created, 1 changed")
	if got := ls.sent(rUpload); !strings.Contains(got, "R-1,2026-12-10") || !strings.Contains(got, "inv-12") {
		t.Errorf("upload: sent %q, want the file and the batch key", got)
	}
	bad := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {"x"}, "batch_key": {"no spaces"}}
	r = upload(bad, nil)
	status(t, "upload wrong", r, http.StatusUnprocessableEntity)
	holds(t, "upload wrong", r.page(t).mainText(), "Choose a company.", "Enter a batch key", "Choose a CSV file")
	r = upload(fields, bytes.Repeat([]byte("x"), memoMaxFile+1))
	status(t, "upload large", r, http.StatusUnprocessableEntity)
	holds(t, "upload large", r.page(t).mainText(), "larger than 1 MB")
	ls.set(rUpload, answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"cash.memo_upload_invalid","errors":[{"field":"rows[2].amount","code":"x","message":"wrong"}]}`))
	r = upload(fields, csv)
	status(t, "upload refused", r, http.StatusUnprocessableEntity)
	holds(t, "upload refused", r.page(t).mainText(), "The batch was not uploaded", "Rows of the file are wrong")
	ls.set(rUpload, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "upload down", upload(fields, csv), http.StatusServiceUnavailable)
}
