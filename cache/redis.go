package cache

import(
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/redisstore"
)

// Redis stores one hash per group and uses single-key Lua scripts, including
// on Redis Cluster. The prefix must be separate from authoritative storage.
type Redis struct{eval redisstore.EvalFunc;prefix string}
var _ Backend=(*Redis)(nil)
func NewRedis(eval redisstore.EvalFunc,prefix string)(*Redis,error){
	if eval==nil||strings.TrimSpace(prefix)==""||len(prefix)>128{return nil,ErrInvalidConfig}
	return &Redis{eval:eval,prefix:prefix},nil
}
func(r *Redis) key(k repository.GroupKey)string{
	b,_:=json.Marshal([]string{k.Scope,k.Group})
	h:=sha256.Sum256(b)
	return r.prefix+":settings-cache:v1:"+hex.EncodeToString(h[:])
}
const probeScript = `
local token = redis.call('HGET',KEYS[1],'token')
if not token then
  redis.call('DEL',KEYS[1])
  redis.call('HSET',KEYS[1],'token',ARGV[1])
  redis.call('PEXPIRE',KEYS[1],ARGV[2])
  token = ARGV[1]
end
if redis.call('PTTL',KEYS[1]) < 0 then
  redis.call('DEL',KEYS[1])
  return 'X'
end
local p=redis.call('HGET',KEYS[1],'payload')
if p then return token .. ':' .. p end
return token .. ':'
`
// Version comparison uses decimal strings to avoid Lua double precision loss.
const fillScript = `
if redis.call('HGET',KEYS[1],'token') ~= ARGV[1] then return 'O' end
if redis.call('PTTL',KEYS[1]) <= 0 then return 'O' end
local old=redis.call('HGET',KEYS[1],'version')
local v=ARGV[2]
if old and (#old > #v or (#old == #v and old >= v)) then return 'O' end
redis.call('HSET',KEYS[1],'version',v,'payload',ARGV[3])
return 'O'
`
const invalidateScript = `redis.call('DEL',KEYS[1]); return 'O'`
func(r *Redis) run(ctx context.Context,script,key string,args ...any)(string,error){
	if err:=ctx.Err();err!=nil{return "",err}
	out,err:=r.eval(ctx,script,[]string{key},args...);if err!=nil{return "",err}
	switch v:=out.(type){case string:return v,nil;case []byte:return string(v),nil;default:return "",ErrInvalidEntry}
}
func(r *Redis) Probe(ctx context.Context,k repository.GroupKey,ttl time.Duration)(string,*repository.Record,error){
	if ttl<time.Millisecond{return "",nil,ErrInvalidConfig}
	token,err:=Token();if err!=nil{return "",nil,err}
	out,err:=r.run(ctx,probeScript,r.key(k),token,ttl.Milliseconds());if err!=nil{return "",nil,err}
	p:=strings.SplitN(out,":",2)
	if len(p)!=2||len(p[0])!=32{return "",nil,ErrInvalidEntry}
	if _,err=hex.DecodeString(p[0]);err!=nil{return "",nil,ErrInvalidEntry}
	if p[1]==""{return p[0],nil,nil}
	var rec repository.Record
	if json.Unmarshal([]byte(p[1]),&rec)!=nil||rec.Version==0{return "",nil,ErrInvalidEntry}
	return p[0],&rec,nil
}
func(r *Redis) Fill(ctx context.Context,k repository.GroupKey,token string,rec repository.Record)error{
	if token==""||rec.Version==0{return ErrInvalidEntry}
	b,err:=json.Marshal(rec);if err!=nil{return ErrInvalidEntry}
	out,err:=r.run(ctx,fillScript,r.key(k),token,strconv.FormatUint(rec.Version,10),string(b));if err!=nil{return err}
	if out!="O"{return ErrInvalidEntry};return nil
}
func(r *Redis) Invalidate(ctx context.Context,k repository.GroupKey)error{
	out,err:=r.run(ctx,invalidateScript,r.key(k));if err!=nil{return err}
	if out!="O"{return ErrInvalidEntry};return nil
}
