// Package contracttest provides a reusable conformance suite for custom repositories.
package contracttest

import(
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

// Run expects an isolated, empty repository for each factory invocation.
func Run(t *testing.T,newStore func(*testing.T) repository.Repository){
	t.Helper()
	t.Run("lifecycle",func(t *testing.T){
		r:=newStore(t);ctx:=context.Background()
		k:=repository.GroupKey{Scope:"brand:abc",Group:"payments"}
		other:=repository.GroupKey{Scope:"brand:ABC",Group:"payments"}
		_,err:=r.Load(ctx,k);if !errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
		input:=repository.Record{Values:map[string]json.RawMessage{"amount":json.RawMessage("123")},Locked:map[string]bool{"amount":true}}
		first,err:=r.Create(ctx,k,input);if err!=nil||first.Version!=1||first.UpdatedAt.IsZero(){t.Fatal(first.Version,err)}
		input.Values["amount"][0]='9';first.Values["amount"][0]='8'
		current,err:=r.Load(ctx,k);if err!=nil||string(current.Values["amount"])!="123"||!current.Locked["amount"]{t.Fatal("alias or lost metadata",err)}
		_,err=r.Create(ctx,k,input);if !errors.Is(err,repository.ErrVersionConflict){t.Fatal(err)}
		_,err=r.Load(ctx,other);if !errors.Is(err,repository.ErrNotFound){t.Fatal("scope leak",err)}
		if _,err=r.Create(ctx,other,input);err!=nil{t.Fatal("case-sensitive scope",err)}
		next,err:=r.CompareAndSwap(ctx,k,1,current);if err!=nil||next.Version!=2{t.Fatal(next.Version,err)}
		_,err=r.CompareAndSwap(ctx,k,1,current);if !errors.Is(err,repository.ErrVersionConflict){t.Fatal(err)}
		if err=r.Delete(ctx,k,1);!errors.Is(err,repository.ErrVersionConflict){t.Fatal(err)}
		if err=r.Delete(ctx,k,2);err!=nil{t.Fatal(err)}
		_,err=r.Load(ctx,k);if !errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
		again,err:=r.Create(ctx,k,current);if err!=nil||again.Version!=4{t.Fatal("ABA risk",again.Version,err)}
		_,err=r.CompareAndSwap(ctx,k,2,current);if !errors.Is(err,repository.ErrVersionConflict){t.Fatal(err)}
		cancelled,cancel:=context.WithCancel(ctx);cancel()
		_,err=r.Load(cancelled,k);if !errors.Is(err,context.Canceled){t.Fatal(err)}
	})
	t.Run("concurrent create and CAS",func(t *testing.T){
		r:=newStore(t);ctx:=context.Background();k:=repository.GroupKey{Scope:"global",Group:"race"}
		var wins atomic.Int32
		var wg sync.WaitGroup
		for i:=0;i<16;i++{wg.Add(1);go func(){defer wg.Done()
			_,err:=r.Create(ctx,k,repository.Record{})
			if err==nil{wins.Add(1)}else if !errors.Is(err,repository.ErrVersionConflict){t.Error(err)}
		}()}
		wg.Wait();if wins.Load()!=1{t.Fatalf("create winners=%d",wins.Load())}
		wins.Store(0)
		for i:=0;i<16;i++{wg.Add(1);go func(){defer wg.Done()
			_,err:=r.CompareAndSwap(ctx,k,1,repository.Record{})
			if err==nil{wins.Add(1)}else if !errors.Is(err,repository.ErrVersionConflict){t.Error(err)}
		}()}
		wg.Wait();if wins.Load()!=1{t.Fatalf("CAS winners=%d",wins.Load())}
	})
}
