package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestExportArtifactStorePutListConsumeAndZero(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := NewExportArtifactStore(5*time.Minute, 4)
	config := []byte("synthetic-config-payload")
	qr := []byte("synthetic-qr-png")
	meta, err := store.Put(ExportArtifactInput{
		ActorID: "user-1", ProfileID: "p-1", Filename: "avari-p-1.conf",
		Config: config, QRPNG: qr, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(config)
	if meta.ID == "" || len(meta.ID) < 16 || meta.ActorID != "user-1" || meta.ProfileID != "p-1" ||
		meta.Filename != "avari-p-1.conf" || meta.Size != len(config) ||
		meta.SHA256 != hex.EncodeToString(sum[:]) || !meta.QRAvailable ||
		!meta.CreatedAt.Equal(now) || !meta.ExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("meta: %+v", meta)
	}
	// Random IDs are at least 128 bits of entropy (24 bytes base64url).
	if len(meta.ID) != len("exp-")+32 {
		t.Fatalf("artifact id length=%d (%q)", len(meta.ID), meta.ID)
	}
	// List is actor-scoped and never exposes contents.
	if list := store.List("user-2", now); len(list) != 0 {
		t.Fatalf("foreign list: %+v", list)
	}
	list := store.List("user-1", now)
	if len(list) != 1 || list[0].ID != meta.ID || list[0].Size != len(config) {
		t.Fatalf("owner list: %+v", list)
	}
	// Foreign consume fails without deleting the owner's artifact.
	if _, ok := store.Consume("user-2", meta.ID, now); ok {
		t.Fatal("foreign consume succeeded")
	}
	got, ok := store.Consume("user-1", meta.ID, now)
	if !ok || !bytes.Equal(got.Config, config) || !bytes.Equal(got.QRPNG, qr) || got.SHA256 != meta.SHA256 {
		t.Fatalf("consume: ok=%v %+v", ok, got)
	}
	if _, ok := store.Consume("user-1", meta.ID, now); ok {
		t.Fatal("artifact consumed twice")
	}
	if list := store.List("user-1", now); len(list) != 0 {
		t.Fatalf("consumed artifact listed: %+v", list)
	}
	// Internal copies were zeroed on consumption.
	store.mu.Lock()
	if len(store.entries) != 0 {
		t.Fatalf("entries after consume: %d", len(store.entries))
	}
	store.mu.Unlock()
}

func TestExportArtifactStoreExpiryAndZeroing(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := NewExportArtifactStore(5*time.Minute, 4)
	meta, err := store.Put(ExportArtifactInput{
		ActorID: "user-1", ProfileID: "p-exp", Filename: "avari-p-exp.conf",
		Config: []byte("secret-config-expiry"), QRPNG: []byte("qr-expiry"), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	entry := store.entries[meta.ID]
	if entry == nil {
		t.Fatal("entry missing")
	}
	ownedConfig := entry.config
	ownedQR := entry.qr
	// Exactly at expiry the artifact is not ready.
	if list := store.List("user-1", meta.ExpiresAt); len(list) != 0 {
		t.Fatalf("expired artifact listed: %+v", list)
	}
	if _, ok := store.Consume("user-1", meta.ID, meta.ExpiresAt); ok {
		t.Fatal("expired artifact consumed")
	}
	for _, b := range ownedConfig {
		if b != 0 {
			t.Fatalf("expired config not zeroed: %v", ownedConfig)
		}
	}
	for _, b := range ownedQR {
		if b != 0 {
			t.Fatalf("expired qr not zeroed: %v", ownedQR)
		}
	}
	if len(store.entries) != 0 {
		t.Fatalf("expired entries retained: %d", len(store.entries))
	}
}

func TestExportArtifactStoreCapacityEvictsOldest(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := NewExportArtifactStore(5*time.Minute, 2)
	first, err := store.Put(ExportArtifactInput{ActorID: "user-1", ProfileID: "p-1", Filename: "avari-p-1.conf", Config: []byte("one"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Put(ExportArtifactInput{ActorID: "user-1", ProfileID: "p-2", Filename: "avari-p-2.conf", Config: []byte("two"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	third, err := store.Put(ExportArtifactInput{ActorID: "user-1", ProfileID: "p-3", Filename: "avari-p-3.conf", Config: []byte("three"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Consume("user-1", first.ID, now); ok {
		t.Fatal("oldest artifact was not evicted")
	}
	if _, ok := store.Consume("user-1", second.ID, now); !ok {
		t.Fatal("second artifact lost")
	}
	if _, ok := store.Consume("user-1", third.ID, now); !ok {
		t.Fatal("third artifact lost")
	}
	// Discard removes a specific actor's artifact only.
	keep, _ := store.Put(ExportArtifactInput{ActorID: "user-1", ProfileID: "p-4", Filename: "avari-p-4.conf", Config: []byte("keep"), Now: now})
	drop, _ := store.Put(ExportArtifactInput{ActorID: "user-1", ProfileID: "p-5", Filename: "avari-p-5.conf", Config: []byte("drop"), Now: now})
	store.Discard("user-2", drop.ID)
	if list := store.List("user-1", now); len(list) != 2 {
		t.Fatalf("foreign discard removed artifact: %+v", list)
	}
	store.Discard("user-1", drop.ID)
	list := store.List("user-1", now)
	if len(list) != 1 || list[0].ID != keep.ID {
		t.Fatalf("discard result: %+v", list)
	}
}

func TestExportArtifactStoreValidation(t *testing.T) {
	store := NewExportArtifactStore(5*time.Minute, 2)
	now := time.Unix(1_800_000_000, 0)
	base := ExportArtifactInput{ActorID: "user-1", ProfileID: "p-1", Filename: "avari-p-1.conf", Config: []byte("cfg"), Now: now}
	cases := map[string]func(*ExportArtifactInput){
		"empty actor":  func(in *ExportArtifactInput) { in.ActorID = "" },
		"bad profile":  func(in *ExportArtifactInput) { in.ProfileID = "bad id!" },
		"bad filename": func(in *ExportArtifactInput) { in.Filename = "../escape" },
		"empty config": func(in *ExportArtifactInput) { in.Config = nil },
		"large config": func(in *ExportArtifactInput) { in.Config = make([]byte, ExportArtifactMaxConfig+1) },
		"large qr":     func(in *ExportArtifactInput) { in.QRPNG = make([]byte, ExportArtifactMaxQR+1) },
	}
	for name, mutate := range cases {
		in := base
		mutate(&in)
		if _, err := store.Put(in); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	meta, err := store.Put(base)
	if err != nil {
		t.Fatal(err)
	}
	if meta.QRAvailable {
		t.Fatal("empty QR marked available")
	}
	// Consume rejects invalid ids and empty actor without consuming.
	if _, ok := store.Consume("", meta.ID, now); ok {
		t.Fatal("empty actor consumed")
	}
	if _, ok := store.Consume("user-1", "bad id!", now); ok {
		t.Fatal("invalid id consumed")
	}
	if list := store.List("user-1", now); len(list) != 1 {
		t.Fatal("artifact lost after invalid reads")
	}
}
