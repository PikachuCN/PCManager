package model

import "time"

// AgentRelease stores a Windows PCManager Agent executable release (from GitHub Auto-OTA or manual upload).
type AgentRelease struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Version      string    `gorm:"size:64;index;not null" json:"version"`
	VersionCode  int64     `gorm:"index;not null" json:"versionCode"`
	Channel      string    `gorm:"size:32;index;not null;default:stable" json:"channel"` // stable | beta
	Arch         string    `gorm:"size:32;index;not null;default:amd64" json:"arch"`    // amd64 | arm64
	FileName     string    `gorm:"size:255;not null" json:"fileName"`
	FilePath     string    `gorm:"size:500;not null" json:"-"`
	FileSize     int64     `json:"fileSize"`
	Sha256       string    `gorm:"size:64;uniqueIndex;not null" json:"sha256"`
	Signature    string    `gorm:"type:text" json:"signature"` // Optional Ed25519 signature
	ReleaseNotes string    `gorm:"type:text" json:"releaseNotes"`
	Source       string    `gorm:"size:32;not null;default:upload" json:"source"` // github | upload
	SourceURL    string    `gorm:"size:500" json:"sourceUrl"`
	IsActive     bool      `gorm:"index;not null;default:false" json:"isActive"`
	CreatedBy    string    `gorm:"size:64" json:"createdBy"`
	CreatedAt    time.Time `gorm:"index" json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (AgentRelease) TableName() string { return "agent_releases" }

// OtaTask tracks per-device OTA upgrade execution and circuit breaker history.
type OtaTask struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	DeviceID          uint       `gorm:"index;not null" json:"deviceId"`
	ReleaseID         uint       `gorm:"index;not null" json:"releaseId"`
	TargetVersion     string     `gorm:"size:64;not null" json:"targetVersion"`
	TargetVersionCode int64      `gorm:"index;not null" json:"targetVersionCode"`
	Channel           string     `gorm:"size:32;not null" json:"channel"`
	Phase             string     `gorm:"size:32;not null;default:PENDING" json:"phase"` // PENDING | DOWNLOADING | VERIFYING | INSTALLING | INSTALLED | ROLLED_BACK | FAILED
	Status            int        `gorm:"index;not null;default:0" json:"status"`        // 0=pending, 1=running, 2=success, 3=failed
	ErrorMessage      string     `gorm:"type:text" json:"errorMessage"`
	CommandID         string     `gorm:"size:64;index" json:"commandId"`
	CreatedBy         string     `gorm:"size:64" json:"createdBy"`
	CreatedAt         time.Time  `gorm:"index" json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	CompletedAt       *time.Time `json:"completedAt"`
}

func (OtaTask) TableName() string { return "ota_tasks" }
