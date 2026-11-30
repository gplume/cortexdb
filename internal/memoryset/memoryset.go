// Package memoryset carries the eligible rows for native memory retrieval.
package memoryset

import (
	"context"
	"encoding/json"
	"sort"
)

// A memory search supplies the eligible messages before any vector can take a rank.
type key struct{}
type Population struct {
	vectors *Population
	ids     map[string]bool
	json    string
}

func With(ctx context.Context, ids []string) context.Context {
	if ids == nil {
		ids = []string{}
	}
	data, _ := json.Marshal(ids)
	members := make(map[string]bool, len(ids))
	for _, id := range ids {
		members[id] = true
	}
	return context.WithValue(ctx, key{}, &Population{ids: members, json: string(data)})
}
func (p *Population) Contains(id string) bool { return p.ids[id] }
func From(ctx context.Context) *Population {
	p, _ := ctx.Value(key{}).(*Population)
	return p
}

func (p *Population) JSON() string { return p.json }

func (p *Population) Len() int {
	if p == nil {
		return 0
	}
	return len(p.ids)
}
func (p *Population) MissingVectors() int {
	if p == nil || p.vectors == nil {
		return 0
	}
	return p.Len() - p.vectors.Len()
}
func WithVectors(ctx context.Context, ids []string) context.Context {
	p := *From(ctx)
	p.vectors = From(With(ctx, ids))
	return context.WithValue(ctx, key{}, &p)
}
func Vectors(ctx context.Context) *Population {
	p := From(ctx)
	if p != nil && p.vectors != nil {
		return p.vectors
	}
	return p
}

func (p *Population) MissingIDs() []string {
	if p == nil || p.vectors == nil {
		return nil
	}
	ids := make([]string, 0, p.MissingVectors())
	for id := range p.ids {
		if !p.vectors.Contains(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
