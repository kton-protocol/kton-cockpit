package binaries

// SetUnionOpening sets the hook OpenUnion calls while it holds the sources shared, until reset is called.
func SetUnionOpening(f func()) (reset func()) {
	unionOpening = f
	return func() { unionOpening = func() {} }
}

// HeldCounts are how many unions the memory index has opened and refreshed in this process.
func HeldCounts() (opens, refreshes int64) { return heldOpens.Load(), heldRefreshes.Load() }
