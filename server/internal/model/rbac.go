package model

import "time"

// User represents a management console account.
type User struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Username        string     `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash    string     `gorm:"size:255;not null" json:"-"`
	PasswordChanged bool       `gorm:"not null;default:false" json:"passwordChanged"`
	DisplayName     string     `gorm:"size:128" json:"displayName"`
	Email           string     `gorm:"size:128" json:"email"`
	Phone           string     `gorm:"size:32" json:"phone"`
	Status          int        `gorm:"not null;default:1" json:"status"` // 1=enabled, 0=disabled
	IsSuperAdmin    bool       `gorm:"not null;default:false" json:"isSuperAdmin"`
	LastLoginAt     *time.Time `json:"lastLoginAt"`
	LastLoginIP     string     `gorm:"size:64" json:"lastLoginIp"`
	Remark          string     `gorm:"size:500" json:"remark"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func (User) TableName() string { return "sys_users" }

// Role defines an RBAC role with group-level row DataScope ("all" or "custom_groups").
type Role struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Code        string    `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Description string    `gorm:"size:500" json:"description"`
	DataScope   string    `gorm:"size:32;not null;default:custom_groups" json:"dataScope"` // all | custom_groups
	IsSystem    bool      `gorm:"not null;default:false" json:"isSystem"`
	Status      int       `gorm:"not null;default:1" json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Role) TableName() string { return "sys_roles" }

// UserRole maps users to roles (many-to-many).
type UserRole struct {
	UserID uint `gorm:"primaryKey" json:"userId"`
	RoleID uint `gorm:"primaryKey" json:"roleId"`
}

func (UserRole) TableName() string { return "sys_user_roles" }

// Permission defines a catalog entry for 3-level RBAC permission codes.
type Permission struct {
	Code        string `gorm:"size:128;primaryKey" json:"code"`
	Name        string `gorm:"size:128;not null" json:"name"`
	Module      string `gorm:"size:64;index;not null" json:"module"`
	Type        string `gorm:"size:32;not null;default:button" json:"type"` // menu | button | api
	ParentCode  string `gorm:"size:128" json:"parentCode"`
	SortOrder   int    `gorm:"not null;default:0" json:"sortOrder"`
	Description string `gorm:"size:500" json:"description"`
}

func (Permission) TableName() string { return "sys_permissions" }

// RolePermission maps roles to permission codes.
type RolePermission struct {
	RoleID         uint   `gorm:"primaryKey" json:"roleId"`
	PermissionCode string `gorm:"size:128;primaryKey" json:"permissionCode"`
}

func (RolePermission) TableName() string { return "sys_role_permissions" }

// RoleGroupScope maps a custom_groups role to allowed DeviceGroup IDs.
type RoleGroupScope struct {
	RoleID  uint `gorm:"primaryKey" json:"roleId"`
	GroupID uint `gorm:"primaryKey" json:"groupId"`
}

func (RoleGroupScope) TableName() string { return "sys_role_group_scopes" }

// UserPasskey stores WebAuthn / FIDO2 credentials bound to a user.
type UserPasskey struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	UserID         uint       `gorm:"index;not null" json:"userId"`
	Name           string     `gorm:"size:128;not null" json:"name"`
	CredentialID   string     `gorm:"size:255;uniqueIndex;not null" json:"credentialId"`
	CredentialJSON string     `gorm:"type:text;not null" json:"-"`
	SignCount      uint32     `gorm:"not null;default:0" json:"signCount"`
	LastUsedAt     *time.Time `json:"lastUsedAt"`
	CreatedAt      time.Time  `json:"createdAt"`
}

func (UserPasskey) TableName() string { return "sys_user_passkeys" }

// AuditLog records management console and automated sensitive operations.
type AuditLog struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	UserID     uint      `gorm:"index" json:"userId"`
	Username   string    `gorm:"size:64;index" json:"username"`
	Action     string    `gorm:"size:128;index;not null" json:"action"`
	Resource   string    `gorm:"size:64;index" json:"resource"`
	ResourceID string    `gorm:"size:128" json:"resourceId"`
	Method     string    `gorm:"size:16" json:"method"`
	Path       string    `gorm:"size:255" json:"path"`
	StatusCode int       `json:"statusCode"`
	ClientIP   string    `gorm:"size:64" json:"clientIp"`
	Detail     string    `gorm:"type:text" json:"detail"`
	DurationMs int64     `json:"durationMs"`
	CreatedAt  time.Time `gorm:"index" json:"createdAt"`
}

func (AuditLog) TableName() string { return "sys_audit_logs" }

// SystemSetting stores persisted key-value JSON settings across all DB dialects.
type SystemSetting struct {
	Key         string    `gorm:"size:128;primaryKey" json:"key"`
	Value       string    `gorm:"type:text" json:"value"`
	Description string    `gorm:"size:255" json:"description"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (SystemSetting) TableName() string { return "sys_settings" }
