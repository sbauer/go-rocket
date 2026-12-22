package rocket

import (
	"errors"
	"fmt"
)

var (
	// ErrCRCMismatch reports that a replay section's computed CRC32 did not
	// match its stored CRC32.
	ErrCRCMismatch = errors.New("CRC mismatch")
	// ErrUnsupportedAttribute reports that network decoding encountered an
	// attribute or product attribute whose wire format is not yet supported.
	ErrUnsupportedAttribute = errors.New("unsupported attribute")
	// ErrUnknownClass reports that network decoding encountered an object or
	// class with no known class mapping or spawn trajectory.
	ErrUnknownClass = errors.New("unknown class")
)

// CRCMismatchError reports a CRC32 validation failure for a replay section.
type CRCMismatchError struct {
	Section  string
	Stored   uint32
	Computed uint32
}

func (e *CRCMismatchError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s CRC mismatch: stored 0x%08x, computed 0x%08x", e.Section, e.Stored, e.Computed)
}

func (e *CRCMismatchError) Is(target error) bool {
	return target == ErrCRCMismatch
}
