// Package encryption provides versioned authenticated encryption using AES-256-GCM.
package encryption

import(
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
)

var ErrEncryptionFailed=errors.New("settings: encryption failed")
type Encrypter interface{
	Seal([]byte,[]byte)([]byte,error)
	Open([]byte,[]byte)([]byte,error)
}
type Keyring struct{ active string; keys map[string]cipher.AEAD }
type envelope struct{ Key string `json:"kid"`; Data []byte `json:"data"` }
func New(active string,keys map[string][]byte)(*Keyring,error){
	if active==""{return nil,ErrEncryptionFailed}
	k:=&Keyring{active:active,keys:make(map[string]cipher.AEAD,len(keys))}
	seen:=map[[32]byte]bool{}
	for id,key:=range keys{
		if id==""||len(key)!=32{return nil,ErrEncryptionFailed}
		fingerprint:=sha256.Sum256(key);if seen[fingerprint]{return nil,ErrEncryptionFailed};seen[fingerprint]=true
		b,err:=aes.NewCipher(key);if err!=nil{return nil,ErrEncryptionFailed}
		g,err:=cipher.NewGCM(b);if err!=nil{return nil,ErrEncryptionFailed};k.keys[id]=g
	}
	if k.keys[active]==nil{return nil,ErrEncryptionFailed}
	return k,nil
}
func(k *Keyring) Seal(plain,aad []byte)([]byte,error){
	if k==nil||k.keys[k.active]==nil{return nil,ErrEncryptionFailed}
	g:=k.keys[k.active];nonce:=make([]byte,g.NonceSize())
	if _,err:=io.ReadFull(rand.Reader,nonce);err!=nil{return nil,ErrEncryptionFailed}
	return json.Marshal(envelope{k.active,g.Seal(nonce,nonce,plain,aad)})
}
func(k *Keyring) Open(data,aad []byte)([]byte,error){
	if k==nil{return nil,ErrEncryptionFailed}
	var e envelope
	if json.Unmarshal(data,&e)!=nil{return nil,ErrEncryptionFailed}
	g:=k.keys[e.Key];if g==nil||len(e.Data)<g.NonceSize()+g.Overhead(){return nil,ErrEncryptionFailed}
	p,err:=g.Open(nil,e.Data[:g.NonceSize()],e.Data[g.NonceSize():],aad)
	if err!=nil{return nil,ErrEncryptionFailed};return p,nil
}
