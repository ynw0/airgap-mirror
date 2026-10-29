package apt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/openpgp"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

const maxResignRelease = 64 << 20

// ResignItem 是一个套件的就地重签结果。包文件和 Release 正文不动，只替换 InRelease。
type ResignItem struct {
	Suite string `json:"suite"`
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

// ResignRepository 用本机私钥为 root/dists 下每个已有套件重新签名。
func ResignRepository(root, keyFile string) ([]ResignItem, error) {
	if strings.TrimSpace(keyFile) == "" {
		keyFile = "/etc/airgap-mirror/apt.key"
	}
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("目录必须是绝对路径: %w", domain.ErrInvalid)
	}
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("必须是目录: %w", domain.ErrInvalid)
	}
	entity, err := loadSigningEntity(keyFile)
	if err != nil {
		return nil, err
	}
	dists := filepath.Join(root, "dists")
	entries, err := os.ReadDir(dists)
	if err != nil {
		return nil, fmt.Errorf("没有 dists 目录，不能重签: %w", domain.ErrInvalid)
	}
	var items []ResignItem
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		suite := entry.Name()
		if suite == "" || strings.Contains(suite, "..") || strings.ContainsAny(suite, "/\\ \t") {
			continue
		}
		item := ResignItem{Suite: suite, Path: filepath.Join(dists, suite, "InRelease")}
		if err = resignSuite(entity, filepath.Join(dists, suite)); err != nil {
			item.Error = err.Error()
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("dists 下没有套件: %w", domain.ErrInvalid)
	}
	return items, nil
}

func resignSuite(entity *openpgp.Entity, suiteDir string) error {
	body, err := os.ReadFile(filepath.Join(suiteDir, "Release"))
	if err != nil {
		return fmt.Errorf("读取 Release 失败: %w", err)
	}
	if len(body) == 0 || len(body) > maxResignRelease {
		return fmt.Errorf("Release 大小无效")
	}
	signed, err := clearSignRelease(entity, body)
	if err != nil {
		return err
	}
	tmp := filepath.Join(suiteDir, "InRelease.airgap-new")
	if err = os.WriteFile(tmp, signed, 0644); err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, filepath.Join(suiteDir, "InRelease")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
