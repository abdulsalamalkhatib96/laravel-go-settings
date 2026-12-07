package integration

import(
 "context"
 "database/sql"
 "fmt"
 "os"
 "path/filepath"
 "testing"
 "time"

 _ "github.com/go-sql-driver/mysql"
 _ "github.com/jackc/pgx/v5/stdlib"
 _ "github.com/mattn/go-sqlite3"
 "github.com/redis/go-redis/v9"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/migration"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
 "encoding/json"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/cache"
 "errors"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository/contracttest"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository/redisstore"
)

func testSQL(t *testing.T,driver,dsn string,dialect sqlstore.Dialect){
 t.Helper()
 contracttest.Run(t,func(t *testing.T)repository.Repository{
  if dialect==sqlstore.SQLite{dsn=filepath.Join(t.TempDir(),"settings.db")+"?_busy_timeout=10000"}
  db,err:=sql.Open(driver,dsn);if err!=nil{t.Fatal(err)}
  t.Cleanup(func(){db.Close()})
  // Serialize SQLite writers on one connection; CAS still arbitrates concurrent callers.
  if dialect==sqlstore.SQLite{db.SetMaxOpenConns(1)}
  ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);defer cancel()
  if err=db.PingContext(ctx);err!=nil{t.Fatal(err)}
  s,err:=sqlstore.New(db,dialect);if err!=nil{t.Fatal(err)}
  if err=s.Migrate(ctx);err!=nil{t.Fatal(err)}
  // Dedicated disposable integration database only.
  if _,err=db.ExecContext(ctx,"DELETE FROM settings_groups");err!=nil{t.Fatal(err)}
  return s
 })
}
func TestSQLite(t *testing.T){testSQL(t,"sqlite3","",sqlstore.SQLite)}
func TestMySQL(t *testing.T){
 dsn:=os.Getenv("SETTINGS_TEST_MYSQL");if dsn==""{t.Skip("SETTINGS_TEST_MYSQL not set")}
 testSQL(t,"mysql",dsn,sqlstore.MySQL)
}
func TestPostgreSQL(t *testing.T){
 dsn:=os.Getenv("SETTINGS_TEST_POSTGRES");if dsn==""{t.Skip("SETTINGS_TEST_POSTGRES not set")}
 testSQL(t,"pgx",dsn,sqlstore.PostgreSQL)
}
func TestRedis(t *testing.T){
 addr:=os.Getenv("SETTINGS_TEST_REDIS");if addr==""{t.Skip("SETTINGS_TEST_REDIS not set")}
 contracttest.Run(t,func(t *testing.T)repository.Repository{
  client:=redis.NewClient(&redis.Options{Addr:addr,MaxRetries:-1})
  t.Cleanup(func(){client.Close()})
  ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
  if err:=client.Ping(ctx).Err();err!=nil{t.Fatal(err)}
  prefix:=fmt.Sprintf("settings-test:%d",time.Now().UnixNano())
  s,err:=redisstore.New(func(ctx context.Context,script string,keys []string,args ...any)(any,error){
   return client.Eval(ctx,script,keys,args...).Result()
  },prefix)
  if err!=nil{t.Fatal(err)}
  return s
 })
}

