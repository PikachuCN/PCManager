package wechat

import (
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ChatMessage 表示按需提取的微信会话单条消息。
type ChatMessage struct {
	ServerID   int64  `json:"serverId"`
	MsgType    uint32 `json:"msgType"`
	IsSender   bool   `json:"isSender"`
	Content    string `json:"content"`
	CreateTime int64  `json:"createTime"`
}

// MD5Hex 计算小写 32 位 MD5 摘要，用于匹配微信 Msg_<md5(peerWxID)> 表名与附件目录名。
func MD5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// IsNumberedMessageShard 仅接受 message_0.db / message_1.db 等编号聊天分库，排除 FTS/资源/公众号分库。
func IsNumberedMessageShard(name string) bool {
	if !strings.HasPrefix(name, "message_") || !strings.HasSuffix(name, ".db") {
		return false
	}
	idx := name[len("message_") : len(name)-len(".db")]
	if idx == "" {
		return false
	}
	for i := 0; i < len(idx); i++ {
		if idx[i] < '0' || idx[i] > '9' {
			return false
		}
	}
	return true
}

// ListMessageShards 列出 db_storage/message 下全部按序号排序的聊天分库。
func ListMessageShards(dbStorage string) ([]string, error) {
	dir := filepath.Join(dbStorage, "message")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if IsNumberedMessageShard(entry.Name()) {
			out = append(out, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

// ExtractMessagesFromEncryptedShards 在指定账号 db_storage 中按需定位 peerWxID 会话并只读提取聊天记录。
func ExtractMessagesFromEncryptedShards(dbStorage string, key []byte, selfWxID, peerWxID string, limit int) ([]ChatMessage, error) {
	if limit <= 0 {
		limit = 5000
	}
	shards, err := ListMessageShards(dbStorage)
	if err != nil {
		return nil, err
	}
	tableName := "Msg_" + MD5Hex(peerWxID)
	for _, shard := range shards {
		tmp := filepath.Join(os.TempDir(), fmt.Sprintf("pcmanager-wx-msg-%d-%d.db", os.Getpid(), time.Now().UnixNano()))
		err := DecryptSQLCipherDatabase(shard, tmp, key)
		if err != nil {
			RemovePlaintextDatabase(tmp)
			continue
		}
		msgs, found, readErr := ReadMessagesFromPlainShard(tmp, selfWxID, tableName, limit)
		RemovePlaintextDatabase(tmp)
		if readErr != nil {
			continue
		}
		if found {
			return msgs, nil
		}
	}
	return nil, nil
}

// ReadMessagesFromPlainShard 从明文 message_N.db 只读查询指定 Msg_<md5> 会话表。
func ReadMessagesFromPlainShard(plainShardPath, selfWxID, tableName string, limit int) ([]ChatMessage, bool, error) {
	db, err := openReadOnlySQLite(plainShardPath)
	if err != nil {
		return nil, false, err
	}
	defer db.Close()

	var exists int
	if err := db.QueryRow(`SELECT 1 FROM sqlite_master WHERE type='table' AND name=? LIMIT 1`, tableName).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return nil, false, nil
		}
		return nil, false, err
	}

	var selfID int64
	_ = db.QueryRow(`SELECT rowid FROM Name2Id WHERE user_name=? LIMIT 1`, selfWxID).Scan(&selfID)

	query := fmt.Sprintf(
		`SELECT server_id, local_type, real_sender_id, create_time, message_content FROM "%s" ORDER BY create_time ASC LIMIT %d`,
		tableName, limit,
	)
	rows, err := db.Query(query)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()

	var out []ChatMessage
	for rows.Next() {
		var serverID, rawType, realSender, createTime sql.NullInt64
		var rawContent any
		if err := rows.Scan(&serverID, &rawType, &realSender, &createTime, &rawContent); err != nil {
			return nil, true, err
		}
		baseType, appSub := SplitLocalType(rawType.Int64)
		var contentStr string
		switch v := rawContent.(type) {
		case []byte:
			contentStr = BuildMessageContent(baseType, appSub, v, true)
		case string:
			contentStr = BuildMessageContent(baseType, appSub, []byte(v), false)
		default:
			contentStr = BuildMessageContent(baseType, appSub, nil, false)
		}
		out = append(out, ChatMessage{
			ServerID:   serverID.Int64,
			MsgType:    baseType,
			IsSender:   selfID > 0 && realSender.Int64 == selfID,
			Content:    contentStr,
			CreateTime: createTime.Int64,
		})
	}
	return out, true, rows.Err()
}
