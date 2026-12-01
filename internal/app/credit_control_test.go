package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

// TestSchedCreditControlOptIn verifies the scheduled credit-control job is a
// no-op on a fresh installation: without an explicit balance threshold it must
// never suspend accounts. Threshold decisions themselves are covered by the
// billing package; this guard only protects the scheduler's default.
func TestSchedCreditControlOptIn(t *testing.T) {
	a := newTestApplication(t)
	a.configManager = NewConfigManager(a)

	// No billing.Credit* config registered -> GetInt returns 0 -> no-op.
	require.NotPanics(t, func() { a.SchedCreditControl() })

	var events int64
	require.NoError(t, a.DB().Model(&domain.BillingCreditEvent{}).Count(&events).Error)
	assert.Zero(t, events, "fresh installation must not emit credit events")
}

// TestSchedCreditControlWithTerminator verifies the terminator hook is stored
// and the job still completes when one is injected (no sessions -> no sends).
func TestSchedCreditControlWithTerminator(t *testing.T) {
	a := newTestApplication(t)
	a.configManager = NewConfigManager(a)
	a.SetSessionTerminator(&noopTerminator{})
	require.NotNil(t, a.sessionTerminator)
	require.NotPanics(t, func() { a.SchedCreditControl() })
}

type noopTerminator struct{}

func (noopTerminator) TerminateAccountSessions(_ context.Context, _, _ string) error { return nil }
