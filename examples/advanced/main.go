// Run with: go run ./examples/advanced
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

type Currency string

const (
	AED Currency = "AED"
	USD Currency = "USD"
)

// Monetary amounts here are integer minor units; no floating point is used.
type PaymentSettings struct {
	Enabled    bool           `settings:"enabled"`
	MinDeposit int64          `settings:"min_deposit"`
	MaxDeposit int64          `settings:"max_deposit"`
	Currency   Currency       `settings:"currency"`
	Timeout    time.Duration  `settings:"timeout"`
	Zone       *time.Location `settings:"zone"`
}

func (p PaymentSettings) Validate() error {
	if p.MinDeposit <= 0 || p.Timeout <= 0 {
		return errors.New("minimum deposit and timeout must be positive")
	}
	return nil
}

func run() error {
	registry := codec.NewRegistry()
	if err := codec.Register(registry, codec.Duration{}); err != nil {
		return err
	}
	if err := codec.Register(registry, codec.Location{}); err != nil {
		return err
	}
	if err := codec.Register(registry, codec.Enum(AED, USD)); err != nil {
		return err
	}
	definition := settings.Define("payments", PaymentSettings{
		Enabled: true, MinDeposit: 100, MaxDeposit: 10000, Currency: AED,
		Timeout: 30 * time.Second, Zone: time.UTC,
	}, settings.WithCodecs(registry), settings.WithStrictJSON()).
		WithRule("max_deposit", "range", func(p PaymentSettings) bool {
			return p.MaxDeposit >= p.MinDeposit
		})
	manager := settings.New(memory.New())
	if err := settings.Register(manager, definition); err != nil {
		return err
	}
	ctx := context.Background()
	snapshot, err := settings.Update(ctx, manager, definition, func(p *PaymentSettings) error {
		p.Enabled = false // Explicit false survives; it does not mean "use default".
		p.Timeout = 90 * time.Second
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("enabled=%t timeout=%s currency=%s zone=%s version=%d\n",
		snapshot.Value.Enabled, snapshot.Value.Timeout, snapshot.Value.Currency,
		snapshot.Value.Zone, snapshot.Version)

	_, err = settings.Update(ctx, manager, definition, func(p *PaymentSettings) error {
		p.MaxDeposit = p.MinDeposit - 1
		return nil
	})
	var validation *settings.ValidationError
	if !errors.As(err, &validation) {
		return fmt.Errorf("expected a validation error, got %v", err)
	}
	for _, violation := range validation.Violations {
		fmt.Printf("rejected field=%s code=%s\n", violation.Field, violation.Code)
	}
	current, err := settings.Refresh(ctx, manager, definition)
	if err != nil {
		return err
	}
	fmt.Printf("version after rejected update=%d\n", current.Version)
	return nil
}

func main() {
	if err := run(); err != nil {
		panic(err)
	}
}
