package radiusd

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
	"layeh.com/radius"
	"layeh.com/radius/rfc3576"
)

// TestClassifyResponseUnknownSemantics pins the RFC 5176 handoff hazard:
// an ACK with 201 (residual context removed) or a NAK with 503 (session
// context not found) means the NAS no longer has the session, so a Disconnect
// must never be auto-retried.
func TestClassifyResponseUnknownSemantics(t *testing.T) {
	t.Run("plain ACK is known success", func(t *testing.T) {
		pkt := radius.New(radius.CodeDisconnectACK, []byte("s"))
		res := &CoAResult{}
		classifyResponse(res, pkt)
		assert.True(t, res.Success)
		assert.False(t, res.Unknown)
		assert.Zero(t, res.ErrorCause)
	})

	t.Run("ACK with residual-context-removed is unknown", func(t *testing.T) {
		pkt := radius.New(radius.CodeDisconnectACK, []byte("s"))
		require.NoError(t, rfc3576.ErrorCause_Add(pkt, rfc3576.ErrorCause_Value_ResidualContextRemoved))
		res := &CoAResult{}
		classifyResponse(res, pkt)
		assert.True(t, res.Success, "it is still an ACK")
		assert.True(t, res.Unknown, "but the session context is gone")
		assert.Equal(t, int(rfc3576.ErrorCause_Value_ResidualContextRemoved), res.ErrorCause)
	})

	t.Run("NAK with session-context-not-found is unknown", func(t *testing.T) {
		pkt := radius.New(radius.CodeDisconnectNAK, []byte("s"))
		require.NoError(t, rfc3576.ErrorCause_Add(pkt, rfc3576.ErrorCause_Value_SessionContextNotFound))
		res := &CoAResult{}
		classifyResponse(res, pkt)
		assert.False(t, res.Success)
		assert.True(t, res.Unknown)
		assert.Equal(t, int(rfc3576.ErrorCause_Value_SessionContextNotFound), res.ErrorCause)
	})

	t.Run("other NAK causes remain known terminal failures", func(t *testing.T) {
		pkt := radius.New(radius.CodeCoANAK, []byte("s"))
		require.NoError(t, rfc3576.ErrorCause_Add(pkt, rfc3576.ErrorCause_Value_UnsupportedAttribute))
		res := &CoAResult{}
		classifyResponse(res, pkt)
		assert.False(t, res.Success)
		assert.False(t, res.Unknown)
	})
}

// TestCoATaskUnknownIsTerminal verifies an unknown outcome is persisted as a
// terminal status and is excluded from automatic redelivery.
func TestCoATaskUnknownIsTerminal(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/coa-unknown.db"), &gorm.Config{})
	require.NoError(t, err)
	t.Cleanup(func() {
		if sqlDB, sqlErr := db.DB(); sqlErr == nil {
			_ = sqlDB.Close()
		}
	})
	require.NoError(t, db.AutoMigrate(&domain.RadiusCoATask{}))
	mgr := NewCoATaskManager(db)
	ctx := context.Background()

	identityJSON, err := json.Marshal(SessionIdentity{Username: "u", AcctSessionID: "s"})
	require.NoError(t, err)
	makeTask := func(id int64, status string, attempts int) *domain.RadiusCoATask {
		task := &domain.RadiusCoATask{
			ID:            id,
			AcctSessionID: "s", Username: "u", NasAddr: "10.0.0.1",
			Action: "disconnect", IdentityJSON: string(identityJSON),
			Status: status, Attempts: attempts,
		}
		require.NoError(t, mgr.Create(ctx, task))
		return task
	}

	unknownTask := makeTask(200, "unknown", 1)
	require.NoError(t, mgr.Complete(ctx, unknownTask.ID, &CoAResult{Unknown: true, TimedOut: true}, nil))
	var stored domain.RadiusCoATask
	require.NoError(t, db.First(&stored, unknownTask.ID).Error)
	assert.Equal(t, "unknown", stored.Status)

	sendingTask := makeTask(101, "sending", 1)
	timeoutTask := makeTask(102, "timeout", 1)
	pending, err := mgr.Pending(ctx, 50)
	require.NoError(t, err)
	ids := make([]int64, 0, len(pending))
	for _, p := range pending {
		ids = append(ids, p.ID)
	}
	assert.Contains(t, ids, sendingTask.ID, "sending tasks remain eligible")
	assert.NotContains(t, ids, unknownTask.ID, "unknown must never be auto-retried")
	assert.NotContains(t, ids, timeoutTask.ID, "timeout must never be auto-retried (handoff hazard)")
}
