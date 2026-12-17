package application

import (
	"github.com/iBlog/iblog-ms-go-content/internal/domain/policy"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// Authorize decides resource.action for c on something ownerID owns (0: no
// owner) the way the monolith's Guard did: the access policies first, then
// c's permissions. A policy that denies it is an error, for the owner too
// (the built-in owner rules only apply once no policy said no). granted
// reports whether a policy or a permission allows it beyond those rules.
func (c Caller) Authorize(resource, action string, ownerID int64) (granted bool, err error) {
	attrs := map[string]any{}
	if ownerID != 0 {
		attrs["owner_id"] = ownerID
	}
	d := policy.Decide(policy.Request{
		UserID: c.UserID, Roles: append([]string{"user"}, c.Roles...), Can: c.Can,
		Resource: resource, Action: action, Attrs: attrs, Env: c.Env,
	}, c.Policies)
	if d.Denied() {
		return false, errs.Forbidden("access.denied", "%s.%s is not allowed for you right now", resource, action)
	}
	return d.Allowed, nil
}
