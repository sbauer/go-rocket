package source

import (
	"io/ioutil"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFromBytes_Should_Return_A_Source_With_Error_If_Nil_Data(t *testing.T) {
	source := FromBytes(nil)

	assert.NotNil(t, source.Error())
	if source.Reader() != nil {
		t.Fatalf("expected untyped nil reader, got %#v", source.Reader())
	}
}

func TestFromBytes_Should_Return_Source_With_Reader(t *testing.T) {
	want := []byte{1, 2, 3, 4}
	source := FromBytes(want)

	assert.Nil(t, source.Error())
	assert.NotNil(t, source.Reader())

	sized, ok := source.Reader().(interface{ Len() int })
	assert.True(t, ok, "reader should implement Len() int")
	assert.Equal(t, len(want), sized.Len())

	got, err := ioutil.ReadAll(source.Reader())
	assert.Nil(t, err)
	assert.Equal(t, want, got)
}
