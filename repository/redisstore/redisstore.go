// Package redisstore provides atomic Redis persistence without owning a Redis client.
package redisstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

// EvalFunc adapts a client such as go-redis. It must return Redis bulk strings as
// string or []byte and propagate transport/server errors unchanged.
type EvalFunc func(ctx context.Context, script string, keys []string, args ...any)(any,error)

type Store struct { eval EvalFunc; prefix string }
var _ repository.Repository = (*Store)(nil)

func New(eval EvalFunc,prefix string)(*Store,error){
	if eval==nil||strings.TrimSpace(prefix)==""||len(prefix)>128{return nil,errors.New("settings: invalid Redis configuration")}
	return &Store{eval:eval,prefix:prefix},nil
}

func(s *Store) key(k repository.GroupKey)(string,error){
	if k.Scope==""||len(k.Scope)>512||k.Group==""||len(k.Group)>64{return "",repository.ErrInvalidRecord}
	b,err:=json.Marshal([]string{k.Scope,k.Group});if err!=nil{return "",err}
	h:=sha256.Sum256(b)
	return s.prefix+":group:"+hex.EncodeToString(h[:]),nil
}

const loadScript = `
local v = redis.call('HGET',KEYS[1],'version')
if not v then
  if redis.call('EXISTS',KEYS[1]) == 1 then return 'X' end
  return 'N'
end
local d = redis.call('HGET',KEYS[1],'deleted')
local p = redis.call('HGET',KEYS[1],'payload')
if not p or (d ~= '0' and d ~= '1') then return 'X' end
return d .. ':' .. v .. ':' .. p
`

// Compare decimal version strings instead of Lua numbers: Lua doubles cannot
// distinguish all 64-bit integer versions. All mutations touch exactly one key.
const writeScript = `
local v = redis.call('HGET',KEYS[1],'version')
if ARGV[1] == '0' then
  if redis.call('EXISTS',KEYS[1]) == 1 then return 'C' end
else
  if not v or v ~= ARGV[1] or redis.call('HGET',KEYS[1],'deleted') ~= ARGV[2] then return 'C' end
end
redis.call('HSET',KEYS[1],'version',ARGV[3],'deleted',ARGV[4],'payload',ARGV[5])
return 'O'
`

func(s *Store) run(ctx context.Context,script,key string,args ...any)(string,error){
	if err:=ctx.Err();err!=nil{return "",err}
	value,err:=s.eval(ctx,script,[]string{key},args...);if err!=nil{return "",err}
	switch v:=value.(type){case string:return v,nil;case []byte:return string(v),nil;default:return "",fmt.Errorf("%w: unexpected Redis response",repository.ErrInvalidRecord)}
}

type row struct{ record repository.Record; deleted bool }
func(s *Store) read(ctx context.Context,k repository.GroupKey)(row,error){
	key,err:=s.key(k);if err!=nil{return row{},err}
	result,err:=s.run(ctx,loadScript,key);if err!=nil{return row{},err}
	if result=="N"{return row{},repository.ErrNotFound}
	p:=strings.SplitN(result,":",3)
	if len(p)!=3||(p[0]!="0"&&p[0]!="1"){return row{},repository.ErrInvalidRecord}
	v,err:=strconv.ParseUint(p[1],10,63);if err!=nil||v==0{return row{},repository.ErrInvalidRecord}
	var r repository.Record
	if json.Unmarshal([]byte(p[2]),&r)!=nil||r.Version!=v{return row{},repository.ErrInvalidRecord}
	return row{record:r.Clone(),deleted:p[0]=="1"},nil
}

func(s *Store) Load(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	r,err:=s.read(ctx,k);if err!=nil{return repository.Record{},err}
	if r.deleted{return repository.Record{},repository.ErrNotFound}
	return r.record,nil
}

func(s *Store) Create(ctx context.Context,k repository.GroupKey,r repository.Record)(repository.Record,error){
	old,err:=s.read(ctx,k)
	if err==nil{
		if !old.deleted{return repository.Record{},repository.ErrVersionConflict}
		return s.replace(ctx,k,old.record.Version,r,true,false)
	}
	if !errors.Is(err,repository.ErrNotFound){return repository.Record{},err}
	return s.replace(ctx,k,0,r,false,false)
}

func(s *Store) replace(ctx context.Context,k repository.GroupKey,v uint64,r repository.Record,wasDeleted,deleteNow bool)(repository.Record,error){
	key,err:=s.key(k);if err!=nil{return repository.Record{},err}
	next,err:=repository.Next(r,v);if err!=nil{return repository.Record{},err}
	b,err:=json.Marshal(next);if err!=nil{return repository.Record{},repository.ErrInvalidRecord}
	oldFlag,newFlag:="0","0"
	if wasDeleted{oldFlag="1"};if deleteNow{newFlag="1"}
	result,err:=s.run(ctx,writeScript,key,strconv.FormatUint(v,10),oldFlag,strconv.FormatUint(next.Version,10),newFlag,string(b))
	if err!=nil{return repository.Record{},err}
	switch result{case "O":return next,nil;case "C":return repository.Record{},repository.ErrVersionConflict;default:return repository.Record{},repository.ErrInvalidRecord}
}

func(s *Store) CompareAndSwap(ctx context.Context,k repository.GroupKey,v uint64,r repository.Record)(repository.Record,error){
	if v==0{return repository.Record{},repository.ErrVersionConflict}
	return s.replace(ctx,k,v,r,false,false)
}

func(s *Store) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{
	if v==0{return repository.ErrVersionConflict}
	_,err:=s.replace(ctx,k,v,repository.Record{},false,true)
	return err
}
