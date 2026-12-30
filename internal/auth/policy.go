package auth

import (
	"strings"

	"github.com/hardiksethi22/tslinks/internal/store"
)

// CanRead enforces namespace read_policy for caller.
// Cross-tailnet shared callers are denied unless explicitly listed in an allowlist policy.
func CanRead(ns store.Namespace, caller Identity) bool {
	if caller.Login == "" && !caller.Tagged {
		return false
	}
	if caller.Shared {
		return ns.ReadPolicy == store.ReadPolicyAllowlist && inAllowlist(ns.Allowlist, caller)
	}
	if caller.IsAdmin {
		return true
	}
	if !caller.Tagged && ns.OwnerLogin != "" && strings.EqualFold(caller.Login, ns.OwnerLogin) {
		return true
	}
	switch ns.ReadPolicy {
	case store.ReadPolicyTailnet:
		return true
	case store.ReadPolicyOwnerOnly:
		return false
	case store.ReadPolicyAllowlist:
		return inAllowlist(ns.Allowlist, caller)
	default:
		return false
	}
}

// CanEdit enforces namespace edit_policy for caller.
// Cross-tailnet shared callers are denied unless explicitly listed in an allowlist policy.
func CanEdit(ns store.Namespace, caller Identity) bool {
	if caller.Login == "" && !caller.Tagged {
		return false
	}
	if caller.Shared {
		return ns.EditPolicy == store.EditPolicyAllowlist && inAllowlist(ns.Allowlist, caller)
	}
	if caller.IsAdmin {
		return true
	}
	if !caller.Tagged && ns.OwnerLogin != "" && strings.EqualFold(caller.Login, ns.OwnerLogin) {
		return true
	}
	switch ns.EditPolicy {
	case store.EditPolicySharedTailnet:
		return !caller.Tagged && caller.Login != ""
	case store.EditPolicyOwnerOnly:
		return false
	case store.EditPolicyAllowlist:
		return inAllowlist(ns.Allowlist, caller)
	default:
		return false
	}
}

// CanManageNamespace reports whether caller may edit namespace metadata or policies.
func CanManageNamespace(ns store.Namespace, caller Identity) bool {
	if caller.Shared {
		return false
	}
	if caller.IsAdmin {
		return true
	}
	return !caller.Tagged && caller.Login != "" && ns.OwnerLogin != "" && strings.EqualFold(caller.Login, ns.OwnerLogin)
}

// CanManageGlobalNamespaces reports whether caller may create or delete namespaces.
func CanManageGlobalNamespaces(caller Identity) bool {
	if caller.Shared {
		return false
	}
	return caller.IsAdmin
}

func inAllowlist(entries []string, caller Identity) bool {
	for _, raw := range entries {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "tag:") {
			if caller.Shared {
				continue
			}
			for _, t := range caller.Tags {
				if strings.EqualFold(t, entry) {
					return true
				}
			}
			continue
		}
		if !caller.Tagged && caller.Login != "" && strings.EqualFold(caller.Login, entry) {
			return true
		}
	}
	return false
}
