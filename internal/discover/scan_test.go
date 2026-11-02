package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanClassifiesRepositoryLayouts(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "debin", "dists", "bookworm", "InRelease"), clearsign("Components: main contrib\nArchitectures: amd64 arm64\n"))
	mustWrite(t, filepath.Join(root, "debin", "dists", "bookworm", "main", "source", "Sources.gz"), "src")
	mustWrite(t, filepath.Join(root, "debin", "pool", "main", "maven-metadata.xml"), "not-a-repo")
	mustWrite(t, filepath.Join(root, "ubuntu", "dists", "jammy", "Release"), "Components: main universe\nArchitectures: amd64\n")
	mustWrite(t, filepath.Join(root, "Ubuntu-ppa", "owner", "myppa", "ubuntu", "dists", "jammy", "InRelease"), clearsign("Components: main\nArchitectures: amd64\n"))
	mustWrite(t, filepath.Join(root, "ros", "ubuntu", "dists", "noetic", "Release"), "Components: main\nArchitectures: amd64\n")
	mustWrite(t, filepath.Join(root, "maven2", "com", "example", "app", "maven-metadata.xml"), "<metadata/>")
	mustWrite(t, filepath.Join(root, "jenkins", "updates", "current", "update-center.json"), "{}")
	mustWrite(t, filepath.Join(root, "anaconda", "pkgs", "main", "linux-64", "repodata.json"), "{}")
	mustWrite(t, filepath.Join(root, "gradle", "distributions", "gradle-8.10-bin.zip"), "zip")
	mustWrite(t, filepath.Join(root, "notes", "readme.txt"), "x")

	got, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Truncated {
		t.Fatal("truncated")
	}
	apt := map[string]Candidate{}
	for _, item := range got.Creatable {
		if item.Kind == "apt" {
			apt[item.Name] = item
		}
	}
	bookworm := apt["debin bookworm"]
	if bookworm.Type != "apt" || bookworm.Provider != "apt-generic" || bookworm.ReleaseMode != "inrelease" || !bookworm.IncludeSource {
		t.Fatalf("bookworm = %+v", bookworm)
	}
	if len(bookworm.Architectures) != 2 || bookworm.Components[0] != "main" {
		t.Fatalf("bookworm fields = %+v", bookworm)
	}
	if apt["ubuntu jammy"].ReleaseMode != "detached" || apt["ubuntu jammy"].IncludeSource {
		t.Fatalf("jammy = %+v", apt["ubuntu jammy"])
	}
	if apt["ubuntu jammy"].Path != filepath.Join(root, "ubuntu") {
		t.Fatalf("jammy path = %s", apt["ubuntu jammy"].Path)
	}
	foundROS := false
	foundPPA := false
	foundMaven := false
	for _, item := range got.Creatable {
		if item.Suite == "noetic" && item.Path == filepath.Join(root, "ros", "ubuntu") {
			foundROS = true
		}
		if item.Suite == "jammy" && item.Path == filepath.Join(root, "Ubuntu-ppa", "owner", "myppa", "ubuntu") {
			foundPPA = true
		}
		if item.Kind == "maven" && item.Provider == "maven-generic" && item.Path == filepath.Join(root, "maven2") {
			foundMaven = true
		}
	}
	if !foundROS || !foundPPA || !foundMaven {
		t.Fatalf("creatable = %+v", got.Creatable)
	}
	found := map[string]Candidate{}
	for _, item := range got.Creatable {
		found[item.Kind] = item
	}
	if found["conda"].Type != "conda" || found["conda"].Provider != "conda" || len(found["conda"].Channels) != 1 || found["conda"].Channels[0] != "pkgs/main" {
		t.Fatalf("conda = %+v", found["conda"])
	}
	if found["gradle"].Type != "gradle" || found["jenkins"].Entry != "updates/current/update-center.json" {
		t.Fatalf("gradle=%+v jenkins=%+v", found["gradle"], found["jenkins"])
	}
	if len(got.Unsupported) != 0 {
		t.Fatalf("unsupported = %+v", got.Unsupported)
	}
	if len(got.Unrecognized) != 1 || got.Unrecognized[0].Path != filepath.Join(root, "notes") {
		t.Fatalf("unrecognized = %+v", got.Unrecognized)
	}
}

func TestScanRejectsRelativePath(t *testing.T) {
	if _, err := Scan("disk1"); err == nil {
		t.Fatal("relative path should fail")
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func clearsign(plain string) string {
	return "-----BEGIN PGP SIGNED MESSAGE-----\nHash: SHA256\n\n" + plain + "\n-----BEGIN PGP SIGNATURE-----\nAA==\n-----END PGP SIGNATURE-----\n"
}
