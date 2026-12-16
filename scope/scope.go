// Package scope defines isolated settings namespaces.
package scope

import (
	"encoding/base64"
	"errors"
	"strings"
)

var ErrUnknownScope = errors.New("settings: invalid scope")

type Scope struct{ kind, id string }

func Global() Scope          { return Scope{kind: "global"} }
func Brand(id string) Scope  { return Scope{"brand", id} }
func Tenant(id string) Scope { return Scope{"tenant", id} }
func User(id string) Scope   { return Scope{"user", id} }

// Custom creates an application namespace. Built-in kinds are reserved.
func Custom(kind, id string) Scope {
	switch kind {
	case "global", "tenant", "user", "brand":
		return Scope{}
	}
	return Scope{kind, id}
}
func (s Scope) Key() (string, error) {
	if s.kind == "global" && s.id == "" {
		return "global", nil
	}
	if s.kind == "" || s.kind == "global" || strings.TrimSpace(s.id) == "" || len(s.kind) > 64 || len(s.id) > 128 {
		return "", ErrUnknownScope
	}
	for _, c := range s.kind {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return "", ErrUnknownScope
		}
	}
	return s.kind + ":" + base64.RawURLEncoding.EncodeToString([]byte(s.id)), nil
}
