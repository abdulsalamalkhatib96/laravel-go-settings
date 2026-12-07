package encryption

import (
	"encoding/json"
	"sort"
)

// Rotator authenticates ciphertext before reporting its key or rewrapping it.
// An unchanged result must be an independent copy of the original ciphertext.
type Rotator interface {
	Encrypter
	ActiveKeyID() string
	Rewrap(ciphertext, aad []byte) (rewrapped []byte, changed bool, err error)
	AuthenticatedKeyID(ciphertext, aad []byte) (string, error)
}

var _ Rotator = (*Keyring)(nil)

func(k *Keyring) ActiveKeyID()string { if k==nil{return ""};return k.active }
func(k *Keyring) KeyIDs()[]string {
	if k==nil{return nil}
	ids:=make([]string,0,len(k.keys))
	for id:=range k.keys{ids=append(ids,id)}
	sort.Strings(ids);return ids
}

// WithActive returns a new immutable keyring. Existing readers keep their keyring.
// Deploy the combined keyset to all readers before switching the active key.
func(k *Keyring) WithActive(id string)(*Keyring,error){
	if k==nil||k.keys[id]==nil{return nil,ErrEncryptionFailed}
	return &Keyring{active:id,keys:k.keys},nil
}

func(k *Keyring) AuthenticatedKeyID(data,aad []byte)(string,error){
	var e envelope
	if json.Unmarshal(data,&e)!=nil{return "",ErrEncryptionFailed}
	p,err:=k.Open(data,aad);if err!=nil{return "",ErrEncryptionFailed}
	clear(p)
	return e.Key,nil
}
func(k *Keyring) Rewrap(data,aad []byte)([]byte,bool,error){
	var e envelope
	if json.Unmarshal(data,&e)!=nil{return nil,false,ErrEncryptionFailed}
	p,err:=k.Open(data,aad);if err!=nil{return nil,false,ErrEncryptionFailed}
	defer clear(p)
	if e.Key==k.active{return append([]byte(nil),data...),false,nil}
	out,err:=k.Seal(p,aad);if err!=nil{return nil,false,ErrEncryptionFailed}
	return out,true,nil
}
