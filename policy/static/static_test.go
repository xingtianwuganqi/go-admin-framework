package static

import (
	"context"
	"testing"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

func TestPolicyExplicitPermissions(t *testing.T) {
	p, err := New(map[string][]string{
		"viewer": {"users:list", "users:read"},
		"ops":    {"wallets:action:grant-credits"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cases := []struct {
		actor core.Principal
		req   core.AccessRequest
		want  bool
	}{
		{core.Principal{ID: "1", Roles: []string{"viewer"}}, core.AccessRequest{Resource: "users", Operation: core.OpList}, true},
		{core.Principal{ID: "1", Roles: []string{"viewer"}}, core.AccessRequest{Resource: "users", Operation: core.OpUpdate}, false},
		{core.Principal{ID: "1", Roles: []string{"unknown"}}, core.AccessRequest{Resource: "users", Operation: core.OpRead}, false},
		{core.Principal{ID: "1", Roles: []string{"ops"}}, core.AccessRequest{Resource: "wallets", Operation: core.OpAction, Action: "grant-credits"}, true},
		{core.Principal{ID: "1", Roles: []string{"ops"}}, core.AccessRequest{Resource: "wallets", Operation: core.OpAction, Action: "other"}, false},
		{core.Principal{ID: "", Roles: []string{"viewer"}}, core.AccessRequest{Resource: "users", Operation: core.OpList}, false},
		{core.Principal{ID: "1", Roles: []string{"viewer"}}, core.AccessRequest{Resource: "", Operation: core.OpList}, false},
	}
	for i, tc := range cases {
		got, err := p.Allowed(ctx, tc.actor, tc.req)
		if err != nil || got != tc.want {
			t.Fatalf("case %d: got=%v err=%v", i, got, err)
		}
	}
}

func TestPolicyValidation(t *testing.T) {
	if _, err := New(map[string][]string{"": {"users:list"}}); err == nil {
		t.Fatal("empty role accepted")
	}
	if _, err := New(map[string][]string{"viewer": {"users list"}}); err == nil {
		t.Fatal("invalid permission accepted")
	}
	if _, err := New(map[string][]string{"viewer": {""}}); err == nil {
		t.Fatal("empty permission accepted")
	}
}
