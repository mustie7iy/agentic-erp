package einvoicing_test

import (
	"context"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/einvoicing"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// TestCreditNoteReasons (ADR-0087 §4): the pick list of a UAE tax credit
// note's reason codes is the list the render checks a reason against
// (CreditReasons), each code named by itself, searched and paged as any
// pick list.
func TestCreditNoteReasons(t *testing.T) {
	for _, c := range []struct {
		name string
		q    lookup.Query
		want []string
	}{
		{"every reason by code", lookup.Query{Limit: 10}, []string{"DL8.61.1.A", "DL8.61.1.B", "DL8.61.1.C", "DL8.61.1.D", "DL8.61.1.E", "VD"}},
		{"searched", lookup.Query{Prefix: "vd", Limit: 10}, []string{"VD"}},
		{"a company changes nothing", lookup.Query{Company: "0192a000-0000-7000-8000-000000000001", After: "DL8.61.1.D", Limit: 1}, []string{"DL8.61.1.E"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := einvoicing.CreditNoteReasons(context.Background(), c.q)
			if err != nil {
				t.Fatal(err)
			}
			var codes []string
			for _, e := range got {
				codes = append(codes, e.Code)
				if e.Name != e.Code {
					t.Errorf("%s: name got %q, want the code", e.Code, e.Name)
				}
			}
			if !slices.Equal(codes, c.want) {
				t.Errorf("codes: got %v, want %v", codes, c.want)
			}
		})
	}
	all, err := einvoicing.CreditNoteReasons(context.Background(), lookup.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(einvoicing.CreditReasons) {
		t.Errorf("reasons: got %d, want the %d the render accepts", len(all), len(einvoicing.CreditReasons))
	}
}
