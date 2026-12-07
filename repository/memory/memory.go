// Package memory supplies a concurrency-safe in-process repository.
package memory

import (
	"context"
	"sync"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

type entry struct { record repository.Record; deleted bool }
type Store struct { mu sync.RWMutex; records map[repository.GroupKey]entry }
func New() *Store { return &Store{records:make(map[repository.GroupKey]entry)} }
var _ repository.Repository = (*Store)(nil)

func (s *Store) Load(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	s.mu.RLock(); defer s.mu.RUnlock()
	if err:=ctx.Err();err!=nil{return repository.Record{},err}
	e,ok:=s.records[k];if !ok||e.deleted{return repository.Record{},repository.ErrNotFound}
	return e.record.Clone(),nil
}
func(s *Store) Create(ctx context.Context,k repository.GroupKey,r repository.Record)(repository.Record,error){
	s.mu.Lock();defer s.mu.Unlock()
	if err:=ctx.Err();err!=nil{return repository.Record{},err}
	if s.records==nil{s.records=make(map[repository.GroupKey]entry)}
	old,ok:=s.records[k];if ok&&!old.deleted{return repository.Record{},repository.ErrVersionConflict}
	next,err:=repository.Next(r,old.record.Version);if err!=nil{return repository.Record{},err}
	s.records[k]=entry{record:next};return next.Clone(),nil
}
func(s *Store) CompareAndSwap(ctx context.Context,k repository.GroupKey,v uint64,r repository.Record)(repository.Record,error){
	s.mu.Lock();defer s.mu.Unlock()
	if err:=ctx.Err();err!=nil{return repository.Record{},err}
	old,ok:=s.records[k];if !ok||old.deleted||old.record.Version!=v{return repository.Record{},repository.ErrVersionConflict}
	next,err:=repository.Next(r,v);if err!=nil{return repository.Record{},err}
	s.records[k]=entry{record:next};return next.Clone(),nil
}
func(s *Store) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{
	s.mu.Lock();defer s.mu.Unlock()
	if err:=ctx.Err();err!=nil{return err}
	old,ok:=s.records[k];if !ok||old.deleted||old.record.Version!=v{return repository.ErrVersionConflict}
	next,err:=repository.Next(repository.Record{},v);if err!=nil{return err}
	s.records[k]=entry{record:next,deleted:true};return nil
}
