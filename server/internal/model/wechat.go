package model

import "time"

// WxAccount represents a company-managed WeChat account observed on a PC.
type WxAccount struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	WxId          string     `gorm:"size:128;uniqueIndex;not null" json:"wxId"`
	Alias         string     `gorm:"size:128;index" json:"alias"`
	NickName      string     `gorm:"size:255" json:"nickName"`
	Avatar        string     `gorm:"size:500" json:"avatar"`
	Phone         string     `gorm:"size:64" json:"phone"`
	Gender        int        `json:"gender"` // 0=unknown, 1=male, 2=female
	Region        string     `gorm:"size:128" json:"region"`
	Signature     string     `gorm:"size:500" json:"signature"`
	WeChatVersion int        `json:"weChatVersion"` // 3 or 4
	DeviceID      uint       `gorm:"index" json:"deviceId"`
	GroupID       uint       `gorm:"index" json:"groupId"`
	MachineName   string     `gorm:"size:128;index" json:"machineName"`
	Remark        string     `gorm:"size:255" json:"remark"` // Salesperson ownership note
	FriendCount   int        `json:"friendCount"`
	LastSyncAt    *time.Time `gorm:"index" json:"lastSyncAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

func (WxAccount) TableName() string { return "wx_accounts" }

// WxContact represents a company-wide deduplicated WeChat customer keyed by immutable WxId.
type WxContact struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	WxId        string `gorm:"size:128;uniqueIndex;not null" json:"wxId"`
	Alias       string `gorm:"size:128;index" json:"alias"`
	NickName    string `gorm:"size:255;index" json:"nickName"`
	Avatar      string `gorm:"size:500" json:"avatar"`
	Gender      int    `json:"gender"`
	Country     string `gorm:"size:64" json:"country"`
	Province    string `gorm:"size:64" json:"province"`
	City        string `gorm:"size:64" json:"city"`
	Signature   string `gorm:"size:500" json:"signature"`
	Phone       string `gorm:"size:64;index" json:"phone"`
	ContactType string `gorm:"size:32;index" json:"contactType"` // 个人 | 公众号 | 企业 | 群
	SalesCount  int    `gorm:"index;not null;default:0" json:"salesCount"`

	// Management-only fields (never overwritten by agent sync)
	Level        string `gorm:"size:64;index" json:"level"`
	ManageRemark string `gorm:"type:text" json:"manageRemark"`
	ManageTags   string `gorm:"size:500" json:"manageTags"`

	// On-demand chat/media sync state
	ChatSyncRequested   bool       `gorm:"not null;default:false" json:"chatSyncRequested"`
	ChatSyncedAt        *time.Time `json:"chatSyncedAt"`
	ChatSyncMedia       bool       `gorm:"not null;default:false" json:"chatSyncMedia"`
	MediaFileCount      int        `json:"mediaFileCount"`
	MediaBytes          int64      `json:"mediaBytes"`
	MediaFetchRequested bool       `gorm:"not null;default:false" json:"mediaFetchRequested"`
	MediaFetchedAt      *time.Time `json:"mediaFetchedAt"`
	MediaCachedCount    int        `json:"mediaCachedCount"`

	FirstSeenAt time.Time `gorm:"index" json:"firstSeenAt"`
	LastSeenAt  time.Time `gorm:"index" json:"lastSeenAt"`
	// UpdatedAt is strictly updated ONLY on new creation, identity field changes, or management field edits.
	UpdatedAt time.Time `gorm:"index" json:"updatedAt"`
}

func (WxContact) TableName() string { return "wx_contacts" }

// WxFriendship maps a managed WxAccount to a WxContact (unique composite key).
type WxFriendship struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	AccountWxId string     `gorm:"size:128;uniqueIndex:idx_wx_friend_pair;index;not null" json:"accountWxId"`
	ContactWxId string     `gorm:"size:128;uniqueIndex:idx_wx_friend_pair;index;not null" json:"contactWxId"`
	Remark      string     `gorm:"size:255" json:"remark"`
	RemarkPhone string     `gorm:"size:64" json:"remarkPhone"`
	Description string     `gorm:"size:500" json:"description"`
	Labels      string     `gorm:"size:500" json:"labels"`
	Source      string     `gorm:"size:128" json:"source"`
	AddTime     *time.Time `json:"addTime"`
	IsDeleted   bool       `gorm:"index;not null;default:false" json:"isDeleted"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

func (WxFriendship) TableName() string { return "wx_friendships" }

