package wechat

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var systemAccounts = map[string]struct{}{
	"filehelper": {}, "newsapp": {}, "fmessage": {}, "weibo": {}, "qqmail": {},
	"tmessage": {}, "qmessage": {}, "qqsync": {}, "floatbottle": {}, "lbsapp": {},
	"shakeapp": {}, "medianote": {}, "qqfriend": {}, "readerapp": {}, "blogapp": {},
	"facebookapp": {}, "masssendapp": {}, "meishiapp": {}, "feedsapp": {}, "voip": {},
	"blogappweixin": {}, "weixin": {}, "brandsessionholder": {}, "weixinreminder": {},
	"officialaccounts": {}, "notification_messages": {}, "wxitil": {},
	"userexperience_alarm": {}, "notifymessage": {}, "exmail_tool": {}, "mphelper": {},
	"voicevoipnote": {}, "qqmobile": {}, "wechat": {}, "weixinantivirus": {},
}

// ContactRecord 描述提取的单个微信好友记录（保留非 wxid_ 早期自定义原始 ID）。
type ContactRecord struct {
	WxID        string `json:"wxId"`
	Alias       string `json:"alias"`
	NickName    string `json:"nickName"`
	Avatar      string `json:"avatar"`
	Remark      string `json:"remark"`
	Description string `json:"description"`
	Signature   string `json:"signature"`
	Gender      int    `json:"gender"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	Source      string `json:"source"`
}

// AccountContacts 描述单个微信账号及其真人好友集合。
type AccountContacts struct {
	AccountDir    string          `json:"accountDir"`
	WxID          string          `json:"wxId"`
	Alias         string          `json:"alias"`
	NickName      string          `json:"nickName"`
	Avatar        string          `json:"avatar"`
	WeChatVersion int             `json:"weChatVersion"`
	KeyHex        string          `json:"-"`
	Contacts      []ContactRecord `json:"contacts"`
}

// openReadOnlySQLite 通过纯 Go 零 CGO 的 glebarez/sqlite 只读打开临时解密数据库。
func openReadOnlySQLite(path string) (*sql.DB, error) {
	// mode=ro + query_only 确保底层 SQLite 引擎绝对不执行写入
	dsn := filepath.ToSlash(path) + "?_pragma=query_only(1)&_pragma=busy_timeout(3000)"
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		return nil, fmt.Errorf("打开只读 SQLite 数据库失败: %w", err)
	}
	return gdb.DB()
}

// ExtractContactsFromEncryptedDB 只读解密指定 contact.db 到临时文件并提取账号与真人好友，
// 完成后立即删除临时明文文件，绝不改动源加密库。
func ExtractContactsFromEncryptedDB(accountDir, encryptedDB string, key []byte, keyHex string) (*AccountContacts, error) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pcmanager-wx-contact-%d-%d.db", os.Getpid(), time.Now().UnixNano()))
	defer RemovePlaintextDatabase(tmp)

	if err := DecryptSQLCipherDatabase(encryptedDB, tmp, key); err != nil {
		return nil, err
	}
	return ReadContactsFromPlainDB(accountDir, tmp, keyHex)
}

// ReadContactsFromPlainDB 从明文 contact.db 提取受管微信号身份与真人好友列表。
func ReadContactsFromPlainDB(accountDir, plainDBPath, keyHex string) (*AccountContacts, error) {
	db, err := openReadOnlySQLite(plainDBPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	acc := &AccountContacts{
		AccountDir:    accountDir,
		WeChatVersion: 4,
		KeyHex:        strings.ToUpper(strings.TrimSpace(keyHex)),
	}
	resolveSelfIdentity(db, acc)
	if acc.WxID == "" {
		acc.WxID = StripAccountDirSuffix(accountDir)
		if acc.WxID == "" {
			acc.WxID = accountDir
		}
	}

	rows, err := db.Query(`
		SELECT username, alias, nick_name, remark, description, small_head_url, extra_buffer
		FROM contact
		WHERE local_type = 1 AND verify_flag = 0
		  AND username NOT LIKE 'gh_%'
		  AND username NOT LIKE '%@chatroom'
		  AND username NOT LIKE '%@openim'
		  AND username <> ?`, acc.WxID)
	if err != nil {
		return nil, fmt.Errorf("查询 contact 表失败: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var username, alias, nick, remark, desc, avatar sql.NullString
		var extra []byte
		if err := rows.Scan(&username, &alias, &nick, &remark, &desc, &avatar, &extra); err != nil {
			return nil, err
		}
		wxID := strings.TrimSpace(username.String)
		if wxID == "" {
			continue
		}
		if _, isSys := systemAccounts[strings.ToLower(wxID)]; isSys {
			continue
		}
		gender, country, province, city := ParseExtraBuffer(extra)
		acc.Contacts = append(acc.Contacts, ContactRecord{
			WxID:        wxID,
			Alias:       alias.String,
			NickName:    nick.String,
			Remark:      remark.String,
			Description: desc.String,
			Signature:   desc.String,
			Avatar:      avatar.String,
			Gender:      gender,
			Country:     country,
			Province:    province,
			City:        city,
			Source:      "微信4.x",
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return acc, nil
}

func resolveSelfIdentity(db *sql.DB, acc *AccountContacts) {
	candidates := []string{}
	if stripped := StripAccountDirSuffix(acc.AccountDir); stripped != "" && stripped != acc.AccountDir {
		candidates = append(candidates, stripped)
	}
	candidates = append(candidates, acc.AccountDir)

	for _, cand := range candidates {
		var u, alias, nick, avatar sql.NullString
		err := db.QueryRow(
			`SELECT username, alias, nick_name, small_head_url FROM contact WHERE username = ? LIMIT 1`,
			cand,
		).Scan(&u, &alias, &nick, &avatar)
		if err == nil && strings.TrimSpace(u.String) != "" {
			acc.WxID = strings.TrimSpace(u.String)
			acc.Alias = alias.String
			acc.NickName = nick.String
			acc.Avatar = avatar.String
			return
		}
	}
}

// ParseExtraBuffer 解析微信 contact.extra_buffer 的 protobuf 二进制字段：
// field 2 (varint): gender，field 5: country，field 6: province，field 7: city。
func ParseExtraBuffer(raw []byte) (gender int, country, province, city string) {
	offset := 0
	for offset < len(raw) {
		tag, next, ok := readVarint(raw, offset)
		if !ok {
			break
		}
		offset = next
		field := tag >> 3
		wire := tag & 7
		switch wire {
		case 0: // varint
			val, n, ok := readVarint(raw, offset)
			if !ok {
				return
			}
			offset = n
			if field == 2 {
				gender = int(val)
			}
		case 1: // 64-bit
			offset += 8
		case 2: // length-delimited
			ln, n, ok := readVarint(raw, offset)
			if !ok {
				return
			}
			offset = n
			end := offset + int(ln)
			if end < offset || end > len(raw) {
				return
			}
			text := cleanUTF8Text(raw[offset:end])
			offset = end
			switch field {
			case 5:
				country = text
			case 6:
				province = text
			case 7:
				city = text
			}
		case 5: // 32-bit
			offset += 4
		default:
			return
		}
	}
	return gender, country, province, city
}

func readVarint(raw []byte, offset int) (uint64, int, bool) {
	var val uint64
	var shift uint
	for offset < len(raw) && shift <= 63 {
		b := raw[offset]
		offset++
		val |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return val, offset, true
		}
		shift += 7
	}
	return 0, offset, false
}

func cleanUTF8Text(b []byte) string {
	var out strings.Builder
	for len(b) > 0 {
		r, sz := utf8.DecodeRune(b)
		b = b[sz:]
		if r == utf8.RuneError && sz == 1 {
			continue
		}
		if r >= ' ' || r == '\t' {
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String())
}
