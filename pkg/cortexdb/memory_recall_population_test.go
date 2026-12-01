package cortexdb

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecallMemoryEligiblePopulation(t *testing.T) {
	db, err := Open(DefaultConfig(filepath.Join(t.TempDir(), "population.db")), WithReviewGate())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkRecallMemoryPopulation(t, db)
}
func TestPostgresRecallMemoryEligiblePopulation(t *testing.T) {
	db := openPostgresBrain(t, 2)
	WithReviewGate()(db)
	checkRecallMemoryPopulation(t, db)
}
func checkRecallMemoryPopulation(t *testing.T, db *DB) {
	ctx := t.Context()
	body := "xylometer " + strings.Repeat("ordinary ", 100)
	WithEmbedder(fixedCosineEmbedder{body: 0.91})(db)
	save := func(id, text, status string) {
		t.Helper()
		_, err := db.SaveMemory(ctx, MemorySaveRequest{MemoryID: id, Content: text, Scope: MemoryScopeUser, UserID: "owner", ReviewStatus: status, ReviewedBy: "fixture", Entities: []ToolEntityInput{{Name: "Xylometer", Type: "device"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	save("visible", body, ReviewAccepted)
	scores := map[string]float64{}
	check := func() {
		t.Helper()
		for _, mode := range []string{RetrievalModeLexical, RetrievalModeAuto, RetrievalModeGraph, RetrievalModePPR} {
			req := MemorySearchRequest{Query: "xylometer", UserID: "owner", Scope: MemoryScopeUser, TopK: 1, RetrievalMode: mode}
			if mode == RetrievalModeGraph {
				req.EntityNames = []string{"Xylometer"}
			}
			r, err := db.RecallMemory(ctx, req)
			if err != nil {
				t.Fatal(mode, err)
			}
			if len(r.Results) != 1 || r.Results[0].Memory.ID != "visible" {
				t.Fatalf("%s: %+v", mode, r.Results)
			}
			if before, ok := scores[mode]; ok && math.Abs(before-r.Results[0].Score) > 1e-6 {
				t.Fatalf("%s score changed after adding rejected memories: %g -> %g", mode, before, r.Results[0].Score)
			}
			scores[mode] = r.Results[0].Score
			if mode == RetrievalModeAuto && !slices.Contains(r.Results[0].Via, memoryViaSemantic) {
				t.Fatalf("eligible vector displaced: %+v", r.Results[0])
			}
		}
	}
	check()
	for i := range 32 {
		save(fmt.Sprintf("hidden-%02d", i), "xylometer", ReviewRejected)
	}
	check()
	row, err := db.GetMemory(ctx, MemoryGetRequest{MemoryID: "visible"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := row.Memory.Metadata[MetaRecallCount]; ok {
		t.Fatal("read-only recall updated the returned memory")
	}
}

func TestRecallMemoryWithBlockedWriter(t *testing.T) {
	db, err := Open(DefaultConfig(filepath.Join(t.TempDir(), "blocked.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if _, err = db.SaveMemory(ctx, MemorySaveRequest{MemoryID: "kept", Scope: MemoryScopeGlobal, Content: "xylometer"}); err != nil {
		t.Fatal(err)
	}
	writer, err := db.SQL().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err = writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer writer.ExecContext(ctx, "ROLLBACK")
	bounded, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	result, err := db.RecallMemory(bounded, MemorySearchRequest{Scope: MemoryScopeGlobal, Query: "xylometer"})
	if err != nil || len(result.Results) != 1 {
		t.Fatal(result, err)
	}
}

func TestRecallQualifiesSemanticSeedsBeforeFusionAndPPR(t *testing.T) {
	const query = "sapphire varnish"
	values := fixedCosineEmbedder{"ordinary airplane": 0.599, "sapphire varnish recipe": 0.1}
	for i := range 8 {
		values[fmt.Sprintf("mineral pigment %d", i)] = 0.62 + float64(i)/100
	}
	db, err := Open(DefaultConfig(filepath.Join(t.TempDir(), "floor.db")), WithEmbedder(values))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for content := range values {
		_, err := db.SaveMemory(t.Context(), MemorySaveRequest{MemoryID: content, Scope: MemoryScopeGlobal, Content: content, Entities: []ToolEntityInput{{Name: "private entity " + content, Type: "test"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{RetrievalModeAuto, RetrievalModePPR} {
		r, err := db.RecallMemory(t.Context(), MemorySearchRequest{Query: query, Scope: MemoryScopeGlobal, RetrievalMode: mode})
		if err != nil {
			t.Fatal(err)
		}
		if r.SemanticFloor == nil || *r.SemanticFloor != 0.6 {
			t.Fatal(r.SemanticFloor)
		}
		floor := 0.55
		lower, err := db.RecallMemory(t.Context(), MemorySearchRequest{Query: query, Scope: MemoryScopeGlobal, RetrievalMode: mode}, RecallOptions{SemanticFloor: &floor})
		if err != nil || lower.SemanticFloor == nil || *lower.SemanticFloor != 0.55 || len(lower.Results) != 10 {
			t.Fatal(lower, err)
		}
		again, err := db.RecallMemory(t.Context(), MemorySearchRequest{Query: query, Scope: MemoryScopeGlobal, RetrievalMode: mode})
		if err != nil || len(again.Results) != 9 || *again.SemanticFloor != 0.6 {
			t.Fatal(again, err)
		}
		if r.Eligible != len(values) || len(r.Results) != 9 {
			t.Fatalf("%s: %+v", mode, r)
		}
		for _, h := range r.Results {
			switch h.Memory.Content {
			case "ordinary airplane":
				t.Fatalf("%s resurrected unqualified seed: %+v", mode, h)
			case "sapphire varnish recipe":
				if !slices.Contains(h.Via, memoryViaKeyword) || slices.Contains(h.Via, memoryViaSemantic) {
					t.Fatal(h)
				}
			default:
				if !slices.Contains(h.Via, memoryViaSemantic) {
					t.Fatal(h)
				}
			}
		}
	}
}
