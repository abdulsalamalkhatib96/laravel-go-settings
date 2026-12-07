// Package cache provides optional bounded-staleness caching for settings repositories.
package cache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

var ErrInvalidConfig = errors.New("settings cache: invalid configuration")
var ErrInvalidEntry = errors.New("settings cache: invalid entry")

// Probe returns either a record or a unique reservation token for a cache miss.
// Fill must atomically check that the reservation is still current, and must
// not extend its original expiry. Invalidate removes both record and token.
// All methods must isolate mutable data and respect context cancellation.
type Backend interface {
	Probe(context.Context, repository.GroupKey, time.Duration) (string, *repository.Record, error)
	Fill(context.Context, repository.GroupKey, string, repository.Record) error
	Invalidate(context.Context, repository.GroupKey) error
}

// Token generates a cryptographically random reservation identity. Never reuse
// a token after eviction, expiration or invalidation.
func Token() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil { return "", err }
	return hex.EncodeToString(b[:]), nil
}

type Mode uint8
const (
	// BoundedStaleness permits cached reads until the original reservation TTL.
	BoundedStaleness Mode = iota
	// Strong bypasses caching completely and delegates consistency to the source.
	Strong
)

type Config struct {
	TTL time.Duration
	Mode Mode
	// CacheTimeout bounds each backend operation independently.
	CacheTimeout time.Duration
	// OnError receives a sanitized operation name, never a raw backend error.
	// It must be concurrency-safe, non-blocking, and must not panic.
	OnError func(operation string)
}

func DefaultConfig() Config {
	return Config{TTL: 30*time.Second, CacheTimeout: 200*time.Millisecond}
}
