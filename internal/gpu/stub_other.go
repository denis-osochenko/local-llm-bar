//go:build !(linux && cgo)

package gpu

// OpenNVML is unavailable in this build.
func OpenNVML(index int) (Source, error) { return nil, ErrUnsupported }
