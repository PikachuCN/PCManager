package wechat

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

var zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}

// SplitLocalType 将微信 4.x message_N.db 的 64 位 local_type 拆解为低 32 位基础消息类型与高 32 位应用子类型。
func SplitLocalType(rawType int64) (baseType uint32, appSubType uint32) {
	u := uint64(rawType)
	return uint32(u & 0xFFFFFFFF), uint32(u >> 32)
}

// BuildMessageContent 根据基础类型、应用子类型及原始正文（纯文本或 zstd 压缩 XML 字节）生成统一可读摘要。
func BuildMessageContent(baseType, appSub uint32, raw []byte, isBlob bool) string {
	switch baseType {
	case 1:
		return string(raw)
	case 3:
		return "[图片]"
	case 34:
		return "[语音]"
	case 43:
		return "[视频]"
	case 47:
		return "[表情]"
	case 50:
		return "[音视频通话]"
	case 10000:
		return "[系统] " + strings.TrimSpace(stripSenderPrefix(string(raw)))
	}

	xmlStr, ok := decodeMessageXML(raw, isBlob)
	if !ok {
		return fmt.Sprintf("[类型%d]", baseType)
	}
	switch baseType {
	case 48:
		return parseLocationXML(xmlStr)
	case 49:
		return parseAppXML(xmlStr, appSub)
	default:
		return fmt.Sprintf("[类型%d]", baseType)
	}
}

func decodeMessageXML(raw []byte, isBlob bool) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	data := raw
	if isBlob || bytes.HasPrefix(raw, zstdMagic) {
		if bytes.HasPrefix(raw, zstdMagic) {
			dec, err := zstd.NewReader(nil)
			if err != nil {
				return "", false
			}
			defer dec.Close()
			plain, err := dec.DecodeAll(raw, nil)
			if err != nil {
				return "", false
			}
			data = plain
		}
	}
	text := string(data)
	if idx := strings.IndexByte(text, '<'); idx >= 0 {
		text = text[idx:]
	}
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	return text, true
}

func stripSenderPrefix(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx > 0 && idx < 60 && strings.Contains(s[:idx], ":") {
		return s[idx+1:]
	}
	return s
}

func parseLocationXML(xmlStr string) string {
	poi := extractXMLAttr(xmlStr, "poiname")
	label := extractXMLAttr(xmlStr, "label")
	switch {
	case poi != "" && label != "":
		return fmt.Sprintf("[位置] %s（%s）", poi, label)
	case poi != "":
		return fmt.Sprintf("[位置] %s", poi)
	case label != "":
		return fmt.Sprintf("[位置] %s", label)
	default:
		return "[位置]"
	}
}

func parseAppXML(xmlStr string, appSub uint32) string {
	title := extractXMLTag(xmlStr, "title")
	sub := appSub
	if sub == 0 {
		if parsed, err := strconv.ParseUint(extractXMLTag(xmlStr, "type"), 10, 32); err == nil {
			sub = uint32(parsed)
		}
	}
	switch sub {
	case 2000:
		fee := extractXMLTag(xmlStr, "feedesc")
		memo := extractXMLTag(xmlStr, "pay_memo")
		parts := make([]string, 0, 2)
		if fee != "" {
			parts = append(parts, fee)
		}
		if memo != "" {
			parts = append(parts, memo)
		}
		if len(parts) == 0 {
			return "[转账]"
		}
		return "[转账] " + strings.Join(parts, " ")
	case 2001:
		return labeledSummary("红包", title)
	case 5:
		return labeledSummary("链接", title)
	case 6:
		return labeledSummary("文件", title)
	case 19:
		return labeledSummary("聊天记录", title)
	case 33, 36:
		return labeledSummary("小程序", title)
	case 51:
		return labeledSummary("视频号", title)
	case 57:
		if title == "" {
			return "[引用消息]"
		}
		return title
	default:
		if title != "" {
			return "[链接] " + title
		}
		if sub > 0 {
			return fmt.Sprintf("[应用消息:%d]", sub)
		}
		return "[应用消息]"
	}
}

func labeledSummary(label, title string) string {
	if title == "" {
		return "[" + label + "]"
	}
	return fmt.Sprintf("[%s] %s", label, title)
}

func extractXMLTag(xmlStr, tag string) string {
	pat := fmt.Sprintf(`(?s)<%s>(?:<!\[CDATA\[(.*?)\]\]>|(.*?))</%s>`, regexp.QuoteMeta(tag), regexp.QuoteMeta(tag))
	re, err := regexp.Compile(pat)
	if err != nil {
		return ""
	}
	m := re.FindStringSubmatch(xmlStr)
	if len(m) < 3 {
		return ""
	}
	raw := m[1]
	if raw == "" {
		raw = m[2]
	}
	return strings.TrimSpace(html.UnescapeString(raw))
}

func extractXMLAttr(xmlStr, attr string) string {
	pat := fmt.Sprintf(`\b%s\s*=\s*"([^"]*)"`, regexp.QuoteMeta(attr))
	re, err := regexp.Compile(pat)
	if err != nil {
		return ""
	}
	m := re.FindStringSubmatch(xmlStr)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(m[1]))
}
