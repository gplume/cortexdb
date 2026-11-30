package cortexdb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/liliang-cn/cortexdb/v2/pkg/core"
)

func TestMemoryWriteGraphAndRollback(t *testing.T) {
	db, err := Open(DefaultConfig(filepath.Join(t.TempDir(), "write.db")), WithReviewGate())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkMemoryWrite(t, db)
}

func TestPostgresMemoryWriteGraphAndRollback(t *testing.T) {
	checkMemoryWrite(t, openPostgresBrain(t, 2))
}

func checkMemoryWrite(t *testing.T, db *DB) {
	ctx := t.Context()
	req := MemorySaveRequest{MemoryID: "kept", Scope: MemoryScopeUser, UserID: "owner", Content: "The Saffron Beacon guides the fleet.", IndexText: true}
	if _, err := db.SaveMemory(ctx, req); err != nil {
		t.Fatal(err)
	}
	graphHits := func(name string) int {
		t.Helper()
		result, err := db.RecallMemory(ctx, MemorySearchRequest{Scope: req.Scope, UserID: req.UserID, EntityNames: []string{name}, Query: "unmentionedword", RetrievalMode: RetrievalModeGraph})
		if err != nil {
			t.Fatal(err)
		}
		return len(result.Results)
	}
	if n := graphHits("Saffron Beacon"); n != 1 {
		t.Fatal("missing native mention", n)
	}
	interrupted := errors.New("application acknowledgement failed")
	if err := db.MemoryWrite(ctx, func(ctx context.Context, _ *sql.Tx) error {
		replacement := req
		replacement.MemoryID = "next"
		replacement.Supersedes = []string{req.MemoryID}
		replacement.Content = "A new Red Lantern."
		if _, err := db.SaveMemory(ctx, replacement); err != nil {
			return err
		}
		return interrupted
	}); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	if _, err := db.GetMemory(ctx, MemoryGetRequest{MemoryID: "next"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatal(err)
	}
	old, err := db.GetMemory(ctx, MemoryGetRequest{MemoryID: req.MemoryID})
	if err != nil || old.Memory.SupersededBy != "" || graphHits("Red Lantern") != 0 {
		t.Fatal(old, err)
	}
	changed := "The Azure Harbor guides the fleet."
	if _, err := db.UpdateMemory(ctx, MemoryUpdateRequest{MemoryID: req.MemoryID, Content: &changed, IndexText: true}); err != nil {
		t.Fatal(err)
	}
	if graphHits("Saffron Beacon") != 0 || graphHits("Azure Harbor") != 1 {
		t.Fatal("old mention survived the correction")
	}
	// Updating an explicitly attached node through the same transaction must not
	// attempt to reacquire the database writer.
	text := "The Azure Harbor lights the fleet."
	if err := db.MemoryWrite(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := db.UpdateMemory(ctx, MemoryUpdateRequest{MemoryID: req.MemoryID, Content: &text})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	node, err := db.Graph().GetNode(ctx, memoryGraphNodeID(req.MemoryID))
	if err != nil || node.Content != text {
		t.Fatal(node, err)
	}

}

func TestPrivateMemorySurvivesPoolReplacement(t *testing.T) {
	db, err := Open(DefaultConfig(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SQL().SetMaxOpenConns(1)
	db.SQL().SetMaxIdleConns(0)
	ctx := t.Context()
	req := MemorySaveRequest{MemoryID: "kept", Scope: MemoryScopeUser, UserID: "owner", Content: "Retain across connections.", IndexText: true}
	if _, err := db.SaveMemory(ctx, req); err != nil {
		t.Fatal(err)
	}
	result, err := db.GetMemory(ctx, MemoryGetRequest{MemoryID: req.MemoryID})
	if err != nil || result.Memory.Content != req.Content {
		t.Fatal(result, err)
	}
	separate, err := Open(DefaultConfig(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	defer separate.Close()
	if _, err := separate.GetMemory(ctx, MemoryGetRequest{MemoryID: req.MemoryID}); !errors.Is(err, core.ErrNotFound) {
		t.Fatal(err)
	}
}
