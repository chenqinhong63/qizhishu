package types

import "testing"

func TestEmployeeRoleSitsBelowViewer(t *testing.T) {
	if !TenantRoleEmployee.IsValid() {
		t.Fatal("employee must be a valid tenant role")
	}
	if !TenantRoleViewer.HasPermission(TenantRoleEmployee) || !TenantRoleOwner.HasPermission(TenantRoleEmployee) {
		t.Fatal("every other role must satisfy an employee-level requirement")
	}
	for _, min := range []TenantRole{TenantRoleViewer, TenantRoleContributor, TenantRoleAdmin, TenantRoleOwner} {
		if TenantRoleEmployee.HasPermission(min) {
			t.Fatalf("employee must not satisfy %s", min)
		}
	}
	if TenantRole("").HasPermission(TenantRoleEmployee) {
		t.Fatal("an unknown role must not satisfy the employee floor")
	}
}
