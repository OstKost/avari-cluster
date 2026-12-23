package storage

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestProfileViewsPreserveMetadataAfterRotate(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := profiles.Command{OperationID: "op-create", ProfileID: "p-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Laptop", Route: "Direct", UserID: "user-1", ServerID: "node-b"}
	if _, err := store.Accept(ctx, create); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "node-b", create.OperationID); err != nil {
		t.Fatal(err)
	}
	view, err := store.ProfileView(ctx, "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Name != "Laptop" || view.Route != "Direct" || view.UserID != "user-1" || view.ServerID != "node-b" {
		t.Fatalf("create metadata lost: %+v", view)
	}
	rotate := profiles.Command{OperationID: "op-rotate", ProfileID: "p-1", OwnerID: "node-b", ExpectedVersion: 1, Kind: profiles.Rotate}
	if _, err := store.Accept(ctx, rotate); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "node-b", rotate.OperationID); err != nil {
		t.Fatal(err)
	}
	view, err = store.ProfileView(ctx, "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Name != "Laptop" || view.Route != "Direct" || view.UserID != "user-1" || view.ServerID != "node-b" || view.Version != 2 {
		t.Fatalf("rotate metadata lost: %+v", view)
	}
	userID, err := store.ProfileUserID(ctx, "p-1")
	if err != nil || userID != "user-1" {
		t.Fatalf("profile user after rotate: %q %v", userID, err)
	}
	views, err := store.ListProfileViewsForUser(ctx, "user-1")
	if err != nil || len(views) != 1 || views[0].ID != "p-1" || views[0].Name != "Laptop" {
		t.Fatalf("self profiles after rotate: %+v %v", views, err)
	}
}

func TestProfileMetadataMigrationBackfillsExistingProfiles(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	create := profiles.Command{OperationID: "op-create", ProfileID: "p-old", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Old phone", Route: "Double Hop", UserID: "user-9", ServerID: "node-b"}
	if _, err := store.Accept(ctx, create); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "node-b", create.OperationID); err != nil {
		t.Fatal(err)
	}
	rotate := profiles.Command{OperationID: "op-rotate", ProfileID: "p-old", OwnerID: "node-b", ExpectedVersion: 1, Kind: profiles.Rotate}
	if _, err := store.Accept(ctx, rotate); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "node-b", rotate.OperationID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("DROP TABLE profile_metadata; PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	view, err := reopened.ProfileView(ctx, "p-old")
	if err != nil {
		t.Fatal(err)
	}
	if view.Name != "Old phone" || view.Route != "Double Hop" || view.UserID != "user-9" || view.ServerID != "node-b" {
		t.Fatalf("migration did not backfill metadata: %+v", view)
	}
	userID, err := reopened.ProfileUserID(ctx, "p-old")
	if err != nil || userID != "user-9" {
		t.Fatalf("profile user after migration: %q %v", userID, err)
	}
}

func TestProfileViewsIncludePendingSelfCreate(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := profiles.Command{OperationID: "op-pending", ProfileID: "p-pending", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Pending phone", Route: "Double Hop", UserID: "user-1", ServerID: "node-b"}
	if _, err := store.Accept(ctx, create); err != nil {
		t.Fatal(err)
	}
	views, err := store.ListProfileViewsForUser(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].ID != "p-pending" || views[0].Status != "Pending" || views[0].Name != "Pending phone" || views[0].Route != "Double Hop" || views[0].OperationID != "op-pending" {
		t.Fatalf("pending self create not projected: %+v", views)
	}
	if other, err := store.ListProfileViewsForUser(ctx, "user-2"); err != nil || len(other) != 0 {
		t.Fatalf("pending self create leaked to another user: %+v %v", other, err)
	}
	if _, err := store.Decide(ctx, "node-b", create.OperationID); err != nil {
		t.Fatal(err)
	}
	views, err = store.ListProfileViewsForUser(ctx, "user-1")
	if err != nil || len(views) != 1 || views[0].ID != "p-pending" {
		t.Fatalf("pending view must not duplicate after owner decision: %+v %v", views, err)
	}
}
