package apt

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

func validAPTJSON(t *testing.T, raw string) json.RawMessage {
	t.Helper()
	if !json.Valid([]byte(raw)) {
		t.Fatalf("invalid JSON fixture: %s", raw)
	}
	return json.RawMessage(raw)
}

func TestValidateConfigRequiresSuiteAndReleaseMode(t *testing.T) {
	a := New(nil)
	src := domain.Source{
		Type: domain.SourceAPT, Provider: Provider,
		UpstreamURL: "https://deb.debian.org/debian", PublicURL: "https://repo.internal/apt",
		ConfigJSON: validAPTJSON(t, `{"suite":"","releaseMode":"inrelease","gcOwnsPool":false,"architectures":["amd64"],"components":["main"],"includeSource":false,"signingKeyFile":"/etc/airgap-mirror/apt.key"}`),
	}
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("empty suite should be invalid, got %v", err)
	}
	src.ConfigJSON = validAPTJSON(t, `{"suite":"bookworm","releaseMode":"unsigned","gcOwnsPool":false,"architectures":["amd64"],"components":["main"],"includeSource":false,"signingKeyFile":"/etc/airgap-mirror/apt.key"}`)
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown releaseMode should be invalid, got %v", err)
	}
}

func TestValidateConfigRequiresSubsetFields(t *testing.T) {
	a := New(nil)
	src := domain.Source{
		Type: domain.SourceAPT, Provider: Provider,
		UpstreamURL: "https://deb.debian.org/debian", PublicURL: "https://repo.internal/apt",
		ConfigJSON: json.RawMessage(`{"suite":"bookworm","releaseMode":"inrelease"}`),
	}
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("omitted filter fields must be invalid, got %v", err)
	}
	src.ConfigJSON = validAPTJSON(t, `{"suite":"bookworm","releaseMode":"inrelease","gcOwnsPool":false,"architectures":["amd64"],"components":["main"],"includeSource":false,"signingKeyFile":"/etc/airgap-mirror/apt.key"}`)
	if err := a.ValidateConfig(context.Background(), src); err != nil {
		t.Fatal(err)
	}
}

func TestManagedPathsPoolRequiresOptIn(t *testing.T) {
	a := New(nil)
	src := domain.Source{
		Type: domain.SourceAPT, Provider: Provider,
		UpstreamURL: "https://deb.debian.org/debian", PublicURL: "https://repo.internal/apt",
		ConfigJSON: validAPTJSON(t, `{"suite":"bookworm","releaseMode":"inrelease","gcOwnsPool":false,"architectures":["amd64"],"components":["main"],"includeSource":false,"signingKeyFile":"/etc/airgap-mirror/apt.key"}`),
	}
	matcher, err := a.ManagedPaths(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	owned, err := matcher("dists/bookworm/InRelease")
	if err != nil || !owned {
		t.Fatalf("dists must be owned: %v %v", owned, err)
	}
	owned, err = matcher("pool/main/a.deb")
	if err != nil || owned {
		t.Fatalf("pool must not be owned by default: %v %v", owned, err)
	}
	src.ConfigJSON = validAPTJSON(t, `{"suite":"bookworm","releaseMode":"inrelease","gcOwnsPool":true,"architectures":["amd64"],"components":["main"],"includeSource":false,"signingKeyFile":"/etc/airgap-mirror/apt.key"}`)
	matcher, err = a.ManagedPaths(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	owned, err = matcher("pool/main/a.deb")
	if err != nil || !owned {
		t.Fatalf("gcOwnsPool should own pool: %v %v", owned, err)
	}
}
