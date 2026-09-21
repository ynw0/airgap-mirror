package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

func TestDeleteSourceRemovesControlPlane(t *testing.T) {
	ctx := context.Background()
	store := openServerDB(t)
	src := testSource(t)
	if err := store.CreateSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	eid, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err = store.CreateEpoch(ctx, domain.Epoch{
		ID: eid, SourceID: src.ID, Status: domain.EpochComplete, TotalBatches: 1, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetSource(ctx, src.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("source still present: %v", err)
	}
	if _, err = store.GetEpoch(ctx, eid); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("epoch still present: %v", err)
	}
}

func TestDeleteSourceRejectsActiveEpoch(t *testing.T) {
	ctx := context.Background()
	store := openServerDB(t)
	src := testSource(t)
	if err := store.CreateSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	eid, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err = store.CreateEpoch(ctx, domain.Epoch{
		ID: eid, SourceID: src.ID, Status: domain.EpochTransferring, TotalBatches: 1, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	state, err := store.GetState(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	state.ActiveEpochID = eid
	state.UpdatedAt = now
	if err = store.PutState(ctx, state); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteSource(ctx, src.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	if _, err = store.GetSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
}
