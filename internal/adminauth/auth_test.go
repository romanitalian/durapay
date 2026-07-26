package adminauth

import "testing"

func TestRoleAtLeast(t *testing.T) {
	if !RoleAtLeast("admin", RoleAdmin) {
		t.Fatal("admin should pass admin")
	}
	if !RoleAtLeast("admin", RoleViewer) {
		t.Fatal("admin should pass viewer")
	}
	if RoleAtLeast("viewer", RoleOperator) {
		t.Fatal("viewer should not pass operator")
	}
	if !RoleAtLeast("operator", RoleOperator) {
		t.Fatal("operator should pass operator")
	}
}

func TestValidRole(t *testing.T) {
	if !ValidRole("admin") || !ValidRole("operator") || !ValidRole("viewer") {
		t.Fatal("expected valid roles")
	}
	if ValidRole("root") {
		t.Fatal("root must be invalid")
	}
}

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !CheckPassword(hash, "secret123") {
		t.Fatal("password should match")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("wrong password should fail")
	}
}
