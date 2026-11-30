package platform

import "testing"

func TestWinAssocQuerySafe(t *testing.T) {
	// Querying association state must never panic or mutate the system.
	_ = IsFileAssociated()
}
