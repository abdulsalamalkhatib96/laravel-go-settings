// Package migration manages versioned settings changes within repository transactions.
package migration

import(
	"context"
	"errors"
	"regexp"
	"sort"
	"sync"
)

var(
	ErrInvalidMigration=errors.New("settings migration: invalid migration")
	ErrDuplicateMigration=errors.New("settings migration: duplicate version")
	ErrHistoryMismatch=errors.New("settings migration: history does not match registered migrations")
	ErrIrreversible=errors.New("settings migration: irreversible migration")
	ErrTransactionalRequired=errors.New("settings migration: transactional repository required")
	ErrDestinationExists=errors.New("settings migration: destination exists")
	ErrInvalidOperation=errors.New("settings migration: invalid operation")
	ErrLocked=errors.New("settings migration: setting is locked")
)

var namePattern=regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

type Step func(context.Context,*Editor)error

// Version is a positive, strictly ordered integer, not a timestamp at runtime.
// Applied migration IDs and names are immutable. Do not edit deployed callbacks.
type Migration struct {
	Version uint64
	Name string
	Up Step
	Down Step
}

type Registry struct{
	mu sync.RWMutex
	items map[uint64]Migration
}

func NewRegistry()*Registry{return &Registry{items:make(map[uint64]Migration)}}
func(r *Registry) Register(m Migration)error{
	if m.Version==0||!namePattern.MatchString(m.Name)||m.Up==nil{return ErrInvalidMigration}
	r.mu.Lock();defer r.mu.Unlock()
	if r.items==nil{r.items=make(map[uint64]Migration)}
	if _,ok:=r.items[m.Version];ok{return ErrDuplicateMigration}
	for _,existing:=range r.items{if existing.Name==m.Name{return ErrDuplicateMigration}}
	r.items[m.Version]=m;return nil
}
func(r *Registry) List()[]Migration{
	r.mu.RLock();defer r.mu.RUnlock()
	out:=make([]Migration,0,len(r.items))
	for _,m:=range r.items{out=append(out,m)}
	sort.Slice(out,func(i,j int)bool{return out[i].Version<out[j].Version})
	return out
}
