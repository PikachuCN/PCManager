package config

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

const (
	passwordSaltSize   = 16
	passwordHashSize   = 32
	passwordIterations = 100_000
)

// defaultPasswordSHA256 为 SHA-256("admin123")，不在源码和二进制中明文保存默认口令。
var defaultPasswordSHA256 = [32]byte{
	0x24, 0x0b, 0xe5, 0x18, 0xfa, 0xbd, 0x27, 0x24,
	0xdd, 0xb6, 0xf0, 0x4e, 0xeb, 0x1d, 0xa5, 0x96,
	0x74, 0x48, 0xd7, 0xe8, 0x31, 0xc0, 0x8c, 0x8f,
	0xa8, 0x22, 0x80, 0x9f, 0x74, 0xc7, 0x20, 0xa9,
}

// IsUsingDefaultPassword 判断当前配置是否仍使用内置默认口令回退。
func (c *AgentConfig) IsUsingDefaultPassword() bool {
	return strings.TrimSpace(c.PasswordHash) == "" || strings.TrimSpace(c.PasswordSalt) == ""
}

// VerifyPassword 使用固定时间比较验证本地 IT 运维工具箱管理口令。
func (c *AgentConfig) VerifyPassword(input string) bool {
	if c.IsUsingDefaultPassword() {
		sum := sha256.Sum256([]byte(input))
		return subtle.ConstantTimeCompare(sum[:], defaultPasswordSHA256[:]) == 1
	}
	salt, err := base64.StdEncoding.DecodeString(c.PasswordSalt)
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := base64.StdEncoding.DecodeString(c.PasswordHash)
	if err != nil || len(expected) == 0 {
		return false
	}
	actual := pbkdf2.Key([]byte(input), salt, passwordIterations, len(expected), sha256.New)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// SetPassword 使用随机盐 + PBKDF2-HMAC-SHA256 (100000轮) 生成并写入新口令哈希。
func (c *AgentConfig) SetPassword(newPassword string) error {
	if strings.TrimSpace(newPassword) == "" {
		return errors.New("新口令不能为空")
	}
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	hash := pbkdf2.Key([]byte(newPassword), salt, passwordIterations, passwordHashSize, sha256.New)
	c.PasswordSalt = base64.StdEncoding.EncodeToString(salt)
	c.PasswordHash = base64.StdEncoding.EncodeToString(hash)
	return nil
}
