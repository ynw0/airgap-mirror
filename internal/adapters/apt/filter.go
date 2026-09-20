package apt

import (
	"strings"
)

// indexWanted 只保留 config 声明的 component 与 binary-<arch>，以及显式打开的 source/Sources。
func indexWanted(cfg Config, p string) bool {
	base, isPkg, isSrc := baseIndexName(p)
	parts := strings.Split(base, "/")
	if isSrc {
		if !cfg.IncludeSource {
			return false
		}
		if len(parts) != 3 || parts[1] != "source" {
			return false
		}
		return hasToken(cfg.Components, parts[0])
	}
	if !isPkg {
		return false
	}
	if len(parts) != 3 {
		return false
	}
	arch, ok := strings.CutPrefix(parts[1], "binary-")
	if !ok || arch == "" {
		return false
	}
	return hasToken(cfg.Components, parts[0]) && hasToken(cfg.Architectures, arch)
}

func filterParseIndexes(cfg Config, entries []releaseEntry) []releaseEntry {
	picked := pickParseIndexes(entries)
	out := make([]releaseEntry, 0, len(picked))
	for _, e := range picked {
		if indexWanted(cfg, e.Path) {
			out = append(out, e)
		}
	}
	return out
}

func plannedIndexPaths(cfg Config) []string {
	out := make([]string, 0, len(cfg.Components)*len(cfg.Architectures)+len(cfg.Components))
	for _, comp := range cfg.Components {
		for _, arch := range cfg.Architectures {
			out = append(out, comp+"/binary-"+arch+"/Packages")
		}
		if cfg.IncludeSource {
			out = append(out, comp+"/source/Sources")
		}
	}
	return out
}
