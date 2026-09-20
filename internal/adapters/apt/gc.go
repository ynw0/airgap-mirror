package apt

import (
	"context"
	"path"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/pack"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

func (a *Adapter) ManagedPaths(ctx context.Context, source domain.Source) (ports.ManagedPathMatcher, error) {
	_ = ctx
	cfg, err := parseConfig(source)
	if err != nil {
		return nil, err
	}
	dist := path.Join("dists", cfg.Suite)
	return func(logical string) (bool, error) {
		if err := pack.ValidateLogicalPath(logical); err != nil {
			return false, err
		}
		if logical == dist || strings.HasPrefix(logical, dist+"/") {
			return true, nil
		}
		if cfg.GCOwnsPool && (logical == "pool" || strings.HasPrefix(logical, "pool/")) {
			return true, nil
		}
		return false, nil
	}, nil
}

var _ ports.ManagedPathAdapter = (*Adapter)(nil)
