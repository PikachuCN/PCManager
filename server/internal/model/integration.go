package model

import "time"

// OpenApiKey stores external API credentials (X-Access-Key + X-Secret-Key) following MCMS V5 conventions.
type OpenApiKey struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	Name        string     `gorm:"size:128;not null" json:"name"`
	AccessKeyID string     `gorm:"size:64;uniqueIndex;not null" json:"accessKeyId"`
	SecretHash  string     `gorm:"size:255;not null" json:"-"`
	Permissions string     `gorm:"type:text" json:"permissions"` // JSON string array
	Enabled     bool       `gorm:"not null;default:true" json:"enabled"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	CallCount   int64      `gorm:"not null;default:0" json:"callCount"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	LastUsedIP  string     `gorm:"size:64" json:"lastUsedIp"`
	Remark      string     `gorm:"size:500" json:"remark"`
	CreatedBy   string     `gorm:"size:64" json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

func (OpenApiKey) TableName() string { return "open_api_keys" }

// OpenApiLog audits external /api/open/v1/* calls.
type OpenApiLog struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	AccessKeyID string    `gorm:"size:64;index" json:"accessKeyId"`
	KeyName     string    `gorm:"size:128" json:"keyName"`
	Method      string    `gorm:"size:16" json:"method"`
	Endpoint    string    `gorm:"size:255;index" json:"endpoint"`
	StatusCode  int       `json:"statusCode"`
	DurationMs  int64     `json:"durationMs"`
	ClientIP    string    `gorm:"size:64" json:"clientIp"`
	ErrorMsg    string    `gorm:"size:500" json:"errorMsg"`
	CreatedAt   time.Time `gorm:"index" json:"createdAt"`
}

func (OpenApiLog) TableName() string { return "open_api_logs" }

// McmsSyncConfig stores the persisted MCMS V5 FixedAsset integration settings (SecretKey encrypted via AES-256-GCM).
type McmsSyncConfig struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Enabled             bool      `gorm:"not null;default:false" json:"enabled"`
	BaseURL             string    `gorm:"size:255" json:"baseUrl"`
	AccessKey           string    `gorm:"size:128" json:"accessKey"`
	SecretKeyEnc        string    `gorm:"type:text" json:"-"` // AES-256-GCM enc:v1:...
	SyncIntervalMinutes int       `gorm:"not null;default:30" json:"syncIntervalMinutes"`
	PushBackHardware    bool      `gorm:"not null;default:false" json:"pushBackHardware"`
	AutoBindAssetCode   bool      `gorm:"not null;default:true" json:"autoBindAssetCode"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

func (McmsSyncConfig) TableName() string { return "mcms_sync_configs" }

// McmsSyncLog records each MCMS V5 FixedAsset reconciliation run.
type McmsSyncLog struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	TriggerType     string    `gorm:"size:32;not null" json:"triggerType"` // manual | scheduled
	Status          string    `gorm:"size:32;not null" json:"status"`      // success | partial | failed
	TotalRemote     int       `json:"totalRemote"`
	MatchedCount    int       `json:"matchedCount"`
	UpdatedCount    int       `json:"updatedCount"`
	PushedBackCount int       `json:"pushedBackCount"`
	UnmatchedCount  int       `json:"unmatchedCount"`
	DurationMs      int64     `json:"durationMs"`
	Summary         string    `gorm:"size:500" json:"summary"`
	Details         string    `gorm:"type:text" json:"details"`
	CreatedAt       time.Time `gorm:"index" json:"createdAt"`
}

func (McmsSyncLog) TableName() string { return "mcms_sync_logs" }
