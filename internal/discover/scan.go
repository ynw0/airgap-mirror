package discover

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

const (
	maxDepth         = 8
	maxHits          = 2000
	maxVisits        = 20000
	maxReleaseBytes  = 1 << 20
	mavenBranchDepth = 8
	mavenBranches    = 4
)

// Result 是一次目录扫描。creatable 可以建源，unsupported 只展示，unrecognized 是没有认出布局的顶层子目录。
type Result struct {
	Path         string      `json:"path"`
	Creatable    []Candidate `json:"creatable"`
	Unsupported  []Candidate `json:"unsupported"`
	Unrecognized []Candidate `json:"unrecognized"`
	Truncated    bool        `json:"truncated"`
}

// Candidate 是一个仓库根或其中一个 APT 套件。
type Candidate struct {
	Path          string   `json:"path"`
	Kind          string   `json:"kind"`
	Name          string   `json:"name"`
	Detail        string   `json:"detail,omitempty"`
	Type          string   `json:"type,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Suite         string   `json:"suite,omitempty"`
	ReleaseMode   string   `json:"releaseMode,omitempty"`
	Architectures []string `json:"architectures,omitempty"`
	Components    []string `json:"components,omitempty"`
	IncludeSource bool     `json:"includeSource"`
	Channels      []string `json:"channels,omitempty"`
	Entry         string   `json:"entry,omitempty"`
}

type budget struct {
	visits    int
	hits      int
	truncated bool
}

// Scan 读取 root。root 本身是仓库则直接返回；否则只展开其子目录。不跟随符号链接，不进入 pool。
func Scan(root string) (Result, error) {
	var out Result
	if !filepath.IsAbs(root) {
		return out, fmt.Errorf("目录必须是绝对路径: %w", domain.ErrInvalid)
	}
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil {
		return out, err
	}
	if !info.IsDir() {
		return out, fmt.Errorf("必须是目录: %w", domain.ErrInvalid)
	}
	out.Path = root
	var b budget
	if hits := classify(root, &b); len(hits) > 0 || b.truncated {
		out.Creatable, out.Unsupported = split(hits)
		out.Truncated = b.truncated
		return out, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		if b.truncated {
			break
		}
		if !entry.IsDir() || skipName(entry.Name()) {
			continue
		}
		child := filepath.Join(root, entry.Name())
		hits := walk(child, 0, &b)
		if len(hits) == 0 {
			out.Unrecognized = append(out.Unrecognized, Candidate{
				Path:   child,
				Kind:   "unknown",
				Name:   entry.Name(),
				Detail: "没有认出 APT、PyPI、Maven、Jenkins、Conda 或 Gradle 布局",
			})
			continue
		}
		creatable, unsupported := split(hits)
		out.Creatable = append(out.Creatable, creatable...)
		out.Unsupported = append(out.Unsupported, unsupported...)
	}
	out.Truncated = b.truncated
	return out, nil
}

func split(hits []Candidate) (creatable, unsupported []Candidate) {
	for _, hit := range hits {
		if hit.Type != "" {
			creatable = append(creatable, hit)
			continue
		}
		unsupported = append(unsupported, hit)
	}
	return creatable, unsupported
}

func walk(dir string, depth int, b *budget) []Candidate {
	if b.truncated || depth > maxDepth {
		return nil
	}
	if !visit(b) {
		return nil
	}
	if hits := classify(dir, b); len(hits) > 0 {
		return hits
	}
	entries, err := os.ReadDir(dir)
	if err != nil || b.truncated {
		return nil
	}
	var hits []Candidate
	for _, entry := range entries {
		if b.truncated {
			break
		}
		if !entry.IsDir() || skipName(entry.Name()) {
			continue
		}
		hits = append(hits, walk(filepath.Join(dir, entry.Name()), depth+1, b)...)
	}
	return hits
}

func visit(b *budget) bool {
	b.visits++
	if b.visits > maxVisits || b.hits >= maxHits {
		b.truncated = true
		return false
	}
	return true
}

func classify(dir string, b *budget) []Candidate {
	if hits, ok := classifyAPT(dir, b); ok {
		return hits
	}
	if isRealDir(filepath.Join(dir, "simple")) {
		b.hits++
		return []Candidate{{
			Path:     dir,
			Kind:     "pypi",
			Name:     filepath.Base(dir),
			Detail:   "Python 包目录，里面有 simple/。",
			Type:     "pypi",
			Provider: "pypi",
		}}
	}
	if entry := jenkinsEntry(dir); entry != "" {
		b.hits++
		return []Candidate{{
			Path:     dir,
			Kind:     "jenkins",
			Name:     filepath.Base(dir),
			Detail:   "Jenkins 插件更新目录，里面有 update-center.json。",
			Type:     "jenkins",
			Provider: "jenkins",
			Entry:    entry,
		}}
	}
	if gradleRepo(dir) {
		b.hits++
		return []Candidate{{
			Path:     dir,
			Kind:     "gradle",
			Name:     filepath.Base(dir),
			Detail:   "Gradle 安装包目录，里面有 gradle 的 zip。",
			Type:     "gradle",
			Provider: "gradle",
		}}
	}
	if condaRepo(dir) {
		b.hits++
		return []Candidate{{
			Path:     dir,
			Kind:     "conda",
			Name:     filepath.Base(dir),
			Detail:   "Conda 软件目录，里面有 repodata.json。",
			Type:     "conda",
			Provider: "conda",
			Channels: condaChannels(dir),
		}}
	}
	if mavenRepo(dir) {
		b.hits++
		return []Candidate{{
			Path:     dir,
			Kind:     "maven",
			Name:     filepath.Base(dir),
			Detail:   "Maven 包目录，里面有 maven-metadata.xml。",
			Type:     "maven",
			Provider: "maven-generic",
		}}
	}
	return nil
}

func classifyAPT(dir string, b *budget) ([]Candidate, bool) {
	dists := filepath.Join(dir, "dists")
	if !isRealDir(dists) {
		return nil, false
	}
	entries, err := os.ReadDir(dists)
	if err != nil {
		b.hits++
		return []Candidate{{Path: dir, Kind: "apt", Name: filepath.Base(dir), Detail: err.Error()}}, true
	}
	var hits []Candidate
	for _, entry := range entries {
		if b.hits >= maxHits {
			b.truncated = true
			break
		}
		if !entry.IsDir() || !validSuite(entry.Name()) {
			continue
		}
		hit, ok := readSuite(dir, entry.Name())
		if !ok {
			continue
		}
		hits = append(hits, hit)
		b.hits++
	}
	if len(hits) == 0 {
		b.hits++
		hits = append(hits, Candidate{Path: dir, Kind: "apt", Name: filepath.Base(dir), Detail: "dists 下没有 InRelease 或 Release"})
	}
	return hits, true
}

func readSuite(repo, suite string) (Candidate, bool) {
	base := filepath.Join(repo, "dists", suite)
	name := filepath.Base(repo) + " " + suite
	inRelease := filepath.Join(base, "InRelease")
	release := filepath.Join(base, "Release")
	var plain []byte
	var mode string
	var err error
	if isRealFile(inRelease) {
		mode = "inrelease"
		plain, err = readReleasePlain(inRelease, true)
	} else if isRealFile(release) {
		mode = "detached"
		plain, err = readReleasePlain(release, false)
	} else {
		return Candidate{}, false
	}
	if err != nil {
		return Candidate{Path: repo, Kind: "apt", Name: name, Suite: suite, Detail: err.Error()}, true
	}
	arch, comp := releaseFields(string(plain))
	if len(arch) == 0 || len(comp) == 0 {
		return Candidate{Path: repo, Kind: "apt", Name: name, Suite: suite, Detail: "Release 缺少 Architectures 或 Components"}, true
	}
	return Candidate{
		Path:          repo,
		Kind:          "apt",
		Name:          name,
		Detail:        mode,
		Type:          "apt",
		Provider:      "apt-generic",
		Suite:         suite,
		ReleaseMode:   mode,
		Architectures: arch,
		Components:    comp,
		IncludeSource: suiteHasSources(base, comp),
	}, true
}

func readReleasePlain(path string, clearsigned bool) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maxReleaseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxReleaseBytes {
		return nil, fmt.Errorf("%s 超过 %d 字节", filepath.Base(path), maxReleaseBytes)
	}
	if !clearsigned {
		return body, nil
	}
	plain, err := clearSignedBody(body)
	if err != nil {
		return nil, err
	}
	return plain, nil
}

func clearSignedBody(in []byte) ([]byte, error) {
	s := strings.ReplaceAll(string(in), "\r\n", "\n")
	if !strings.HasPrefix(s, "-----BEGIN PGP SIGNED MESSAGE-----\n") {
		return nil, fmt.Errorf("InRelease 不是 OpenPGP 明文签名")
	}
	start := strings.Index(s, "\n\n")
	if start < 0 {
		return nil, fmt.Errorf("InRelease 头不完整")
	}
	body := s[start+2:]
	end := strings.Index(body, "\n-----BEGIN PGP SIGNATURE-----")
	if end < 0 {
		return nil, fmt.Errorf("InRelease 缺少签名块")
	}
	lines := strings.Split(body[:end], "\n")
	for i := range lines {
		lines[i] = strings.TrimPrefix(lines[i], "- ")
	}
	return []byte(strings.Join(lines, "\n")), nil
}

func releaseFields(plain string) (arch, comp []string) {
	for _, line := range strings.Split(plain, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		switch {
		case strings.HasPrefix(line, "SHA256:"), strings.HasPrefix(line, "SHA1:"), strings.HasPrefix(line, "MD5Sum:"):
			return arch, comp
		case strings.HasPrefix(line, "Architectures:"):
			arch = strings.Fields(strings.TrimPrefix(line, "Architectures:"))
		case strings.HasPrefix(line, "Architecture:") && len(arch) == 0:
			arch = strings.Fields(strings.TrimPrefix(line, "Architecture:"))
		case strings.HasPrefix(line, "Components:"):
			comp = strings.Fields(strings.TrimPrefix(line, "Components:"))
		}
	}
	return arch, comp
}

func suiteHasSources(suiteDir string, components []string) bool {
	for _, component := range components {
		sourceDir := filepath.Join(suiteDir, component, "source")
		entries, err := os.ReadDir(sourceDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "Sources" || strings.HasPrefix(name, "Sources.") {
				return true
			}
		}
	}
	return false
}

func jenkinsEntry(dir string) string {
	for _, rel := range []string{
		"update-center.json",
		filepath.Join("updates", "update-center.json"),
		filepath.Join("updates", "current", "update-center.json"),
		"update-center.actual.json",
		filepath.Join("updates", "current", "update-center.actual.json"),
	} {
		if isRealFile(filepath.Join(dir, rel)) {
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

func gradleRepo(dir string) bool {
	if dirHasGradleZip(dir) {
		return true
	}
	return dirHasGradleZip(filepath.Join(dir, "distributions"))
}

func dirHasGradleZip(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if strings.HasSuffix(name, ".zip") && strings.Contains(name, "gradle") {
			return true
		}
	}
	return false
}

func condaChannels(root string) []string {
	var out []string
	if condaPlatform(root) {
		out = append(out, ".")
	}
	for _, parent := range []string{"pkgs", "cloud"} {
		entries, err := os.ReadDir(filepath.Join(root, parent))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			rel := parent + "/" + entry.Name()
			if condaPlatform(filepath.Join(root, rel)) {
				out = append(out, rel)
			}
		}
	}
	return out
}

func condaPlatform(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() && isRealFile(filepath.Join(dir, entry.Name(), "repodata.json")) {
			return true
		}
	}
	return false
}

func condaRepo(dir string) bool {
	for _, rel := range []string{
		"repodata.json",
		filepath.Join("pkgs", "main", "linux-64", "repodata.json"),
		filepath.Join("pkgs", "main", "noarch", "repodata.json"),
		filepath.Join("pkgs", "free", "linux-64", "repodata.json"),
		filepath.Join("cloud", "conda-forge", "linux-64", "repodata.json"),
	} {
		if isRealFile(filepath.Join(dir, rel)) {
			return true
		}
	}
	return false
}

func mavenRepo(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	followed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Name() == "maven-metadata.xml" {
			return true
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() || skipName(entry.Name()) {
			continue
		}
		if mavenBranch(filepath.Join(dir, entry.Name()), 1) {
			return true
		}
		followed++
		if followed >= mavenBranches {
			break
		}
	}
	return false
}

func mavenBranch(dir string, depth int) bool {
	if depth > mavenBranchDepth {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	var next string
	for _, entry := range entries {
		if !entry.IsDir() && entry.Name() == "maven-metadata.xml" {
			return true
		}
		if next == "" && entry.IsDir() && !skipName(entry.Name()) {
			next = entry.Name()
		}
	}
	if next == "" {
		return false
	}
	return mavenBranch(filepath.Join(dir, next), depth+1)
}

func validSuite(name string) bool {
	if name == "" || name == "." || strings.Contains(name, "..") {
		return false
	}
	return !strings.ContainsAny(name, "/\\ \t")
}

func skipName(name string) bool {
	switch name {
	case "pool", "packages", ".git", ".svn", ".airgap-staging":
		return true
	default:
		return strings.HasPrefix(name, ".")
	}
}

func isRealDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func isRealFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