// WxIdentityHistory records historical changes of Alias / NickName / Phone on a WxContact.
type WxIdentityHistory struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	WxId       string    `gorm:"size:128;index;not null" json:"wxId"`
	Field      string    `gorm:"size:64;not null" json:"field"`
	OldValue   string    `gorm:"size:500" json:"oldValue"`
	NewValue   string    `gorm:"size:500" json:"newValue"`
	ObservedBy string    `gorm:"size:128" json:"observedBy"`
	CreatedAt  time.Time `gorm:"index" json:"createdAt"`
}

func (WxIdentityHistory) TableName() string { return "wx_identity_history" }

// WxDbKey stores AES-256-GCM ("enc:v1:") encrypted SQLCipher database keys for fast agent reuse.
type WxDbKey struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	Account           string    `gorm:"size:128;index;not null" json:"account"`
	DeviceID          uint      `gorm:"index" json:"deviceId"`
	GroupID           uint      `gorm:"index" json:"groupId"`
	MachineName       string    `gorm:"size:128;index" json:"machineName"`
	AccountDir        string    `gorm:"size:255;index" json:"accountDir"`
	KeyHex            string    `gorm:"type:text;not null" json:"-"` // Stored encrypted as enc:v1:...
	WeChatVersion     int       `json:"weChatVersion"`
	WeChatFullVersion string    `gorm:"size:64" json:"weChatFullVersion"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (WxDbKey) TableName() string { return "wx_db_keys" }

// WxMessage stores on-demand synced chat messages deduplicated by (AccountWxId, PeerWxId, ServerId).
type WxMessage struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	AccountWxId string    `gorm:"size:128;uniqueIndex:idx_wx_msg_dedup;index;not null" json:"accountWxId"`
	PeerWxId    string    `gorm:"size:128;uniqueIndex:idx_wx_msg_dedup;index;not null" json:"peerWxId"`
	ServerId    int64     `gorm:"uniqueIndex:idx_wx_msg_dedup;not null" json:"serverId"`
	MsgType     int       `json:"msgType"`
	IsSender    bool      `json:"isSender"`
	Content     string    `gorm:"type:text" json:"content"`
	MsgTime     time.Time `gorm:"index" json:"msgTime"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (WxMessage) TableName() string { return "wx_messages" }

// WxUiContact stores passive UIA-observed WeChat roster entries for cross-reconciliation.
type WxUiContact struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	DeviceID    uint      `gorm:"index" json:"deviceId"`
	GroupID     uint      `gorm:"index" json:"groupId"`
	MachineName string    `gorm:"size:128;index" json:"machineName"`
	DeviceName  string    `gorm:"size:128" json:"deviceName"`
	DisplayName string    `gorm:"size:255;index;not null" json:"displayName"`
	Category    string    `gorm:"size:64" json:"category"`
	Sightings   int       `gorm:"not null;default:1" json:"sightings"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `gorm:"index" json:"lastSeenAt"`
}

func (WxUiContact) TableName() string { return "wx_ui_contacts" }

// WxActivity records passive WeChat foreground window activity timelines.
type WxActivity struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	DeviceID    uint      `gorm:"index" json:"deviceId"`
	GroupID     uint      `gorm:"index" json:"groupId"`
	MachineName string    `gorm:"size:128;index" json:"machineName"`
	DeviceName  string    `gorm:"size:128" json:"deviceName"`
	Chat        string    `gorm:"size:255;index" json:"chat"`
	Category    string    `gorm:"size:64" json:"category"`
	WindowTitle string    `gorm:"size:500" json:"windowTitle"`
	CreatedAt   time.Time `gorm:"index" json:"createdAt"`
}

func (WxActivity) TableName() string { return "wx_activities" }

// WxMediaCache tracks on-demand cached images and SILK voice messages with 7-day automatic expiry.
type WxMediaCache struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	AccountWxId string    `gorm:"size:128;index;not null" json:"accountWxId"`
	ContactWxId string    `gorm:"size:128;index;not null" json:"contactWxId"`
	ServerId    int64     `gorm:"index" json:"serverId"`
	MediaType   string    `gorm:"size:32;index;not null" json:"mediaType"` // image | voice | file
	FileName    string    `gorm:"size:255;not null" json:"fileName"`
	MimeType    string    `gorm:"size:128;not null" json:"mimeType"`
	FilePath    string    `gorm:"size:500;not null" json:"-"`
	FileSize    int64     `json:"fileSize"`
	ExpiresAt   time.Time `gorm:"index;not null" json:"expiresAt"`
	CreatedAt   time.Time `gorm:"index" json:"createdAt"`
}

func (WxMediaCache) TableName() string { return "wx_media_cache" }
