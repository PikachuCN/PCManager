package wechat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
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

// ExtractContactsFromEncryptedDB 只读解密指定 contact.db 到临时文件并经纯 Go B-Tree 解析器提取好友，
// 完成后立即删除临时明文文件，绝不改动源加密库，零外部 SQLite 依赖。
func ExtractContactsFromEncryptedDB(accountDir, encryptedDB string, key []byte, keyHex string) (*AccountContacts, error) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pcmanager-wx-contact-%d-%d.db", os.Getpid(), time.Now().UnixNano()))
	defer RemovePlaintextDatabase(tmp)

	if err := DecryptSQLCipherDatabase(encryptedDB, tmp, key); err != nil {
		return nil, err
	}
	return ReadContactsFromPlainDB(accountDir, tmp, keyHex)
}

// ReadContactsFromPlainDB 使用零依赖纯 Go B-Tree 页解析器从明文 contact.db 提取账号与真人好友。
func ReadContactsFromPlainDB(accountDir, plainDBPath, keyHex string) (*AccountContacts, error) {
	db, err := OpenReadOnlyBTree(plainDBPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	acc := &AccountContacts{
		AccountDir:    accountDir,
		WeChatVersion: 4,
		KeyHex:        strings.ToUpper(strings.TrimSpace(keyHex)),
	}

	selfCandidates := make([]string, 0, 2)
	if stripped := StripAccountDirSuffix(accountDir); stripped != "" && stripped != accountDir {
		selfCandidates = append(selfCandidates, stripped)
	}
	selfCandidates = append(selfCandidates, accountDir)

	var allRows []ContactRecord
	err = db.ScanTable("contact", func(row BTreeRow) bool {
		username := strings.TrimSpace(row.String("username"))
		if username == "" {
			return true
		}
		// 匹配当前登录受管号自身资料
		for _, cand := range selfCandidates {
			if username == cand {
				acc.WxID = username
				acc.Alias = row.String("alias")
				acc.NickName = row.String("nick_name")
				acc.Avatar = row.String("small_head_url")
				return true
			}
		}

		if row.Int64("local_type") != 1 || row.Int64("verify_flag") != 0 {
			return true
		}
		lower := strings.ToLower(username)
		if strings.HasPrefix(lower, "gh_") ||
			strings.HasSuffix(lower, "@chatroom") ||
			strings.HasSuffix(lower, "@openim") {
			return true
		}
		if _, isSys := systemAccounts[lower]; isSys {
			return true
		}
		gender, country, province, city := ParseExtraBuffer(row.Bytes("extra_buffer"))
		desc := row.String("description")
		allRows = append(allRows, ContactRecord{
			WxID:        username,
			Alias:       row.String("alias"),
			NickName:    row.String("nick_name"),
			Remark:      row.String("remark"),
			Description: desc,
			Signature:   desc,
			Avatar:      row.String("small_head_url"),
			Gender:      gender,
			Country:     country,
			Province:    province,
			City:        city,
			Source:      "微信4.x",
		})
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("扫描 contact 表失败: %w", err)
	}

	if acc.WxID == "" {
		acc.WxID = StripAccountDirSuffix(accountDir)
		if acc.WxID == "" {
			acc.WxID = accountDir
		}
	}
	for _, ct := range allRows {
		if ct.WxID != acc.WxID {
			acc.Contacts = append(acc.Contacts, ct)
		}
	}
	return acc, nil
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
