package wechat

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/crypto/pbkdf2"
)

// SQLCipher 4.x 标准分页加密参数（与微信 4.x 归档数据库保持一致）。
const (
	SQLCipherPageSize      = 4096
	SQLCipherSaltSize      = 16
	SQLCipherReserve       = 80 // 16B IV + 64B HMAC-SHA512
	SQLCipherIVSize        = 16
	SQLCipherHMACSize      = 64
	SQLCipherKeySize       = 32
	SQLCipherKDFIterations = 256_000
)

var sqliteHeaderMagic = [16]byte{'S', 'Q', 'L', 'i', 't', 'e', ' ', 'f', 'o', 'r', 'm', 'a', 't', ' ', '3', 0}

// DeriveSQLCipherKeys 使用 PBKDF2-HMAC-SHA512 (256000轮) 派生 32 字节加密密钥，
// 再以 salt ^ 0x3a 经 2 轮 PBKDF2-HMAC-SHA512 派生 32 字节 HMAC 校验密钥。
func DeriveSQLCipherKeys(passphrase, salt []byte) (encKey, macKey [SQLCipherKeySize]byte, err error) {
	if len(salt) != SQLCipherSaltSize {
		return encKey, macKey, fmt.Errorf("SQLCipher salt 长度必须为 %d 字节，实际 %d", SQLCipherSaltSize, len(salt))
	}
	if len(passphrase) == 0 {
		return encKey, macKey, errors.New("SQLCipher passphrase 不能为空")
	}
	derivedEnc := pbkdf2.Key(passphrase, salt, SQLCipherKDFIterations, SQLCipherKeySize, sha512.New)
	copy(encKey[:], derivedEnc)

	var macSalt [SQLCipherSaltSize]byte
	for i := 0; i < SQLCipherSaltSize; i++ {
		macSalt[i] = salt[i] ^ 0x3a
	}
	derivedMac := pbkdf2.Key(encKey[:], macSalt[:], 2, SQLCipherKeySize, sha512.New)
	copy(macKey[:], derivedMac)
	return encKey, macKey, nil
}

// VerifySQLCipherPage 校验单个 4096 字节页尾部的 64 字节 HMAC-SHA512。
func VerifySQLCipherPage(page []byte, macKey []byte, pageNumber uint32) bool {
	if len(page) != SQLCipherPageSize {
		return false
	}
	macOffset := SQLCipherPageSize - SQLCipherHMACSize
	start := 0
	if pageNumber == 1 {
		start = SQLCipherSaltSize
	}
	var pageNumLE [4]byte
	binary.LittleEndian.PutUint32(pageNumLE[:], pageNumber)

	mac := hmac.New(sha512.New, macKey)
	mac.Write(page[start:macOffset])
	mac.Write(pageNumLE[:])
	expected := mac.Sum(nil)
	return hmac.Equal(expected, page[macOffset:])
}

// VerifyPassphrasePage 仅使用数据库首页 4096 字节校验 32 字节密钥是否匹配（约 ~0.5s，零写盘）。
func VerifyPassphrasePage(firstPage []byte, passphrase []byte) bool {
	if len(firstPage) != SQLCipherPageSize || len(passphrase) != SQLCipherKeySize {
		return false
	}
	_, macKey, err := DeriveSQLCipherKeys(passphrase, firstPage[:SQLCipherSaltSize])
	if err != nil {
		return false
	}
	return VerifySQLCipherPage(firstPage, macKey[:], 1)
}

// VerifyPassphrase 以只读方式读取加密库首页并校验密钥是否有效。
func VerifyPassphrase(dbPath string, passphrase []byte) (bool, error) {
	f, err := os.Open(dbPath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var firstPage [SQLCipherPageSize]byte
	if _, err := io.ReadFull(f, firstPage[:]); err != nil {
		return false, nil
	}
	return VerifyPassphrasePage(firstPage[:], passphrase), nil
}

// DecryptSQLCipherDatabase 以纯 Go（零 CGO）将 SQLCipher-4 加密库只读解密到临时明文库 destination，
// 严格遵循只读原则，绝不修改 source 文件；忽略超出 SQLite 头声明逻辑页数的预分配尾页。
func DecryptSQLCipherDatabase(source, destination string, passphrase []byte) error {
	if len(passphrase) != SQLCipherKeySize {
		return fmt.Errorf("SQLCipher passphrase 必须为 %d 字节，实际 %d", SQLCipherKeySize, len(passphrase))
	}
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("打开加密数据库失败: %w", err)
	}
	defer in.Close()

	st, err := in.Stat()
	if err != nil {
		return err
	}
	size := st.Size()
	if size < SQLCipherPageSize || size%SQLCipherPageSize != 0 {
		return fmt.Errorf("数据库大小(%d)不符合 4096 字节分页对齐", size)
	}
	physicalPages := uint64(size / SQLCipherPageSize)

	var firstPage [SQLCipherPageSize]byte
	if _, err := io.ReadFull(in, firstPage[:]); err != nil {
		return fmt.Errorf("读取数据库首页失败: %w", err)
	}

	encKey, macKey, err := DeriveSQLCipherKeys(passphrase, firstPage[:SQLCipherSaltSize])
	if err != nil {
		return err
	}
	firstPlain, err := decryptPage(firstPage[:], encKey[:], macKey[:], 1)
	if err != nil {
		return err
	}
	logicalPages, err := parseLogicalPageCount(firstPlain[:], physicalPages)
	if err != nil {
		return err
	}

	out, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("创建临时明文数据库失败: %w", err)
	}
	defer out.Close()

	if _, err := out.Write(firstPlain[:]); err != nil {
		return err
	}

	var encrypted [SQLCipherPageSize]byte
	var zeroPage [SQLCipherPageSize]byte
	for idx := uint64(1); idx < logicalPages; idx++ {
		if _, err := io.ReadFull(in, encrypted[:]); err != nil {
			return fmt.Errorf("读取第 %d 页失败: %w", idx+1, err)
		}
		if bytes.Equal(encrypted[:], zeroPage[:]) {
			if _, err := out.Write(zeroPage[:]); err != nil {
				return err
			}
			continue
		}
		plain, err := decryptPage(encrypted[:], encKey[:], macKey[:], uint32(idx+1))
		if err != nil {
			return err
		}
		if _, err := out.Write(plain[:]); err != nil {
			return err
		}
	}
	return nil
}

