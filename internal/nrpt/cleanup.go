package nrpt

import "errors"

// IsCleanupError reports that removing Volna's rules could not be confirmed,
// including when Apply returned both the installation and rollback errors.
func IsCleanupError(err error) bool {
	return errors.Is(err, errCleanup)
}
