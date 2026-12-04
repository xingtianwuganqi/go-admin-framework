package core

import "context"

// Dashboard is the optional read-only landing page contract.
type Dashboard struct {
	Cards func(ctx context.Context, actor Principal) ([]StatCard, error)
}

// StatCard is one safe aggregate. Values must already be formatted and
// redacted by the host.
type StatCard struct {
	Label       string
	Value       string
	Description string
}
