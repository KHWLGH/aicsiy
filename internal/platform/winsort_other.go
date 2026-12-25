//go:build !windows

package platform

// CompareLogicalNames falls back to the portable pure-Go natural comparator on non-Windows OSes.
func CompareLogicalNames(a, b string) (int, bool) {
	return 0, false
}

// LogicalSortKey falls back to pure-Go natural comparison on non-Windows OSes.
func LogicalSortKey(_ string) ([]byte, bool) {
	return nil, false
}
