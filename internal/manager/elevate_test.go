//go:build windows

package manager

import "testing"

// TestIsAdminNoError is a regression test: the previous SID-membership
// implementation failed with ERROR_CANNOT_IMPERSONATE when the process ran
// under an impersonation token.
func TestIsAdminNoError(t *testing.T) {
	if _, err := IsAdmin(); err != nil {
		t.Fatalf("IsAdmin returned an error: %v", err)
	}
}
