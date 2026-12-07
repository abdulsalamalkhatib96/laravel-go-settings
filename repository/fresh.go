package repository

import "context"

// FreshReader is an optional capability for decorators that cache reads.
// It must bypass all cache layers and return the authoritative record.
type FreshReader interface {
	LoadFresh(context.Context, GroupKey) (Record,error)
}

func LoadFresh(ctx context.Context,r Repository,k GroupKey)(Record,error){
	if fresh,ok:=r.(FreshReader);ok{return fresh.LoadFresh(ctx,k)}
	return r.Load(ctx,k)
}
