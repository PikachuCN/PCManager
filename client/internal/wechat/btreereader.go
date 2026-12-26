package wechat

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

// ReadOnlyDB 是零外部依赖的纯 Go SQLite 3 B-Tree 只读表扫描器，
// 直接解析标准 4096（或 512..65536）字节页结构、sqlite_schema 映射、表内部页 (0x05)、
// 表叶子页 (0x0D)、溢出页链表 (Overflow Pages) 与全部 SQLite Record 序列化类型，
// 彻底消除对 SQLite / GORM / modernc.org 引擎的依赖。
type ReadOnlyDB struct {
	file       *os.File
	fileSize   int64
	pageSize   int
	usableSize int
	tables     map[string]tableSchema // key 为小写表名
}

type tableSchema struct {
	name         string
	rootPage     uint32
	columns      []string       // 按建表顺序的小写列名
	colIndex     map[string]int // 小写列名 -> 列索引
	rowidAliasIx int            // INTEGER PRIMARY KEY 列索引，无则为 -1
}

// BTreeRow 表示表叶子页上的一行记录。
type BTreeRow struct {
	RowID        int64
	values       []any
	colIndex     map[string]int
	rowidAliasIx int
}

// Raw 按列名（忽略大小写）返回原始解码值（nil / int64 / float64 / string / []byte）。
func (r BTreeRow) Raw(col string) any {
	lc := strings.ToLower(strings.TrimSpace(col))
	if lc == "rowid" || lc == "_rowid_" || lc == "oid" {
		return r.RowID
	}
	idx, ok := r.colIndex[lc]
	if !ok {
		return nil
	}
	if idx == r.rowidAliasIx {
		if idx >= len(r.values) || r.values[idx] == nil {
			return r.RowID
		}
	}
	if idx < 0 || idx >= len(r.values) {
		return nil
	}
	return r.values[idx]
}

// String 按列名读取文本值。
func (r BTreeRow) String(col string) string {
	switch v := r.Raw(col).(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return ""
	}
}

// Int64 按列名读取整数值。
func (r BTreeRow) Int64(col string) int64 {
	switch v := r.Raw(col).(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	default:
		return 0
	}
}

// Bytes 按列名读取二进制切片（若底层为 TEXT 则转为字节切片）。
func (r BTreeRow) Bytes(col string) []byte {
	switch v := r.Raw(col).(type) {
	case []byte:
		return v
	case string:
		return []byte(v)
	default:
		return nil
	}
}

// OpenReadOnlyBTree 以只读模式打开明文 SQLite 3 数据库并加载 sqlite_schema 表结构。
func OpenReadOnlyBTree(path string) (*ReadOnlyDB, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开只读 SQLite 文件失败: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if st.Size() < 100 {
		_ = f.Close()
		return nil, errors.New("SQLite 文件小于 100 字节头长度")
	}

	var hdr [100]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("读取 SQLite 文件头失败: %w", err)
	}
	if !bytes.Equal(hdr[:16], sqliteHeaderMagic[:]) {
		_ = f.Close()
		return nil, errors.New("文件头不是有效的 SQLite format 3 魔数")
	}

	rawPageSize := int(binary.BigEndian.Uint16(hdr[16:18]))
	if rawPageSize == 1 {
		rawPageSize = 65536
	}
	if rawPageSize < 512 || rawPageSize > 65536 || (rawPageSize&(rawPageSize-1)) != 0 {
		_ = f.Close()
		return nil, fmt.Errorf("无效的 SQLite 页大小: %d", rawPageSize)
	}
	reserved := int(hdr[20])
	usable := rawPageSize - reserved
	if usable < 480 {
		_ = f.Close()
		return nil, fmt.Errorf("无效的 SQLite 可用页大小: pageSize=%d reserved=%d", rawPageSize, reserved)
	}

	db := &ReadOnlyDB{
		file:       f,
		fileSize:   st.Size(),
		pageSize:   rawPageSize,
		usableSize: usable,
		tables:     make(map[string]tableSchema),
	}
	if err := db.loadSchema(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return db, nil
}

// Close 关闭底层只读文件句柄。
func (db *ReadOnlyDB) Close() error {
	if db == nil || db.file == nil {
		return nil
	}
	return db.file.Close()
}

