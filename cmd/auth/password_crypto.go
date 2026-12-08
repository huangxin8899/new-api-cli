package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"

	"github.com/huangxin8899/new-api-cli/internal/client"
)

// loginEncryptionKey 是 /api/user/login/encryption-key 的响应。
type loginEncryptionKey struct {
	Enabled   bool   `json:"enabled"`
	KID       string `json:"kid"`
	PublicKey string `json:"public_key"`
}

// fetchLoginEncryptionKey 询问站点是否要求加密密码，并拿到当前公钥。
func fetchLoginEncryptionKey(ctx context.Context, c *client.Client) (*loginEncryptionKey, error) {
	resp, err := c.Do(ctx, client.Request{
		Method: http.MethodGet,
		Path:   "/api/user/login/encryption-key",
		NoAuth: true,
	})
	if err != nil {
		return nil, err
	}
	var key loginEncryptionKey
	if err := resp.Decode(&key); err != nil {
		return nil, err
	}
	return &key, nil
}

// encryptPasswordV2 复刻服务端的 v2 密码信封：
//
//	v2.<base64(RSA-OAEP 包裹的 AES-256 key)>.<base64(12 字节 nonce)>.<base64(GCM 密文)>
//
// RSA-OAEP 使用 SHA-256，标签 "password-v2"；AES-GCM 的附加数据为
// "password-v2:<keyID>"。这与 common.DecryptPassword 一一对应。
func encryptPasswordV2(password, keyID, publicKeyPEM string) (string, error) {
	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return "", fmt.Errorf("站点公钥不是合法 PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("解析站点公钥失败: %w", err)
	}
	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return "", fmt.Errorf("站点公钥不是 RSA")
	}
	if keyID == "" {
		return "", fmt.Errorf("站点未返回密钥 ID")
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", fmt.Errorf("生成会话密钥失败: %w", err)
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, key, []byte("password-v2"))
	if err != nil {
		return "", fmt.Errorf("加密会话密钥失败: %w", err)
	}
	aesBlock, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("初始化 AES 失败: %w", err)
	}
	gcm, err := cipher.NewGCM(aesBlock)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 失败: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("生成 nonce 失败: %w", err)
	}
	ciphertext := gcm.Seal(nil, nonce, []byte(password), []byte("password-v2:"+keyID))

	return "v2." +
		base64.StdEncoding.EncodeToString(wrapped) + "." +
		base64.StdEncoding.EncodeToString(nonce) + "." +
		base64.StdEncoding.EncodeToString(ciphertext), nil
}
