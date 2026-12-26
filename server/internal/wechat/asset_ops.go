package wechat

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AssetService implements company-wide WeChat digital asset deduplication, overlap calculation,
// identity change history, AES-256-GCM DB key protection, and on-demand message ingestion.
type AssetService struct {
	db        *gorm.DB
	protector *security.KeyProtector
}

func NewAssetService(db *gorm.DB, protector *security.KeyProtector) *AssetService {
	return &AssetService{
		db:        db,
		protector: protector,
	}
}

// ClassifyContactType infers the WeChat contact category from its immutable wxId.
func ClassifyContactType(wxID string) string {
	lower := strings.ToLower(strings.TrimSpace(wxID))
	switch {
	case strings.HasSuffix(lower, "@chatroom"):
		return "群"
	case strings.HasPrefix(lower, "gh_"):
		return "公众号"
	case strings.HasSuffix(lower, "@openim"):
		return "企业"
	default:
		return "个人"
	}
}

// GenderText maps numeric gender codes to Chinese labels.
func GenderText(g int) string {
	switch g {
	case 1:
		return "男"
	case 2:
		return "女"
	default:
		return "未知"
	}
}

// SyncAccountInput represents the managed account payload from an agent sync.
type SyncAccountInput struct {
	WxId          string `json:"wxId"`
	Alias         string `json:"alias"`
	NickName      string `json:"nickName"`
	Avatar        string `json:"avatar"`
	Phone         string `json:"phone"`
	Gender        int    `json:"gender"`
	Region        string `json:"region"`
	Signature     string `json:"signature"`
	WeChatVersion int    `json:"weChatVersion"`
}

