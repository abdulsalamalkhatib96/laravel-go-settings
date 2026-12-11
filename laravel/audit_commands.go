package laravel

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	framework "go.laravel.com"
	"go.laravel.com/console"
)

// AuditAuthorizer must authenticate the operator and authorize the exact
// operation, group and scope. Return a trusted actor ID or an error.
type AuditAuthorizer func(context.Context, string, string, scope.Scope) (string, error)

type AuditGroup struct {
	name string
	history func(context.Context, *settings.Manager, uint64, int, ...settings.Option) ([]audit.Entry, error)
	restore func(context.Context, *settings.Manager, uint64, uint64, ...settings.Option) (uint64, error)
}

// BindAuditGroup exposes only a specifically chosen typed definition. It
// does not grant access; Options.AuthorizeAudit must authorize every call.
func BindAuditGroup[T any](d *settings.Definition[T]) (AuditGroup, error) {
	if d == nil {
		return AuditGroup{}, settings.ErrInvalidType
	}
	return AuditGroup{
		name: d.Group(),
		history: func(ctx context.Context, m *settings.Manager, before uint64, limit int, opts ...settings.Option) ([]audit.Entry, error) {
			return settings.AuditHistory(ctx, m, d, before, limit, opts...)
		},
		restore: func(ctx context.Context, m *settings.Manager, version, expected uint64, opts ...settings.Option) (uint64, error) {
			s, err := settings.RestoreVersion(ctx, m, d, version, expected, opts...)
			return s.Version, err
		},
	}, nil
}

type auditCommand struct {
	pkg *Package
	operation string
	kind, id string
	before, expected uint64
	limit int
	confirm bool
}

func (c *auditCommand) Name() string { return "settings:" + c.operation }
func (c *auditCommand) Description() string {
	if c.operation == "restore" {
		return "Restore approved non-secret fields from a retained version"
	}
	return "Read authorized settings audit metadata"
}
func (c *auditCommand) Arguments() []framework.Argument {
	args := []framework.Argument{{Name: "GROUP", Required: true}}
	if c.operation == "restore" {
		args = append(args, framework.Argument{Name: "VERSION", Required: true})
	}
	return args
}
func (c *auditCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.kind, "scope", "", "Explicit global, brand, tenant or user scope")
	flags.StringVar(&c.id, "id", "", "Identifier for non-global scope")
	if c.operation == "restore" {
		flags.Uint64Var(&c.expected, "expected", 0, "Required current version")
		flags.BoolVar(&c.confirm, "confirm", false, "Confirm the new version write")
	} else {
		flags.Uint64Var(&c.before, "before", 0, "Exclusive version cursor")
		flags.IntVar(&c.limit, "limit", 50, "Maximum entries (1..100)")
	}
}

func (c *auditCommand) target() (scope.Scope, error) {
	var target scope.Scope
	switch c.kind {
	case "global":
		if c.id != "" {
			return target, settings.ErrUnknownScope
		}
		target = scope.Global()
	case "brand":
		target = scope.Brand(c.id)
	case "tenant":
		target = scope.Tenant(c.id)
	case "user":
		target = scope.User(c.id)
	default:
		return target, settings.ErrUnknownScope
	}
	_, err := target.Key()
	return target, err
}

func (c *auditCommand) Run(ctx context.Context, out *console.Console) error {
	if len(out.Args) == 0 {
		return console.Usagef("GROUP is required")
	}
	group, ok := c.pkg.auditGroups[out.Args[0]]
	if !ok {
		return console.Usagef("group is not registered for audit commands")
	}
	target, err := c.target()
	if err != nil {
		return err
	}
	actor, err := c.pkg.options.AuthorizeAudit(ctx, c.operation, group.name, target)
	if err != nil {
		return err
	}
	if strings.TrimSpace(actor) == "" {
		return audit.ErrActorRequired
	}
	ctx = audit.WithActor(ctx, actor)
	opt := settings.WithScope(target)
	if c.operation == "history" {
		entries, err := group.history(ctx, c.pkg.manager, c.before, c.limit, opt)
		if err != nil {
			return err
		}
		rows := make([][]string, 0, len(entries))
		for _, e := range entries {
			rows = append(rows, []string{fmt.Sprint(e.Version), e.Operation, e.Actor, e.At.UTC().Format("2006-01-02T15:04:05Z")})
		}
		out.Table([]string{"Version", "Operation", "Actor", "UTC"}, rows)
		return nil
	}
	if len(out.Args) != 2 || !c.confirm || c.expected == 0 {
		return console.Usagef("VERSION, --expected and --confirm are required")
	}
	version, err := strconv.ParseUint(out.Args[1], 10, 64)
	if err != nil || version == 0 || version >= c.expected {
		return settings.ErrInvalidValue
	}
	newVersion, err := group.restore(ctx, c.pkg.manager, version, c.expected, opt)
	if err != nil {
		return err
	}
	out.Line(fmt.Sprintf("Restored approved fields; committed version %d", newVersion))
	return nil
}
