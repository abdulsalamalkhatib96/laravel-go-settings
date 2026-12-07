package integration

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/redisstore"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
	"github.com/redis/go-redis/v9"
)

type advancedStorageMode string

const (
	advancedStorageSafe advancedStorageMode = "safe"
	advancedStorageFast advancedStorageMode = "fast"
)

type advancedStorageSecret string

type advancedStorageNested struct {
	Enabled bool              `json:"enabled"`
	Retries []int             `json:"retries"`
	Labels  map[string]string `json:"labels"`
}

type advancedStorageSettings struct {
	Sequence uint64                `settings:"sequence"`
	Nested   advancedStorageNested `settings:"nested"`
	Window   time.Duration         `settings:"window"`
	Zone     *time.Location        `settings:"zone"`
	Mode     advancedStorageMode   `settings:"mode"`
	Secret   advancedStorageSecret `settings:"secret" encrypted:"true"`
	Minimum  int                   `settings:"minimum"`
	Maximum  int                   `settings:"maximum"`
}

func runAdvancedStorage(t *testing.T, ctx context.Context, repo repository.Repository) {
	t.Helper()
	reg := codec.NewRegistry()
	if err := codec.Register[time.Duration](reg, codec.Duration{}); err != nil {
		t.Fatal(err)
	}
	if err := codec.Register[*time.Location](reg, codec.Location{}); err != nil {
		t.Fatal(err)
	}
	if err := codec.Register[advancedStorageMode](reg, codec.Enum(advancedStorageSafe, advancedStorageFast)); err != nil {
		t.Fatal(err)
	}
	if err := codec.Register[advancedStorageSecret](reg, codec.Text(
		func(v advancedStorageSecret) (string, error) { return "encoded:" + string(v), nil },
		func(s string) (advancedStorageSecret, error) {
			if !strings.HasPrefix(s, "encoded:") {
				return "", errors.New("invalid secret representation")
			}
			return advancedStorageSecret(strings.TrimPrefix(s, "encoded:")), nil
		},
	)); err != nil {
		t.Fatal(err)
	}
	keyring, err := encryption.New("integration", map[string][]byte{"integration": bytes.Repeat([]byte{0x42}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation("Asia/Dubai")
	if err != nil {
		t.Fatal(err)
	}
	defaults := advancedStorageSettings{
		Sequence: ^uint64(0),
		Nested: advancedStorageNested{
			Enabled: true,
			Retries: []int{0, 1, 3},
			Labels:  map[string]string{"language": "العربية", "empty": ""},
		},
		Window:  90 * time.Second,
		Zone:    zone,
		Mode:    advancedStorageSafe,
		Secret:  "integration-private-token",
		Minimum: 10,
		Maximum: 20,
	}
	group := fmt.Sprintf("advanced_%d", time.Now().UnixNano())
	key := repository.GroupKey{Scope: "global", Group: group}
	m := settings.New(repo, settings.WithEncryption(keyring))
	d := settings.Define(group, defaults, settings.WithCodecs(reg), settings.WithStrictJSON()).
		WithRule("maximum", "range", func(v advancedStorageSettings) bool { return v.Maximum >= v.Minimum })
	if err = settings.Register(m, d); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(ctx, m, d)
	if err != nil {
		t.Fatal(err)
	}
	s, err = settings.Save(ctx, m, d, s)
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != 1 {
		t.Fatalf("initial version: got %d, want 1", s.Version)
	}
	fresh, err := settings.Refresh(ctx, m, d)
	if err != nil || !reflect.DeepEqual(fresh.Value, defaults) {
		t.Fatalf("advanced types did not roundtrip through repository: %#v, %v", fresh.Value, err)
	}
	record, err := repo.Load(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if string(record.Values["sequence"]) != "18446744073709551615" || string(record.Values["window"]) != `"1m30s"` || string(record.Values["zone"]) != `"Asia/Dubai"` || string(record.Values["mode"]) != `"safe"` {
		t.Fatalf("wire types changed: sequence=%s, window=%s, zone=%s, mode=%s", record.Values["sequence"], record.Values["window"], record.Values["zone"], record.Values["mode"])
	}
	if bytes.Contains(record.Values["secret"], []byte("integration-private-token")) || bytes.Contains(record.Values["secret"], []byte("encoded:")) {
		t.Fatal("custom codec output was persisted without encryption")
	}
	fresh.Value.Minimum = 21
	if _, err = settings.Save(ctx, m, d, fresh); !errors.Is(err, settings.ErrInvalidValue) {
		t.Fatalf("cross-field validation did not reject write: %v", err)
	}
	afterFailure, err := repo.Load(ctx, key)
	if err != nil || !reflect.DeepEqual(record, afterFailure) {
		t.Fatalf("invalid write changed persisted data or version: %v", err)
	}
	fresh.Value.Minimum = 10
	fresh.Value.Zone = nil
	fresh.Value.Mode = advancedStorageFast
	fresh.Value.Window = 250 * time.Millisecond
	fresh.Value.Nested.Enabled = false
	s, err = settings.Save(ctx, m, d, fresh)
	if err != nil {
		t.Fatal(err)
	}
	got, err := settings.Refresh(ctx, m, d)
	if err != nil || got.Version != 2 || !reflect.DeepEqual(got.Value, fresh.Value) {
		t.Fatalf("nullable/enum update failed: version=%d, value=%#v, err=%v", got.Version, got.Value, err)
	}
	if got.Value.Zone != nil || got.Value.Sequence != ^uint64(0) {
		t.Fatal("nullable state or uint64 precision was lost")
	}
	stored, err := repo.Load(ctx, key)
	if err != nil || string(stored.Values["zone"]) != "null" {
		t.Fatalf("nil location was not persisted as null: %v", err)
	}
}

func TestAdvancedTypesStorage(t *testing.T) {
	cases := []struct {
		name, driver, dsn string
		dialect           sqlstore.Dialect
	}{
		{"sqlite", "sqlite3", "", sqlstore.SQLite},
		{"mysql", "mysql", os.Getenv("SETTINGS_TEST_MYSQL"), sqlstore.MySQL},
		{"postgres", "pgx", os.Getenv("SETTINGS_TEST_POSTGRES"), sqlstore.PostgreSQL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dialect != sqlstore.SQLite && tc.dsn == "" {
				t.Skip("service not configured")
			}
			if tc.dialect == sqlstore.SQLite {
				tc.dsn = filepath.Join(t.TempDir(), "advanced.db") + "?_busy_timeout=10000"
			}
			db, err := sql.Open(tc.driver, tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			if tc.dialect == sqlstore.SQLite {
				db.SetMaxOpenConns(1)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err = db.PingContext(ctx); err != nil {
				t.Fatal(err)
			}
			repo, err := sqlstore.New(db, tc.dialect)
			if err != nil {
				t.Fatal(err)
			}
			if err = repo.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			// Each subtest owns a unique group in a disposable integration DB.
			// Do not clear tables: other sequential tests manage their own data.
			runAdvancedStorage(t, ctx, repo)
		})
	}
	t.Run("redis", func(t *testing.T) {
		addr := os.Getenv("SETTINGS_TEST_REDIS")
		if addr == "" {
			t.Skip("SETTINGS_TEST_REDIS not set")
		}
		client := redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1})
		t.Cleanup(func() { client.Close() })
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := client.Ping(ctx).Err(); err != nil {
			t.Fatal(err)
		}
		prefix := fmt.Sprintf("settings-advanced-test:%d", time.Now().UnixNano())
		repo, err := redisstore.New(func(ctx context.Context, script string, keys []string, args ...any) (any, error) {
			return client.Eval(ctx, script, keys, args...).Result()
		}, prefix)
		if err != nil {
			t.Fatal(err)
		}
		runAdvancedStorage(t, ctx, repo)
	})
}
