package cortexdb

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"

	"github.com/liliang-cn/cortexdb/v2/internal/memoryset"
	"github.com/liliang-cn/cortexdb/v2/pkg/core"
)

// A read can encounter memories saved offline or with another producer.
// Keep their derived vectors in memory for the active population and space.
// A later correction invalidates reuse even when the memory ID stays the same.
type transientMemoryVectors struct {
	mu      sync.Mutex
	space   string
	entries map[string]memoryVectorEntry
}
type memoryVectorEntry struct {
	digest [32]byte
	vector []float32
}

func (db *DB) transientMemoryScores(ctx context.Context, query []float32) ([]core.ScoredMessage, error) {
	ids := memoryset.From(ctx).MissingIDs()
	opt, _ := ctx.Value(memoryRecallKey{}).(RecallOptions)
	if opt.VectorSpace == "" {
		return nil, nil
	}
	cache := &db.memoryVectors
	cache.mu.Lock()
	defer cache.mu.Unlock()
	prior := cache.entries
	if cache.space != opt.VectorSpace {
		prior = nil
	}
	entries := make(map[string]memoryVectorEntry, len(ids))
	records := make([]MemoryRecord, len(ids))
	var texts []string
	var positions []int
	for i, id := range ids {
		row, err := db.loadMemoryRow(ctx, id)
		if err != nil {
			return nil, err
		}
		records[i] = row.record
		digest := sha256.Sum256([]byte(row.record.Content))
		entry, ok := prior[id]
		if ok && entry.digest == digest && len(entry.vector) == len(query) {
			entries[id] = entry
			continue
		}
		entries[id] = memoryVectorEntry{digest: digest}
		positions = append(positions, i)
		texts = append(texts, row.record.Content)
	}
	// Batch size affects transport only; every eligible missing vector participates.
	for start := 0; start < len(texts); start += 16 {
		end := min(len(texts), start+16)
		vecs, err := db.embedder.EmbedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		if len(vecs) != end-start {
			return nil, fmt.Errorf("embedding provider returned %d vectors for %d memories", len(vecs), end-start)
		}
		for j, vec := range vecs {
			if len(vec) != len(query) {
				return nil, fmt.Errorf("memory vector dimension %d differs from query dimension %d", len(vec), len(query))
			}
			id := ids[positions[start+j]]
			entry := entries[id]
			entry.vector = vec
			entries[id] = entry
		}
	}
	cache.space, cache.entries = opt.VectorSpace, entries
	out := make([]core.ScoredMessage, 0, len(ids))
	similarity := db.store.GetSimilarityFunc()
	for _, r := range records {
		out = append(out, core.ScoredMessage{Message: &core.Message{ID: r.ID, SessionID: r.SessionID, Role: r.Role, Content: r.Content, Metadata: r.Metadata, CreatedAt: r.CreatedAt}, Score: similarity(query, entries[r.ID].vector)})
	}
	return out, nil
}
