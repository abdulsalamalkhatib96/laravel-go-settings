package migration_test

import(
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/migration"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

func TestAtomicHistoryAndRollback(t *testing.T){
	ctx:=context.Background();store:=memory.New();reg:=migration.NewRegistry()
	ref:=migration.Ref{Scope:scope.Global(),Group:"payments"}
	field:=migration.Field{Ref:ref,Name:"currency"}
	next:=migration.Field{Ref:ref,Name:"default_currency"}
	plain:=migration.Plain{}
	if err:=reg.Register(migration.Migration{Version:1,Name:"create_payments",Up:func(ctx context.Context,e *migration.Editor)error{
		if err:=e.CreateGroup(ctx,ref);err!=nil{return err};return e.Add(ctx,field,json.RawMessage(`"AED"`),plain)
	},Down:func(ctx context.Context,e *migration.Editor)error{return e.DropGroup(ctx,ref)}});err!=nil{t.Fatal(err)}
	if err:=reg.Register(migration.Migration{Version:2,Name:"rename_currency",Up:func(ctx context.Context,e *migration.Editor)error{return e.Rename(ctx,field,next.Name,plain)},Down:func(ctx context.Context,e *migration.Editor)error{return e.Rename(ctx,next,field.Name,plain)}});err!=nil{t.Fatal(err)}
	r,err:=migration.NewRunner(store,reg);if err!=nil{t.Fatal(err)}
	if err=r.Up(ctx);err!=nil{t.Fatal(err)}
	if err=r.Up(ctx);err!=nil{t.Fatal(err)}
	status,err:=r.Status(ctx);if err!=nil||len(status.Applied)!=2||len(status.Pending)!=0{t.Fatal(status,err)}
	rec,err:=store.Load(ctx,repository.GroupKey{Scope:"global",Group:"payments"});if err!=nil||string(rec.Values[next.Name])!=`"AED"`{t.Fatal(rec,err)}
	if err=r.Rollback(ctx,1);err!=nil{t.Fatal(err)}
	rec,err=store.Load(ctx,repository.GroupKey{Scope:"global",Group:"payments"});if err!=nil||string(rec.Values[field.Name])!=`"AED"`{t.Fatal(rec,err)}
	if err=r.Rollback(ctx,1);err!=nil{t.Fatal(err)}
	if _,err=store.Load(ctx,repository.GroupKey{Scope:"global",Group:"payments"});!errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
	if err=r.Up(ctx);err!=nil{t.Fatal(err)}
}
func TestFailureRollsBackDataAndJournal(t *testing.T){
	ctx:=context.Background();store:=memory.New();reg:=migration.NewRegistry();ref:=migration.Ref{Scope:scope.Global(),Group:"broken"}
	boom:=errors.New("failure")
	if err:=reg.Register(migration.Migration{Version:1,Name:"failure",Up:func(ctx context.Context,e *migration.Editor)error{if err:=e.CreateGroup(ctx,ref);err!=nil{return err};return boom}});err!=nil{t.Fatal(err)}
	r,_:=migration.NewRunner(store,reg)
	if err:=r.Up(ctx);!errors.Is(err,boom){t.Fatal(err)}
	if _,err:=store.Load(ctx,repository.GroupKey{Scope:"global",Group:"broken"});!errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
	s,err:=r.Status(ctx);if err!=nil||len(s.Applied)!=0{t.Fatal(s,err)}
}
func TestConcurrentRunners(t *testing.T){
	ctx:=context.Background();store:=memory.New();reg:=migration.NewRegistry();ref:=migration.Ref{Scope:scope.Global(),Group:"race"}
	if err:=reg.Register(migration.Migration{Version:1,Name:"create_race",Up:func(ctx context.Context,e *migration.Editor)error{return e.CreateGroup(ctx,ref)}});err!=nil{t.Fatal(err)}
	r,_:=migration.NewRunner(store,reg);var wg sync.WaitGroup
	for i:=0;i<8;i++{wg.Add(1);go func(){defer wg.Done();if err:=r.Up(ctx);err!=nil{t.Error(err)}}()}
	wg.Wait()
	s,err:=r.Status(ctx);if err!=nil||len(s.Applied)!=1{t.Fatal(s,err)}
	if err=r.Rollback(ctx,1);!errors.Is(err,migration.ErrIrreversible){t.Fatal(err)}
}
func TestEncryptedRenameRebindsAAD(t *testing.T){
	ctx:=context.Background();store:=memory.New();reg:=migration.NewRegistry()
	keyring,err:=encryption.New("k1",map[string][]byte{"k1":make([]byte,32)});if err!=nil{t.Fatal(err)}
	codec:=migration.Encrypted{Encrypter:keyring}
	from:=migration.Ref{Scope:scope.Global(),Group:"old_group"};to:=migration.Ref{Scope:scope.Global(),Group:"new_group"}
	f:=migration.Field{Ref:from,Name:"secret"}
	if err=reg.Register(migration.Migration{Version:1,Name:"encrypted_move",Up:func(ctx context.Context,e *migration.Editor)error{
		if err:=e.CreateGroup(ctx,from);err!=nil{return err}
		if err:=e.Add(ctx,f,json.RawMessage(`"example"`),codec);err!=nil{return err}
		return e.RenameGroup(ctx,from,to,map[string]migration.Codec{"secret":codec})
	}});err!=nil{t.Fatal(err)}
	r,_:=migration.NewRunner(store,reg);if err=r.Up(ctx);err!=nil{t.Fatal(err)}
	rec,err:=store.Load(ctx,repository.GroupKey{Scope:"global",Group:"new_group"});if err!=nil{t.Fatal(err)}
	if _,err=codec.Decode(f,rec.Values["secret"]);err==nil{t.Fatal("old AAD accepted")}
	p,err:=codec.Decode(migration.Field{Ref:to,Name:"secret"},rec.Values["secret"]);if err!=nil||string(p)!=`"example"`{t.Fatal(err)}
}
