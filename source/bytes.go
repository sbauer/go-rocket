package source

import (
	"bytes"
	"errors"
	"io"
)

// ByteSource is used when you have a slice of bytes that need parsing.
type ByteSource struct {
	reader *bytes.Reader
	error  error
}

func (byteSource *ByteSource) Error() error {
	return byteSource.error
}

func (byteSource *ByteSource) Reader() io.Reader {
	if byteSource.reader == nil {
		return nil
	}
	return byteSource.reader
}

// FromBytes returns a source for a byte slice
func FromBytes(data []byte) Source {
	source := &ByteSource{}

	if data == nil {
		source.error = errors.New("nil bytes found")
	} else {
		source.reader = bytes.NewReader(data)
	}

	return source
}
