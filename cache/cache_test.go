package cache_test

import(
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/cache"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)
var key=repository.GroupKey{Scope:"global",Group:"payments"}
func value(v string)repository.Record{return repository.Record{Values:map[string]json.RawMessage{"x":json.RawMessage(v)}}}
func setup(t *testing.T)(*memory.Store,*cache.Memory,*cache.Repository){
	t.Helper();s:=memory.New();b,err:=cache.NewMemory(64);if err!=nil{t.Fatal(err)}
	r,err:=cache.New(s,b,cache.DefaultConfig());if err!=nil{t.Fatal(err)}
	return s,b,r
}
func TestInvalidationAndIsolation(t *testing.T){
	ctx:=context.Background();s,b,r:=setup(t)
	if _,err:=r.Create(ctx,key,value("1"));err!=nil{t.Fatal(err)}
	first,err:=r.Load(ctx,key);if err!=nil{t.Fatal(err)}
	first.Values["x"][0]='9'
	again,err:=r.Load(ctx,key);if err!=nil||string(again.Values["x"])!="1"{t.Fatal(again,err)}
	token,_,err:=b.Probe(ctx,key,time.Second);if err!=nil{t.Fatal(err)}
	if _,err=r.CompareAndSwap(ctx,key,1,value("2"));err!=nil{t.Fatal(err)}
	if err=b.Fill(ctx,key,token,first);err!=nil{t.Fatal(err)}
	latest,err:=r.Load(ctx,key);if err!=nil||latest.Version!=2{t.Fatal(latest,err)}
	if _,err=s.CompareAndSwap(ctx,key,2,value("3"));err!=nil{t.Fatal(err)}
	fresh,err:=r.LoadFresh(ctx,key);if err!=nil||fresh.Version!=3{t.Fatal(fresh,err)}
	if err=r.Delete(ctx,key,3);err!=nil{t.Fatal(err)}
	if _,err=r.Load(ctx,key);!errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
	if _,err=r.Create(ctx,key,value("4"));err!=nil{t.Fatal(err)}
	v,err:=r.Load(ctx,key);if err!=nil||v.Version!=5{t.Fatal(v,err)}
}
func TestMemoryReservationAndVersionFence(t *testing.T){
	ctx:=context.Background();b,_:=cache.NewMemory(1)
	token,_,_:=b.Probe(ctx,key,time.Minute)
	r:=value("1");r.Version=10
	if err:=b.Fill(ctx,key,token,r);err!=nil{t.Fatal(err)}
	r.Version=9;if err:=b.Fill(ctx,key,token,r);err!=nil{t.Fatal(err)}
	_,got,_:=b.Probe(ctx,key,time.Minute);if got==nil||got.Version!=10{t.Fatal(got)}
	other:=repository.GroupKey{Scope:"global",Group:"other"}
	b.Probe(ctx,other,time.Minute)
	newToken,got,_:=b.Probe(ctx,key,time.Minute)
	if got!=nil||newToken==token{t.Fatal("eviction must invalidate reservation")}
	if err:=b.Fill(ctx,key,token,r);err!=nil{t.Fatal(err)}
	_,got,_=b.Probe(ctx,key,time.Minute);if got!=nil{t.Fatal("stale fill")}
}
type counting struct{repository.Repository;loads atomic.Int32}
func(c *counting) Load(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	c.loads.Add(1);return c.Repository.Load(ctx,k)
}
func TestCoalescing(t *testing.T){
	ctx:=context.Background();source:=&counting{Repository:memory.New()};b,_:=cache.NewMemory(64)
	r,_:=cache.New(source,b,cache.DefaultConfig());r.Create(ctx,key,value("1"))
	var wg sync.WaitGroup
	for i:=0;i<40;i++{wg.Add(1);go func(){defer wg.Done();v,err:=r.Load(ctx,key);if err!=nil||v.Version!=1{t.Error(v,err)}}()}
	wg.Wait();if n:=source.loads.Load();n!=1{t.Fatalf("expected 1 source load, got %d",n)}
}
type failing struct{}
func(failing) Probe(context.Context,repository.GroupKey,time.Duration)(string,*repository.Record,error){return "",nil,errors.New("cache unavailable")}
func(failing) Fill(context.Context,repository.GroupKey,string,repository.Record)error{return errors.New("cache unavailable")}
func(failing) Invalidate(context.Context,repository.GroupKey)error{return errors.New("cache unavailable")}
func TestFailOpenAndStrong(t *testing.T){
	ctx:=context.Background();s:=memory.New();cfg:=cache.DefaultConfig()
	r,_:=cache.New(s,failing{},cfg)
	if _,err:=r.Create(ctx,key,value("1"));err!=nil{t.Fatal(err)}
	if v,err:=r.Load(ctx,key);err!=nil||v.Version!=1{t.Fatal(v,err)}
	cfg.Mode=cache.Strong;b,_:=cache.NewMemory(2);strong,_:=cache.New(s,b,cfg)
	if _,err:=s.CompareAndSwap(ctx,key,1,value("2"));err!=nil{t.Fatal(err)}
	if v,err:=strong.Load(ctx,key);err!=nil||v.Version!=2{t.Fatal(v,err)}
}
func TestTransactionalInvalidation(t *testing.T){
	ctx:=context.Background();s:=memory.New();b,_:=cache.NewMemory(2)
	r,_:=cache.NewTransactional(s,b,cache.DefaultConfig())
	r.Create(ctx,key,value("1"));r.Load(ctx,key)
	if err:=r.Transact(ctx,func(tx repository.Repository)error{_,err:=tx.CompareAndSwap(ctx,key,1,value("2"));return err});err!=nil{t.Fatal(err)}
	if v,err:=r.Load(ctx,key);err!=nil||v.Version!=2{t.Fatal(v,err)}
	boom:=errors.New("rollback")
	if err:=r.Transact(ctx,func(tx repository.Repository)error{_,err:=tx.CompareAndSwap(ctx,key,2,value("3"));if err!=nil{return err};return boom});!errors.Is(err,boom){t.Fatal(err)}
	if v,err:=r.Load(ctx,key);err!=nil||v.Version!=2{t.Fatal(v,err)}
}
