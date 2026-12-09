// Package iso3166 holds the country codes of ISO 3166-1 alpha-2 a
// passport's issuing country may be on a PINT AE Billing 1.0.4 (PDK 1.4.4)
// e-invoice (BTAE-18, BTAE-19): the codes both of the rules' tests list,
// IBR-013-AE's and IBR-011-AE's list and IBR-012-AE's and IBR-010-AE's
// pattern. The list adds 1A (Kosovo) and XI (Northern Ireland), which the
// pattern refuses, so neither is here. The e-invoice's check (einvoicing)
// and the company's legal registration (config) both read it (ADR-0061 As
// built A001).
package iso3166

import "strings"

// alpha2 is the list, as the rules' tests write it, less 1A and XI.
const alpha2 = `
	AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH
	BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL
	CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET
	FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU
	GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE
	KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC
	MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC
	NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT
	PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR
	SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA
	UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW
`

var codes = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range strings.Fields(alpha2) {
		m[c] = true
	}
	return m
}()

// Valid reports whether c is one of the list's codes, upper case.
func Valid(c string) bool {
	return codes[c]
}
