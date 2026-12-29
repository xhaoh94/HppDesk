//go:build android

package remote

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// 安卓控制端保存远端系统密码时使用应用私有目录中的本机密钥做 AES-GCM。
// 应用沙箱本身限制其它进程读取，这里再加一层，避免设置导出文件中出现明文。
func androidSecretKey(create bool) ([]byte, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, "hppet", "remote")
	name := filepath.Join(dir, "device-login.key")
	if create {
		if err = os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); e == nil {
			key := make([]byte, 32)
			if _, e = io.ReadFull(rand.Reader, key); e != nil {
				_ = f.Close()
				_ = os.Remove(name)
				clear(key)
				return nil, e
			}
			_, e = f.Write(key)
			closeErr := f.Close()
			if e != nil || closeErr != nil {
				_ = os.Remove(name)
				clear(key)
				return nil, errors.Join(e, closeErr)
			}
			return key, nil
		} else if !errors.Is(e, os.ErrExist) {
			return nil, e
		}
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if len(data) != 32 {
		clear(data)
		return nil, errors.New("本机凭据密钥无效")
	}
	return data, nil
}

func protectSystem(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 8192 {
		return nil, errors.New("无效的本地凭据")
	}
	key, err := androidSecretKey(encrypt)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	label := []byte("hppet/remote/device-login/v1")
	if encrypt {
		return seal.Seal(nil, nil, data, label), nil
	}
	return seal.Open(nil, nil, data, label)
}
