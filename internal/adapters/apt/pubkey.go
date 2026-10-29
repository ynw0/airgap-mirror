package apt

import (
	"bytes"
	"fmt"
	"os"

	"golang.org/x/crypto/openpgp"
	"golang.org/x/crypto/openpgp/armor"
)

// ExportArmoredPublicKey 从签名私钥导出可发给客户端的公钥，输出里不含私钥。
func ExportArmoredPublicKey(keyFile string) ([]byte, error) {
	entity, err := loadSigningEntity(keyFile)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		return nil, err
	}
	if err = entity.Serialize(w); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	if err = validatePublicArmor(buf.Bytes()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PublishedPublicKey 读取已发布的公钥；没有公钥文件时从本机签名私钥导出公钥。
func PublishedPublicKey() ([]byte, error) {
	for _, path := range []string{"/etc/airgap-mirror/apt.pub", "/usr/share/airgap-mirror/apt.asc"} {
		body, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if err = validatePublicArmor(body); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return body, nil
	}
	return ExportArmoredPublicKey("/etc/airgap-mirror/apt.key")
}

func validatePublicArmor(body []byte) error {
	if bytes.Contains(body, []byte("PRIVATE KEY")) {
		return fmt.Errorf("公钥文件里出现了私钥")
	}
	if !bytes.Contains(body, []byte("BEGIN PGP PUBLIC KEY BLOCK")) {
		return fmt.Errorf("不是 OpenPGP 公钥")
	}
	return nil
}
