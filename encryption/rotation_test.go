package encryption_test

import(
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
)
func TestRotationAndAuthentication(t *testing.T){
	old:=bytes.Repeat([]byte{1},32);next:=bytes.Repeat([]byte{2},32)
	k,err:=encryption.New("old",map[string][]byte{"old":old,"new":next});if err!=nil{t.Fatal(err)}
	aad:=[]byte("scope/group/field")
	cipher,err:=k.Seal([]byte("secret"),aad);if err!=nil{t.Fatal(err)}
	newRing,err:=k.WithActive("new");if err!=nil{t.Fatal(err)}
	if k.ActiveKeyID()!="old"{t.Fatal("original modified")}
	if _,_,err=newRing.Rewrap(cipher,[]byte("different field"));err==nil{t.Fatal("AAD mismatch accepted")}
	rotated,changed,err:=newRing.Rewrap(cipher,aad);if err!=nil||!changed{t.Fatal(changed,err)}
	id,err:=newRing.AuthenticatedKeyID(rotated,aad);if err!=nil||id!="new"{t.Fatal(id,err)}
	p,err:=k.Open(rotated,aad);if err!=nil||string(p)!="secret"{t.Fatal(err)}
	again,changed,err:=newRing.Rewrap(rotated,aad);if err!=nil||changed||!bytes.Equal(again,rotated){t.Fatal(changed,err)}
	again[0]='!';if bytes.Equal(again,rotated){t.Fatal("alias")}
	var envelope map[string]any;if err=json.Unmarshal(rotated,&envelope);err!=nil{t.Fatal(err)}
	envelope["kid"]="old";bad,_:=json.Marshal(envelope)
	if _,err=newRing.AuthenticatedKeyID(bad,aad);err==nil{t.Fatal("tampered key ID accepted")}
	onlyNew,_:=encryption.New("new",map[string][]byte{"new":next})
	if _,err=onlyNew.Open(cipher,aad);err==nil{t.Fatal("removed key accepted")}
	if got:=fmt.Sprintf("%#v",*newRing);got!="EncryptionKeyring{redacted}"{t.Fatal("keyring format not redacted")}
}
