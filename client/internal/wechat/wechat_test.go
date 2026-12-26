package wechat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// ==================== 纯标准库 SQLite 3 二进制夹具构建器（零外部 SQLite 库依赖） ====================

type testSQLiteTable struct {
	name string
	ddl  string
	rows []testSQLiteRow
}

type testSQLiteRow struct {
	rowID  int64
	values []any
}

// buildSQLite3Fixture 用纯 Go 标准库生成符合 SQLite 3 格式规范的二进制数据库，
// 支持每页末尾预留 reserved=80 字节、0x05 表内部页多页分裂、以及跨多溢出页的大 BLOB/TEXT！
func buildSQLite3Fixture(t *testing.T, reserved int, tables []testSQLiteTable, forceInterior bool) []byte {
	t.Helper()
	const pageSize = SQLCipherPageSize
	usable := pageSize - reserved

	// pages[0] = page 1 (sqlite_schema), 1-indexed pageNum = len(pages)
	pages := [][]byte{make([]byte, pageSize)}

	allocPage := func() (uint32, []byte) {
		p := make([]byte, pageSize)
		pages = append(pages, p)
		return uint32(len(pages)), p
	}

	// 将超长 payload 切分为内联前缀 + Overflow Pages 链表
	encodeLeafCell := func(rowID int64, values []any) []byte {
		payload := encodeSQLiteRecordForTest(values)
		var cell bytes.Buffer
		cell.Write(encodeSQLiteVarintForTest(uint64(len(payload))))
		cell.Write(encodeSQLiteVarintForTest(uint64(rowID)))

		x := usable - 35
		if len(payload) <= x {
			cell.Write(payload)
			return cell.Bytes()
		}

		m := ((usable - 12) * 32 / 255) - 23
		k := m + ((len(payload) - m) % (usable - 4))
		localLen := m
		if k <= x {
			localLen = k
		}
		cell.Write(payload[:localLen])

		// 构建溢出页链表
		rem := payload[localLen:]
		var ovNums []uint32
		var ovPages [][]byte
		chunkCap := usable - 4
		for len(rem) > 0 {
			pgNum, pg := allocPage()
			n := len(rem)
			if n > chunkCap {
				n = chunkCap
			}
			copy(pg[4:4+n], rem[:n])
			rem = rem[n:]
			ovNums = append(ovNums, pgNum)
			ovPages = append(ovPages, pg)
		}
		for i := 0; i < len(ovPages)-1; i++ {
			binary.BigEndian.PutUint32(ovPages[i][0:4], ovNums[i+1])
		}
		var firstPtr [4]byte
		binary.BigEndian.PutUint32(firstPtr[:], ovNums[0])
		cell.Write(firstPtr[:])
		return cell.Bytes()
	}

	writeLeafPage := func(pg []byte, hdrOff int, cells [][]byte) {
		pg[hdrOff] = 0x0D
		binary.BigEndian.PutUint16(pg[hdrOff+3:hdrOff+5], uint16(len(cells)))
		contentCursor := usable
		for i, c := range cells {
			contentCursor -= len(c)
			if contentCursor < hdrOff+8+(i+1)*2 {
				t.Fatalf("测试夹具单页溢出: need=%d avail=%d", len(c), contentCursor-(hdrOff+8+(i+1)*2))
			}
			copy(pg[contentCursor:contentCursor+len(c)], c)
			binary.BigEndian.PutUint16(pg[hdrOff+8+i*2:hdrOff+8+(i+1)*2], uint16(contentCursor))
		}
		binary.BigEndian.PutUint16(pg[hdrOff+5:hdrOff+7], uint16(contentCursor))
	}

	var schemaCells [][]byte
	for idx, tbl := range tables {
		var leafCells [][]byte
		var leafRowIDs []int64
		for _, r := range tbl.rows {
			leafCells = append(leafCells, encodeLeafCell(r.rowID, r.values))
			leafRowIDs = append(leafRowIDs, r.rowID)
		}

		var rootPage uint32
		if forceInterior && len(leafCells) >= 2 {
			// 构造 0x05 表内部页 -> 指向 2 个 0x0D 叶子页，完整覆盖 B-Tree 内部页递归逻辑
			mid := len(leafCells) / 2
			leftPgNum, leftPg := allocPage()
			writeLeafPage(leftPg, 0, leafCells[:mid])

			rightPgNum, rightPg := allocPage()
			writeLeafPage(rightPg, 0, leafCells[mid:])

			intPgNum, intPg := allocPage()
			intPg[0] = 0x05
			binary.BigEndian.PutUint16(intPg[3:5], 1) // 1 个内部索引 cell + rightmost pointer
			binary.BigEndian.PutUint32(intPg[8:12], rightPgNum)

			var intCell bytes.Buffer
			var childBuf [4]byte
			binary.BigEndian.PutUint32(childBuf[:], leftPgNum)
			intCell.Write(childBuf[:])
			intCell.Write(encodeSQLiteVarintForTest(uint64(leafRowIDs[mid-1])))
			ic := intCell.Bytes()
			off := usable - len(ic)
			copy(intPg[off:off+len(ic)], ic)
			binary.BigEndian.PutUint16(intPg[5:7], uint16(off))
			binary.BigEndian.PutUint16(intPg[12:14], uint16(off))
			rootPage = intPgNum
		} else {
			pgNum, pg := allocPage()
			writeLeafPage(pg, 0, leafCells)
			rootPage = pgNum
		}

		schemaCells = append(schemaCells, encodeLeafCell(int64(idx+1), []any{
			"table",
			tbl.name,
			tbl.name,
			int64(rootPage),
			tbl.ddl,
		}))
	}

	// 写入 100 字节 SQLite 3 文件头 + Page 1 sqlite_schema 叶子页
	p1 := pages[0]
	copy(p1[0:16], sqliteHeaderMagic[:])
	binary.BigEndian.PutUint16(p1[16:18], uint16(pageSize))
	p1[18] = 1
	p1[19] = 1
	p1[20] = byte(reserved)
	p1[21] = 64
	p1[22] = 32
	p1[23] = 32
	binary.BigEndian.PutUint32(p1[28:32], uint32(len(pages)))
	binary.BigEndian.PutUint32(p1[56:60], 1) // UTF-8
	writeLeafPage(p1, 100, schemaCells)

	var out bytes.Buffer
	for _, pg := range pages {
		out.Write(pg)
	}
	return out.Bytes()
}

