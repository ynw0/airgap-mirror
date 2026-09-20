package pypi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

func TestValidateConfigRequiresAbsoluteHTTP(t *testing.T) {
	a := New(nil)
	src := domain.Source{Type: domain.SourcePyPI, Provider: Provider, UpstreamURL: "https://pypi.org/simple", PublicURL: "repo.internal/pypi", ConfigJSON: json.RawMessage(`{"platforms":["any"],"includeSdist":false}`)}
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("publicUrl without scheme must be invalid, got %v", err)
	}
	src.PublicURL = "https://repo.internal/pypi/simple"
	if err := a.ValidateConfig(context.Background(), src); err != nil {
		t.Fatal(err)
	}
}

func TestValidateConfigRequiresPlatformsAndIncludeSdist(t *testing.T) {
	a := New(nil)
	src := domain.Source{Type: domain.SourcePyPI, Provider: Provider, UpstreamURL: "https://pypi.org/simple", PublicURL: "https://repo.internal/pypi/simple", ConfigJSON: json.RawMessage(`{}`)}
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("empty pypi config must be invalid, got %v", err)
	}
	src.ConfigJSON = json.RawMessage(`{"platforms":["manylinux2014_x86_64"]}`)
	if err := a.ValidateConfig(context.Background(), src); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("omitted includeSdist must be invalid, got %v", err)
	}
}
