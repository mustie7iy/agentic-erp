package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// TestCustomerTerms: SAP's net due date of a customer item is its
// baseline date plus the last net period its terms give (ZBD3T, else
// ZBD2T, else ZBD1T), a credit memo naming no invoice due on its baseline
// date and one naming an invoice (REBZG) as an invoice; an item without a
// baseline date has no terms, and a value that does not parse is refused
// naming its field (V007).
func TestCustomerTerms(t *testing.T) {
	line := func(zbd1t, zbd2t, zbd3t, rebzg string) sap.ACDOCA {
		return sap.ACDOCA{ZFBDT: "20260310", ZTERM: "ZB01", ZBD1T: zbd1t, ZBD2T: zbd2t, ZBD3T: zbd3t, REBZG: rebzg}
	}
	for name, tc := range map[string]struct {
		line   sap.ACDOCA
		credit bool
		want   string
	}{
		"net in ZBD1T":                     {line("30", "", "", ""), false, "ZB01 2026-03-10 30 due 2026-04-09"},
		"net in ZBD2T after a discount":    {line("14", "30", "", ""), false, "ZB01 2026-03-10 30 due 2026-04-09"},
		"net in ZBD3T":                     {line("10", "20", " 45 ", ""), false, "ZB01 2026-03-10 45 due 2026-04-24"},
		"no period":                        {line("", "", "", ""), false, "ZB01 2026-03-10 0 due 2026-03-10"},
		"a credit memo naming no invoice":  {line("30", "", "", ""), true, "ZB01 2026-03-10 0 due 2026-03-10"},
		"a credit memo naming an invoice":  {line("30", "", "", "0100000001"), true, "ZB01 2026-03-10 30 due 2026-04-09"},
		"a credit memo due as an invoice":  {line("30", "", "", "V"), true, "ZB01 2026-03-10 30 due 2026-04-09"},
		"no baseline date":                 {sap.ACDOCA{ZTERM: "NT30", ZBD1T: "30"}, false, "<nil>"},
		"SAP's initial baseline date":      {sap.ACDOCA{ZFBDT: "00000000", ZBD1T: "30"}, false, "<nil>"},
		"a baseline date that is none":     {sap.ACDOCA{ZFBDT: "2026", ZBD1T: "30"}, false, "error baseline date (ZFBDT)"},
		"days that are no number":          {line("x", "", "", ""), false, `error ZBD1T: "x" is not a number of days`},
		"negative days":                    {line("", "-5", "", ""), false, `error ZBD2T: "-5" is not a number of days`},
		"days that are no number in ZBD3T": {line("", "", "3.5", ""), false, `error ZBD3T: "3.5" is not a number of days`},
	} {
		t.Run(name, func(t *testing.T) {
			terms, err := customerTerms(tc.line, tc.credit)
			got := fmt.Sprint(terms)
			switch {
			case err != nil:
				got = "error " + err.Error()
			case terms != nil:
				got = fmt.Sprintf("%s %s %d due %s", terms.PaymentTermCode, terms.BaselineDate.Format("2006-01-02"), terms.NetDays,
					terms.NetDueDate().Format("2006-01-02"))
			}
			if !strings.HasPrefix(got, tc.want) {
				t.Errorf("terms: got %s, want %s", got, tc.want)
			}
		})
	}
	long := line("400", "", "", "")
	if got := loadableTerms(long, false); got != nil {
		t.Errorf("terms of 400 days: got %+v, want none, the item due on its document date", got)
	}
	if got := loadableTerms(line("x", "", "", ""), false); got != nil {
		t.Errorf("terms that do not parse: got %+v, want none", got)
	}
	blank := line("30", "", "", "")
	blank.ZTERM = ""
	if got := loadableTerms(blank, false); got != nil {
		t.Errorf("terms without a key: got %+v, want none, the item due on its document date", got)
	}
}
