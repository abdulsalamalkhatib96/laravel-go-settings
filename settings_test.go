package settings_test

import(
	"context"
	"errors"
	"sync"
	"testing"
	"github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
)
type config struct{
	Count int `settings:"count"`
	Names []string `settings:"names"`
	Secret string `settings:"secret" encrypted:"true"`
}
func setup(t *testing.T)(*settings.Manager,*settings.Definition[config],*memory.Store){
	t.Helper()
	r:=memory.New();e,err:=encryption.New("k1",map[string][]byte{"k1":make([]byte,32)})
	if err!=nil{t.Fatal(err)}
	m:=settings.New(r,settings.WithEncryption(e));d:=settings.Define("example",config{Names:[]string{"default"},Secret:"secret-value"})
	if err=settings.Register(m,d);err!=nil{t.Fatal(err)};return m,d,r
}
func TestIsolationAndConflict(t *testing.T){
	ctx:=context.Background();m,d,r:=setup(t)
	a,err:=settings.Load(ctx,m,d);if err!=nil{t.Fatal(err)}
	b,err:=settings.Load(ctx,m,d);if err!=nil{t.Fatal(err)}
	a.Value.Names[0]="changed"
	if b.Value.Names[0]!="default"{t.Fatal("shared defaults")}
	if _,err=settings.Save(ctx,m,d,a);err!=nil{t.Fatal(err)}
	if _,err=settings.Save(ctx,m,d,b);!errors.Is(err,settings.ErrVersionConflict){t.Fatalf("expected conflict: %v",err)}
	rec,err:=r.Load(ctx,repository.GroupKey{Scope:"global",Group:"example"});if err!=nil{t.Fatal(err)}
	if string(rec.Values["secret"])==`"secret-value"`{t.Fatal("plaintext secret")}
	exp,err:=settings.Export(ctx,m,d);if err!=nil{t.Fatal(err)};if _,ok:=exp["secret"];ok{t.Fatal("secret exported")}
	brand,err:=settings.Load(ctx,m,d,settings.WithScope(scope.Brand("A")));if err!=nil||brand.Value.Names[0]!="default"{t.Fatal("scope leak",err)}
	if _,err=settings.Save(ctx,m,d,a,settings.WithScope(scope.Brand("A")));!errors.Is(err,settings.ErrInvalidSnapshot){t.Fatal(err)}
	if err=settings.Lock(ctx,m,d,"names");err!=nil{t.Fatal(err)}
	if _,err=settings.Reset(ctx,m,d);!errors.Is(err,settings.ErrLockedSetting){t.Fatal(err)}
}
func TestConcurrentUpdates(t *testing.T){
	ctx:=context.Background();m,d,_:=setup(t)
	var wg sync.WaitGroup
	for i:=0;i<20;i++{wg.Add(1);go func(){defer wg.Done();for{
		_,err:=settings.Update(ctx,m,d,func(c *config)error{c.Count++;return nil})
		if errors.Is(err,settings.ErrVersionConflict){continue};if err!=nil{t.Error(err)};return
	}}()}
	wg.Wait()
	s,err:=settings.Load(ctx,m,d);if err!=nil||s.Value.Count!=20{t.Fatalf("lost update: %v %v",s.Value.Count,err)}
}
func TestCancellation(t *testing.T){
	m,d,_:=setup(t);ctx,cancel:=context.WithCancel(context.Background());cancel()
	_,err:=settings.Load(ctx,m,d);if !errors.Is(err,context.Canceled){t.Fatal(err)}
}
