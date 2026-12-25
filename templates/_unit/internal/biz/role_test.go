package biz

import (
	"errors"
	"reflect"
	"testing"
)

// A role grants only permissions from the catalog, spelled exactly.
func TestValidateGrants(t *testing.T) {
	for _, tc := range []struct {
		name   string
		grants []string
		want   error
	}{
		{"none", nil, nil},
		{"known permissions", []string{"users:read", "sessions:revoke"}, nil},
		{"unknown action", []string{"users:export"}, UnknownPermission},
		{"unknown among known", []string{"users:read", "billing:read", "roles:read"}, UnknownPermission},
		{"other letter case", []string{"Users:Read"}, UnknownPermission},
		{"wildcard", []string{"users:*"}, UnknownPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateGrants(tc.grants); !errors.Is(err, tc.want) {
				t.Errorf("validateGrants(%q) = %v, want %v", tc.grants, err, tc.want)
			}
		})
	}
}

// The audit trail names a role's new name and permissions, but only that
// its free-text description changed.
func TestRolePatchDetails(t *testing.T) {
	name, description, permissions := "support", "Call Ada on +62 811", []string{"users:read"}
	for _, tc := range []struct {
		name  string
		patch RolePatch
		want  map[string]any
	}{
		{"nothing", RolePatch{}, map[string]any{}},
		{"description", RolePatch{Description: &description}, map[string]any{"description_changed": true}},
		{"everything", RolePatch{Name: &name, Description: &description, Permissions: &permissions},
			map[string]any{"name": "support", "description_changed": true, "permissions": []string{"users:read"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rolePatchDetails(tc.patch); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rolePatchDetails = %v, want %v", got, tc.want)
			}
		})
	}
}
