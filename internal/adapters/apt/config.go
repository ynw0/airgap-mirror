package apt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

const cursorKind = "apt-subset-v1"

// Config 为 APT 源合同。全部字段必填，省略不等于全量。
type Config struct {
	Suite          string
	ReleaseMode    string
	GCOwnsPool     bool
	Architectures  []string
	Components     []string
	IncludeSource  bool
	SigningKeyFile string
}

type rawConfig struct {
	Suite          string          `json:"suite"`
	ReleaseMode    string          `json:"releaseMode"`
	GCOwnsPool     json.RawMessage `json:"gcOwnsPool"`
	Architectures  []string        `json:"architectures"`
	Components     []string        `json:"components"`
	IncludeSource  json.RawMessage `json:"includeSource"`
	SigningKeyFile string          `json:"signingKeyFile"`
}

func parseConfig(source domain.Source) (Config, error) {
	var cfg Config
	if len(source.ConfigJSON) == 0 {
		return cfg, fmt.Errorf("apt config is required: %w", domain.ErrInvalid)
	}
	var raw rawConfig
	if err := json.Unmarshal(source.ConfigJSON, &raw); err != nil {
		return cfg, fmt.Errorf("decode apt config: %w", err)
	}
	cfg.Suite = strings.Trim(raw.Suite, "/")
	if cfg.Suite == "" || strings.Contains(cfg.Suite, "..") {
		return cfg, fmt.Errorf("suite is required and must be a relative suite name: %w", domain.ErrInvalid)
	}
	if raw.ReleaseMode != "inrelease" && raw.ReleaseMode != "detached" {
		return cfg, fmt.Errorf("releaseMode must be inrelease or detached: %w", domain.ErrInvalid)
	}
	cfg.ReleaseMode = raw.ReleaseMode
	owns, err := requiredBool(raw.GCOwnsPool, "gcOwnsPool")
	if err != nil {
		return cfg, err
	}
	cfg.GCOwnsPool = owns
	cfg.Architectures, err = normalizeTokenList(raw.Architectures, "architectures")
	if err != nil {
		return cfg, err
	}
	cfg.Components, err = normalizeTokenList(raw.Components, "components")
	if err != nil {
		return cfg, err
	}
	inc, err := requiredBool(raw.IncludeSource, "includeSource")
	if err != nil {
		return cfg, err
	}
	cfg.IncludeSource = inc
	key := strings.TrimSpace(raw.SigningKeyFile)
	if err = signingKeyPathSyntax(key); err != nil {
		return cfg, err
	}
	cfg.SigningKeyFile = key
	return cfg, nil
}

func requiredBool(raw json.RawMessage, field string) (bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(raw) == "null" {
		return false, fmt.Errorf("%s is required: %w", field, domain.ErrInvalid)
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", field, domain.ErrInvalid)
	}
	return v, nil
}

func normalizeTokenList(vals []string, field string) ([]string, error) {
	if len(vals) == 0 {
		return nil, fmt.Errorf("%s must be a non-empty array: %w", field, domain.ErrInvalid)
	}
	out := make([]string, 0, len(vals))
	seen := map[string]struct{}{}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, fmt.Errorf("%s entries must be non-empty: %w", field, domain.ErrInvalid)
		}
		if strings.Contains(v, "..") || strings.ContainsAny(v, "/\\ \t") {
			return nil, fmt.Errorf("%s entry %q is invalid: %w", field, v, domain.ErrInvalid)
		}
		if _, ok := seen[v]; ok {
			return nil, fmt.Errorf("%s has duplicate %q: %w", field, v, domain.ErrInvalid)
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, nil
}

func signingKeyPathSyntax(p string) error {
	if p == "" {
		return fmt.Errorf("signingKeyFile is required: %w", domain.ErrInvalid)
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("signingKeyFile must not contain ..: %w", domain.ErrInvalid)
	}
	unix := strings.HasPrefix(p, "/")
	win := len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
	unc := strings.HasPrefix(p, `\\`)
	if !unix && !win && !unc {
		return fmt.Errorf("signingKeyFile must be an absolute path: %w", domain.ErrInvalid)
	}
	return nil
}

func hasToken(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func canonicalFilter(cfg Config) []byte {
	arch := append([]string(nil), cfg.Architectures...)
	comps := append([]string(nil), cfg.Components...)
	sort.Strings(arch)
	sort.Strings(comps)
	b, err := json.Marshal(struct {
		Architectures []string `json:"architectures"`
		Components    []string `json:"components"`
		IncludeSource bool     `json:"includeSource"`
		Suite         string   `json:"suite"`
	}{arch, comps, cfg.IncludeSource, cfg.Suite})
	if err != nil {
		return nil
	}
	return b
}

func subsetCursorValue(upstreamSHA string, cfg Config) string {
	h := sha256.New()
	_, _ = h.Write([]byte(upstreamSHA))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(canonicalFilter(cfg))
	return hex.EncodeToString(h.Sum(nil))
}
