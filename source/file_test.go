package source

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFileSourceError_Should_Return_Error(t *testing.T) {
	badFileSource := &FileSource{error: errors.New("bad file")}

	if badFileSource.Error() == nil {
		t.Fatal("expected error from FileSource")
	}
	if badFileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", badFileSource.Reader())
	}
}

func TestFileSource_Should_Return_Error_If_No_File(t *testing.T) {
	fileSource := FromFile("../samples/not.there")

	if fileSource.Error() == nil {
		t.Fatal("expected error for missing file")
	}
	if fileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", fileSource.Reader())
	}
}

func TestFileSource_Should_Return_Error_And_Nil_Reader_On_Read_Failure(t *testing.T) {
	dir := t.TempDir()

	fileSource := FromFile(dir)

	if fileSource.Error() == nil {
		t.Fatal("expected error when reading a directory")
	}
	if fileSource.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", fileSource.Reader())
	}
}

func TestFileSource_Should_Read_Valid_File_With_Len(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replay.replay")
	want := []byte("replay-data")
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}

	fileSource := FromFile(path)
	if fileSource.Error() != nil {
		t.Fatalf("unexpected error: %v", fileSource.Error())
	}
	if fileSource.Reader() == nil {
		t.Fatal("expected non-nil reader")
	}

	sized, ok := fileSource.Reader().(interface{ Len() int })
	if !ok {
		t.Fatal("reader should implement Len() int")
	}
	if sized.Len() != len(want) {
		t.Fatalf("Len() = %d, want %d", sized.Len(), len(want))
	}

	got, err := io.ReadAll(fileSource.Reader())
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
