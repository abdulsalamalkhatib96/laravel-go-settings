package settings_test

import(
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)
type secrets struct{
	Secret string `settings:"secret" encrypted:"true"`
	Second string `settings:"second" encrypted:"true"`
	Enabled bool `settings:"enabled"`
}
func TestBulkRotationPreservesValuesAndLocks(t *testing.T){
	ctx:=context.Background();store:=memory.New()
	keys:=map[string][]byte{"old":bytes.Repeat([]byte{1},32),"new":bytes.Repeat([]byte{2},32)}
	old,_:=encryption.New("old",keys);next,_:=old.WithActive("new")
	d:=settings.Define("payments",secrets{"private-value","another-secret",true})
	m:=settings.New(store,settings.WithEncryption(old));if err:=settings.Register(m,d);err!=nil{t.Fatal(err)}
	for _,s:=range []scope.Scope{scope.Global(),scope.Brand("a")}{
		if _,err:=settings.Update(ctx,m,d,func(v *secrets)error{return nil},settings.WithScope(s));err!=nil{t.Fatal(err)}
		if err:=settings.Lock(ctx,m,d,"secret",settings.WithScope(s));err!=nil{t.Fatal(err)}
	}
	n:=settings.New(store,settings.WithEncryption(next));if err:=settings.Register(n,d);err!=nil{t.Fatal(err)}
	results:=settings.RotateBulk(ctx,n,d,[]settings.RotationTarget{{Scope:scope.Global()},{Scope:scope.Brand("a")},{Scope:scope.Brand("missing")}})
	if len(results)!=3||results[0].Err!=nil||results[0].Result.Rotated!=2||results[1].Err!=nil||results[1].Result.Rotated!=2||!results[2].Result.Missing{t.Fatal(results)}
	r,err:=settings.Rotate(ctx,n,d);if err!=nil||r.Rotated!=0||r.Version!=3{t.Fatal(r,err)}
	usage,err:=settings.InspectKeyUsage(ctx,n,d);if err!=nil||len(usage)!=1||usage[0].KeyID!="new"||usage[0].Count!=2{t.Fatal(usage,err)}
	s,err:=settings.Refresh(ctx,n,d);if err!=nil||s.Value.Secret!="private-value"||!s.Value.Enabled{t.Fatal(err)}
	if _,err=settings.Update(ctx,n,d,func(v *secrets)error{v.Secret="changed";return nil});!errors.Is(err,settings.ErrLockedSetting){t.Fatal(err)}
	b,err:=json.Marshal(s);if err!=nil||strings.Contains(string(b),"private-value")||strings.Contains(string(b),"enabled"){t.Fatal("snapshot JSON leak")}
	for _,format:=range []string{"%v","%+v","%#v"}{if strings.Contains(fmt.Sprintf(format,s),"private-value"){t.Fatal("snapshot log leak")}}
	if strings.Contains(fmt.Sprintf("%#v",d),"private-value"){t.Fatal("definition log leak")}
}
func TestRotationFailureDoesNotCommit(t *testing.T){
	ctx:=context.Background();store:=memory.New()
	keys:=map[string][]byte{"old":bytes.Repeat([]byte{1},32),"new":bytes.Repeat([]byte{2},32)}
	old,_:=encryption.New("old",keys);next,_:=old.WithActive("new")
	d:=settings.Define("payments",secrets{"one","two",true})
	m:=settings.New(store,settings.WithEncryption(old));if err:=settings.Register(m,d);err!=nil{t.Fatal(err)}
	if _,err:=settings.Update(ctx,m,d,func(v *secrets)error{return nil});err!=nil{t.Fatal(err)}
	k:=repository.GroupKey{Scope:"global",Group:"payments"}
	before,err:=store.Load(ctx,k);if err!=nil{t.Fatal(err)}
	before.Values["second"]=json.RawMessage(`{"kid":"old","data":"AAAA"}`)
	before,err=store.CompareAndSwap(ctx,k,before.Version,before);if err!=nil{t.Fatal(err)}
	n:=settings.New(store,settings.WithEncryption(next));if err=settings.Register(n,d);err!=nil{t.Fatal(err)}
	r,err:=settings.Rotate(ctx,n,d);if !errors.Is(err,settings.ErrEncryptionFailed)||r.Rotated!=0{t.Fatal(r,err)}
	after,err:=store.Load(ctx,k);if err!=nil||after.Version!=before.Version||!bytes.Equal(after.Values["secret"],before.Values["secret"]){t.Fatal("partial write",err)}
}
type conflictStore struct{repository.Repository}
func(c conflictStore) CompareAndSwap(context.Context,repository.GroupKey,uint64,repository.Record)(repository.Record,error){return repository.Record{},repository.ErrVersionConflict}
func TestRotationReportsConflict(t *testing.T){
	ctx:=context.Background();store:=memory.New()
	keys:=map[string][]byte{"old":bytes.Repeat([]byte{1},32),"new":bytes.Repeat([]byte{2},32)}
	old,_:=encryption.New("old",keys);next,_:=old.WithActive("new")
	d:=settings.Define("payments",secrets{"one","two",true})
	m:=settings.New(store,settings.WithEncryption(old));if err:=settings.Register(m,d);err!=nil{t.Fatal(err)}
	if _,err:=settings.Update(ctx,m,d,func(v *secrets)error{return nil});err!=nil{t.Fatal(err)}
	n:=settings.New(conflictStore{store},settings.WithEncryption(next));if err:=settings.Register(n,d);err!=nil{t.Fatal(err)}
	r,err:=settings.Rotate(ctx,n,d);if !errors.Is(err,settings.ErrVersionConflict)||r.Rotated!=0{t.Fatal(r,err)}
}
