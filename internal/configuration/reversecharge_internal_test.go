package configuration

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestReverseChargeRefusedWithoutAUAEPack (A012): a UAE company that
// adopted no pack, or another country's, may not add an output
// reverse-charge code; nor may a UAE company the base does not hold yet.
// The reason names what is missing; a company of another country is not
// held to the rule (the UAE is the one country with such a code).
func TestReverseChargeRefusedWithoutAUAEPack(t *testing.T) {
	drs := config.TaxCode{Code: "DRS", Direction: config.TaxOutput, Kind: config.TaxReverseCharge}
	doc := func(country string, adopted ...config.PackAdoption) *config.Config {
		return &config.Config{Companies: []config.Company{{Code: "5000", Country: country, TaxCodes: []config.TaxCode{drs}}}, Packs: adopted}
	}
	base := &config.Config{Companies: []config.Company{{Code: "1000", Country: "AE"}}}
	for _, c := range []struct {
		name     string
		proposed *config.Config
		want     string // the reason, "" none refused
	}{
		{"no pack", doc("AE"), "the company adopted no UAE country pack"},
		{"another country's pack", doc("AE", config.PackAdoption{Company: "5000", Country: "CA", Version: "2026.1"}), "the company adopted no UAE country pack"},
		{"another country", doc("CA"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ""
			if r := (Dependencies{}).reverseChargeRefused(base, c.proposed); r != nil {
				got = r.Company + " " + r.Code + ": " + r.Reason
			}
			want := ""
			if c.want != "" {
				want = "5000 DRS: " + c.want
			}
			if got != want {
				t.Errorf("refusal: got %q, want %q", got, want)
			}
		})
	}
}
