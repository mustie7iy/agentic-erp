package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestAssetPostAcqFormStubbed: the acquisition's form from a line, its
// company and currency from the worklist; against an offset account for
// the machine, its currency and accounts suggested; neither leads to the
// worklist; what the screen refuses is said on each field with the key
// kept and nothing sent; a number no asset or account has, or whose
// lookup is refused or fails; posted from the line onto an asset typed
// and against an account, each with the form's key; refused, a fresh
// key; a person who may not post is barred.
func TestAssetPostAcqFormStubbed(t *testing.T) {
	x := newAssetPostStubIDs()
	st := assetPostStubbed(t, x, assetPostPermissions...)
	_, b, token := stubStack(t, st)
	source := ui.AssetPostSourceOf(x.entry.String(), 2)
	asset := x.asset.String()

	line := b.get(ui.AssetPostAcquireFrom(source, x.company.String(), "CAD", ""))
	status(t, "from a line", line, http.StatusOK)
	holds(t, "from a line", line.page(t).mainText(), "line 2", "asset clearing account", "Open the entry")
	form := line.page(t).form(ui.NewAcquisitionPath)
	if field(form, ui.FieldCurrency) != "CAD" || field(form, ui.FieldSource) != source {
		t.Errorf("from a line: got currency %q and source %q, want the worklist's", field(form, ui.FieldCurrency), field(form, ui.FieldSource))
	}
	offset := b.get(ui.NewAcquisitionForAsset(asset))
	status(t, "against an account", offset, http.StatusOK)
	holds(t, "against an account", offset.page(t).mainText(), "100001", "Offset account")
	if !strings.Contains(offset.body, `value="300000"`) || field(offset.page(t).form(ui.NewAcquisitionPath), ui.FieldCurrency) != "CAD" {
		t.Error("against an account: got no account suggested or not the asset's currency")
	}
	if r := b.get(ui.NewAcquisitionPath); r.status != http.StatusSeeOther || r.location() != ui.ClearingItemsPath {
		t.Errorf("neither: got %d to %q, want the worklist", r.status, r.location())
	}
	status(t, "a line that is not one", b.get(ui.NewAcquisitionFor("x:1")), http.StatusNotFound)
	status(t, "an asset that is not one", b.get(ui.NewAcquisitionForAsset("x")), http.StatusNotFound)

	var sent sentCall
	st.routes["POST /v1/asset-acquisitions"] = receive(&sent, 201, mrpBody(t, ptr(assetPostAcqOf(x, x.acq, "posted", true))))
	for name, tc := range map[string]struct {
		values []string
		want   []string
	}{
		"nothing typed": {[]string{ui.FieldSource, source}, []string{"Choose the company.", "Correct these fields"}},
		"no number":     {[]string{ui.FieldSource, source, ui.FieldCompany, x.company.String()}, []string{"Enter the asset's number."}},
		"no currency": {[]string{ui.FieldSource, source, ui.FieldCompany, x.company.String(), ui.FieldAssetPostNumber, "100001",
			ui.FieldAssetPostAmount, "10", ui.FieldAssetPostValueDate, "x", ui.FieldAssetPostText, strings.Repeat("t", 201)},
			[]string{"Enter the amount's currency.", "Enter a date as YYYY-MM-DD."}},
		"no account": {[]string{ui.FieldAsset, asset}, []string{"Enter the offset account's number.", "Enter the amount."}},
	} {
		t.Run(name, func(t *testing.T) {
			v := assetPostForm(token, tc.values...)
			got := b.do(http.MethodPost, ui.NewAcquisitionPath, v)
			status(t, name, got, http.StatusUnprocessableEntity)
			holds(t, name, got.page(t).mainText(), tc.want...)
			if k := field(got.page(t).form(ui.NewAcquisitionPath), "idempotency_key"); k != v.Get("idempotency_key") {
				t.Errorf("got key %q, want the form's kept", k)
			}
		})
	}
	if sent.key != "" {
		t.Errorf("the screen's refusals: got %s sent, want nothing", sent.body)
	}

	v := assetPostForm(token, ui.FieldSource, source, ui.FieldCompany, x.company.String(), ui.FieldAssetPostNumber, "100001",
		ui.FieldAssetPostAmount, "5000", ui.FieldCurrency, "cad")
	posted := b.do(http.MethodPost, ui.NewAcquisitionPath, v)
	if posted.status != http.StatusSeeOther || posted.location() != ui.AcquisitionPath(x.acq.String())+"?done=posted" {
		t.Fatalf("posted: got %d to %q, want 303 to the acquisition", posted.status, posted.location())
	}
	want := `{"asset_id":"` + asset + `","source":{"entry_id":"` + x.entry.String() + `","line_no":2},"amount":{"amount":"5000","currency":"CAD"}}`
	if sent.body != want || sent.key != v.Get("idempotency_key") {
		t.Errorf("createAssetAcquisition: got %s with key %s, want %s with the form's key", sent.body, sent.key, want)
	}
	v = assetPostForm(token, ui.FieldAsset, asset, ui.FieldAssetPostOffset, "300000", ui.FieldAssetPostAmount, "8500.00", ui.FieldCurrency, "CAD",
		ui.FieldPostingDate, "2026-11-03", ui.FieldAssetPostText, "In kind")
	if r := b.do(http.MethodPost, ui.NewAcquisitionPath, v); r.status != http.StatusSeeOther || !strings.Contains(sent.body, `"offset_account_id"`) ||
		!strings.Contains(sent.body, `"text":"In kind"`) {
		t.Errorf("against an account: got %d sending %s, want the account's id and the text", r.status, sent.body)
	}

	st.routes["POST /v1/asset-acquisitions"] = answer(422, problemJSON(422, "assets.amount_exceeds_line"))
	v = assetPostForm(token, ui.FieldSource, source, ui.FieldAsset, asset)
	refused := b.do(http.MethodPost, ui.NewAcquisitionPath, v)
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "The amount is more than is left of the line for this asset.")
	if k := field(refused.page(t).form(ui.NewAcquisitionPath), "idempotency_key"); k == v.Get("idempotency_key") || k == "" {
		t.Errorf("refused: got key %q, want a fresh one", k)
	}
	st.routes["POST /v1/asset-acquisitions"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API down", b.do(http.MethodPost, ui.NewAcquisitionPath, v), http.StatusServiceUnavailable)
	status(t, "a form that is not the page's", b.do(http.MethodPost, ui.NewAcquisitionPath, assetPostForm(token, "idempotency_key", "x")),
		http.StatusBadRequest)
	status(t, "a post naming nothing", b.do(http.MethodPost, ui.NewAcquisitionPath, assetPostForm(token)), http.StatusNotFound)

	for name, tc := range map[string]struct {
		route, answer string
		code          int
		offset        bool
		want          string
	}{
		"no such asset":   {"GET /v1/assets", `{"items":[]}`, http.StatusOK, false, "No asset of the company has this number."},
		"asset refused":   {"GET /v1/assets", problemJSON(403, "identity.permission_missing"), http.StatusForbidden, false, "Asset number"},
		"no such account": {"GET /v1/accounts", `{"items":[]}`, http.StatusOK, true, "No account of the company has this number."},
		"account failed":  {"GET /v1/accounts", problemJSON(500, "platform.internal"), http.StatusInternalServerError, true, "Offset account"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes[tc.route] = answer(tc.code, tc.answer)
			v := assetPostForm(token, ui.FieldSource, source, ui.FieldCompany, x.company.String(), ui.FieldAssetPostNumber, "9")
			if tc.offset {
				v = assetPostForm(token, ui.FieldAsset, asset, ui.FieldAssetPostOffset, "9", ui.FieldAssetPostAmount, "1", ui.FieldCurrency, "CAD")
			}
			got := b.do(http.MethodPost, ui.NewAcquisitionPath, v)
			status(t, name, got, http.StatusUnprocessableEntity)
			holds(t, name, got.page(t).mainText(), tc.want)
		})
	}

	st.routes["GET /v1/assets/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "the asset refused", b.get(ui.NewAcquisitionForAsset(asset)), http.StatusForbidden)

	_, reader, rtoken := stubStack(t, assetPostStubbed(t, x, permReadAssets))
	holds(t, "a reader at the form", reader.get(ui.NewAcquisitionForAsset(asset)).page(t).mainText(), "You may not post asset acquisitions")
	status(t, "a reader's post", reader.do(http.MethodPost, ui.NewAcquisitionPath, assetPostForm(rtoken, ui.FieldAsset, asset)), http.StatusForbidden)
	status(t, "a reader at the impairment", reader.get(ui.NewImpairmentFor(asset)), http.StatusForbidden)
}

