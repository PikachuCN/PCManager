package wechat

import (
	"context"
	"fmt"
	"strings"
)

// ArchiveSummary 表示客户端主屏与心跳使用的微信归档状态摘要。
type ArchiveSummary struct {
	DetectedInstalls []Install `json:"detectedInstalls"`
	AccountDirs      int       `json:"accountDirs"`
	SyncedAccounts   int       `json:"syncedAccounts"`
	SyncedContacts   int       `json:"syncedContacts"`
	SkippedNoKey     int       `json:"skippedNoKey"`
	LastSyncAt       string    `json:"lastSyncAt,omitempty"`
}

// SyncContactsResult 描述一次联系人同步扫描结果。
type SyncContactsResult struct {
	Accounts     []AccountContacts `json:"accounts"`
	SkippedNoKey int               `json:"skippedNoKey"`
}

// SyncContacts 使用可插拔 KeyProvider 只读提取本机全部可解密微信 4.x 账号的联系人。
func SyncContacts(ctx context.Context, rootDir string, provider KeyProvider) (*SyncContactsResult, error) {
	dbs := FindV4AccountDatabases(rootDir)
	res := &SyncContactsResult{}
	if len(dbs) == 0 {
		return res, nil
	}
	for _, db := range dbs {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if provider == nil {
			res.SkippedNoKey++
			continue
		}
		key, keyHex, err := provider.GetKey(ctx, db.AccountDir, db.ContactDB)
		if err != nil || len(key) != SQLCipherKeySize {
			res.SkippedNoKey++
			continue
		}
		acc, err := ExtractContactsFromEncryptedDB(db.AccountDir, db.ContactDB, key, keyHex)
		if err != nil {
			continue
		}
		res.Accounts = append(res.Accounts, *acc)
	}
	return res, nil
}

// SyncPeerChatRequest 表示服务端按需发起的指定客户聊天与媒体提取请求。
type SyncPeerChatRequest struct {
	AccountWxID string `json:"accountWxId"`
	PeerWxID    string `json:"peerWxId"`
	Limit       int    `json:"limit,omitempty"`
	FetchMedia  bool   `json:"fetchMedia,omitempty"`
}

// SyncPeerChatResult 返回单个客户的按需聊天、图片与语音归档结果。
type SyncPeerChatResult struct {
	AccountWxID string        `json:"accountWxId"`
	PeerWxID    string        `json:"peerWxId"`
	Messages    []ChatMessage `json:"messages"`
	Images      []MediaImage  `json:"images,omitempty"`
	Voices      []VoiceItem   `json:"voices,omitempty"`
}

// SyncPeerChat 按需定位对应账号目录、校验密钥并只读提取指定客户会话记录与可选媒体。
func SyncPeerChat(ctx context.Context, rootDir string, provider KeyProvider, req SyncPeerChatRequest) (*SyncPeerChatResult, error) {
	if strings.TrimSpace(req.PeerWxID) == "" {
		return nil, fmt.Errorf("peerWxId 不能为空")
	}
	dbs := FindV4AccountDatabases(rootDir)
	for _, db := range dbs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if provider == nil {
			continue
		}
		key, keyHex, err := provider.GetKey(ctx, db.AccountDir, db.ContactDB)
		if err != nil || len(key) != SQLCipherKeySize {
			continue
		}
		acc, err := ExtractContactsFromEncryptedDB(db.AccountDir, db.ContactDB, key, keyHex)
		if err != nil {
			continue
		}
		if req.AccountWxID != "" && !strings.EqualFold(acc.WxID, req.AccountWxID) && !strings.EqualFold(db.AccountDir, req.AccountWxID) {
			continue
		}
		msgs, err := ExtractMessagesFromEncryptedShards(db.DBStorage, key, acc.WxID, req.PeerWxID, req.Limit)
		if err != nil {
			return nil, err
		}
		out := &SyncPeerChatResult{
			AccountWxID: acc.WxID,
			PeerWxID:    req.PeerWxID,
			Messages:    msgs,
		}
		if req.FetchMedia {
			out.Images = ExtractImages(db.DBStorage, req.PeerWxID, 100, 80*1024*1024)
			if voices, vErr := ExtractVoices(db.DBStorage, key, req.PeerWxID, 300, 40*1024*1024); vErr == nil {
				out.Voices = voices
			}
		}
		return out, nil
	}
	return nil, ErrKeyNotFound
}
