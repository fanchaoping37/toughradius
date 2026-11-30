package domain

import "time"

// SessionReconcileStatusStopMissing is an internal reconciliation state. It is
// deliberately not an RFC 2866 Acct-Status-Type value: a missing Stop must be
// recorded as an offline candidate, never as a fabricated NAS Stop.
const SessionReconcileStatusStopMissing = "STOP_MISSING"

// RadiusSessionReconcileMarker records a reconciliation decision for a session
// whose NAS Stop was never observed. The online session is intentionally kept
// as an offline candidate; only a real Accounting-Stop may close it.
type RadiusSessionReconcileMarker struct {
	ID              int64     `json:"id,string"`
	AcctSessionId   string    `gorm:"uniqueIndex;size:128" json:"acct_session_id"`
	Username        string    `gorm:"index;size:128" json:"username"`
	NasAddr         string    `gorm:"size:64" json:"nas_addr"`
	Status          string    `gorm:"size:20;index" json:"status"`
	DetectedAt      time.Time `gorm:"index" json:"detected_at"`
	AcctSessionTime int       `json:"acct_session_time"`
	InputTotal      int64     `json:"input_total"`
	OutputTotal     int64     `json:"output_total"`
	InputPackets    int       `json:"input_packets"`
	OutputPackets   int       `json:"output_packets"`
	Reason          string    `gorm:"size:255" json:"reason"`
}

func (RadiusSessionReconcileMarker) TableName() string {
	return "radius_session_reconcile_marker"
}
