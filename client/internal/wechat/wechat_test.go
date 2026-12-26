package wechat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/klauspost/compress/zstd"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSQLCipher4RoundTripContactChatAndVoiceReadOnly(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, SQLCipherKeySize)
	for i := range key {
		key[i] = byte(i + 11)
	}
	keyHex := hex.EncodeToString(key)
	salt := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

	// 1. 构建真实明文 contact.db（按 SQLCipher-4 真实页格式预留每页末尾 80 字节）并分页加密 + 追加预分配垃圾尾页
	plainContact := filepath.Join(dir, "plain_contact.db")
	initReservedSQLite(t, plainContact)
	gdb, err := gorm.Open(sqlite.Open(filepath.ToSlash(plainContact)), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("创建明文 contact.db 失败: %v", err)
	}
	sqlDB, _ := gdb.DB()
	defer sqlDB.Close()
	_, err = sqlDB.Exec(`
		CREATE TABLE contact (
			username TEXT, alias TEXT, nick_name TEXT, remark TEXT,
			description TEXT, small_head_url TEXT, local_type INT, verify_flag INT, extra_buffer BLOB
		);
	`)
	if err != nil {
		t.Fatal(err)
	}
	// protobuf extra_buffer: field2=1(male), field5="CN", field6="GD", field7="SZ"
	extraBuf := []byte{0x10, 0x01, 0x2a, 0x02, 'C', 'N', 0x32, 0x02, 'G', 'D', 0x3a, 0x02, 'S', 'Z'}
	_, err = sqlDB.Exec(`
		INSERT INTO contact VALUES
		('wxid_sales_self', 'sales01', '张销售', '', '', 'https://a/self.png', 1, 0, NULL),
		('legacy_vip_001', 'vip_alias', '老客户王总', '重点客户', '大客户备注', 'https://a/1.png', 1, 0, ?),
		('wxid_client_002', '', '李经理', '', '', '', 1, 0, NULL),
		('gh_official_999', '', '公众号', '', '', '', 1, 0, NULL),
		('123456@chatroom', '', '测试群', '', '', '', 1, 0, NULL),
		('filehelper', '', '文件传输助手', '', '', '', 1, 0, NULL);
	`, extraBuf)
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()

	plainBytes, err := os.ReadFile(plainContact)
	if err != nil {
		t.Fatal(err)
	}
	encryptedBytes, err := EncryptSQLCipherDatabase(plainBytes, key, salt)
	if err != nil {
		t.Fatalf("EncryptSQLCipherDatabase 失败: %v", err)
	}
	// 追加 1 个未解密的预分配尾页（模拟真实微信 4.x SQLite 预分配空间）
	garbagePage := bytes.Repeat([]byte{0xAB}, SQLCipherPageSize)
	encryptedWithPrealloc := append(encryptedBytes, garbagePage...)

	accountRoot := filepath.Join(dir, "xwechat_files", "wxid_sales_self_8a9f")
	contactDBPath := filepath.Join(accountRoot, "db_storage", "contact", "contact.db")
	if err := os.MkdirAll(filepath.Dir(contactDBPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contactDBPath, encryptedWithPrealloc, 0o600); err != nil {
		t.Fatal(err)
	}
	origHash := sha256.Sum256(encryptedWithPrealloc)

	// 验证正确密钥与错误密钥首页校验
	ok, err := VerifyPassphrase(contactDBPath, key)
	if err != nil || !ok {
		t.Fatalf("正确密钥首页校验失败: ok=%v err=%v", ok, err)
	}
	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0xFF
	ok, err = VerifyPassphrase(contactDBPath, wrongKey)
	if err != nil || ok {
		t.Fatalf("错误密钥不应通过首页校验: ok=%v err=%v", ok, err)
	}

	// 只读解密并提取联系人：必须保留非 wxid_ 的 legacy_vip_001，过滤公众号/群/系统号/本人
	acc, err := ExtractContactsFromEncryptedDB("wxid_sales_self_8a9f", contactDBPath, key, keyHex)
	if err != nil {
		t.Fatalf("ExtractContactsFromEncryptedDB 失败: %v", err)
	}
	if acc.WxID != "wxid_sales_self" || acc.NickName != "张销售" {
		t.Fatalf("账号身份剥离后缀还原失败: %+v", acc)
	}
	if len(acc.Contacts) != 2 {
		t.Fatalf("期望提取 2 名真人好友（含非 wxid_ 老号），实际 %d: %+v", len(acc.Contacts), acc.Contacts)
	}
	var foundLegacy bool
	for _, c := range acc.Contacts {
		if c.WxID == "legacy_vip_001" {
			foundLegacy = true
			if c.Gender != 1 || c.Country != "CN" || c.Province != "GD" || c.City != "SZ" {
				t.Fatalf("ExtraBuf 省市性别解析错误: %+v", c)
			}
		}
	}
	if !foundLegacy {
		t.Fatal("未保留非 wxid_ 早期自定义原始微信号 legacy_vip_001")
	}

	// 严格核验源加密库未被修改半字节
	afterBytes, _ := os.ReadFile(contactDBPath)
	if sha256.Sum256(afterBytes) != origHash {
		t.Fatal("红线违规：源加密数据库文件发生了修改！")
	}

	// 2. 构建真实加密 message_0.db（含 64 位 local_type + zstd 压缩 XML）
	peer := "legacy_vip_001"
	tableName := "Msg_" + MD5Hex(peer)
	plainMsg := filepath.Join(dir, "plain_msg.db")
	initReservedSQLite(t, plainMsg)
	mgdb, err := gorm.Open(sqlite.Open(filepath.ToSlash(plainMsg)), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	msql, _ := mgdb.DB()
	defer msql.Close()
	_, err = msql.Exec(`
		CREATE TABLE Name2Id (user_name TEXT);
		INSERT INTO Name2Id (rowid, user_name) VALUES (1, 'wxid_sales_self'), (2, 'legacy_vip_001');
		CREATE TABLE "` + tableName + `" (
			server_id INT, local_type INT, real_sender_id INT, create_time INT, message_content BLOB
		);
	`)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := zstd.NewWriter(nil)
	compressedXML := enc.EncodeAll([]byte(`<appmsg><feedesc>¥288.00</feedesc><pay_memo>合同定金</pay_memo></appmsg>`), nil)
	_ = enc.Close()

	combinedTransferType := int64((uint64(2000) << 32) | 49)
	_, err = msql.Exec(`INSERT INTO "`+tableName+`" VALUES (1001, 1, 1, 1700000001, '你好王总'), (1002, ?, 2, 1700000002, ?)`,
		combinedTransferType, compressedXML)
	if err != nil {
		t.Fatal(err)
	}
	_ = msql.Close()

	plainMsgBytes, _ := os.ReadFile(plainMsg)
	encMsgBytes, err := EncryptSQLCipherDatabase(plainMsgBytes, key, salt)
	if err != nil {
		t.Fatal(err)
	}
	msgShardPath := filepath.Join(accountRoot, "db_storage", "message", "message_0.db")
	if err := os.MkdirAll(filepath.Dir(msgShardPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msgShardPath, encMsgBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	// 验证通过 ChainKeyProvider（优先服务端 API 缓存 Key：{ code:0, data:{ items:[{keyHex}], latest:{keyHex} } }）完成同步
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/wechat/db-key" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Device-ID") != "dev-9" || r.Header.Get("X-Device-Secret") != "sec-9" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    0,
			"message": "ok",
			"data": map[string]any{
				"items":  []map[string]any{{"keyHex": keyHex}},
				"latest": map[string]any{"keyHex": keyHex},
			},
		})
	}))
	defer srv.Close()

	provider := NewChainKeyProvider(
		&ServerKeyProvider{ServerURL: srv.URL, DeviceID: "dev-9", DeviceSecret: "sec-9", HTTPClient: srv.Client()},
		&ConfigKeyProvider{},
	)
	chatRes, err := SyncPeerChat(context.Background(), filepath.Join(dir, "xwechat_files"), provider, SyncPeerChatRequest{
		AccountWxID: "wxid_sales_self",
		PeerWxID:    peer,
	})
	if err != nil {
		t.Fatalf("SyncPeerChat 失败: %v", err)
	}
	if len(chatRes.Messages) != 2 {
		t.Fatalf("期望提取 2 条消息，实际 %d: %+v", len(chatRes.Messages), chatRes.Messages)
	}
	if !chatRes.Messages[0].IsSender || chatRes.Messages[0].Content != "你好王总" {
		t.Fatalf("文本消息解析异常: %+v", chatRes.Messages[0])
	}
	if chatRes.Messages[1].IsSender || chatRes.Messages[1].MsgType != 49 || chatRes.Messages[1].Content != "[转账] ¥288.00 合同定金" {
		t.Fatalf("64位 local_type + zstd XML 解析异常: %+v", chatRes.Messages[1])
	}
}

