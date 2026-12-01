package radiusd

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

// TestCoATaskClaimFencing verifies only one instance can own a task at a time,
// and that an expired lease can be reclaimed after a crash.
func TestCoATaskClaimFencing(t *testing.T) {
	db := coaTaskTestDB(t)
	mgr := NewCoATaskManager(db)
	ctx := context.Background()
	task := coaTestTask()
	require.NoError(t, mgr.Create(ctx, task))

	claimed, err := mgr.Claim(ctx, task.ID, "node-a", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed, "first owner must win")

	claimed, err = mgr.Claim(ctx, task.ID, "node-b", time.Minute)
	require.NoError(t, err)
	assert.False(t, claimed, "a second instance must be fenced out while the lease is live")

	// Expire the lease as if node-a crashed before completing.
	require.NoError(t, db.Model(&domain.RadiusCoATask{}).Where("id = ?", task.ID).
		Updates(map[string]interface{}{"lease_until": time.Now().UTC().Add(-time.Second)}).Error)
	claimed, err = mgr.Claim(ctx, task.ID, "node-b", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed, "an expired lease must be reclaimable")

	var stored domain.RadiusCoATask
	require.NoError(t, db.First(&stored, task.ID).Error)
	assert.Equal(t, "node-b", stored.LeaseOwner)
}

// TestCompleteByOwnerRejectsStaleOwner verifies a fenced-out owner cannot
// overwrite a newer outcome after its lease expired and was reclaimed.
func TestCompleteByOwnerRejectsStaleOwner(t *testing.T) {
	db := coaTaskTestDB(t)
	mgr := NewCoATaskManager(db)
	ctx := context.Background()
	task := coaTestTask()
	require.NoError(t, mgr.Create(ctx, task))

	require.NoError(t, db.Model(&domain.RadiusCoATask{}).Where("id = ?", task.ID).
		Updates(map[string]interface{}{"lease_owner": "node-b"}).Error)
	err := mgr.CompleteByOwner(ctx, task.ID, "node-a", &CoAResult{Success: true}, nil)
	assert.Error(t, err, "stale owner must be rejected")

	require.NoError(t, mgr.CompleteByOwner(ctx, task.ID, "node-b", &CoAResult{Success: true}, nil))
	var stored domain.RadiusCoATask
	require.NoError(t, db.First(&stored, task.ID).Error)
	assert.Equal(t, "ack", stored.Status)
}
