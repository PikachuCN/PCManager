package wechat

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MediaImage 表示按需解码后的归档图片。
type MediaImage struct {
	Name       string `json:"name"`
	Data       []byte `json:"-"`
	DataBase64 string `json:"dataBase64"`
}

// VoiceItem 表示按需提取的 SILK 语音记录。
type VoiceItem struct {
	SvrID      int64  `json:"svrId"`
	Data       []byte `json:"-"`
	DataBase64 string `json:"dataBase64"`
}

// DecryptDatBytes 通过 JPEG/PNG/GIF 文件头魔数推导单字节 XOR 密钥并还原图片原始字节。
func DecryptDatBytes(raw []byte) ([]byte, string, bool) {
	if len(raw) < 4 {
		return nil, "", false
	}
	magics := []struct {
		b0, b1 byte
		ext    string
	}{
		{0xFF, 0xD8, ".jpg"},
		{0x89, 0x50, ".png"},
		{0x47, 0x49, ".gif"},
	}
	for _, m := range magics {
		key := raw[0] ^ m.b0
		if raw[1]^key == m.b1 {
			out := make([]byte, len(raw))
			for i, b := range raw {
				out[i] = b ^ key
			}
			return out, m.ext, true
		}
	}
	return nil, "", false
}

// ExtractImages 按需扫描指定联系人附件目录下的 .dat 图片（跳过 *_t.dat 缩略图），按时间倒序解码并限幅。
func ExtractImages(dbStorage, peerWxID string, maxCount int, maxBytes int64) []MediaImage {
	if maxCount <= 0 {
		maxCount = 100
	}
	if maxBytes <= 0 {
		maxBytes = 80 * 1024 * 1024
	}
	accountRoot := filepath.Dir(dbStorage)
	attachDir := filepath.Join(accountRoot, "msg", "attach", MD5Hex(peerWxID))

	type fileEntry struct {
		path    string
		modTime time.Time
	}
	var files []fileEntry
	_ = filepath.WalkDir(attachDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".dat") {
			return nil
		}
		stem := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		if strings.HasSuffix(stem, "_t") {
			return nil
		}
		var mt time.Time
		if info, err := d.Info(); err == nil {
			mt = info.ModTime()
		}
		files = append(files, fileEntry{path: path, modTime: mt})
		return nil
	})

	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.After(files[j].modTime)
	})

	var out []MediaImage
	var total int64
	for _, fe := range files {
		if len(out) >= maxCount || total >= maxBytes {
			break
		}
		raw, err := os.ReadFile(fe.path)
		if err != nil {
			continue
		}
		plain, ext, ok := DecryptDatBytes(raw)
		if !ok {
			continue
		}
		total += int64(len(plain))
		stem := strings.TrimSuffix(filepath.Base(fe.path), filepath.Ext(fe.path))
		out = append(out, MediaImage{
			Name:       stem + ext,
			Data:       plain,
			DataBase64: base64.StdEncoding.EncodeToString(plain),
		})
	}
	return out
}

// ExtractVoices 从加密的 message\media_0.db 只读提取指定会话的 SILK 语音数据。
func ExtractVoices(dbStorage string, key []byte, peerWxID string, maxCount int, maxBytes int64) ([]VoiceItem, error) {
	if maxCount <= 0 {
		maxCount = 300
	}
	if maxBytes <= 0 {
		maxBytes = 40 * 1024 * 1024
	}
	mediaDB := filepath.Join(dbStorage, "message", "media_0.db")
	if info, err := os.Stat(mediaDB); err != nil || info.IsDir() {
		return nil, nil
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pcmanager-wx-voice-%d-%d.db", os.Getpid(), time.Now().UnixNano()))
	defer RemovePlaintextDatabase(tmp)

	if err := DecryptSQLCipherDatabase(mediaDB, tmp, key); err != nil {
		return nil, err
	}
	return ReadVoicesFromPlainDB(tmp, peerWxID, maxCount, maxBytes)
}

// ReadVoicesFromPlainDB 使用纯 Go B-Tree 页解析器从明文 media_0.db 只读提取 SILK 语音（自动拼接溢出页 BLOB）。
func ReadVoicesFromPlainDB(plainMediaDB, peerWxID string, maxCount int, maxBytes int64) ([]VoiceItem, error) {
	db, err := OpenReadOnlyBTree(plainMediaDB)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if !db.HasTable("Name2Id") || !db.HasTable("VoiceInfo") {
		return nil, nil
	}
	var chatID int64
	_ = db.ScanTable("Name2Id", func(row BTreeRow) bool {
		if row.String("user_name") == peerWxID {
			chatID = row.RowID
			return false
		}
		return true
	})
	if chatID <= 0 {
		return nil, nil
	}

	type rawVoice struct {
		svrID      int64
		createTime int64
		data       []byte
	}
	var rows []rawVoice
	err = db.ScanTable("VoiceInfo", func(row BTreeRow) bool {
		if row.Int64("chat_name_id") != chatID {
			return true
		}
		data := row.Bytes("voice_data")
		if len(data) == 0 {
			return true
		}
		rows = append(rows, rawVoice{
			svrID:      row.Int64("svr_id"),
			createTime: row.Int64("create_time"),
			data:       data,
		})
		return true
	})
	if err != nil {
		return nil, err
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].createTime > rows[j].createTime
	})

	var out []VoiceItem
	var total int64
	for _, rv := range rows {
		if len(out) >= maxCount || total+int64(len(rv.data)) > maxBytes {
			break
		}
		total += int64(len(rv.data))
		out = append(out, VoiceItem{
			SvrID:      rv.svrID,
			Data:       rv.data,
			DataBase64: base64.StdEncoding.EncodeToString(rv.data),
		})
	}
	return out, nil
}
