//go:build !volna_release

package bundle

// Direct go runs, tests and the build helper use the pinned upstream ZIP.
var embedded []byte

// Embedded reports whether the system engine is part of the application.
const Embedded = false
