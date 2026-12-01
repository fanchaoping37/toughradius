package domain

import "time"

// RadiusUpstreamStopTask is the durable outbox entry for an upstream
// RFC 2866 Accounting-Request(Stop). Secrets are deliberately not persisted;
// workers resolve the current managed upstream credential at send time.
type RadiusUpstreamStopTask struct {
	ID int64 `gorm:"primaryKey" json:"id,string"`
	DedupKey string `gorm:"uniqueIndex;size:160" json:"dedup_key"`
	UpstreamID int64 `gorm:"index" json:"upstream_id,string"`
	UpstreamName string `json:"upstream_name"`
	UpstreamAddr string `json:"upstream_addr"`
	UpstreamPort int `json:"upstream_port"`
	Username string `gorm:"index;size:128" json:"username"`
	AcctSessionID string `gorm:"index;size:128" json:"acct_session_id"`
	NASIP string `json:"nas_ip"`
	NASPortID string `json:"nas_port_id"`
	CallingStation string `json:"calling_station"`
	SessionTime int64 `json:"session_time"`
	InputOctets int64 `json:"input_octets"`
	OutputOctets int64 `json:"output_octets"`
	TerminateCause int `json:"terminate_cause"`
	EventTimestamp time.Time `json:"event_timestamp"`
	Identifier int `json:"identifier"`
	LeaseOwner string `gorm:"size:128" json:"lease_owner"`
	LeaseUntil time.Time `json:"lease_until"`
	Status string `gorm:"index;size:20" json:"status"` // pending | sending | ack | nak | unknown | failed
	Attempts int `json:"attempts"`
	ResponseCode string `json:"response_code"`
	Error string `json:"error"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	SentAt time.Time `json:"sent_at"`
	FinishedAt time.Time `json:"finished_at"`
}

func (RadiusUpstreamStopTask) TableName() string { return "radius_upstream_stop_task" }

// RadiusReplicateTask is one destination-specific durable mirror delivery.
// The task stores the original request attributes and packet identity, never a
// shared secret. The worker resolves the current target credential at send time.
type RadiusReplicateTask struct {
	ID int64 `gorm:"primaryKey" json:"id,string"`
	SourceKey string `gorm:"size:64;index" json:"source_key"`
	DedupKey string `gorm:"uniqueIndex;size:64" json:"dedup_key"`
	UpstreamID int64 `gorm:"index" json:"upstream_id,string"`
	UpstreamName string `json:"upstream_name"`
	UpstreamAddr string `json:"upstream_addr"`
	UpstreamPort int `json:"upstream_port"`
	Username string `gorm:"index;size:128" json:"username"`
	PacketCode int `json:"packet_code"`
	PacketIdentifier int `json:"packet_identifier"`
	PacketAuthenticator []byte `json:"-"`
	AttributesJSON []byte `json:"-"`
	EnrichClass string `json:"enrich_class"`
	Ready bool `gorm:"index" json:"ready"`
	NextAttemptAt time.Time `gorm:"index" json:"next_attempt_at"`
	Status string `gorm:"index;size:20" json:"status"` // pending | sending | sent | unknown | failed
	Attempts int `json:"attempts"`
	ResponseCode string `json:"response_code"`
	Error string `json:"error"`
	LeaseOwner string `gorm:"size:128" json:"-"`
	LeaseUntil time.Time `json:"-"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	SentAt time.Time `json:"sent_at"`
	FinishedAt time.Time `json:"finished_at"`
}

func (RadiusReplicateTask) TableName() string { return "radius_replicate_task" }

// RadiusUpstreamDMTask is the durable outbox for RFC 5176 Disconnect-Request
// messages sent to an upstream Dynamic Authorization Server. It stores only
// session identity and delivery metadata; the upstream shared secret is
// resolved from the managed credential vault at send time.
type RadiusUpstreamDMTask struct {
	ID int64 `gorm:"primaryKey" json:"id,string"`
	DedupKey string `gorm:"uniqueIndex;size:160" json:"dedup_key"`
	UpstreamID int64 `gorm:"index" json:"upstream_id,string"`
	UpstreamName string `json:"upstream_name"`
	UpstreamAddr string `json:"upstream_addr"`
	UpstreamPort int `json:"upstream_port"`
	Username string `gorm:"index;size:128" json:"username"`
	AcctSessionID string `gorm:"index;size:128" json:"acct_session_id"`
	NASIP string `json:"nas_ip"`
	NASIdentifier string `json:"nas_identifier"`
	NASPort uint32 `json:"nas_port"`
	NASPortID string `json:"nas_port_id"`
	FramedIP string `json:"framed_ip"`
	CallingStation string `json:"calling_station"`
	Identifier int `json:"identifier"`
	EventTimestamp uint32 `json:"event_timestamp"`
	Attempts int `json:"attempts"`
	NextAttemptAt time.Time `gorm:"index" json:"next_attempt_at"`
	LeaseOwner string `gorm:"size:128" json:"-"`
	LeaseUntil time.Time `json:"-"`
	Status string `gorm:"index;size:20" json:"status"` // pending | sending | ack | nak | unknown | failed
	ResponseCode string `json:"response_code"`
	Error string `json:"error"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	SentAt time.Time `json:"sent_at"`
	FinishedAt time.Time `json:"finished_at"`
}

func (RadiusUpstreamDMTask) TableName() string { return "radius_upstream_dm_task" }
