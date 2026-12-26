package model

import "time"

// DeviceGroup organizes PCs by department/office and acts as the unit of RBAC DataScope isolation.
type DeviceGroup struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Code        string    `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Description string    `gorm:"size:500" json:"description"`
	Color       string    `gorm:"size:32;default:#1677ff" json:"color"`
	PolicyID    uint      `gorm:"index" json:"policyId"`
	SortOrder   int       `gorm:"not null;default:0" json:"sortOrder"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (DeviceGroup) TableName() string { return "device_groups" }

// EnrollmentToken authorizes new PC agents to enroll into a target DeviceGroup.
type EnrollmentToken struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Name      string     `gorm:"size:128;not null" json:"name"`
	Token     string     `gorm:"size:128;uniqueIndex;not null" json:"token"`
	GroupID   uint       `gorm:"index;not null" json:"groupId"`
	MaxUses   int        `gorm:"not null;default:0" json:"maxUses"` // 0 = unlimited
	UsedCount int        `gorm:"not null;default:0" json:"usedCount"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Enabled   bool       `gorm:"not null;default:true" json:"enabled"`
	Remark    string     `gorm:"size:500" json:"remark"`
	CreatedBy string     `gorm:"size:64" json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

func (EnrollmentToken) TableName() string { return "enrollment_tokens" }

