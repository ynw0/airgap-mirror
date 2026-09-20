package apt

import (
	"bytes"
	"context"
	"crypto"
	"fmt"
	"os"
	"path"
	"strings"

	"golang.org/x/crypto/openpgp"
	"golang.org/x/crypto/openpgp/clearsign"
	"golang.org/x/crypto/openpgp/packet"

	"github.com/ynw0/airgap-mirror/internal/adapters/common"
	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

var signHash = &packet.Config{DefaultHash: crypto.SHA256}

func loadSigningEntity(keyFile string) (*openpgp.Entity, error) {
	if err := signingKeyPathSyntax(keyFile); err != nil {
		return nil, err
	}
	f, err := os.Open(keyFile)
	if err != nil {
		return nil, fmt.Errorf("open signingKeyFile: %w", err)
	}
	defer f.Close()
	entities, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil {
		if _, seekErr := f.Seek(0, 0); seekErr != nil {
			return nil, fmt.Errorf("read signingKeyFile: %w", err)
		}
		entities, err = openpgp.ReadKeyRing(f)
		if err != nil {
			return nil, fmt.Errorf("parse signingKeyFile: %w", err)
		}
	}
	if len(entities) != 1 {
		return nil, fmt.Errorf("signingKeyFile must contain exactly one OpenPGP key: %w", domain.ErrInvalid)
	}
	entity := entities[0]
	if err = assertUsablePrivateKey(entity); err != nil {
		return nil, err
	}
	return entity, nil
}

func assertUsablePrivateKey(entity *openpgp.Entity) error {
	if entity.PrivateKey == nil {
		return fmt.Errorf("signingKeyFile does not contain a private key: %w", domain.ErrInvalid)
	}
	if entity.PrivateKey.Encrypted {
		return fmt.Errorf("encrypted signing keys are rejected: %w", domain.ErrInvalid)
	}
	for _, sub := range entity.Subkeys {
		if sub.PrivateKey != nil && sub.PrivateKey.Encrypted {
			return fmt.Errorf("encrypted signing keys are rejected: %w", domain.ErrInvalid)
		}
	}
	return nil
}

func signingPrivateKey(entity *openpgp.Entity) (*packet.PrivateKey, error) {
	if entity.PrivateKey != nil && !entity.PrivateKey.Encrypted {
		return entity.PrivateKey, nil
	}
	for _, sub := range entity.Subkeys {
		if sub.PrivateKey == nil || sub.PrivateKey.Encrypted {
			continue
		}
		if sub.Sig != nil && sub.Sig.FlagSign {
			return sub.PrivateKey, nil
		}
	}
	return nil, fmt.Errorf("signingKeyFile has no usable signing private key: %w", domain.ErrInvalid)
}

func clearSignRelease(entity *openpgp.Entity, release []byte) ([]byte, error) {
	key, err := signingPrivateKey(entity)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w, err := clearsign.Encode(&buf, key, signHash)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(release); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func detachSignRelease(entity *openpgp.Entity, release []byte) ([]byte, error) {
	var buf bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&buf, entity, bytes.NewReader(release), signHash); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *Adapter) MaterializeMetadata(ctx context.Context, req ports.MetadataRequest) ([]domain.GeneratedFile, error) {
	_ = ctx
	cfg, err := parseConfig(req.Source)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Source.RootPath) == "" {
		return nil, fmt.Errorf("apt signing requires source rootPath: %w", domain.ErrInvalid)
	}
	entity, err := loadSigningEntity(cfg.SigningKeyFile)
	if err != nil {
		return nil, err
	}
	repo, err := common.OpenLocalRepository(req.Source.RootPath)
	if err != nil {
		return nil, err
	}
	releaseLogical := path.Join("dists", cfg.Suite, "Release")
	body, _, err := repo.ReadFile(releaseLogical, 32<<20)
	if err != nil {
		return nil, fmt.Errorf("read published Release: %w", err)
	}
	if cfg.ReleaseMode == "inrelease" {
		signed, err := clearSignRelease(entity, body)
		if err != nil {
			return nil, err
		}
		logical := path.Join("dists", cfg.Suite, "InRelease")
		return []domain.GeneratedFile{{LogicalPath: logical, Content: signed, SHA256: shaHex(signed), Size: int64(len(signed))}}, nil
	}
	sig, err := detachSignRelease(entity, body)
	if err != nil {
		return nil, err
	}
	logical := path.Join("dists", cfg.Suite, "Release.gpg")
	return []domain.GeneratedFile{{LogicalPath: logical, Content: sig, SHA256: shaHex(sig), Size: int64(len(sig))}}, nil
}
