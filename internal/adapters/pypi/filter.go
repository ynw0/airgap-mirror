package pypi

import "strings"

func wheelPlatformTag(filename string) (string, bool) {
	if !strings.HasSuffix(filename, ".whl") {
		return "", false
	}
	stem := strings.TrimSuffix(filename, ".whl")
	parts := strings.Split(stem, "-")
	if len(parts) < 5 {
		return "", false
	}
	tag := parts[len(parts)-1]
	if tag == "" {
		return "", false
	}
	return tag, true
}

func isSdist(filename string) bool {
	lower := strings.ToLower(filename)
	return strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.bz2")
}

func hasPlatform(cfg Config, tag string) bool {
	for _, p := range cfg.Platforms {
		if p == tag {
			return true
		}
	}
	return false
}

func fileWanted(cfg Config, filename string) bool {
	if len(cfg.Platforms) == 0 {
		return true
	}
	if plat, ok := wheelPlatformTag(filename); ok {
		if hasPlatform(cfg, plat) {
			return true
		}
		for _, seg := range strings.Split(plat, ".") {
			if hasPlatform(cfg, seg) {
				return true
			}
		}
		return false
	}
	return cfg.IncludeSdist && isSdist(filename)
}