func encodeSQLiteVarintForTest(v uint64) []byte {
	if v <= 0x7F {
		return []byte{byte(v)}
	}
	var rev [9]byte
	if v > 0x00FFFFFFFFFFFFFF {
		rev[8] = byte(v)
		v >>= 8
		for i := 7; i >= 0; i-- {
			rev[i] = byte(v&0x7F) | 0x80
			v >>= 7
		}
		return rev[:]
	}
	n := 0
	rev[n] = byte(v & 0x7F)
	v >>= 7
	n++
	for v > 0 {
		rev[n] = byte(v&0x7F) | 0x80
		v >>= 7
		n++
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = rev[n-1-i]
	}
	return out
}

func encodeSQLiteRecordForTest(values []any) []byte {
	var hdrBody bytes.Buffer
	var dataBody bytes.Buffer
	for _, val := range values {
		switch v := val.(type) {
		case nil:
			hdrBody.Write(encodeSQLiteVarintForTest(0))
		case int64:
			switch {
			case v == 0:
				hdrBody.Write(encodeSQLiteVarintForTest(8))
			case v == 1:
				hdrBody.Write(encodeSQLiteVarintForTest(9))
			case v >= -128 && v <= 127:
				hdrBody.Write(encodeSQLiteVarintForTest(1))
				dataBody.WriteByte(byte(int8(v)))
			case v >= -32768 && v <= 32767:
				hdrBody.Write(encodeSQLiteVarintForTest(2))
				var b [2]byte
				binary.BigEndian.PutUint16(b[:], uint16(int16(v)))
				dataBody.Write(b[:])
			case v >= -2147483648 && v <= 2147483647:
				hdrBody.Write(encodeSQLiteVarintForTest(4))
				var b [4]byte
				binary.BigEndian.PutUint32(b[:], uint32(int32(v)))
				dataBody.Write(b[:])
			default:
				hdrBody.Write(encodeSQLiteVarintForTest(6))
				var b [8]byte
				binary.BigEndian.PutUint64(b[:], uint64(v))
				dataBody.Write(b[:])
			}
		case float64:
			hdrBody.Write(encodeSQLiteVarintForTest(7))
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], math.Float64bits(v))
			dataBody.Write(b[:])
		case []byte:
			hdrBody.Write(encodeSQLiteVarintForTest(uint64(len(v)*2 + 12)))
			dataBody.Write(v)
		case string:
			hdrBody.Write(encodeSQLiteVarintForTest(uint64(len(v)*2 + 13)))
			dataBody.WriteString(v)
		}
	}
	// 计算自身头部总长度（含头部长度 varint 自身字节数）
	hb := hdrBody.Bytes()
	hl := uint64(len(hb) + 1)
	hlVar := encodeSQLiteVarintForTest(hl)
	for uint64(len(hlVar)+len(hb)) != hl {
		hl = uint64(len(hlVar) + len(hb))
		hlVar = encodeSQLiteVarintForTest(hl)
	}
	var out bytes.Buffer
	out.Write(hlVar)
	out.Write(hb)
	out.Write(dataBody.Bytes())
	return out.Bytes()
}