// SyncContactInput represents a single friend item inside an agent sync payload.
type SyncContactInput struct {
	WxId        string `json:"wxId"`
	Alias       string `json:"alias"`
	NickName    string `json:"nickName"`
	Avatar      string `json:"avatar"`
	Gender      int    `json:"gender"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	Signature   string `json:"signature"`
	Phone       string `json:"phone"`
	Remark      string `json:"remark"`
	RemarkPhone string `json:"remarkPhone"`
	Description string `json:"description"`
	Labels      string `json:"labels"`
	Source      string `json:"source"`
}

// SyncPayload is posted by a PC agent to upsert a managed account and its friend list.
type SyncPayload struct {
	Account  SyncAccountInput   `json:"account"`
	Contacts []SyncContactInput `json:"contacts"`
}

// SyncResult summarizes the outcome of a WeChat sync operation.
type SyncResult struct {
	Account     string `json:"account"`
	Contacts    int    `json:"contacts"`
	NewContacts int    `json:"newContacts"`
	NewFriends  int    `json:"newFriends"`
	Changes     int    `json:"changes"`
}

// SyncContacts performs company-wide deduplicated Upsert keyed by immutable WxId,
// preserves management-only fields (Level/ManageRemark/ManageTags), updates UpdatedAt ONLY
// on creation or identity change, records WxIdentityHistory, and recalculates SalesCount.
func (s *AssetService) SyncContacts(dev *model.Device, payload SyncPayload) (*SyncResult, error) {
	accWxID := strings.TrimSpace(payload.Account.WxId)
	if accWxID == "" {
		return nil, errors.New("account.wxId 不能为空")
	}

	now := time.Now().UTC()
	var deviceID, groupID uint
	var machineName string
	if dev != nil {
		deviceID = dev.ID
		groupID = dev.GroupID
		machineName = dev.MachineName
		if machineName == "" {
			machineName = dev.Hostname
		}
	}

	// 1. Upsert managed WxAccount (non-empty overwrite)
	var account model.WxAccount
	err := s.db.Where("LOWER(wx_id) = ?", strings.ToLower(accWxID)).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = model.WxAccount{
			WxId:      accWxID,
			CreatedAt: now,
		}
	} else if err != nil {
		return nil, err
	}
	if v := strings.TrimSpace(payload.Account.Alias); v != "" {
		account.Alias = v
	}
	if v := strings.TrimSpace(payload.Account.NickName); v != "" {
		account.NickName = v
	}
	if v := strings.TrimSpace(payload.Account.Avatar); v != "" {
		account.Avatar = v
	}
	if v := strings.TrimSpace(payload.Account.Phone); v != "" {
		account.Phone = v
	}
	if payload.Account.Gender > 0 {
		account.Gender = payload.Account.Gender
	}
	if v := strings.TrimSpace(payload.Account.Region); v != "" {
		account.Region = v
	}
	if v := strings.TrimSpace(payload.Account.Signature); v != "" {
		account.Signature = v
	}
	if payload.Account.WeChatVersion > 0 {
		account.WeChatVersion = payload.Account.WeChatVersion
	}
	if deviceID > 0 {
		account.DeviceID = deviceID
	}
	if groupID > 0 {
		account.GroupID = groupID
	}
	if machineName != "" {
		account.MachineName = machineName
	}
	account.FriendCount = len(payload.Contacts)
	account.LastSyncAt = &now
	account.UpdatedAt = now
	if err := s.db.Save(&account).Error; err != nil {
		return nil, fmt.Errorf("save wx account: %w", err)
	}

	// Canonical account WxId for friendships
	canonicalAccWxID := account.WxId

	// Preload existing contacts & friendships for this batch in memory
	var existingContacts []model.WxContact
	s.db.Find(&existingContacts)
	contactMap := make(map[string]*model.WxContact, len(existingContacts))
	for i := range existingContacts {
		c := &existingContacts[i]
		contactMap[strings.ToLower(c.WxId)] = c
	}

	var existingFriends []model.WxFriendship
	s.db.Where("LOWER(account_wx_id) = ?", strings.ToLower(canonicalAccWxID)).Find(&existingFriends)
	friendMap := make(map[string]*model.WxFriendship, len(existingFriends))
	for i := range existingFriends {
		f := &existingFriends[i]
		friendMap[strings.ToLower(f.ContactWxId)] = f
	}

	affectedLower := make(map[string]string)
	newContacts := 0
	newFriends := 0
	changes := 0

	err = s.db.Transaction(func(tx *gorm.DB) error {
		for _, item := range payload.Contacts {
			cWxID := strings.TrimSpace(item.WxId)
			if cWxID == "" {
				continue
			}
			key := strings.ToLower(cWxID)
			affectedLower[key] = cWxID

			contact, exists := contactMap[key]
			contactChanged := false
			if !exists {
				contact = &model.WxContact{
					WxId:        cWxID,
					ContactType: ClassifyContactType(cWxID),
					FirstSeenAt: now,
					LastSeenAt:  now,
					UpdatedAt:   now,
				}
				contactMap[key] = contact
				newContacts++
				contactChanged = true
			} else {
				track := func(field, oldVal, newVal string) {
					o := strings.TrimSpace(oldVal)
					n := strings.TrimSpace(newVal)
					if o == "" || n == "" || o == n {
						return
					}
					_ = tx.Create(&model.WxIdentityHistory{
						WxId:       contact.WxId,
						Field:      field,
						OldValue:   o,
						NewValue:   n,
						ObservedBy: canonicalAccWxID,
						CreatedAt:  now,
					}).Error
					changes++
					contactChanged = true
				}
				track("微信号", contact.Alias, item.Alias)
				track("昵称", contact.NickName, item.NickName)
				track("手机", contact.Phone, item.Phone)
			}

			// Non-empty identity field refresh (management fields Level/ManageRemark/ManageTags are NEVER touched)
			if v := strings.TrimSpace(item.Alias); v != "" {
				contact.Alias = v
			}
			if v := strings.TrimSpace(item.NickName); v != "" {
				contact.NickName = v
			}
			if v := strings.TrimSpace(item.Avatar); v != "" {
				contact.Avatar = v
			}
			if item.Gender > 0 {
				contact.Gender = item.Gender
			}
			if v := strings.TrimSpace(item.Country); v != "" {
				contact.Country = v
			}
			if v := strings.TrimSpace(item.Province); v != "" {
				contact.Province = v
			}
			if v := strings.TrimSpace(item.City); v != "" {
				contact.City = v
			}
			if v := strings.TrimSpace(item.Signature); v != "" {
				contact.Signature = v
			}
			if v := strings.TrimSpace(item.Phone); v != "" {
				contact.Phone = v
			}
			if contact.ContactType == "" {
				contact.ContactType = ClassifyContactType(contact.WxId)
			}
			contact.LastSeenAt = now

			if !exists {
				if err := tx.Create(contact).Error; err != nil {
					return err
				}
			} else {
				// Use explicit map update so GORM auto-UpdateTimestamp does NOT bump UpdatedAt on routine no-change syncs.
				updates := map[string]any{
					"alias":        contact.Alias,
					"nick_name":    contact.NickName,
					"avatar":       contact.Avatar,
					"gender":       contact.Gender,
					"country":      contact.Country,
					"province":     contact.Province,
					"city":         contact.City,
					"signature":    contact.Signature,
					"phone":        contact.Phone,
					"contact_type": contact.ContactType,
					"last_seen_at": now,
				}
				if contactChanged {
					contact.UpdatedAt = now
					updates["updated_at"] = now
				}
				if err := tx.Model(&model.WxContact{}).Where("id = ?", contact.ID).UpdateColumns(updates).Error; err != nil {
					return err
				}
			}

			// 3. Upsert WxFriendship (AccountWxId x ContactWxId)
			fr, fExists := friendMap[key]
			if !fExists {
				fr = &model.WxFriendship{
					AccountWxId: canonicalAccWxID,
					ContactWxId: contact.WxId,
					CreatedAt:   now,
				}
				friendMap[key] = fr
				newFriends++
			}
			if v := strings.TrimSpace(item.Remark); v != "" {
				fr.Remark = v
			}
			if v := strings.TrimSpace(item.RemarkPhone); v != "" {
				fr.RemarkPhone = v
			}
			if v := strings.TrimSpace(item.Description); v != "" {
				fr.Description = v
			}
			if v := strings.TrimSpace(item.Labels); v != "" {
				fr.Labels = v
			}
			if v := strings.TrimSpace(item.Source); v != "" {
				fr.Source = v
			}
			fr.IsDeleted = false
			fr.UpdatedAt = now

			if !fExists {
				if err := tx.Create(fr).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Save(fr).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 4. Recalculate SalesCount for all affected contacts
	affectedList := make([]string, 0, len(affectedLower))
	for _, cid := range affectedLower {
		affectedList = append(affectedList, cid)
	}
	if err := s.RecountContacts(affectedList); err != nil {
		return nil, err
	}

	return &SyncResult{
		Account:     canonicalAccWxID,
		Contacts:    len(payload.Contacts),
		NewContacts: newContacts,
		NewFriends:  newFriends,
		Changes:     changes,
	}, nil
}

// RecountContacts recalculates SalesCount = distinct non-deleted AccountWxIds for each contact WxId.
func (s *AssetService) RecountContacts(contactWxIDs []string) error {
	seen := make(map[string]bool)
	targets := make([]string, 0, len(contactWxIDs))
	for _, id := range contactWxIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		low := strings.ToLower(trimmed)
		if !seen[low] {
			seen[low] = true
			targets = append(targets, low)
		}
	}
	if len(targets) == 0 {
		return nil
	}

	var allFriends []model.WxFriendship
	if err := s.db.Where("is_deleted = ?", false).Find(&allFriends).Error; err != nil {
		return err
	}
	ownersByContact := make(map[string]map[string]struct{})
	for _, f := range allFriends {
		ck := strings.ToLower(strings.TrimSpace(f.ContactWxId))
		ak := strings.ToLower(strings.TrimSpace(f.AccountWxId))
		if ck == "" || ak == "" {
			continue
		}
		if ownersByContact[ck] == nil {
			ownersByContact[ck] = make(map[string]struct{})
		}
		ownersByContact[ck][ak] = struct{}{}
	}

	var contacts []model.WxContact
	s.db.Where("LOWER(wx_id) IN ?", targets).Find(&contacts)
	for _, c := range contacts {
		n := len(ownersByContact[strings.ToLower(c.WxId)])
		if c.SalesCount != n {
			// UpdateColumns avoids mutating UpdatedAt purely from recount side effects
			_ = s.db.Model(&model.WxContact{}).Where("id = ?", c.ID).UpdateColumn("sales_count", n).Error
		}
	}
	return nil
}

// DeleteContacts removes contacts by ID and cascades deletion of friendships & identity histories.
func (s *AssetService) DeleteContacts(ids []uint) (deletedContacts int, deletedRels int, err error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	var targets []model.WxContact
	if err := s.db.Where("id IN ?", ids).Find(&targets).Error; err != nil {
		return 0, 0, err
	}
	if len(targets) == 0 {
		return 0, 0, nil
	}
	lowerIDs := make([]string, 0, len(targets))
	for _, c := range targets {
		lowerIDs = append(lowerIDs, strings.ToLower(c.WxId))
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		r1 := tx.Where("LOWER(contact_wx_id) IN ?", lowerIDs).Delete(&model.WxFriendship{})
		if r1.Error != nil {
			return r1.Error
		}
		deletedRels = int(r1.RowsAffected)

		if err := tx.Where("LOWER(wx_id) IN ?", lowerIDs).Delete(&model.WxIdentityHistory{}).Error; err != nil {
			return err
		}
		r2 := tx.Where("id IN ?", ids).Delete(&model.WxContact{})
		if r2.Error != nil {
			return r2.Error
		}
		deletedContacts = int(r2.RowsAffected)
		return nil
	})
	return deletedContacts, deletedRels, err
}

// BatchUpdateContacts updates management-only fields (level / manageTags) and bumps UpdatedAt.
func (s *AssetService) BatchUpdateContacts(ids []uint, level *string, manageTags *string) (int, error) {
	if len(ids) == 0 || (level == nil && manageTags == nil) {
		return 0, nil
	}
	updates := map[string]any{
		"updated_at": time.Now().UTC(),
	}
	if level != nil {
		updates["level"] = strings.TrimSpace(*level)
	}
	if manageTags != nil {
		updates["manage_tags"] = strings.TrimSpace(*manageTags)
	}
	res := s.db.Model(&model.WxContact{}).Where("id IN ?", ids).Updates(updates)
	return int(res.RowsAffected), res.Error
}

// DeleteAccounts deletes managed WeChat accounts, cascades their friendships & DB keys,
// and recalculates SalesCount for all affected contacts.
func (s *AssetService) DeleteAccounts(ids []uint) (deletedAccounts int, deletedRels int, err error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	var targets []model.WxAccount
	if err := s.db.Where("id IN ?", ids).Find(&targets).Error; err != nil {
		return 0, 0, err
	}
	if len(targets) == 0 {
		return 0, 0, nil
	}
	accLower := make([]string, 0, len(targets))
	for _, a := range targets {
		accLower = append(accLower, strings.ToLower(a.WxId))
	}

	var affectedFriends []model.WxFriendship
	s.db.Where("LOWER(account_wx_id) IN ?", accLower).Find(&affectedFriends)
	affectedContactIDs := make([]string, 0, len(affectedFriends))
	for _, f := range affectedFriends {
		affectedContactIDs = append(affectedContactIDs, f.ContactWxId)
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		r1 := tx.Where("LOWER(account_wx_id) IN ?", accLower).Delete(&model.WxFriendship{})
		if r1.Error != nil {
			return r1.Error
		}
		deletedRels = int(r1.RowsAffected)

		if err := tx.Where("LOWER(account) IN ?", accLower).Delete(&model.WxDbKey{}).Error; err != nil {
			return err
		}
		r2 := tx.Where("id IN ?", ids).Delete(&model.WxAccount{})
		if r2.Error != nil {
			return r2.Error
		}
		deletedAccounts = int(r2.RowsAffected)
		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	_ = s.RecountContacts(affectedContactIDs)
	return deletedAccounts, deletedRels, nil
}

// SaveDbKey encrypts keyHex using AES-256-GCM ("enc:v1:") and upserts WxDbKey.
func (s *AssetService) SaveDbKey(dev *model.Device, account, accountDir, keyHex string, wxVersion int, fullVersion string) (*model.WxDbKey, error) {
	account = strings.TrimSpace(account)
	keyHex = strings.TrimSpace(keyHex)
	if account == "" || keyHex == "" {
		return nil, errors.New("account 和 keyHex 不能为空")
	}

	encrypted, err := s.protector.Protect(keyHex)
	if err != nil {
		return nil, fmt.Errorf("encrypt wx db key: %w", err)
	}

	var deviceID, groupID uint
	var machineName string
	if dev != nil {
		deviceID = dev.ID
		groupID = dev.GroupID
		machineName = dev.MachineName
		if machineName == "" {
			machineName = dev.Hostname
		}
	}

	now := time.Now().UTC()
	var existing model.WxDbKey
	q := s.db.Where("LOWER(account) = ?", strings.ToLower(account))
	if deviceID > 0 {
		q = q.Where("device_id = ?", deviceID)
	} else if machineName != "" {
		q = q.Where("LOWER(machine_name) = ?", strings.ToLower(machineName))
	}
	if err := q.First(&existing).Error; err == nil {
		existing.AccountDir = accountDir
		existing.KeyHex = encrypted
		if wxVersion > 0 {
			existing.WeChatVersion = wxVersion
		}
		if fullVersion != "" {
			existing.WeChatFullVersion = fullVersion
		}
		if groupID > 0 {
			existing.GroupID = groupID
		}
		if machineName != "" {
			existing.MachineName = machineName
		}
		existing.UpdatedAt = now
		if err := s.db.Save(&existing).Error; err != nil {
			return nil, err
		}
		return &existing, nil
	}

	rec := &model.WxDbKey{
		Account:           account,
		DeviceID:          deviceID,
		GroupID:           groupID,
		MachineName:       machineName,
		AccountDir:        accountDir,
		KeyHex:            encrypted,
		WeChatVersion:     wxVersion,
		WeChatFullVersion: fullVersion,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.db.Create(rec).Error; err != nil {
		return nil, err
	}
	return rec, nil
}

// LookupDbKey returns decrypted DB keys matching a device and optional account / accountDir filter.
type DecryptedDbKey struct {
	Account           string    `json:"account"`
	AccountDir        string    `json:"accountDir"`
	KeyHex            string    `json:"keyHex"`
	WeChatVersion     int       `json:"weChatVersion"`
	WeChatFullVersion string    `json:"weChatFullVersion"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (s *AssetService) LookupDbKeys(deviceID uint, machineName, account, accountDir string) ([]DecryptedDbKey, error) {
	q := s.db.Model(&model.WxDbKey{})
	if deviceID > 0 {
		q = q.Where("device_id = ?", deviceID)
	} else if strings.TrimSpace(machineName) != "" {
		q = q.Where("LOWER(machine_name) = ?", strings.ToLower(strings.TrimSpace(machineName)))
	}
	if strings.TrimSpace(account) != "" {
		q = q.Where("LOWER(account) = ?", strings.ToLower(strings.TrimSpace(account)))
	}
	if strings.TrimSpace(accountDir) != "" {
		q = q.Where("LOWER(account_dir) = ?", strings.ToLower(strings.TrimSpace(accountDir)))
	}
	var rows []model.WxDbKey
	if err := q.Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]DecryptedDbKey, 0, len(rows))
	for _, r := range rows {
		plain, err := s.protector.Unprotect(r.KeyHex)
		if err != nil || plain == "" {
			continue
		}
		out = append(out, DecryptedDbKey{
			Account:           r.Account,
			AccountDir:        r.AccountDir,
			KeyHex:            plain,
			WeChatVersion:     r.WeChatVersion,
			WeChatFullVersion: r.WeChatFullVersion,
			UpdatedAt:         r.UpdatedAt,
		})
	}
	return out, nil
}

