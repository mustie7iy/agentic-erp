package sales

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
)

// TestAuditBatchOutsideAUnitOfWork (V276): a batch's audit record has no
// buffer to go to outside a unit of work, and says so rather than being
// lost.
func TestAuditBatchOutsideAUnitOfWork(t *testing.T) {
	if err := auditBatch(context.Background(), uuid.New(), nil); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("got %v, want audit.ErrNoBuffer", err)
	}
}