// ==================== 单元测试用例 ====================

func TestSQLCipher4RoundTripContactChatAndVoiceOverflowZeroSQLite(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, SQLCipherKeySize)
	for i := range key {
		key[i] = byte(i + 11)
	}
	keyHex := hex.EncodeToString(key)
	salt := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

	// 1. 纯二进制构造含 0x05 内部页 + 多叶子页的 contact.db 并使用 SQLCipher-4 加密 + 预分配尾页
	extraBuf := []byte{0x10, 0x01, 0x2a, 0x02, 'C', 'N', 0x32, 0x02, 'G', 'D', 0x3a, 0x02, 'S', 'Z'}
	plainContactBytes := buildSQLite3Fixture(t, SQLCipherReserve, []testSQLiteTable{
		{
			name: "contact",
			ddl:  `CREATE TABLE contact (id INTEGER PRIMARY KEY, username TEXT, alias TEXT, nick_name TEXT, remark TEXT, description TEXT, small_head_url TEXT, local_type INT, verify_flag INT, extra_buffer BLOB)`,
			rows: []testSQLiteRow{
				{rowID: 1, values: []any{nil, "wxid_sales_self", "sales01", "张销售", "", "", "https://a/self.png", int64(1), int64(0), nil}},
				{rowID: 2, values: []any{nil, "legacy_vip_001", "vip_alias", "老客户王总", "重点客户", "大客户备注", "https://a/1.png", int64(1), int64(0), extraBuf}},
				{rowID: 3, values: []any{nil, "wxid_client_002", "", "李经理", "", "", "", int64(1), int64(0), nil}},
				{rowID: 4, values: []any{nil, "gh_official_999", "", "公众号", "", "", "", int64(1), int64(0), nil}},
				{rowID: 5, values: []any{nil, "123456@chatroom", "", "测试群", "", "", "", int64(1), int64(0), nil}},
				{rowID: 6, values: []any{nil, "filehelper", "", "文件传输助手", "", "", "", int64(1), int64(0), nil}},
			},
		},
	}, true) // forceInterior=true 强制覆盖 0x05 内部页递归

	encContact, err := EncryptSQLCipherDatabase(plainContactBytes, key, salt)
	if err != nil {
		t.Fatalf("EncryptSQLCipherDatabase(contact) 失败: %v", err)
	}
	// 追加 1 个未解密预分配尾页验证忽略逻辑
	encContactWithPrealloc := append(encContact, bytes.Repeat([]byte{0xAB}, SQLCipherPageSize)...)

	accountRoot := filepath.Join(dir, "xwechat_files", "wxid_sales_self_8a9f")
	contactDBPath := filepath.Join(accountRoot, "db_storage", "contact", "contact.db")
	if err := os.MkdirAll(filepath.Dir(contactDBPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contactDBPath, encContactWithPrealloc, 0o600); err != nil {
		t.Fatal(err)
	}
	origHash := sha256.Sum256(encContactWithPrealloc)

	ok, err := VerifyPassphrase(contactDBPath, key)
	if err != nil || !ok {
		t.Fatalf("正确密钥首页校验失败: ok=%v err=%v", ok, err)
	}
	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0xFF
	if ok, _ := VerifyPassphrase(contactDBPath, wrongKey); ok {
		t.Fatal("错误密钥不应通过首页校验")
	}

	acc, err := ExtractContactsFromEncryptedDB("wxid_sales_self_8a9f", contactDBPath, key, keyHex)
	if err != nil {
		t.Fatalf("ExtractContactsFromEncryptedDB 失败: %v", err)
	}
	if acc.WxID != "wxid_sales_self" || acc.NickName != "张销售" {
		t.Fatalf("受管账号身份还原失败: %+v", acc)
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
		t.Fatal("未保留非 wxid_ 早期自定义原始号 legacy_vip_001")
	}

	// 严格核验源加密库零改动
	afterBytes, _ := os.ReadFile(contactDBPath)
	if sha256.Sum256(afterBytes) != origHash {
		t.Fatal("红线违规：源加密数据库文件发生了修改！")
	}

	// 2. 构造 message_0.db（含 64 位 local_type + zstd 压缩 XML）与 media_0.db（含跨 3 个溢出页的 10KB SILK 大语音 BLOB）
	peer := "legacy_vip_001"
	tableName := "Msg_" + MD5Hex(peer)
	enc, _ := zstd.NewWriter(nil)
	compressedXML := enc.EncodeAll([]byte(`<appmsg><feedesc>¥288.00</feedesc><pay_memo>合同定金</pay_memo></appmsg>`), nil)
	_ = enc.Close()

	combinedTransferType := int64((uint64(2000) << 32) | 49)
	plainMsgBytes := buildSQLite3Fixture(t, SQLCipherReserve, []testSQLiteTable{
		{
			name: "Name2Id",
			ddl:  `CREATE TABLE Name2Id (user_name TEXT)`,
			rows: []testSQLiteRow{
				{rowID: 1, values: []any{"wxid_sales_self"}},
				{rowID: 2, values: []any{"legacy_vip_001"}},
			},
		},
		{
			name: tableName,
			ddl:  `CREATE TABLE "` + tableName + `" (server_id INT, local_type INT, real_sender_id INT, create_time INT, message_content BLOB)`,
			rows: []testSQLiteRow{
				{rowID: 1, values: []any{int64(1002), combinedTransferType, int64(2), int64(1700000002), compressedXML}},
				{rowID: 2, values: []any{int64(1001), int64(1), int64(1), int64(1700000001), "你好王总"}},
			},
		},
	}, false)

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

	// 10KB 大 SILK 语音 BLOB -> 强制跨越 3 个 SQLite Overflow Pages 链表
	largeSilkVoice := make([]byte, 10240)
	copy(largeSilkVoice, []byte("\x02#!SILK_V3"))
	for i := 10; i < len(largeSilkVoice); i++ {
		largeSilkVoice[i] = byte((i * 31) & 0xFF)
	}
	plainMediaBytes := buildSQLite3Fixture(t, SQLCipherReserve, []testSQLiteTable{
		{
			name: "Name2Id",
			ddl:  `CREATE TABLE Name2Id (user_name TEXT)`,
			rows: []testSQLiteRow{{rowID: 7, values: []any{peer}}},
		},
		{
			name: "VoiceInfo",
			ddl:  `CREATE TABLE VoiceInfo (chat_name_id INT, svr_id INT, create_time INT, voice_data BLOB)`,
			rows: []testSQLiteRow{{rowID: 1, values: []any{int64(7), int64(88990011), int64(1700000099), largeSilkVoice}}},
		},
	}, false)
	encMediaBytes, err := EncryptSQLCipherDatabase(plainMediaBytes, key, salt)
	if err != nil {
		t.Fatal(err)
	}
	mediaDBPath := filepath.Join(accountRoot, "db_storage", "message", "media_0.db")
	if err := os.WriteFile(mediaDBPath, encMediaBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	// 验证 ChainKeyProvider 命中服务端 { code:0, data:{ items:[{keyHex}], latest:{keyHex} } } 并提取消息与跨溢出页语音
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
		FetchMedia:  true,
	})
	if err != nil {
		t.Fatalf("SyncPeerChat 失败: %v", err)
	}
	if len(chatRes.Messages) != 2 {
		t.Fatalf("期望提取 2 条消息，实际 %d: %+v", len(chatRes.Messages), chatRes.Messages)
	}
	// 按 create_time 升序排好序
	if !chatRes.Messages[0].IsSender || chatRes.Messages[0].Content != "你好王总" {
		t.Fatalf("文本消息解析异常: %+v", chatRes.Messages[0])
	}
	if chatRes.Messages[1].IsSender || chatRes.Messages[1].MsgType != 49 || chatRes.Messages[1].Content != "[转账] ¥288.00 合同定金" {
		t.Fatalf("64位 local_type + zstd XML 解析异常: %+v", chatRes.Messages[1])
	}
	if len(chatRes.Voices) != 1 {
		t.Fatalf("跨溢出页 10KB SILK 语音提取数量异常: voices=%d", len(chatRes.Voices))
	}
	if chatRes.Voices[0].SvrID != 88990011 || !bytes.Equal(chatRes.Voices[0].Data, largeSilkVoice) {
		t.Fatalf("跨溢出页 10KB SILK 语音内容不一致: svrId=%d len=%d", chatRes.Voices[0].SvrID, len(chatRes.Voices[0].Data))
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

	jpegOrig := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	jpegEnc := make([]byte, len(jpegOrig))
	for i, b := range jpegOrig {
		jpegEnc[i] = b ^ 0x5A
	}
	dec, ext, ok := DecryptDatBytes(jpegEnc)
	if !ok || ext != ".jpg" || !bytes.Equal(dec, jpegOrig) {
		t.Fatalf("XOR JPEG 解码失败: ok=%v ext=%q", ok, ext)
	}

	if !IsNumberedMessageShard("message_0.db") || !IsNumberedMessageShard("message_12.db") {
		t.Fatal("合法编号聊天分库被误拒")
	}
	if IsNumberedMessageShard("message_fts.db") || IsNumberedMessageShard("biz_message_0.db") {
		t.Fatal("非聊天分库不应被接受")
	}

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

	cand := extractCandidateKeyHexes([]byte(`{"code":0,"data":{"latest":{"keyHex":"AAAA"},"items":[{"keyHex":"BBBB"},{"keyHex":"AAAA"}],"keyHex":"CCCC"}}`))
	if len(cand) != 3 || cand[0] != "AAAA" || cand[1] != "BBBB" || cand[2] != "CCCC" {
		t.Fatalf("服务端 db-key 候选提取顺序异常: %+v", cand)
	}
	candItemsOnly := extractCandidateKeyHexes([]byte(`{"code":0,"data":{"items":[{"keyHex":"DDDD"}]}}`))
	if len(candItemsOnly) != 1 || candItemsOnly[0] != "DDDD" {
		t.Fatalf("仅含 data.items 时提取失败: %+v", candItemsOnly)
	}
}
