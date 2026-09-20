package apt

import "testing"

func TestIndexWantedFiltersArchComponentAndSource(t *testing.T) {
	cfg := Config{
		Architectures: []string{"amd64"},
		Components:    []string{"main"},
		IncludeSource: false,
	}
	if !indexWanted(cfg, "main/binary-amd64/Packages.xz") {
		t.Fatal("amd64 main Packages must match")
	}
	if indexWanted(cfg, "main/binary-arm64/Packages.xz") {
		t.Fatal("arm64 must be excluded")
	}
	if indexWanted(cfg, "contrib/binary-amd64/Packages") {
		t.Fatal("contrib must be excluded")
	}
	if indexWanted(cfg, "main/source/Sources.xz") {
		t.Fatal("Sources must be excluded when includeSource is false")
	}
	if indexWanted(cfg, "main/debian-installer/binary-amd64/Packages.xz") {
		t.Fatal("debian-installer must be excluded")
	}
	cfg.IncludeSource = true
	if !indexWanted(cfg, "main/source/Sources.gz") {
		t.Fatal("Sources must match when includeSource is true")
	}
}

func TestFilterParseIndexesPicksBestCompression(t *testing.T) {
	cfg := Config{Architectures: []string{"amd64"}, Components: []string{"main"}}
	got := filterParseIndexes(cfg, []releaseEntry{
		{Path: "main/binary-amd64/Packages.gz", SHA256: "a"},
		{Path: "main/binary-amd64/Packages.xz", SHA256: "b"},
		{Path: "main/binary-arm64/Packages.xz", SHA256: "c"},
	})
	if len(got) != 1 || got[0].Path != "main/binary-amd64/Packages.xz" {
		t.Fatalf("expected xz amd64 index, got %+v", got)
	}
}