// MaskKey masks an encrypted WxDbKey for admin audit lists.
func (s *AssetService) MaskKey(stored string) string {
	return s.protector.Mask(stored)
}

// IngestMessagesInput represents chat messages uploaded by an agent for a specific peer.
type IngestMessageItem struct {
	ServerId int64     `json:"serverId"`
	MsgType  int       `json:"msgType"`
	IsSender bool      `json:"isSender"`
	Content  string    `json:"content"`
	MsgTime  time.Time `json:"msgTime"`
}

type IngestMessagesPayload struct {
	AccountWxId    string              `json:"accountWxId"`
	PeerWxId       string              `json:"peerWxId"`
	MediaFileCount int                 `json:"mediaFileCount"`
	MediaBytes     int64               `json:"mediaBytes"`
	Messages       []IngestMessageItem `json:"messages"`
}

// IngestMessages idempotently inserts chat messages deduplicated by (AccountWxId, PeerWxId, ServerId).
func (s *AssetService) IngestMessages(p IngestMessagesPayload) (int, error) {
	acc := strings.TrimSpace(p.AccountWxId)
	peer := strings.TrimSpace(p.PeerWxId)
	if acc == "" || peer == "" {
		return 0, errors.New("accountWxId 和 peerWxId 不能为空")
	}

	now := time.Now().UTC()
	inserted := 0
	for _, m := range p.Messages {
		mt := m.MsgTime
		if mt.IsZero() {
			mt = now
		}
		rec := model.WxMessage{
			AccountWxId: acc,
			PeerWxId:    peer,
			ServerId:    m.ServerId,
			MsgType:     m.MsgType,
			IsSender:    m.IsSender,
			Content:     m.Content,
			MsgTime:     mt.UTC(),
			CreatedAt:   now,
		}
		res := s.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "account_wx_id"}, {Name: "peer_wx_id"}, {Name: "server_id"}},
			DoNothing: true,
		}).Create(&rec)
		if res.Error == nil && res.RowsAffected > 0 {
			inserted++
		}
	}

	updates := map[string]any{
		"chat_sync_requested": false,
		"chat_synced_at":      now,
	}
	if p.MediaFileCount > 0 {
		updates["media_file_count"] = p.MediaFileCount
	}
	if p.MediaBytes > 0 {
		updates["media_bytes"] = p.MediaBytes
	}
	_ = s.db.Model(&model.WxContact{}).Where("LOWER(wx_id) = ?", strings.ToLower(peer)).UpdateColumns(updates).Error

	return inserted, nil
}