// Device represents a managed Windows PC enrolled into PCManager.
type Device struct {
	ID               uint   `gorm:"primaryKey" json:"id"`
	HardwareUUID     string `gorm:"size:128;uniqueIndex;not null" json:"hardwareUuid"`
	DeviceSecretHash string `gorm:"size:128;not null" json:"-"`
	GroupID          uint   `gorm:"index;not null;default:1" json:"groupId"`

	// Identity & OS
	Hostname      string `gorm:"size:128;index" json:"hostname"`
	MachineName   string `gorm:"size:128;index" json:"machineName"`
	DeviceName    string `gorm:"size:128" json:"deviceName"`
	UserName      string `gorm:"size:128" json:"userName"`
	OS            string `gorm:"size:128" json:"os"`
	OSVersion     string `gorm:"size:128" json:"osVersion"`
	Arch          string `gorm:"size:32;default:amd64" json:"arch"`
	ClientVersion string `gorm:"size:64;index" json:"clientVersion"`
	OtaChannel    string `gorm:"size:32;not null;default:stable" json:"otaChannel"` // stable | beta | manual

	// Hardware Inventory
	CPU               string     `gorm:"size:255" json:"cpu"`
	Memory            string     `gorm:"size:128" json:"memory"`
	MemoryTotalMB     int64      `json:"memoryTotalMb"`
	GPU               string     `gorm:"size:255" json:"gpu"`
	Motherboard       string     `gorm:"size:255" json:"motherboard"`
	BIOS              string     `gorm:"size:255" json:"bios"`
	SerialNumber      string     `gorm:"size:128;index" json:"serialNumber"`
	DisksJSON         string     `gorm:"type:text" json:"disksJson"`
	MAC               string     `gorm:"size:128" json:"mac"`
	KmsStatus         string     `gorm:"size:64" json:"kmsStatus"`
	HardwareAlert     bool       `gorm:"not null;default:false" json:"hardwareAlert"`
	HardwareChangedAt *time.Time `json:"hardwareChangedAt"`

	// Live Telemetry & Network
	LocalIP       string  `gorm:"size:64" json:"localIp"`
	PublicIP      string  `gorm:"size:64" json:"publicIp"`
	IPLocation    string  `gorm:"size:128" json:"ipLocation"`
	CPUPercent    float64 `json:"cpuPercent"`
	MemoryPercent float64 `json:"memoryPercent"`
	DiskCPercent  float64 `json:"diskCPercent"`
	DiskCFreeGB   float64 `json:"diskCFreeGb"`
	ActiveWindow  string  `gorm:"size:255" json:"activeWindow"`
	MonitorCount  int     `gorm:"not null;default:1" json:"monitorCount"`
	LastBackup    string  `gorm:"size:128" json:"lastBackup"`

	// MCMS V5 Asset Linkage
	McmsAssetID       int        `gorm:"index" json:"mcmsAssetId"`
	McmsAssetCode     string     `gorm:"size:64;index" json:"mcmsAssetCode"`
	McmsCustodianName string     `gorm:"size:128" json:"mcmsCustodianName"`
	McmsLocation      string     `gorm:"size:255" json:"mcmsLocation"`
	McmsAssetStatus   string     `gorm:"size:64" json:"mcmsAssetStatus"`
	McmsSyncedAt      *time.Time `json:"mcmsSyncedAt"`

	// Lifecycle & Management
	Status       int        `gorm:"not null;default:1;index" json:"status"` // 1=active, 0=disabled, -1=deleted
	Tags         string     `gorm:"size:500" json:"tags"`
	Remark       string     `gorm:"size:500" json:"remark"`
	LastOnlineAt *time.Time `gorm:"index" json:"lastOnlineAt"`
	LastReportAt *time.Time `gorm:"index" json:"lastReportAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (Device) TableName() string { return "devices" }

// DeviceCommand tracks remote operations dispatched to a PC agent.
type DeviceCommand struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	CommandID  string     `gorm:"size:64;uniqueIndex;not null" json:"commandId"`
	DeviceID   uint       `gorm:"index;not null" json:"deviceId"`
	Action     string     `gorm:"size:64;index;not null" json:"action"`
	Payload    string     `gorm:"type:text" json:"payload"`
	Status     string     `gorm:"size:32;index;not null;default:pending" json:"status"` // pending | dispatched | success | failed | timeout
	Result     string     `gorm:"type:text" json:"result"`
	ErrorMsg   string     `gorm:"type:text" json:"errorMsg"`
	CreatedBy  string     `gorm:"size:64" json:"createdBy"`
	CreatedAt  time.Time  `gorm:"index" json:"createdAt"`
	ExecutedAt *time.Time `json:"executedAt"`
}

func (DeviceCommand) TableName() string { return "device_commands" }

// Policy defines audit screenshot and activity monitoring settings assignable to device groups.
type Policy struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	Name               string    `gorm:"size:128;uniqueIndex;not null" json:"name"`
	Enabled            bool      `gorm:"not null;default:true" json:"enabled"`
	ScreenshotInterval int       `gorm:"not null;default:0" json:"screenshotInterval"` // seconds, 0=disabled
	WatchWindows       string    `gorm:"type:text" json:"watchWindows"`                // comma/newline keywords
	WatchInterval      int       `gorm:"not null;default:60" json:"watchInterval"`     // seconds
	ImageQuality       int       `gorm:"not null;default:65" json:"imageQuality"`      // 20~95
	RetentionDays      int       `gorm:"not null;default:30" json:"retentionDays"`
	ActivityAudit      bool      `gorm:"not null;default:true" json:"activityAudit"`
	ForceControlBanner bool      `gorm:"not null;default:true" json:"forceControlBanner"`
	Remark             string    `gorm:"size:500" json:"remark"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func (Policy) TableName() string { return "audit_policies" }

// AuditShot stores metadata for compliance screenshots uploaded by PC agents.
type AuditShot struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	DeviceID    uint      `gorm:"index;not null" json:"deviceId"`
	GroupID     uint      `gorm:"index;not null" json:"groupId"`
	MachineName string    `gorm:"size:128;index" json:"machineName"`
	DeviceName  string    `gorm:"size:128" json:"deviceName"`
	Trigger     string    `gorm:"size:64;index" json:"trigger"` // interval | window | manual
	WindowTitle string    `gorm:"size:500" json:"windowTitle"`
	ProcessName string    `gorm:"size:128" json:"processName"`
	FilePath    string    `gorm:"size:500;not null" json:"-"`
	FileSize    int64     `json:"fileSize"`
	CreatedAt   time.Time `gorm:"index" json:"createdAt"`
}

func (AuditShot) TableName() string { return "audit_shots" }
