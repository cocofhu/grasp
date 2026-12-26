// Package pricing validates installation prices and estimates costs per model.
package pricing

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// Settings provides the raw price table and the installation's unknown-model alias.
type Settings interface {
	Read() (string, time.Time, bool)
	Save(string) error
	UnknownModelAlias() string
}

// Supported pricing currencies.
const (
	CurrencyUSD = "USD"
	CurrencyCNY = "CNY"
)

// ErrInvalidPricing is returned for malformed price tables.
var ErrInvalidPricing = errors.New("invalid token pricing")

// ModelPrice is one model's unit price per 1M tokens for each component.
type ModelPrice struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// Table is the platform price table used for cost estimation. Costs are
// computed at query time, so editing a price re-prices history.
type Table struct {
	Currency  string                `json:"currency"`
	Models    map[string]ModelPrice `json:"models"`
	UpdatedAt *time.Time            `json:"updatedAt,omitempty"`
}

// Load reads the price table (empty table + USD when unset).
func Load(settings Settings) Table {
	out := Table{Currency: CurrencyUSD, Models: map[string]ModelPrice{}}
	raw, updatedAt, ok := settings.Read()
	if !ok {
		return out
	}
	var p Table
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return out
	}
	if p.Currency == "" {
		p.Currency = CurrencyUSD
	}
	if p.Models == nil {
		p.Models = map[string]ModelPrice{}
	}
	p.UpdatedAt = &updatedAt
	return p
}

// Save validates and persists the price table.
func Save(settings Settings, p Table) (Table, error) {
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency == "" {
		p.Currency = CurrencyUSD
	}
	if p.Currency != CurrencyUSD && p.Currency != CurrencyCNY {
		return Table{}, fmt.Errorf("%w: currency %q", ErrInvalidPricing, p.Currency)
	}
	clean := make(map[string]ModelPrice, len(p.Models))
	for k, v := range p.Models {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		for _, f := range []float64{v.Input, v.Output, v.CacheRead, v.CacheWrite} {
			if f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
				return Table{}, fmt.Errorf("%w: model %q has invalid price", ErrInvalidPricing, key)
			}
		}
		clean[key] = v
	}
	p.Models = clean
	p.UpdatedAt = nil
	raw, err := json.Marshal(p)
	if err != nil {
		return Table{}, err
	}
	if err := settings.Save(string(raw)); err != nil {
		return Table{}, err
	}
	return Load(settings), nil
}

// price resolves a model's price by exact key, then case-insensitively.
func (p Table) price(modelKey string) (ModelPrice, bool) {
	if v, ok := p.Models[modelKey]; ok {
		return v, true
	}
	lk := strings.ToLower(strings.TrimSpace(modelKey))
	for k, v := range p.Models {
		if strings.ToLower(k) == lk {
			return v, true
		}
	}
	return ModelPrice{}, false
}

// Cost prices one usage slice. ok=false means the model has no price.
func (p Table) Cost(modelKey string, u tokens.TokenUsage) (float64, bool) {
	pr, ok := p.price(modelKey)
	if !ok {
		return 0, false
	}
	c := (float64(u.InputTokens)*pr.Input +
		float64(u.OutputTokens)*pr.Output +
		float64(u.CacheReadTokens)*pr.CacheRead +
		float64(u.CacheWriteTokens)*pr.CacheWrite) / 1e6
	return c, true
}