// TestAssetPostImpFormStubbed: the impairment's form for the machine, a
// loss in its currency with the ledgers to choose and its version; what
// the screen refuses said on each field with the key and version kept;
// posted with the asset's version and the form's key; refused, a fresh
// key and the version read again; no asset leads to the fixed assets.
func TestAssetPostImpFormStubbed(t *testing.T) {
	x := newAssetPostStubIDs()
	st := assetPostStubbed(t, x, assetPostPermissions...)
	_, b, token := stubStack(t, st)
	asset := x.asset.String()
	action := ui.NewImpairmentFor(asset)

	page := b.get(action)
	status(t, "the form", page, http.StatusOK)
	holds(t, "the form", page.page(t).mainText(), "100001", "Impairment loss", "Ledger 0L")
	form := page.page(t).form(action)
	if field(form, "if_match") != `"3"` || field(form, ui.FieldCurrency) != "CAD" {
		t.Errorf("the form: got version %q and currency %q, want the asset's", field(form, "if_match"), field(form, ui.FieldCurrency))
	}
	if r := b.get(ui.NewImpairmentPath); r.status != http.StatusSeeOther || r.location() != ui.FixedAssetsPath {
		t.Errorf("no asset: got %d to %q, want the fixed assets", r.status, r.location())
	}
	status(t, "an asset that is not one", b.get(ui.NewImpairmentFor("x")), http.StatusNotFound)
	status(t, "a post for no asset", b.do(http.MethodPost, ui.NewImpairmentFor("x"), assetPostForm(token, "if_match", `"3"`)), http.StatusNotFound)
	status(t, "a form that is not the page's", b.do(http.MethodPost, action, assetPostForm(token, "idempotency_key", "x")), http.StatusBadRequest)

	v := assetPostForm(token, "if_match", `"2"`, ui.FieldLedger, "x", ui.FieldAssetPostAmount, "")
	wrong := b.do(http.MethodPost, action, v)
	status(t, "wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "wrong", wrong.page(t).mainText(), "Choose a loss or a reversal.", "Enter the amount.")
	if f := wrong.page(t).form(action); field(f, "idempotency_key") != v.Get("idempotency_key") || field(f, "if_match") != `"2"` {
		t.Errorf("wrong: got key %q at %q, want the form's kept", field(f, "idempotency_key"), field(f, "if_match"))
	}
	v = assetPostForm(token, "if_match", `"2"`, ui.FieldAssetPostKind, "loss", ui.FieldAssetPostAmount, "5")
	st.routes["GET /v1/assets/"] = answer(200, assetPostAssetJSON(t, x))
	holds(t, "no currency", b.do(http.MethodPost, action, v).page(t).mainText(), "Enter the amount's currency.")
	st.routes["GET /v1/assets/"] = assetPostWithETag(assetPostAssetJSON(t, x), `"3"`)

	var sent sentCall
	st.routes["POST /v1/assets/"] = receive(&sent, 201, mrpBody(t, ptr(assetPostImpOf(x, "loss"))))
	v = assetPostForm(token, "if_match", `"3"`, ui.FieldAssetPostKind, "loss", ui.FieldAssetPostAmount, "1000.00", ui.FieldCurrency, "CAD")
	posted := b.do(http.MethodPost, action, v)
	if posted.status != http.StatusSeeOther || posted.location() != ui.ImpairmentPath(x.imp.String())+"?done=impaired" {
		t.Fatalf("posted: got %d to %q, want 303 to the impairment", posted.status, posted.location())
	}
	if sent.body != `{"kind":"loss","amount":{"amount":"1000.00","currency":"CAD"}}` || sent.ifMatch != `"3"` || sent.key != v.Get("idempotency_key") {
		t.Errorf("impairAsset: got %s at %s with key %s, want the loss at the asset's version with the form's key", sent.body, sent.ifMatch, sent.key)
	}

	st.routes["POST /v1/assets/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	refused := b.do(http.MethodPost, action, v)
	status(t, "refused", refused, http.StatusPreconditionFailed)
	holds(t, "refused", refused.page(t).mainText(), "It was changed since you opened the page.")
	if f := refused.page(t).form(action); field(f, "idempotency_key") == v.Get("idempotency_key") || field(f, "if_match") != `"3"` {
		t.Errorf("refused: got key %q at %q, want a fresh key at the version read again", field(f, "idempotency_key"), field(f, "if_match"))
	}
	st.routes["POST /v1/assets/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API down", b.do(http.MethodPost, action, v), http.StatusServiceUnavailable)
	st.routes["GET /v1/assets/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "the asset gone", b.get(action), http.StatusNotFound)
}
