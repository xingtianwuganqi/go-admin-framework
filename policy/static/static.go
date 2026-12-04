// Package static implements a minimal, explicit role-to-permission Authorizer.
// There is no implicit superuser and unknown roles/permissions are denied.
package static

import (
	"context"
	"fmt"
	"strings"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

// Policy maps role names to explicit permission strings such as
// "users:list", "users:read" or "wallets:action:grant-credits".
type Policy struct {
	roles map[string]map[string]struct{}
}

// New builds a policy from role -> permissions. Empty permission lists and
// empty role names are rejected to prevent accidental configuration mistakes.
func New(roles map[string][]string) (*Policy, error) {
	p := &Policy{roles: make(map[string]map[string]struct{}, len(roles))}
	for role, perms := range roles {
		role = strings.TrimSpace(role)
		if role == "" {
			return nil, fmt.Errorf("policy: role name cannot be empty")
		}
		if _, dup := p.roles[role]; dup {
			return nil, fmt.Errorf("policy: duplicate role %q", role)
		}
		set := make(map[string]struct{}, len(perms))
		for _, perm := range perms {
			perm = strings.TrimSpace(perm)
			if perm == "" || strings.ContainsAny(perm, " \t\r\n") {
				return nil, fmt.Errorf("policy: role %q has an invalid permission", role)
			}
			set[perm] = struct{}{}
		}
		p.roles[role] = set
	}
	return p, nil
}

// Allowed implements core.Authorizer.
func (p *Policy) Allowed(_ context.Context, actor core.Principal, req core.AccessRequest) (bool, error) {
	if p == nil || actor.ID == "" {
		return false, nil
	}
	perm := permission(req)
	if perm == "" {
		return false, nil
	}
	for _, role := range actor.Roles {
		perms, ok := p.roles[role]
		if !ok {
			continue
		}
		if _, ok := perms[perm]; ok {
			return true, nil
		}
	}
	return false, nil
}

// Permission returns the canonical permission key for a request.
func Permission(req core.AccessRequest) string { return permission(req) }

func permission(req core.AccessRequest) string {
	if req.Resource == "" {
		return ""
	}
	if req.Operation == core.OpAction {
		if req.Action == "" {
			return ""
		}
		return req.Resource + ":action:" + req.Action
	}
	if req.Operation == "" {
		return ""
	}
	return req.Resource + ":" + string(req.Operation)
}
