package pypi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

const cursorKind = "pypi-subset-v1"

// Config 为空时同步全部文件。设置平台筛选时同时指定是否包含源码包。
type Config struct {
	Platforms    []string
	IncludeSdist bool
}

type rawConfig struct {
	Platforms    []string        `json:"platforms"`
	IncludeSdist json.RawMessage `json:"includeSdist"`
}

func parseConfig(source domain.Source) (Config, error) {
	var cfg Config
	if len(source.ConfigJSON) == 0 {
		return cfg, nil
	}
	var raw rawConfig
	if err := json.Unmarshal(source.ConfigJSON, &raw); err != nil {
		return cfg, fmt.Errorf("解析 PyPI 配置失败: %w", err)
	}
	if raw.Platforms == nil && len(raw.IncludeSdist) == 0 {
		return cfg, nil
	}
	plats, err := normalizePlatforms(raw.Platforms)
	if err != nil {
		return cfg, err
	}
	cfg.Platforms = plats
	inc, err := requiredBool(raw.IncludeSdist, "includeSdist")
	if err != nil {
		return cfg, err
	}
	cfg.IncludeSdist = inc
	return cfg, nil
}

func requiredBool(raw json.RawMessage, field string) (bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(raw) == "null" {
		return false, fmt.Errorf("%s 必须填写: %w", field, domain.ErrInvalid)
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("%s 必须是布尔值: %w", field, domain.ErrInvalid)
	}
	return v, nil
}

func normalizePlatforms(vals []string) ([]string, error) {
	if len(vals) == 0 {
		return nil, fmt.Errorf("platforms 必须是非空数组: %w", domain.ErrInvalid)
	}
	out := make([]string, 0, len(vals))
	seen := map[string]struct{}{}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, fmt.Errorf("platforms 不能包含空项: %w", domain.ErrInvalid)
		}
		if strings.Contains(v, "..") || strings.ContainsAny(v, "/\\ \t") {
			return nil, fmt.Errorf("platforms 的 %q 无效: %w", v, domain.ErrInvalid)
		}
		if _, ok := seen[v]; ok {
			return nil, fmt.Errorf("platforms 含重复项 %q: %w", v, domain.ErrInvalid)
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, nil
}

func canonicalFilter(cfg Config) []byte {
	plats := append([]string(nil), cfg.Platforms...)
	sort.Strings(plats)
	b, err := json.Marshal(struct {
		Platforms    []string `json:"platforms"`
		IncludeSdist bool     `json:"includeSdist"`
	}{plats, cfg.IncludeSdist})
	if err != nil {
		return nil
	}
	return b
}

func filterDigest(cfg Config) string {
	sum := sha256.Sum256(canonicalFilter(cfg))
	return hex.EncodeToString(sum[:])
}

func subsetCursor(serial int64, cfg Config) domain.Cursor {
	if len(cfg.Platforms) == 0 {
		return domain.Cursor{Kind: "pypi-serial", Value: strconv.FormatInt(serial, 10)}
	}
	return domain.Cursor{Kind: cursorKind, Value: strconv.FormatInt(serial, 10) + ":" + filterDigest(cfg)}
}

func baseSerial(c domain.Cursor, cfg Config) (int64, error) {
	if c.Empty() {
		return 0, nil
	}
	if c.Kind == "pypi-serial" {
		n, err := strconv.ParseInt(c.Value, 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid PyPI base serial %q: %w", c.Value, domain.ErrInvalid)
		}
		if len(cfg.Platforms) != 0 {
			return 0, nil
		}
		return n, nil
	}
	if c.Kind != cursorKind {
		return 0, fmt.Errorf("invalid PyPI cursor kind %s: %w", c.Kind, domain.ErrInvalid)
	}
	serialText, digest, ok := strings.Cut(c.Value, ":")
	if !ok || serialText == "" || digest == "" {
		return 0, fmt.Errorf("invalid PyPI subset cursor %q: %w", c.Value, domain.ErrInvalid)
	}
	n, err := strconv.ParseInt(serialText, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid PyPI base serial %q: %w", serialText, domain.ErrInvalid)
	}
	if digest != filterDigest(cfg) {
		return 0, nil
	}
	return n, nil
}
