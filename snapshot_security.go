package settings

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// SnapshotMetadata is a safe representation for routine logging and transport.
// It deliberately excludes all settings, not just known encrypted fields.
type SnapshotMetadata struct{
	Version uint64 `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}
func(s Snapshot[T]) Metadata()SnapshotMetadata{return SnapshotMetadata{s.Version,s.UpdatedAt}}

// MarshalJSON deliberately serializes metadata only. Use Export for explicitly
// requested non-secret settings; accessing Value directly bypasses redaction.
func(s Snapshot[T]) MarshalJSON()([]byte,error){return json.Marshal(s.Metadata())}
func(s Snapshot[T]) Format(w fmt.State,verb rune){fmt.Fprintf(w,"SettingsSnapshot{Version:%d, UpdatedAt:%s}",s.Version,s.UpdatedAt.UTC().Format(time.RFC3339Nano))}
func(s Snapshot[T]) LogValue()slog.Value{return slog.GroupValue(slog.Uint64("version",s.Version),slog.Time("updated_at",s.UpdatedAt))}

// Definition contains default values; prevent routine serialization/logging.
func(d Definition[T]) MarshalJSON()([]byte,error){return json.Marshal(struct{Group string `json:"group"`}{d.group})}
func(d Definition[T]) Format(w fmt.State,verb rune){fmt.Fprintf(w,"SettingsDefinition{Group:%q}",d.group)}
func(d Definition[T]) LogValue()slog.Value{return slog.GroupValue(slog.String("group",d.group))}
