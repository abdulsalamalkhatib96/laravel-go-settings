// Package repository defines the atomic persistence contract for settings.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"
)

var (
	ErrNotFound = errors.New("settings: not found")
	ErrVersionConflict = errors.New("settings: version conflict")
	ErrInvalidRecord = errors.New("settings: invalid record")
)

type GroupKey struct {
	Scope string
	Group string
}

type Record struct {
	Version uint64
	Values map[string]json.RawMessage
	Locked map[string]bool
	UpdatedAt time.Time
}

// Repository must isolate returned values from stored values, and implement
// Create and CompareAndSwap atomically. Delete must retain a version tombstone
// or otherwise prevent stale snapshots from becoming valid after recreation.
type Repository interface {
	Load(context.Context, GroupKey) (Record, error)
	Create(context.Context, GroupKey, Record) (Record, error)
	CompareAndSwap(context.Context, GroupKey, uint64, Record) (Record, error)
	Delete(context.Context, GroupKey, uint64) error
}

func (r Record) Clone() Record {
	out := r
	out.Values = make(map[string]json.RawMessage, len(r.Values))
	for k, v := range r.Values { out.Values[k] = append(json.RawMessage(nil), v...) }
	out.Locked = make(map[string]bool, len(r.Locked))
	for k,v := range r.Locked { out.Locked[k] = v }
	return out
}

// Next produces a new independent record with a server-side version.
func Next(r Record, previous uint64) (Record,error) {
	if previous >= math.MaxInt64 { return Record{}, ErrInvalidRecord }
	r = r.Clone()
	r.Version = previous+1
	r.UpdatedAt = time.Now().UTC()
	return r,nil
}