func TestTransactionalMigrations(t *testing.T){
 cases:=[]struct{name,driver,dsn string;dialect sqlstore.Dialect}{
  {"sqlite","sqlite3","",sqlstore.SQLite},
  {"mysql","mysql",os.Getenv("SETTINGS_TEST_MYSQL"),sqlstore.MySQL},
  {"postgres","pgx",os.Getenv("SETTINGS_TEST_POSTGRES"),sqlstore.PostgreSQL},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){
  if tc.dialect!=sqlstore.SQLite&&tc.dsn==""{t.Skip("service not configured")}
  if tc.dialect==sqlstore.SQLite{tc.dsn=filepath.Join(t.TempDir(),"migration.db")}
  db,err:=sql.Open(tc.driver,tc.dsn);if err!=nil{t.Fatal(err)};defer db.Close()
  ctx:=context.Background()
  s,err:=sqlstore.New(db,tc.dialect);if err!=nil{t.Fatal(err)}
  if err=s.Migrate(ctx);err!=nil{t.Fatal(err)}
  if _,err=db.ExecContext(ctx,"DELETE FROM settings_groups");err!=nil{t.Fatal(err)}
  reg:=migration.NewRegistry()
  ref:=migration.Ref{Scope:scope.Global(),Group:"migration_test"}
  f:=migration.Field{Ref:ref,Name:"enabled"}
  if err=reg.Register(migration.Migration{Version:1,Name:"create_test",Up:func(ctx context.Context,e *migration.Editor)error{
   if err:=e.CreateGroup(ctx,ref);err!=nil{return err};return e.Add(ctx,f,json.RawMessage("true"),migration.Plain{})
  },Down:func(ctx context.Context,e *migration.Editor)error{return e.DropGroup(ctx,ref)}});err!=nil{t.Fatal(err)}
  runner,err:=migration.NewRunner(s,reg);if err!=nil{t.Fatal(err)}
  if err=runner.Up(ctx);err!=nil{t.Fatal(err)}
  status,err:=runner.Status(ctx);if err!=nil||len(status.Applied)!=1{t.Fatal(status,err)}
  boom:=errors.New("rollback probe")
  if err=reg.Register(migration.Migration{Version:2,Name:"failure_probe",Up:func(ctx context.Context,e *migration.Editor)error{if err:=e.Delete(ctx,f);err!=nil{return err};return boom}});err!=nil{t.Fatal(err)}
  if err=runner.Up(ctx);!errors.Is(err,boom){t.Fatal(err)}
  rec,err:=s.Load(ctx,repository.GroupKey{Scope:"global",Group:"migration_test"});if err!=nil||string(rec.Values["enabled"])!="true"{t.Fatal(rec,err)}
  if err=runner.Rollback(ctx,1);err!=nil{t.Fatal(err)}
  if _,err=s.Load(ctx,repository.GroupKey{Scope:"global",Group:"migration_test"});!errors.Is(err,repository.ErrNotFound){t.Fatal(err)}
 })}
}

func TestRedisCache(t *testing.T){
 addr:=os.Getenv("SETTINGS_TEST_REDIS");if addr==""{t.Skip("service not configured")}
 client:=redis.NewClient(&redis.Options{Addr:addr,MaxRetries:-1});defer client.Close()
 ctx:=context.Background()
 prefix:=fmt.Sprintf("settings-cache-test:%d",time.Now().UnixNano())
 b,err:=cache.NewRedis(func(ctx context.Context,script string,keys []string,args ...any)(any,error){return client.Eval(ctx,script,keys,args...).Result()},prefix);if err!=nil{t.Fatal(err)}
 k:=repository.GroupKey{Scope:"global",Group:"cache"}
 token,rec,err:=b.Probe(ctx,k,time.Second);if err!=nil||rec!=nil{t.Fatal(rec,err)}
 v:=repository.Record{Version:10,Values:map[string]json.RawMessage{"x":json.RawMessage("1")}}
 if err=b.Fill(ctx,k,token,v);err!=nil{t.Fatal(err)}
 v.Version=9;if err=b.Fill(ctx,k,token,v);err!=nil{t.Fatal(err)}
 _,rec,err=b.Probe(ctx,k,time.Second);if err!=nil||rec==nil||rec.Version!=10{t.Fatal(rec,err)}
 if err=b.Invalidate(ctx,k);err!=nil{t.Fatal(err)}
 token2,rec,err:=b.Probe(ctx,k,time.Second);if err!=nil||rec!=nil||token2==token{t.Fatal(rec,err)}
 if err=b.Fill(ctx,k,token,v);err!=nil{t.Fatal(err)}
 _,rec,err=b.Probe(ctx,k,time.Second);if err!=nil||rec!=nil{t.Fatal(rec,err)}
 if err=b.Fill(ctx,k,token2,v);err!=nil{t.Fatal(err)}
 time.Sleep(1100*time.Millisecond)
 _,rec,err=b.Probe(ctx,k,time.Second);if err!=nil||rec!=nil{t.Fatal(rec,err)}
}
