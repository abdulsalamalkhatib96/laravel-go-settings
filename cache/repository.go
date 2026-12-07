package cache

import(
	"context"
	"errors"
	"sync"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

// Repository is a read-through decorator. Every mutation goes to the source.
// Cache failures never replace authoritative results or cause write retries.
type Repository struct{
	source repository.Repository
	backend Backend
	cfg Config
	mu sync.Mutex
	flights map[repository.GroupKey]chan struct{}
}
var _ repository.Repository=(*Repository)(nil)
var _ repository.FreshReader=(*Repository)(nil)

func New(source repository.Repository,backend Backend,cfg Config)(*Repository,error){
	if source==nil||backend==nil||cfg.TTL<time.Millisecond||cfg.CacheTimeout<=0||
		(cfg.Mode!=BoundedStaleness&&cfg.Mode!=Strong){return nil,ErrInvalidConfig}
	return &Repository{source:source,backend:backend,cfg:cfg,flights:make(map[repository.GroupKey]chan struct{})},nil
}

func(r *Repository) report(op string){if r.cfg.OnError!=nil{r.cfg.OnError(op)}}
func(r *Repository) probe(ctx context.Context,k repository.GroupKey)(string,*repository.Record,error){
	c,cancel:=context.WithTimeout(ctx,r.cfg.CacheTimeout);defer cancel()
	return r.backend.Probe(c,k,r.cfg.TTL)
}
func(r *Repository) fill(ctx context.Context,k repository.GroupKey,token string,rec repository.Record){
	c,cancel:=context.WithTimeout(ctx,r.cfg.CacheTimeout);defer cancel()
	if err:=r.backend.Fill(c,k,token,rec);err!=nil{r.report("fill")}
}
// Invalidate removes a group and its in-flight reservation. It uses a bounded
// independent context after committed or ambiguous writes, even if the caller
// was cancelled. Manual callers may pass a context to control the operation.
func(r *Repository) Invalidate(ctx context.Context,k repository.GroupKey)error{
	c,cancel:=context.WithTimeout(ctx,r.cfg.CacheTimeout);defer cancel()
	err:=r.backend.Invalidate(c,k);if err!=nil{r.report("invalidate")};return err
}
func(r *Repository) invalidateAfter(ctx context.Context,k repository.GroupKey){
	_ = r.Invalidate(context.WithoutCancel(ctx),k)
}

func(r *Repository) LoadFresh(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	return repository.LoadFresh(ctx,r.source,k)
}
func(r *Repository) Load(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	if err:=ctx.Err();err!=nil{return repository.Record{},err}
	if r.cfg.Mode==Strong{return r.LoadFresh(ctx,k)}
	// Coalesce same-key misses in this process; waiters can cancel independently.
	// Flights are ephemeral and always removed, including on a panic.
	for{
		_,rec,err:=r.probe(ctx,k)
		if ctx.Err()!=nil{return repository.Record{},ctx.Err()}
		if err!=nil{r.report("probe");return r.LoadFresh(ctx,k)}
		if rec!=nil{
			if rec.Version!=0{return rec.Clone(),nil}
			r.report("invalid_entry");return r.LoadFresh(ctx,k)
		}
		r.mu.Lock()
		if done:=r.flights[k];done!=nil{
			r.mu.Unlock()
			select{case <-ctx.Done():return repository.Record{},ctx.Err();case <-done:continue}
		}
		done:=make(chan struct{});r.flights[k]=done;r.mu.Unlock()
		return r.lead(ctx,k,done)
	}
}
func(r *Repository) lead(ctx context.Context,k repository.GroupKey,done chan struct{})(repository.Record,error){
	defer func(){r.mu.Lock();delete(r.flights,k);close(done);r.mu.Unlock()}()
	// Recheck after acquiring flight leadership: another reader may have filled.
	t,rec,err:=r.probe(ctx,k)
	if err!=nil{r.report("probe");return r.LoadFresh(ctx,k)}
	if rec!=nil&&rec.Version!=0{return rec.Clone(),nil}
	token:=t
	result,err:=r.LoadFresh(ctx,k)
	// Missing records and errors are never cached. Authoritative errors propagate.
	if err!=nil{return repository.Record{},err}
	if token!=""&&ctx.Err()==nil{r.fill(ctx,k,token,result)}
	return result,nil
}

func(r *Repository) Create(ctx context.Context,k repository.GroupKey,rec repository.Record)(repository.Record,error){
	result,err:=r.source.Create(ctx,k,rec)
	r.invalidateAfter(ctx,k)
	return result,err
}
func(r *Repository) CompareAndSwap(ctx context.Context,k repository.GroupKey,v uint64,rec repository.Record)(repository.Record,error){
	result,err:=r.source.CompareAndSwap(ctx,k,v,rec)
	r.invalidateAfter(ctx,k)
	return result,err
}
func(r *Repository) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{
	err:=r.source.Delete(ctx,k,v)
	r.invalidateAfter(ctx,k)
	return err
}

// TransactionalRepository retains the optional transaction capability. A plain
// decorator does not claim to support transactions if its source cannot.
type TransactionalRepository struct{
	*Repository
	tx repository.Transactional
}
var _ repository.Transactional=(*TransactionalRepository)(nil)
func NewTransactional(source repository.Transactional,backend Backend,cfg Config)(*TransactionalRepository,error){
	r,err:=New(source,backend,cfg);if err!=nil{return nil,err}
	return &TransactionalRepository{Repository:r,tx:source},nil
}
type tracking struct{
	repository.Repository
	mu sync.Mutex
	keys map[repository.GroupKey]struct{}
}
func(t *tracking) mark(k repository.GroupKey){t.mu.Lock();t.keys[k]=struct{}{};t.mu.Unlock()}
func(t *tracking) Create(ctx context.Context,k repository.GroupKey,v repository.Record)(repository.Record,error){t.mark(k);return t.Repository.Create(ctx,k,v)}
func(t *tracking) CompareAndSwap(ctx context.Context,k repository.GroupKey,v uint64,rec repository.Record)(repository.Record,error){t.mark(k);return t.Repository.CompareAndSwap(ctx,k,v,rec)}
func(t *tracking) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{t.mark(k);return t.Repository.Delete(ctx,k,v)}
func(r *TransactionalRepository) Transact(ctx context.Context,fn func(repository.Repository)error)error{
	if fn==nil{return errors.New("settings cache: nil transaction callback")}
	keys:=map[repository.GroupKey]struct{}{}
	err:=r.tx.Transact(ctx,func(tx repository.Repository)error{
		return fn(&tracking{Repository:tx,keys:keys})
	})
	// Invalidate only after the transaction finishes; also on ambiguous commit.
	// Transaction callbacks must not retain or use the supplied repository after return.
	for k:=range keys{r.invalidateAfter(ctx,k)}
	return err
}

