package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// loadOrCreateKey 读取或生成 32 字节主密钥。
func loadOrCreateKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(b) != 32 {
			return nil, errors.New("store: master.key 长度不是 32 字节")
		}
		return b, nil
	case errors.Is(err, os.ErrNotExist):
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("store: gen key: %w", err)
		}
		if err := writeFileAtomic(path, key, 0o600); err != nil {
			return nil, err
		}
		return key, nil
	default:
		return nil, fmt.Errorf("store: read key: %w", err)
	}
}

// newGCM 用主密钥构造 AES-GCM。
func (s *Store) newGCM() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, fmt.Errorf("store: aes: %w", err)
	}
	return cipher.NewGCM(block)
}

// sealCredential 加密凭据的 Secret 与 Device 字段。
func (s *Store) sealCredential(c *provider.Credential) (sealedCredential, error) {
	gcm, err := s.newGCM()
	if err != nil {
		return sealedCredential{}, err
	}
	plain, err := json.Marshal(map[string]any{
		"secret":  c.Secret,
		"device":  c.Device,
		"expires": c.ExpiresAt,
	})
	if err != nil {
		return sealedCredential{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return sealedCredential{}, err
	}
	return sealedCredential{Nonce: nonce, Data: gcm.Seal(nil, nonce, plain, nil)}, nil
}

// decryptCredential 解密并还原凭据。
func (s *Store) decryptCredential(sc *sealedCredential, p core.Platform, r core.Region, accountID string) (*provider.Credential, error) {
	if len(sc.Data) == 0 {
		return &provider.Credential{Platform: p, Region: r, AccountID: accountID, Secret: map[string]string{}}, nil
	}
	gcm, err := s.newGCM()
	if err != nil {
		return nil, err
	}
	if len(sc.Nonce) != gcm.NonceSize() {
		return nil, errors.New("store: nonce 长度不合法")
	}
	plain, err := gcm.Open(nil, sc.Nonce, sc.Data, nil)
	if err != nil {
		return nil, fmt.Errorf("store: decrypt: %w", err)
	}
	var m struct {
		Secret  map[string]string `json:"secret"`
		Device  map[string]string `json:"device"`
		Expires time.Time         `json:"expires"`
	}
	if err := json.Unmarshal(plain, &m); err != nil {
		return nil, err
	}
	cred := &provider.Credential{
		Platform:  p,
		Region:    r,
		AccountID: accountID,
		Secret:    m.Secret,
		Device:    m.Device,
		ExpiresAt: m.Expires,
	}
	return cred, nil
}

// writeFileAtomic 写临时文件后 rename 原子替换。
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