func TestSplitLocalTypeZstdAndMediaXOR(t *testing.T) {
	rawType := int64((uint64(57) << 32) | 49)
	base, sub := SplitLocalType(rawType)
	if base != 49 || sub != 57 {
		t.Fatalf("SplitLocalType 失败: base=%d sub=%d", base, sub)
	}
	enc, _ := zstd.NewWriter(nil)
	comp := enc.EncodeAll([]byte(`<appmsg><title><![CDATA[引用回复内容]]></title></appmsg>`), nil)
	_ = enc.Close()
	if got := BuildMessageContent(base, sub, comp, true); got != "引用回复内容" {
		t.Fatalf("zstd 引用消息解析异常: %q", got)
	}
	if got := BuildMessageContent(48, 0, []byte(`<location poiname="总部大楼" label="浦东新区"/>`), false); got != "[位置] 总部大楼（浦东新区）" {
		t.Fatalf("位置消息解析异常: %q", got)
	}

	// XOR 图片魔数解码（JPEG & PNG）
	jpegOrig := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	jpegEnc := make([]byte, len(jpegOrig))
	for i, b := range jpegOrig {
		jpegEnc[i] = b ^ 0x5A
	}
	dec, ext, ok := DecryptDatBytes(jpegEnc)
	if !ok || ext != ".jpg" || !bytes.Equal(dec, jpegOrig) {
		t.Fatalf("XOR JPEG 解码失败: ok=%v ext=%q", ok, ext)
	}

	// 聊天分库命名白名单
	if !IsNumberedMessageShard("message_0.db") || !IsNumberedMessageShard("message_12.db") {
		t.Fatal("合法编号聊天分库被误拒")
	}
	if IsNumberedMessageShard("message_fts.db") || IsNumberedMessageShard("biz_message_0.db") {
		t.Fatal("非聊天分库不应被接受")
	}

	// 活动追踪去重
	tracker := NewActivityTracker(10)
	if _, added := tracker.Record("Weixin.exe", "王总", time.Now()); !added {
		t.Fatal("首次活动应被记录")
	}
	if _, added := tracker.Record("Weixin.exe", "王总", time.Now()); added {
		t.Fatal("连续相同前台窗口应去重")
	}
	if len(tracker.Drain()) != 1 || len(tracker.Drain()) != 0 {
		t.Fatal("Drain 行为异常")
	}
	// 验证 items 回退与优先级顺序（latest -> items -> keyHex）
	cand := extractCandidateKeyHexes([]byte(`{"code":0,"data":{"latest":{"keyHex":"AAAA"},"items":[{"keyHex":"BBBB"},{"keyHex":"AAAA"}],"keyHex":"CCCC"}}`))
	if len(cand) != 3 || cand[0] != "AAAA" || cand[1] != "BBBB" || cand[2] != "CCCC" {
		t.Fatalf("服务端 db-key 候选提取顺序异常: %+v", cand)
	}
	candItemsOnly := extractCandidateKeyHexes([]byte(`{"code":0,"data":{"items":[{"keyHex":"DDDD"}]}}`))
	if len(candItemsOnly) != 1 || candItemsOnly[0] != "DDDD" {
		t.Fatalf("仅含 data.items 时提取失败: %+v", candItemsOnly)
	}
}