// IngestUiRoster upserts passive UIA roster entries for a device.
type UiRosterItem struct {
	DisplayName string `json:"displayName"`
	Category    string `json:"category"`
}

func (s *AssetService) IngestUiRoster(dev *model.Device, items []UiRosterItem) int {
	now := time.Now().UTC()
	var deviceID, groupID uint
	var machineName, deviceName string
	if dev != nil {
		deviceID = dev.ID
		groupID = dev.GroupID
		machineName = dev.MachineName
		if machineName == "" {
			machineName = dev.Hostname
		}
		deviceName = dev.DeviceName
	}

	count := 0
	for _, it := range items {
		name := strings.TrimSpace(it.DisplayName)
		if name == "" {
			continue
		}
		var existing model.WxUiContact
		err := s.db.Where("device_id = ? AND display_name = ?", deviceID, name).First(&existing).Error
		if err == nil {
			existing.Sightings++
			existing.LastSeenAt = now
			if it.Category != "" {
				existing.Category = it.Category
			}
			_ = s.db.Save(&existing).Error
		} else {
			_ = s.db.Create(&model.WxUiContact{
				DeviceID:    deviceID,
				GroupID:     groupID,
				MachineName: machineName,
				DeviceName:  deviceName,
				DisplayName: name,
				Category:    it.Category,
				Sightings:   1,
				FirstSeenAt: now,
				LastSeenAt:  now,
			}).Error
		}
		count++
	}
	return count
}

