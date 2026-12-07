package memory

import (
	"context"
	"errors"
	"sync"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

var _ repository.Transactional = (*Store)(nil)

type transaction struct {
	mu sync.Mutex
	store *Store
	closed bool
}

func(t *transaction) with(ctx context.Context,fn func(*Store) error) error {
	t.mu.Lock(); defer t.mu.Unlock()
	if t.closed{return errors.New("settings: transaction closed")}
	if err:=ctx.Err();err!=nil{return err}
	return fn(t.store)
}
func(t *transaction) Load(ctx context.Context,k repository.GroupKey)(r repository.Record,err error){
	err=t.with(ctx,func(s *Store)error{var e error;r,e=s.Load(ctx,k);return e});return
}
func(t *transaction) Create(ctx context.Context,k repository.GroupKey,v repository.Record)(r repository.Record,err error){
	err=t.with(ctx,func(s *Store)error{var e error;r,e=s.Create(ctx,k,v);return e});return
}
func(t *transaction) CompareAndSwap(ctx context.Context,k repository.GroupKey,version uint64,v repository.Record)(r repository.Record,err error){
	err=t.with(ctx,func(s *Store)error{var e error;r,e=s.CompareAndSwap(ctx,k,version,v);return e});return
}
func(t *transaction) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{
	return t.with(ctx,func(s *Store)error{return s.Delete(ctx,k,v)})
}
func(s *Store) Transact(ctx context.Context,fn func(repository.Repository)error)error{
	if fn==nil{return errors.New("settings: nil transaction callback")}
	s.mu.Lock();defer s.mu.Unlock()
	if err:=ctx.Err();err!=nil{return err}
	staged:=New()
	for k,v:=range s.records{staged.records[k]=entry{record:v.record.Clone(),deleted:v.deleted}}
	tx:=&transaction{store:staged}
	defer func(){tx.mu.Lock();tx.closed=true;tx.mu.Unlock()}()
	if err:=fn(tx);err!=nil{return err}
	tx.mu.Lock();defer tx.mu.Unlock()
	tx.closed=true
	if err:=ctx.Err();err!=nil{return err}
	s.records=staged.records
	return nil
}