// HasTable 检查指定表是否存在（忽略大小写）。
func (db *ReadOnlyDB) HasTable(name string) bool {
	_, ok := db.tables[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// TableNames 返回全部数据表名称列表。
func (db *ReadOnlyDB) TableNames() []string {
	out := make([]string, 0, len(db.tables))
	for _, ts := range db.tables {
		out = append(out, ts.name)
	}
	return out
}

func (db *ReadOnlyDB) loadSchema() error {
	schemaMeta := tableSchema{
		name:         "sqlite_schema",
		rootPage:     1,
		columns:      []string{"type", "name", "tbl_name", "rootpage", "sql"},
		colIndex:     map[string]int{"type": 0, "name": 1, "tbl_name": 2, "rootpage": 3, "sql": 4},
		rowidAliasIx: -1,
	}
	visited := make(map[uint32]bool)
	return db.walkTableBTree(1, schemaMeta, visited, func(row BTreeRow) bool {
		if !strings.EqualFold(row.String("type"), "table") {
			return true
		}
		tblName := strings.TrimSpace(row.String("name"))
		rootPg := row.Int64("rootpage")
		sqlDDL := row.String("sql")
		if tblName == "" || rootPg <= 0 {
			return true
		}
		cols, rowidAlias := parseCreateTableColumns(sqlDDL)
		colMap := make(map[string]int, len(cols))
		for i, c := range cols {
			colMap[c] = i
		}
		db.tables[strings.ToLower(tblName)] = tableSchema{
			name:         tblName,
			rootPage:     uint32(rootPg),
			columns:      cols,
			colIndex:     colMap,
			rowidAliasIx: rowidAlias,
		}
		return true
	})
}

// ScanTable 按 B-Tree 顺序遍历指定表的每一行；fn 返回 false 时立即提前终止扫描。
func (db *ReadOnlyDB) ScanTable(tableName string, fn func(row BTreeRow) bool) error {
	meta, ok := db.tables[strings.ToLower(strings.TrimSpace(tableName))]
	if !ok {
		return fmt.Errorf("未找到数据表 %s", tableName)
	}
	visited := make(map[uint32]bool)
	return db.walkTableBTree(meta.rootPage, meta, visited, fn)
}

func (db *ReadOnlyDB) readPage(pageNum uint32) ([]byte, error) {
	if pageNum == 0 {
		return nil, errors.New("页号不能为 0")
	}
	offset := int64(pageNum-1) * int64(db.pageSize)
	if offset < 0 || offset+int64(db.pageSize) > db.fileSize {
		return nil, fmt.Errorf("页 %d 超出文件边界 (fileSize=%d)", pageNum, db.fileSize)
	}
	buf := make([]byte, db.pageSize)
	if _, err := db.file.ReadAt(buf, offset); err != nil {
		return nil, fmt.Errorf("读取页 %d 失败: %w", pageNum, err)
	}
	return buf, nil
}

func (db *ReadOnlyDB) walkTableBTree(pageNum uint32, meta tableSchema, visited map[uint32]bool, fn func(BTreeRow) bool) error {
	if visited[pageNum] {
		return nil // 防止损坏环状指针导致无限递归
	}
	visited[pageNum] = true

	page, err := db.readPage(pageNum)
	if err != nil {
		return err
	}
	hdrOff := 0
	if pageNum == 1 {
		hdrOff = 100
	}
	if hdrOff+8 > len(page) {
		return fmt.Errorf("页 %d 头部截断", pageNum)
	}
	pageType := page[hdrOff]
	cellCount := int(binary.BigEndian.Uint16(page[hdrOff+3 : hdrOff+5]))

	switch pageType {
	case 0x05: // 表内部页 (Interior Table B-Tree Page)
		if hdrOff+12 > len(page) {
			return fmt.Errorf("表内部页 %d 头部截断", pageNum)
		}
		rightChild := binary.BigEndian.Uint32(page[hdrOff+8 : hdrOff+12])
		ptrBase := hdrOff + 12
		for i := 0; i < cellCount; i++ {
			pos := ptrBase + i*2
			if pos+2 > len(page) {
				break
			}
			cellOff := int(binary.BigEndian.Uint16(page[pos : pos+2]))
			if cellOff+4 > len(page) {
				continue
			}
			leftChild := binary.BigEndian.Uint32(page[cellOff : cellOff+4])
			if err := db.walkTableBTree(leftChild, meta, visited, fn); err != nil {
				return err
			}
		}
		if rightChild > 0 {
			return db.walkTableBTree(rightChild, meta, visited, fn)
		}
		return nil

	case 0x0D: // 表叶子页 (Leaf Table B-Tree Page)
		ptrBase := hdrOff + 8
		for i := 0; i < cellCount; i++ {
			pos := ptrBase + i*2
			if pos+2 > len(page) {
				break
			}
			cellOff := int(binary.BigEndian.Uint16(page[pos : pos+2]))
			if cellOff >= db.usableSize {
				continue
			}
			row, ok, err := db.parseLeafTableCell(page, cellOff, meta)
			if err != nil || !ok {
				continue
			}
			if !fn(row) {
				return nil
			}
		}
		return nil

	default:
		// 忽略空页或非表 B-Tree 页
		return nil
	}
}

func (db *ReadOnlyDB) parseLeafTableCell(page []byte, offset int, meta tableSchema) (BTreeRow, bool, error) {
	payloadLenU, n1 := readSQLiteVarint(page[offset:])
	if n1 <= 0 {
		return BTreeRow{}, false, errors.New("无效的 cell payload varint")
	}
	offset += n1
	if offset >= len(page) {
		return BTreeRow{}, false, errors.New("cell 偏移越界")
	}
	rowIDU, n2 := readSQLiteVarint(page[offset:])
	if n2 <= 0 {
		return BTreeRow{}, false, errors.New("无效的 cell rowid varint")
	}
	offset += n2

	payloadLen := int(payloadLenU)
	if payloadLen < 0 {
		return BTreeRow{}, false, errors.New("负 payload 长度")
	}

	payload, err := db.assembleCellPayload(page, offset, payloadLen)
	if err != nil {
		return BTreeRow{}, false, err
	}
	values, err := decodeSQLiteRecord(payload)
	if err != nil {
		return BTreeRow{}, false, err
	}
	return BTreeRow{
		RowID:        int64(rowIDU),
		values:       values,
		colIndex:     meta.colIndex,
		rowidAliasIx: meta.rowidAliasIx,
	}, true, nil
}

// assembleCellPayload 按 SQLite 官方文件格式规范 §1.6 计算本页内联长度并在跨溢出页时顺链拼接完整载荷。
func (db *ReadOnlyDB) assembleCellPayload(page []byte, offset, payloadLen int) ([]byte, error) {
	u := db.usableSize
	x := u - 35
	if payloadLen <= x {
		if offset+payloadLen > len(page) {
			return nil, errors.New("内联 cell payload 超出页边界")
		}
		return page[offset : offset+payloadLen], nil
	}

	m := ((u - 12) * 32 / 255) - 23
	k := m + ((payloadLen - m) % (u - 4))
	localLen := m
	if k <= x {
		localLen = k
	}
	if localLen < 0 || offset+localLen+4 > len(page) {
		return nil, errors.New("溢出 cell 内联区超出页边界")
	}

	out := make([]byte, 0, payloadLen)
	out = append(out, page[offset:offset+localLen]...)
	nextPg := binary.BigEndian.Uint32(page[offset+localLen : offset+localLen+4])

	// 沿着 Overflow Pages 链表依次拼接剩余字节，防循环保护上限 10000 页
	seen := make(map[uint32]bool)
	for len(out) < payloadLen && nextPg > 0 {
		if seen[nextPg] || len(seen) > 10000 {
			return nil, errors.New("检测到损坏的溢出页循环链")
		}
		seen[nextPg] = true
		ovPage, err := db.readPage(nextPg)
		if err != nil {
			return nil, err
		}
		nextPg = binary.BigEndian.Uint32(ovPage[0:4])
		avail := u - 4
		need := payloadLen - len(out)
		if avail > need {
			avail = need
		}
		if 4+avail > len(ovPage) {
			return nil, errors.New("溢出页内容截断")
		}
		out = append(out, ovPage[4:4+avail]...)
	}
	if len(out) < payloadLen {
		return nil, fmt.Errorf("溢出页链提前结束：已读 %d/%d 字节", len(out), payloadLen)
	}
	return out, nil
}

// decodeSQLiteRecord 解码 SQLite 3 记录体（Record Header + 全部 Serial Types 数据体）。
func decodeSQLiteRecord(payload []byte) ([]any, error) {
	if len(payload) == 0 {
		return nil, nil
	}
	hdrLenU, n := readSQLiteVarint(payload)
	if n <= 0 {
		return nil, errors.New("无效的 record header 长度")
	}
	hdrLen := int(hdrLenU)
	if hdrLen < n || hdrLen > len(payload) {
		return nil, fmt.Errorf("record header 越界: hdrLen=%d payloadLen=%d", hdrLen, len(payload))
	}

	var serialTypes []uint64
	pos := n
	for pos < hdrLen {
		st, step := readSQLiteVarint(payload[pos:hdrLen])
		if step <= 0 {
			return nil, errors.New("解析 serial type 失败")
		}
		serialTypes = append(serialTypes, st)
		pos += step
	}

	vals := make([]any, len(serialTypes))
	dataPos := hdrLen
	for i, st := range serialTypes {
		switch st {
		case 0:
			vals[i] = nil
		case 1:
			if dataPos+1 > len(payload) {
				return vals, nil
			}
			vals[i] = int64(int8(payload[dataPos]))
			dataPos++
		case 2:
			if dataPos+2 > len(payload) {
				return vals, nil
			}
			vals[i] = int64(int16(binary.BigEndian.Uint16(payload[dataPos : dataPos+2])))
			dataPos += 2
		case 3:
			if dataPos+3 > len(payload) {
				return vals, nil
			}
			vals[i] = decodeSignedIntBE(payload[dataPos : dataPos+3])
			dataPos += 3
		case 4:
			if dataPos+4 > len(payload) {
				return vals, nil
			}
			vals[i] = int64(int32(binary.BigEndian.Uint32(payload[dataPos : dataPos+4])))
			dataPos += 4
		case 5:
			if dataPos+6 > len(payload) {
				return vals, nil
			}
			vals[i] = decodeSignedIntBE(payload[dataPos : dataPos+6])
			dataPos += 6
		case 6:
			if dataPos+8 > len(payload) {
				return vals, nil
			}
			vals[i] = int64(binary.BigEndian.Uint64(payload[dataPos : dataPos+8]))
			dataPos += 8
		case 7:
			if dataPos+8 > len(payload) {
				return vals, nil
			}
			vals[i] = math.Float64frombits(binary.BigEndian.Uint64(payload[dataPos : dataPos+8]))
			dataPos += 8
		case 8:
			vals[i] = int64(0)
		case 9:
			vals[i] = int64(1)
		case 10, 11:
			// SQLite 内部保留类型，无数据字节
			vals[i] = nil
		default:
			if st >= 12 {
				sz := int((st - 12) / 2)
				if dataPos+sz > len(payload) {
					sz = len(payload) - dataPos
					if sz < 0 {
						return vals, nil
					}
				}
				chunk := payload[dataPos : dataPos+sz]
				dataPos += sz
				if st%2 == 0 {
					cp := make([]byte, len(chunk))
					copy(cp, chunk)
					vals[i] = cp
				} else {
					vals[i] = string(chunk)
				}
			}
		}
	}
	return vals, nil
}

func decodeSignedIntBE(b []byte) int64 {
	var v uint64
	if len(b) > 0 && b[0]&0x80 != 0 {
		v = ^uint64(0)
	}
	for _, x := range b {
		v = (v << 8) | uint64(x)
	}
	return int64(v)
}

// readSQLiteVarint 解码 SQLite 1~9 字节大端变长整数。
func readSQLiteVarint(b []byte) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	var v uint64
	for i := 0; i < 8 && i < len(b); i++ {
		v = (v << 7) | uint64(b[i]&0x7F)
		if b[i]&0x80 == 0 {
			return v, i + 1
		}
	}
	if len(b) < 9 {
		return 0, 0
	}
	v = (v << 8) | uint64(b[8])
	return v, 9
}

// parseCreateTableColumns 从 CREATE TABLE 语句提取列名列表，并识别 INTEGER PRIMARY KEY 的 rowid 别名列。
func parseCreateTableColumns(ddl string) (cols []string, rowidAliasIx int) {
	rowidAliasIx = -1
	start := strings.IndexByte(ddl, '(')
	end := strings.LastIndexByte(ddl, ')')
	if start < 0 || end <= start {
		return nil, -1
	}
	body := ddl[start+1 : end]
	defs := splitTopLevelComma(body)
	for _, rawDef := range defs {
		def := strings.TrimSpace(rawDef)
		if def == "" {
			continue
		}
		upper := strings.ToUpper(def)
		if strings.HasPrefix(upper, "PRIMARY KEY") ||
			strings.HasPrefix(upper, "FOREIGN KEY") ||
			strings.HasPrefix(upper, "UNIQUE") ||
			strings.HasPrefix(upper, "CHECK") ||
			strings.HasPrefix(upper, "CONSTRAINT") {
			continue
		}
		colName, rest := extractFirstIdentifier(def)
		if colName == "" {
			continue
		}
		idx := len(cols)
		cols = append(cols, strings.ToLower(colName))
		restUp := strings.ToUpper(rest)
		if strings.Contains(restUp, "INTEGER") && strings.Contains(restUp, "PRIMARY") && strings.Contains(restUp, "KEY") {
			rowidAliasIx = idx
		}
	}
	return cols, rowidAliasIx
}

func splitTopLevelComma(s string) []string {
	var out []string
	depth := 0
	inQuote := byte(0)
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			inQuote = ch
		case '[':
			inQuote = ']'
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func extractFirstIdentifier(def string) (name, rest string) {
	def = strings.TrimSpace(def)
	if def == "" {
		return "", ""
	}
	first := def[0]
	if first == '"' || first == '`' || first == '[' || first == '\'' {
		closing := first
		if first == '[' {
			closing = ']'
		}
		if idx := strings.IndexByte(def[1:], closing); idx >= 0 {
			return def[1 : 1+idx], strings.TrimSpace(def[2+idx:])
		}
	}
	for i := 0; i < len(def); i++ {
		if def[i] == ' ' || def[i] == '\t' || def[i] == '\r' || def[i] == '\n' {
			return def[:i], strings.TrimSpace(def[i:])
		}
	}
	return def, ""
}
