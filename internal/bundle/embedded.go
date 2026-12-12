//go:build volna_release

package bundle

import _ "embed"

// The build overlays the verified six-file subset into the package. A release
// build without that overlay must fail rather than ship a network-only core.
//
//go:embed windows-amd64.zip
var embedded []byte

// Embedded reports whether the system engine is part of the application.
const Embedded = true