// IngestActivities records passive foreground WeChat window activities.
type ActivityItem struct {
	Chat        string    `json:"chat"`
	Category    string    `json:"category"`
	WindowTitle string    `json:"windowTitle"`
	Timestamp   time.Time `json:"timestamp"`
}

func (s *AssetService) IngestActivities(dev *model.Device, items []ActivityItem) int {
	now := time.Now().UTC()
	var deviceID, groupID uint
	var machineName, deviceName string
	if dev != nil {
		deviceID = dev.ID
		groupID = dev.GroupID
		machineName = dev.MachineName
		if machineName == "" {
			machineName = dev.Hostname
		}
		deviceName = dev.DeviceName
	}

	count := 0
	for _, it := range items {
		if strings.TrimSpace(it.Chat) == "" && strings.TrimSpace(it.WindowTitle) == "" {
			continue
		}
		ts := it.Timestamp
		if ts.IsZero() {
			ts = now
		}
		_ = s.db.Create(&model.WxActivity{
			DeviceID:    deviceID,
			GroupID:     groupID,
			MachineName: machineName,
			DeviceName:  deviceName,
			Chat:        strings.TrimSpace(it.Chat),
			Category:    strings.TrimSpace(it.Category),
			WindowTitle: strings.TrimSpace(it.WindowTitle),
			CreatedAt:   ts.UTC(),
		}).Error
		count++
	}
	return count
}
