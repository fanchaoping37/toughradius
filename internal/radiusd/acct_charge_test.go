package radiusd

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	sqlite "github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/billing"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

func chargeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "charge.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&domain.BillingAccount{}, &domain.BillingAssetFlow{}, &domain.BillingPlan{},
		&domain.BillingSubscription{}, &domain.BillingSessionUsage{}, &domain.BillingCharge{},
		&domain.BillingOrder{}, &domain.BillingPayment{}, &domain.BillingCard{},
		&domain.BillingCardBatch{}, &domain.BillingLedgerEntry{}, &domain.BillingRefund{},
	))
	return db
}

func chargeTestRequest(t *testing.T, status rfc2866.AcctStatusType, session string, seconds, input, output uint32, at time.Time) *radius.Request {
	t.Helper()
	p := radius.New(radius.CodeAccountingRequest, []byte("nas"))
	p.Secret = []byte("nas")
	require.NoError(t, rfc2865.UserName_SetString(p, "alice"))
	require.NoError(t, rfc2866.AcctStatusType_Set(p, status))
	require.NoError(t, rfc2866.AcctSessionID_SetString(p, session))
	require.NoError(t, rfc2866.AcctSessionTime_Set(p, rfc2866.AcctSessionTime(seconds)))
	require.NoError(t, rfc2866.AcctInputOctets_Set(p, rfc2866.AcctInputOctets(input)))
	require.NoError(t, rfc2866.AcctOutputOctets_Set(p, rfc2866.AcctOutputOctets(output)))
	require.NoError(t, rfc2869.EventTimestamp_Set(p, at))
	return &radius.Request{Packet: p}
}

func chargeTestBalance(t *testing.T, engine *billing.Engine) int64 {
	t.Helper()
	account, err := engine.GetAccount(context.Background(), "alice")
	require.NoError(t, err)
	return account.CashFen
}

func TestChargeAccountingSessionInterimDeltaStopAndIdempotency(t *testing.T) {
	db := chargeTestDB(t)
	ctx := context.Background()
	engine := billing.NewEngine(db)
	account, err := engine.CreateAccount(ctx, "alice", "", 10000, 0, 0)
	require.NoError(t, err)
	require.NoError(t, db.Create(&domain.BillingPlan{
		ID: 1, Name: "time", ChargeType: "time", PriceFen: 10, RoundSeconds: 60, Status: "enabled",
	}).Error)

	at := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, db.Create(&domain.BillingSubscription{
		AccountID: account.ID, PlanID: 1, StartAt: at.Add(-time.Hour), EndAt: at.Add(time.Hour),
		Status: "active", IdempotentKey: "charge-wiring-subscription",
	}).Error)

	first := chargeTestRequest(t, rfc2866.AcctStatusType_Value_InterimUpdate, "sess-1", 100, 1<<20, 1<<20, at)
	billable, err := chargeAccountingSession(ctx, db, "alice", first)
	require.NoError(t, err)
	require.True(t, billable)
	afterFirst := chargeTestBalance(t, engine)
	firstDelta := int64(10000) - afterFirst
	assert.Positive(t, firstDelta, "Interim-Update must charge the first delta")

	second := chargeTestRequest(t, rfc2866.AcctStatusType_Value_InterimUpdate, "sess-1", 200, 2<<20, 2<<20, at.Add(time.Minute))
	billable, err = chargeAccountingSession(ctx, db, "alice", second)
	require.NoError(t, err)
	require.True(t, billable)
	afterSecond := chargeTestBalance(t, engine)
	assert.Equal(t, firstDelta, afterFirst-afterSecond,
		"equal 100-second cumulative deltas must charge the same amount")

	// Replaying an older cumulative snapshot must not charge again.
	_, err = chargeAccountingSession(ctx, db, "alice", first)
	require.NoError(t, err)
	assert.Equal(t, afterSecond, chargeTestBalance(t, engine))

	stop := chargeTestRequest(t, rfc2866.AcctStatusType_Value_Stop, "sess-1", 250, 3<<20, 3<<20, at.Add(2*time.Minute))
	billable, err = chargeAccountingSession(ctx, db, "alice", stop)
	require.NoError(t, err)
	require.True(t, billable, "Stop must charge the final delta")
	assert.Less(t, chargeTestBalance(t, engine), afterSecond)

	var usage domain.BillingSessionUsage
	require.NoError(t, db.Where("session_id = ?", "sess-1").First(&usage).Error)
	assert.Equal(t, int64(250), usage.Seconds, "cumulative counters must be persisted")
}

func TestChargeAccountingSessionSkipsStartAndNonBillableUser(t *testing.T) {
	db := chargeTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC()

	start := chargeTestRequest(t, rfc2866.AcctStatusType_Value_Start, "sess-2", 0, 0, 0, at)
	billable, err := chargeAccountingSession(ctx, db, "nobody", start)
	require.NoError(t, err)
	assert.False(t, billable)

	interim := chargeTestRequest(t, rfc2866.AcctStatusType_Value_InterimUpdate, "sess-2", 10, 100, 100, at)
	billable, err = chargeAccountingSession(ctx, db, "nobody", interim)
	require.NoError(t, err)
	assert.False(t, billable, "missing billing account is not a charging failure")
}
