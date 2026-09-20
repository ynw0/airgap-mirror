package pypi

import "testing"

func TestFileWantedExactPlatformTag(t *testing.T) {
	cfg := Config{Platforms: []string{"manylinux2014_x86_64"}, IncludeSdist: false}
	if !fileWanted(cfg, "pkg-1.0-cp311-cp311-manylinux2014_x86_64.whl") {
		t.Fatal("exact platform tag must match")
	}
	if !fileWanted(cfg, "pkg-1.0-cp311-cp311-manylinux2014_x86_64.manylinux_2_17_x86_64.whl") {
		t.Fatal("compound tag segment must match")
	}
	if fileWanted(cfg, "pkg-1.0-cp311-cp311-manylinux2014_aarch64.whl") {
		t.Fatal("other arch must be excluded")
	}
	if fileWanted(cfg, "pkg-1.0-py3-none-any.whl") {
		t.Fatal("any must not match unless listed")
	}
	if fileWanted(cfg, "pkg-1.0.tar.gz") {
		t.Fatal("sdist must be excluded when includeSdist is false")
	}
	cfg.IncludeSdist = true
	if !fileWanted(cfg, "pkg-1.0.tar.gz") {
		t.Fatal("sdist must match when includeSdist is true")
	}
	cfg.Platforms = []string{"any"}
	cfg.IncludeSdist = false
	if !fileWanted(cfg, "pkg-1.0-py3-none-any.whl") {
		t.Fatal("any wheel must match listed any")
	}
}

func TestSubsetCursorIncludesFilter(t *testing.T) {
	cfg := Config{Platforms: []string{"any"}, IncludeSdist: false}
	c := subsetCursor(12, cfg)
	if c.Kind != cursorKind {
		t.Fatalf("kind %s", c.Kind)
	}
	n, err := baseSerial(c, cfg)
	if err != nil || n != 12 {
		t.Fatalf("serial=%d err=%v", n, err)
	}
	cfg.IncludeSdist = true
	n, err = baseSerial(c, cfg)
	if err != nil || n != 0 {
		t.Fatalf("filter change must reset serial, got %d %v", n, err)
	}
}
