//go:build !(windows && amd64)

package bluetooth

import "github.com/Malzu22/tandem/iphone"

// New returns nil: only Windows is supported.
func New() iphone.Radio { return nil }