func decryptPage(encrypted, key, macKey []byte, pageNumber uint32) ([SQLCipherPageSize]byte, error) {
	var plain [SQLCipherPageSize]byte
	if !VerifySQLCipherPage(encrypted, macKey, pageNumber) {
		return plain, fmt.Errorf("第 %d 页 HMAC-SHA512 校验失败", pageNumber)
	}
	prefix := 0
	if pageNumber == 1 {
		prefix = SQLCipherSaltSize
	}
	cipherEnd := SQLCipherPageSize - SQLCipherReserve
	iv := encrypted[cipherEnd : cipherEnd+SQLCipherIVSize]

	block, err := aes.NewCipher(key)
	if err != nil {
		return plain, err
	}
	body := make([]byte, cipherEnd-prefix)
	copy(body, encrypted[prefix:cipherEnd])
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(body, body)

	if pageNumber == 1 {
		copy(plain[:SQLCipherSaltSize], sqliteHeaderMagic[:])
	}
	copy(plain[prefix:cipherEnd], body)
	// 保留 SQLite 头部第 20 字节的预留区长度（SQLCipher-4 通常为 80），
	// 确保只读 B-Tree 解析器按真实 usableSize = pageSize - reserved 精准拼接超长溢出页链。
	return plain, nil
}

func parseLogicalPageCount(firstPlain []byte, physicalPages uint64) (uint64, error) {
	declared := uint64(binary.BigEndian.Uint32(firstPlain[28:32]))
	if declared == 0 {
		// 部分极小空库或未写满头部的 SQLite 库在偏移 28..32 可能为 0，此时回退为物理页数
		return physicalPages, nil
	}
	if declared > physicalPages {
		return 0, fmt.Errorf("SQLite 逻辑页数无效：声明 %d > 物理 %d", declared, physicalPages)
	}
	return declared, nil
}

// EncryptSQLCipherDatabase 将标准 4096 页大小明文 SQLite 数据库按 SQLCipher-4 格式加密（用于单测黄金样本闭环验证）。
func EncryptSQLCipherDatabase(plainSQLite []byte, passphrase, salt []byte) ([]byte, error) {
	if len(passphrase) != SQLCipherKeySize {
		return nil, fmt.Errorf("passphrase 必须为 %d 字节", SQLCipherKeySize)
	}
	if len(salt) != SQLCipherSaltSize {
		return nil, fmt.Errorf("salt 必须为 %d 字节", SQLCipherSaltSize)
	}
	if len(plainSQLite) < SQLCipherPageSize || len(plainSQLite)%SQLCipherPageSize != 0 {
		return nil, fmt.Errorf("明文 SQLite 大小(%d)必须为 4096 整数倍", len(plainSQLite))
	}
	encKey, macKey, err := DeriveSQLCipherKeys(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(encKey[:])
	if err != nil {
		return nil, err
	}

	pageCount := len(plainSQLite) / SQLCipherPageSize
	out := make([]byte, len(plainSQLite))
	cipherEnd := SQLCipherPageSize - SQLCipherReserve
	macOffset := SQLCipherPageSize - SQLCipherHMACSize

	for i := 0; i < pageCount; i++ {
		pageNum := uint32(i + 1)
		src := plainSQLite[i*SQLCipherPageSize : (i+1)*SQLCipherPageSize]
		dst := out[i*SQLCipherPageSize : (i+1)*SQLCipherPageSize]

		prefix := 0
		if pageNum == 1 {
			prefix = SQLCipherSaltSize
			copy(dst[:SQLCipherSaltSize], salt)
		}

		// SQLCipher 页末尾预留 80 字节（IV+HMAC），明文主体不得覆盖该保留区
		iv := dst[cipherEnd : cipherEnd+SQLCipherIVSize]
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		plainBody := make([]byte, cipherEnd-prefix)
		copy(plainBody, src[prefix:cipherEnd])
		if pageNum == 1 {
			// 在 SQLite 首页偏移 28..32 写入逻辑页数（若原文件为 0）
			if binary.BigEndian.Uint32(src[28:32]) == 0 {
				binary.BigEndian.PutUint32(plainBody[28-prefix:32-prefix], uint32(pageCount))
			}
		}
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(dst[prefix:cipherEnd], plainBody)

		var numLE [4]byte
		binary.LittleEndian.PutUint32(numLE[:], pageNum)
		mac := hmac.New(sha512.New, macKey[:])
		mac.Write(dst[prefix:macOffset])
		mac.Write(numLE[:])
		copy(dst[macOffset:], mac.Sum(nil))
	}
	return out, nil
}

// RemovePlaintextDatabase 彻底清理临时明文数据库及其 WAL/SHM 伴生文件。
func RemovePlaintextDatabase(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
	_ = os.Remove(path + "-wal")
	_ = os.Remove(path + "-shm")
}
