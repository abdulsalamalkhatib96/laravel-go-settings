// Package laravel integrates the dependency-free settings core with Laravel Go.
package laravel

import (
	"context"
	"flag"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	framework "go.laravel.com"
	"go.laravel.com/console"
)

type Options struct {
	// EnableCommands registers the metadata-only settings:list command.
	EnableCommands bool
	// Audit commands are registered only for explicitly bound groups.
	AuditGroups []AuditGroup
	AuthorizeAudit AuditAuthorizer
}

// Package registers an explicitly application-owned manager. The caller owns
// storage setup, migrations, authorization and client shutdown. Construct a
// different manager for every application that needs isolated configuration.
type Package struct {
	manager *settings.Manager
	options Options
	auditGroups map[string]AuditGroup
}

func New(manager *settings.Manager, options Options) (*Package, error) {
	if manager == nil {
		return nil, settings.ErrRepositoryUnavailable
	}
	groups := make(map[string]AuditGroup, len(options.AuditGroups))
	for _, group := range options.AuditGroups {
		if group.name == "" || group.history == nil || group.restore == nil || options.AuthorizeAudit == nil {
			return nil, settings.ErrInvalidValue
		}
		if _, exists := groups[group.name]; exists {
			return nil, settings.ErrDuplicateGroup
		}
		groups[group.name] = group
	}
	options.AuditGroups = nil
	return &Package{manager: manager, options: options, auditGroups: groups}, nil
}

func (p *Package) Register(app *framework.Registrar) error {
	if p == nil || p.manager == nil {
		return settings.ErrRepositoryUnavailable
	}
	app.Services(p.manager)
	if p.options.EnableCommands {
		app.Commands(&listCommand{manager: p.manager})
	}
	if len(p.auditGroups) > 0 {
		app.Commands(&auditCommand{pkg: p, operation: "history"}, &auditCommand{pkg: p, operation: "restore"})
	}
	return nil
}

// From resolves the settings manager from the current framework app context.
// Missing registration is a programming error, as with framework.ServicesOf.
func From(ctx context.Context) *settings.Manager {
	return framework.ServicesOf[*settings.Manager](ctx)
}

type listCommand struct {
	manager *settings.Manager
}

func (*listCommand) Name() string                    { return "settings:list" }
func (*listCommand) Description() string             { return "List registered settings groups (no values)" }
func (*listCommand) Arguments() []framework.Argument { return nil }
func (*listCommand) Flags(*flag.FlagSet)              {}

func (c *listCommand) Run(ctx context.Context, out *console.Console) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rows := make([][]string, 0)
	for _, name := range c.manager.GroupNames() {
		rows = append(rows, []string{name})
	}
	out.Table([]string{"Group"}, rows)
	return nil
}

var _ framework.Package = (*Package)(nil)
