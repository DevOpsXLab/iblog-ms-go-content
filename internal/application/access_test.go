package application

import (
	"testing"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/policy"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

func TestAuthorize(t *testing.T) {
	night := policy.Policy{Name: "no edits at night", Resource: "post", Action: "update", Effect: "deny", Priority: 1,
		Root: &policy.Group{Operator: "and", Conditions: []policy.Condition{{Field: "env.time", Operator: "gte", Value: []string{"22:00"}}}}}
	owner := policy.Policy{Name: "owner edits", Resource: "post", Action: "update", Effect: "allow", Priority: 10,
		Root: &policy.Group{Operator: "and", Conditions: []policy.Condition{{Field: "resource.owner_id", Operator: "eq", Value: []string{"$user.id"}}}}}
	curator := policy.Policy{Name: "curators", Resource: "label", Action: "write", Effect: "allow", Priority: 5, Roles: []string{"curator"}}
	ps := []policy.Policy{night, owner, curator}

	day := Caller{UserID: 7, Env: map[string]any{"time": "10:00"}, Policies: ps}
	if ok, err := day.Authorize("post", "update", 7); err != nil || !ok {
		t.Fatalf("owner by day: %v %v", ok, err)
	}
	if ok, err := day.Authorize("post", "update", 8); err != nil || ok {
		t.Fatalf("someone else's post: %v %v", ok, err)
	}
	late := Caller{UserID: 7, Env: map[string]any{"time": "23:10"}, Policies: ps}
	if _, err := late.Authorize("post", "update", 7); !errs.Is(err, "access.denied") {
		t.Fatalf("owner at night: %v", err)
	}
	admin := Caller{UserID: 1, Perms: []string{"*"}, Env: map[string]any{"time": "23:10"}, Policies: ps}
	if _, err := admin.Authorize("post", "update", 7); !errs.Is(err, "access.denied") {
		t.Fatalf("a deny binds admins too: %v", err)
	}
	if ok, _ := (Caller{UserID: 3, Roles: []string{"curator"}, Policies: ps}).Authorize("label", "write", 0); !ok {
		t.Fatal("curator role allowed by policy")
	}
	if ok, _ := (Caller{UserID: 3, Policies: ps}).Authorize("label", "write", 0); ok {
		t.Fatal("plain user")
	}
	if ok, _ := (Caller{UserID: 3, Perms: []string{"label.write"}}).Authorize("label", "write", 0); !ok {
		t.Fatal("no policies: permissions decide")
	}
	// No env sent (an internal caller): env conditions fail, nothing denied.
	if _, err := (Caller{UserID: 7, Policies: ps}).Authorize("post", "update", 7); err != nil {
		t.Fatalf("no env: %v", err)
	}
}
