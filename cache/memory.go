package cache

import (
	"container/list"
	"context"
	"sync"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

type item struct {
	key repository.GroupKey
	token string
	expires time.Time
	record *repository.Record
}

// Memory is a bounded LRU cache. It is local to one process, not a distributed
// invalidation mechanism. Use a shared Redis backend for multiple processes.
type Memory struct {
	mu sync.Mutex
	max int
	items map[repository.GroupKey]*list.Element
	order *list.List
}

var _ Backend = (*Memory)(nil)

func NewMemory(maxEntries int) (*Memory,error) {
	if maxEntries < 1 { return nil, ErrInvalidConfig }
	return &Memory{max:maxEntries,items:make(map[repository.GroupKey]*list.Element),order:list.New()},nil
}
func(m *Memory) remove(el *list.Element) {
	delete(m.items,el.Value.(*item).key)
	m.order.Remove(el)
}
func(m *Memory) Probe(ctx context.Context,k repository.GroupKey,ttl time.Duration)(string,*repository.Record,error){
	if ttl<=0{return "",nil,ErrInvalidConfig}
	m.mu.Lock();defer m.mu.Unlock()
	if err:=ctx.Err();err!=nil{return "",nil,err}
	now:=time.Now()
	if el:=m.items[k];el!=nil{
		i:=el.Value.(*item)
		if now.Before(i.expires){
			m.order.MoveToFront(el)
			if i.record==nil{return i.token,nil,nil}
			r:=i.record.Clone();return i.token,&r,nil
		}
		m.remove(el)
	}
	token,err:=Token();if err!=nil{return "",nil,err}
	for len(m.items)>=m.max{m.remove(m.order.Back())}
	m.items[k]=m.order.PushFront(&item{key:k,token:token,expires:now.Add(ttl)})
	return token,nil,nil
}
func(m *Memory) Fill(ctx context.Context,k repository.GroupKey,token string,r repository.Record)error{
	if token==""||r.Version==0{return ErrInvalidEntry}
	m.mu.Lock();defer m.mu.Unlock()
	if err:=ctx.Err();err!=nil{return err}
	el:=m.items[k];if el==nil{return nil}
	i:=el.Value.(*item)
	if !time.Now().Before(i.expires){m.remove(el);return nil}
	if i.token!=token{return nil}
	if i.record!=nil&&i.record.Version>=r.Version{return nil}
	copy:=r.Clone();i.record=&copy;m.order.MoveToFront(el)
	return nil
}
func(m *Memory) Invalidate(ctx context.Context,k repository.GroupKey)error{
	m.mu.Lock();defer m.mu.Unlock()
	if err:=ctx.Err();err!=nil{return err}
	if el:=m.items[k];el!=nil{m.remove(el)}
	return nil
}
