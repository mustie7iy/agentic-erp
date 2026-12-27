package web

import (
	"strconv"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The plan's push-out tolerance in days on its form and page (V462;
// ADR-0084 As built V462): how long before the day it is needed a
// receipt may be due without a run proposing to push it out; empty, none.
//
// The contract bounds it at 1 to 999, so the API refuses a number
// outside it as a body that does not match the contract (400), which
// would tell a planner nothing: the form checks it first and says so on
// the field, as it does the lead time. mrp.invalid_push_out_tolerance is
// the context's own check behind the contract's; should the API answer
// it, it is said on the field too (mrpPushOutRefused).

// mrpPushOutCode is the API's refusal of a push-out tolerance.
const mrpPushOutCode = "mrp.invalid_push_out_tolerance"

// days reads a field of whole days, 1 to 999, nil for one left empty;
// what else is typed is said on the field with wrong.
func (t *mrpTyped) days(field string, wrong i18n.Key) *int32 {
	typed := t.values[field]
	if typed == "" {
		return nil
	}
	days, err := strconv.ParseInt(typed, 10, 32)
	if err != nil || days < 1 || days > 999 {
		t.fail(field, wrong)
	}
	n := int32(days)
	return &n
}

// mrpDaysText is days as the form shows them, "" for none.
func mrpDaysText(days gen.OptInt32) string {
	if n, ok := days.Get(); ok {
		return strconv.Itoa(int(n))
	}
	return ""
}

// mrpDaysPatch is a change of days as a merge patch's field, and whether
// it is one: null removes what the plan has, a number sets another.
func mrpDaysPatch(now gen.OptInt32, typed *int32) (gen.OptNilInt32, bool) {
	had, has := now.Get()
	switch {
	case typed == nil && has:
		return gen.OptNilInt32{Set: true, Null: true}, true
	case typed != nil && (!has || *typed != had):
		return gen.NewOptNilInt32(*typed), true
	}
	return gen.OptNilInt32{}, false
}

// mrpPushOutRefused says the API's refusal of the tolerance on its field
// as well, where the planner typed it.
func mrpPushOutRefused(t *mrpTyped, prob gen.Problem) {
	if prob.Code == mrpPushOutCode {
		t.fail(ui.FieldMrpPushOut, i18n.MrpPushOutInvalid)
	}
}
