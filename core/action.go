package core

import "context"

// Action is a host-defined business operation attached to a record.
type Action struct {
	Name           string
	Label          string
	ConfirmMessage string
	Fields         []Field // Create visibility marks an input for this action
	Handler        ActionHandler
}

// ActionInput is passed to the host service. The host must re-check the
// business state (TOCTOU) and the actor's authority before mutating anything.
type ActionInput struct {
	Actor          Principal
	RecordID       string
	Values         map[string]any
	IdempotencyKey string
}

// ActionHandler runs synchronously. It must be idempotent with respect to
// IdempotencyKey when the operation is safety critical.
type ActionHandler func(context.Context, ActionInput) (ActionResult, error)

// ActionResult is a safe, user-visible completion message.
type ActionResult struct {
	Message string
}
