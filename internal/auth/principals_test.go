package auth

import (
	"context"
	"testing"
)

func TestPrincipal_Can_HasPermission(t *testing.T) {
	p := Principal{Kind: KindHuman, Permissions: HumanPermissions}
	perms := []Permission{PermCreateSession, PermListSessions, PermAttachSession, PermStopSession, PermSendInput}
	for _, perm := range perms {
		if !p.Can(perm) {
			t.Errorf("human principal should have permission %s", perm)
		}
	}
}

func TestPrincipal_Can_LacksPermission(t *testing.T) {
	p := Principal{Kind: KindOpenclaw, Permissions: OpenclawPermissions}
	denied := []Permission{PermStopSession, PermSendInput}
	for _, perm := range denied {
		if p.Can(perm) {
			t.Errorf("openclaw principal should NOT have permission %s", perm)
		}
	}
}

func TestPrincipal_Can_EmptyPermissions(t *testing.T) {
	p := Principal{Kind: KindHuman, Permissions: nil}
	if p.Can(PermCreateSession) {
		t.Error("principal with nil permissions should not have any permission")
	}

	p2 := Principal{Kind: KindHuman, Permissions: []Permission{}}
	if p2.Can(PermCreateSession) {
		t.Error("principal with empty permissions should not have any permission")
	}
}

func TestHumanPermissions_Contains(t *testing.T) {
	expected := []Permission{PermCreateSession, PermListSessions, PermAttachSession, PermStopSession, PermSendInput}
	if len(HumanPermissions) != len(expected) {
		t.Fatalf("HumanPermissions has %d items, want %d", len(HumanPermissions), len(expected))
	}
	for _, perm := range expected {
		found := false
		for _, hp := range HumanPermissions {
			if hp == perm {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("HumanPermissions missing %s", perm)
		}
	}
}

func TestOpenclawPermissions_Excludes(t *testing.T) {
	allowed := []Permission{PermCreateSession, PermListSessions, PermAttachSession}
	denied := []Permission{PermStopSession, PermSendInput}

	for _, perm := range allowed {
		found := false
		for _, op := range OpenclawPermissions {
			if op == perm {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("OpenclawPermissions should contain %s", perm)
		}
	}

	for _, perm := range denied {
		for _, op := range OpenclawPermissions {
			if op == perm {
				t.Errorf("OpenclawPermissions should NOT contain %s (security invariant)", perm)
			}
		}
	}
}

func TestWithPrincipal_PrincipalFromCtx_RoundTrip(t *testing.T) {
	original := Principal{Kind: KindHuman, Permissions: HumanPermissions}
	ctx := WithPrincipal(context.Background(), original)

	got, ok := PrincipalFromCtx(ctx)
	if !ok {
		t.Fatal("PrincipalFromCtx returned false for context with principal")
	}
	if got.Kind != original.Kind {
		t.Errorf("Kind = %v, want %v", got.Kind, original.Kind)
	}
	if len(got.Permissions) != len(original.Permissions) {
		t.Fatalf("Permissions length = %d, want %d", len(got.Permissions), len(original.Permissions))
	}
	for i, perm := range got.Permissions {
		if perm != original.Permissions[i] {
			t.Errorf("Permissions[%d] = %s, want %s", i, perm, original.Permissions[i])
		}
	}
}

func TestPrincipalFromCtx_Missing(t *testing.T) {
	p, ok := PrincipalFromCtx(context.Background())
	if ok {
		t.Error("PrincipalFromCtx should return false for empty context")
	}
	if p.Kind != 0 || p.Permissions != nil {
		t.Error("PrincipalFromCtx should return zero Principal for empty context")
	}
}
