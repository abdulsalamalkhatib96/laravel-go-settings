package encryption

import(
	"encoding/json"
	"fmt"
	"log/slog"
)

// Never expose internal AEAD state or key material through common formatters.
func(k Keyring) Format(w fmt.State,verb rune){fmt.Fprint(w,"EncryptionKeyring{redacted}")}
func(k Keyring) MarshalJSON()([]byte,error){return json.Marshal("EncryptionKeyring{redacted}")}
func(k Keyring) LogValue()slog.Value{return slog.StringValue("EncryptionKeyring{redacted}")}
