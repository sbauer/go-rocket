package source

import (
	"errors"
	"io/ioutil"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFileSourceError_Should_Return_Error(t *testing.T) {
	badFileSource := &FileSource{error: errors.New("bad file")}

	assert.NotNil(t, badFileSource.Error())
	if badFileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", badFileSource.Reader())
	}
}

func TestFileSource_Should_Return_Error_If_No_File(t *testing.T) {
	fileSource := FromFile("../samples/not.there")

	assert.NotNil(t, fileSource.Error())
	if fileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", fileSource.Reader())
	}
}

func TestFileSource_Should_Return_Error_And_Nil_Reader_On_Read_Failure(t *testing.T) {
	dir, err := ioutil.TempDir("", "go-rocket-source-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	fileSource := FromFile(dir)

	assert.NotNil(t, fileSource.Error())
	if fileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", fileSource.Reader())
	}
}

func TestFileSource_Should_Read_Valid_File_With_Len(t *testing.T) {
	file, err := ioutil.TempFile("", "go-rocket-source-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file.Name())

	want := []byte("replay-data")
	if _, err := file.Write(want); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	fileSource := FromFile(file.Name())
	assert.Nil(t, fileSource.Error())
	assert.NotNil(t, fileSource.Reader())

	sized, ok := fileSource.Reader().(interface{ Len() int })
	assert.True(t, ok, "reader should implement Len() int")
	assert.Equal(t, len(want), sized.Len())

	got, err := ioutil.ReadAll(fileSource.Reader())
	assert.Nil(t, err)
	assert.Equal(t, want, got)
}
