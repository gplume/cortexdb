// Package memoryset carries the eligible rows for native memory retrieval.
package memoryset

import (
	"context"
	"encoding/json"
)

// A memory search supplies the eligible messages before any vector can take a rank.
type key struct{}
type Population struct {
	ids  map[string]bool
	json string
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