// initReservedSQLite 初始化一个 4096 页大小且每页末尾预留 80 字节（SQLite Header offset 20 = 80）的真实 SQLite 库，
// 精准还原 SQLCipher-4 在每页尾部为 16B IV + 64B HMAC 留白的物理页布局。
func initReservedSQLite(t *testing.T, path string) {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(filepath.ToSlash(path)), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("初始化空 SQLite 失败: %v", err)
	}
	db, _ := gdb.DB()
	if _, err := db.Exec(`PRAGMA page_size = 4096; PRAGMA journal_mode = DELETE; CREATE TABLE _init(id INT); DROP TABLE _init; VACUUM;`); err != nil {
		t.Fatalf("初始化 4096 页失败: %v", err)
	}
	_ = db.Close()

	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < SQLCipherPageSize {
		t.Fatalf("读取初始化库失败: len=%d err=%v", len(raw), err)
	}
	raw[20] = byte(SQLCipherReserve)
	// 空 1 页 B-tree 的 cell content area 起始偏移位于 offset 105..106，须同步更新为 usableSize (4096 - 80 = 4016)
	usable := uint16(SQLCipherPageSize - SQLCipherReserve)
	raw[105] = byte(usable >> 8)
	raw[106] = byte(usable & 0xFF)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("写入 SQLite 页预留字节失败: %v", err)
	}
}
