package web

import (
	"context"
	"regexp"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the forms send (createAssetRetirement, createAssetTransfer), read
// in the person's locale and checked for the shapes the API takes, so
// what was typed stays on the page: the amounts the company's currency
// (the asset's values'), a share as a percentage or a cost, never both,
// the dates dates, the text at most 200 characters. What only the API
// knows (the share against the asset's cost, the periods, the centers'
// validity) is its to refuse, said above the form in its words.

// assetRetPercent is AssetRetirementShare.percent's shape, at most 100; maxAssetRetText
// is the documents' text's length.
var assetRetPercent = regexp.MustCompile(`^(100(\.0{1,4})?|[0-9]{1,2}(\.[0-9]{1,4})?)$`)

const maxAssetRetText = 200

// assetRetAmount reads an amount typed in the field: the API's decimal
// string, or "" with the field's error when it is not one, or below zero
// (or zero, when zero is not allowed).
func assetRetAmount(loc i18n.Locale, t *assetRetTyped, field string, zero bool) string {
	amount, ok := loc.Amount(t.v[field])
	switch {
	case !ok:
		t.fail(field, i18n.AssetRetAmountInvalid)
	case strings.HasPrefix(amount, "-"), !zero && strings.Trim(amount, "0.") == "":
		t.fail(field, i18n.AssetRetAmountPositive)
	default:
		return amount
	}
	return ""
}

// assetRetShare is the share typed, a percentage or a cost in the
// currency; none (all of it) when neither is.
func assetRetShare(loc i18n.Locale, currency string, t *assetRetTyped) gen.OptAssetRetirementShare {
	percent, cost := t.v[ui.FieldAssetRetPercent], t.v[ui.FieldAssetRetCost]
	switch {
	case percent != "" && cost != "":
		t.fail(ui.FieldAssetRetCost, i18n.AssetRetShareBoth)
	case percent != "":
		p, ok := loc.Quantity(percent)
		if !ok || !assetRetPercent.MatchString(p) || strings.Trim(p, "0.") == "" {
			t.fail(ui.FieldAssetRetPercent, i18n.AssetRetPercentInvalid)
			break
		}
		return gen.NewOptAssetRetirementShare(gen.AssetRetirementShare{Percent: gen.NewOptString(p)})
	case cost != "":
		if amount := assetRetAmount(loc, t, ui.FieldAssetRetCost, false); amount != "" {
			return gen.NewOptAssetRetirementShare(gen.AssetRetirementShare{Cost: gen.NewOptMoney(gen.Money{Amount: amount, Currency: currency})})
		}
	}
	return gen.OptAssetRetirementShare{}
}

// assetRetCommon are the value date, the posting date and the text
// typed, none when empty.
func assetRetCommon(t *assetRetTyped) (value, posting gen.OptDate, text gen.OptString) {
	var bad i18n.Key
	if value, bad = dateParam(t.v[ui.FieldAssetRetValueDate]); bad != "" {
		t.fail(ui.FieldAssetRetValueDate, i18n.AssetRetDateInvalid)
	}
	if posting, bad = dateParam(t.v[ui.FieldAssetRetPostingDate]); bad != "" {
		t.fail(ui.FieldAssetRetPostingDate, i18n.AssetRetDateInvalid)
	}
	if k := textError(t.v[ui.FieldAssetRetText], maxAssetRetText); k != "" {
		t.fail(ui.FieldAssetRetText, k)
	}
	if strings.TrimSpace(t.v[ui.FieldAssetRetText]) != "" {
		text = gen.NewOptString(t.v[ui.FieldAssetRetText])
	}
	return value, posting, text
}

// assetRetCurrency is the asset's company's currency, its values'.
func assetRetCurrency(a gen.Asset) string {
	if len(a.Values) == 0 {
		return ""
	}
	return a.Values[0].Cost.Currency
}

// assetRetRetirePost checks the retirement typed and posts it: a sale
// with its proceeds, zero or more, or a scrapping with none.
func (s *Server) assetRetRetirePost(ctx context.Context, _ me, a gen.Asset, t *assetRetTyped, _ assetRetBooks) (string, any, error) {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	currency := assetRetCurrency(a)
	body := &gen.AssetRetirementCreate{AssetID: a.ID, Kind: t.v[ui.FieldAssetRetKind]}
	proceeds := t.v[ui.FieldAssetRetProceeds]
	switch {
	case body.Kind != "sale" && body.Kind != "scrapping":
		t.fail(ui.FieldAssetRetKind, i18n.AssetRetKindNeeded)
	case body.Kind == "scrapping" && proceeds != "":
		t.fail(ui.FieldAssetRetProceeds, i18n.AssetRetProceedsScrapping)
	case body.Kind == "sale" && proceeds == "":
		t.fail(ui.FieldAssetRetProceeds, i18n.AssetRetProceedsNeeded)
	case body.Kind == "sale":
		if amount := assetRetAmount(loc, t, ui.FieldAssetRetProceeds, true); amount != "" {
			body.Proceeds = gen.NewOptMoney(gen.Money{Amount: amount, Currency: currency})
		}
	}
	body.Share = assetRetShare(loc, currency, t)
	body.ValueDate, body.PostingDate, body.Text = assetRetCommon(t)
	if len(t.errs) > 0 {
		return "", nil, nil
	}
	res, err := s.API.CreateAssetRetirement(ctx, body, gen.CreateAssetRetirementParams{IdempotencyKey: t.key})
	if got, ok := res.(*gen.AssetRetirementHeaders); ok {
		return ui.RetirementPath(got.Response.ID.String()), res, err
	}
	return "", res, err
}

// assetRetMovePost checks the transfer typed and posts it: to another
// cost or profit center, by code, or a share to another asset of the
// company, by its number.
func (s *Server) assetRetMovePost(ctx context.Context, m me, a gen.Asset, t *assetRetTyped, b assetRetBooks) (string, any, error) {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	body := &gen.AssetTransferCreate{AssetID: a.ID, Kind: t.v[ui.FieldAssetRetKind]}
	centers := t.v[ui.FieldAssetRetCostCenter] != "" || t.v[ui.FieldAssetRetProfitCenter] != ""
	switch body.Kind {
	case "center":
		if t.v[ui.FieldAssetRetPercent] != "" || t.v[ui.FieldAssetRetCost] != "" {
			t.fail(ui.FieldAssetRetPercent, i18n.AssetRetShareCenter)
		}
		body.CostCenterID, body.ProfitCenterID = assetRetCenters(t, b)
	case "asset":
		if centers {
			t.fail(ui.FieldAssetRetCostCenter, i18n.AssetRetCenterAsset)
		}
		body.ToAssetID = s.assetRetReceiver(ctx, m, a, t)
		body.Share = assetRetShare(loc, assetRetCurrency(a), t)
	default:
		t.fail(ui.FieldAssetRetKind, i18n.AssetRetKindNeeded)
	}
	body.ValueDate, body.PostingDate, body.Text = assetRetCommon(t)
	if len(t.errs) > 0 {
		return "", nil, nil
	}
	res, err := s.API.CreateAssetTransfer(ctx, body, gen.CreateAssetTransferParams{IdempotencyKey: t.key})
	if got, ok := res.(*gen.AssetTransferHeaders); ok {
		return ui.TransferPath(got.Response.ID.String()), res, err
	}
	return "", res, err
}

// assetRetCenters are a center transfer's new cost and profit center,
// by the codes picked (one of them at least), each found in the
// company's (b: the pick lists' books and finders for a person who
// reads them).
func assetRetCenters(t *assetRetTyped, b assetRetBooks) (cost, profit gen.OptUUID) {
	lk := &lookups{left: maxCodeLookups}
	code := func(field string, known book, find finder, unknown i18n.Key) gen.OptUUID {
		c := strings.ToUpper(t.v[field])
		t.v[field] = c
		switch {
		case c == "":
			return gen.OptUUID{}
		case !centerCode.MatchString(c):
			t.fail(field, i18n.EntryCodeInvalid)
			return gen.OptUUID{}
		}
		f := lk.lookUp([]string{c}, known, unknown, find)[c]
		if f.err != "" {
			t.fail(field, f.err)
			return gen.OptUUID{}
		}
		return gen.NewOptUUID(f.id)
	}
	cost = code(ui.FieldAssetRetCostCenter, b.centers, b.findCenter, i18n.EntryCostCenterUnknown)
	profit = code(ui.FieldAssetRetProfitCenter, b.profits, b.findProfit, i18n.EntryProfitCenterUnknown)
	if t.v[ui.FieldAssetRetCostCenter] == "" && t.v[ui.FieldAssetRetProfitCenter] == "" {
		t.fail(ui.FieldAssetRetCostCenter, i18n.AssetRetCenterNeeded)
	}
	return cost, profit
}

// assetRetReceiver is an asset transfer's receiver, by the number picked
// from the assets of the asset's company (pickedAsset).
func (s *Server) assetRetReceiver(ctx context.Context, m me, a gen.Asset, t *assetRetTyped) gen.OptUUID {
	number := t.v[ui.FieldAssetRetReceiver]
	if number == "" {
		t.fail(ui.FieldAssetRetReceiver, i18n.AssetRetReceiverNeeded)
		return gen.OptUUID{}
	}
	id, bad := s.pickedAsset(ctx, m, a.LegalEntityID, number, i18n.AssetRetAssetUnknown, false)
	if bad != "" {
		t.fail(ui.FieldAssetRetReceiver, bad)
		return gen.OptUUID{}
	}
	return gen.NewOptUUID(id)
}
