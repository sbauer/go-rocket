package source

import (
	"bytes"
	"io"
	"testing"
)

func TestFromBytes_Should_Return_A_Source_With_Error_If_Nil_Data(t *testing.T) {
	src := FromBytes(nil)

	if src.Error() == nil {
		t.Fatal("expected an error for nil data")
	}
	if src.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", src.Reader())
	}
}

func TestFromBytes_Should_Return_Source_With_Reader(t *testing.T) {
	want := []byte{1, 2, 3, 4}
	src := FromBytes(want)

	if src.Error() != nil {
		t.Fatalf("unexpected error: %v", src.Error())
	}
	if src.Reader() == nil {
		t.Fatal("expected non-nil reader")
	}

	sized, ok := src.Reader().(interface{ Len() int })
	if !ok {
		t.Fatal("reader should implement Len() int")
	}
	if sized.Len() != len(want) {
		t.Fatalf("Len() = %d, want %d", sized.Len(), len(want))
	}

	got, err := io.ReadAll(src.Reader())
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
