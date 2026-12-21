package source

import (
	"bytes"
	"io"
	"io/ioutil"
	"os"
)

// FileSource represents a replay from a file system
type FileSource struct {
	reader *bytes.Reader
	error  error
}

// Error returns an error if present
func (fileSource *FileSource) Error() error {
	return fileSource.error
}

func (fileSource *FileSource) Reader() io.Reader {
	if fileSource.reader == nil {
		return nil
	}
	return fileSource.reader
}

// FromFile returns a source for a requested file
func FromFile(fileName string) Source {
	source := &FileSource{}
	file, err := os.Open(fileName)
	if err != nil {
		source.error = err
		return source
	}
	defer file.Close()

	data, readError := ioutil.ReadAll(file)
	if readError != nil {
		source.error = readError
		return source
	}

	source.reader = bytes.NewReader(data)
	return source
}
