package binaries

// SetUnionOpening sets the hook OpenUnion calls while it holds the sources shared, until reset is called.
func SetUnionOpening(f func()) (reset func()) {
	unionOpening = f
	return func() { unionOpening = func() {} }
}
