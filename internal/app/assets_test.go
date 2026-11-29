package app

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/assets"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// TestDepreciateKind: the workflows dispatcher, which may not import the
// assets leaf (ADR-0057 §2), names a depreciation run's Operation kind as
// the assets context writes it, and the assets context implements the
// workflow's port.
func TestDepreciateKind(t *testing.T) {
	if workflows.DepreciateKind != assets.KindDepreciate {
		t.Errorf("got %s, want %s", workflows.DepreciateKind, assets.KindDepreciate)
	}
	var _ workflows.Depreciation = Assets(Config{})
}

// TestMrpKind: the workflows dispatcher, which may not import the mrp
// context (a leaf), names its runs' Operation kind as the context does.
func TestMrpKind(t *testing.T) {
	if workflows.MrpKind != mrp.KindRun {
		t.Errorf("got %s, want %s", workflows.MrpKind, mrp.KindRun)
	}
}

// TestSettleKind: the workflows dispatcher names a settlement run's
// Operation kind, and its reversal's, as the controlling context writes
// them (ADR-0064 As built T60l, T60n), and the controlling context
// implements the workflows' port.
func TestSettleKind(t *testing.T) {
	if workflows.SettleKind != controlling.KindSettle {
		t.Errorf("got %s, want %s", workflows.SettleKind, controlling.KindSettle)
	}
	if workflows.ReverseSettlementKind != controlling.KindReverseSettlement {
		t.Errorf("got %s, want %s", workflows.ReverseSettlementKind, controlling.KindReverseSettlement)
	}
	var _ workflows.Settlement = Controlling(Config{})
}
