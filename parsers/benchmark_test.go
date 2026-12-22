package parsers

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/source"
)

func TestParseSizeLimits(t *testing.T) {
	data, err := os.ReadFile("../samples/first.replay")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseWithOptions(source.FromBytes(data), ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	headerSize := int64(parsed.HeaderInfo.HeaderSize)
	networkSize := int64(len(parsed.NetworkData))

	tests := []struct {
		name    string
		options ParseOptions
		wantErr string
	}{
		{
			name:    "negative MaxHeaderBytes",
			options: ParseOptions{MaxHeaderBytes: -1},
			wantErr: "negative MaxHeaderBytes",
		},
		{
			name:    "negative MaxBodyBytes",
			options: ParseOptions{MaxBodyBytes: -1},
			wantErr: "negative MaxBodyBytes",
		},
		{
			name:    "negative MaxNetworkBytes",
			options: ParseOptions{MaxNetworkBytes: -1},
			wantErr: "negative MaxNetworkBytes",
		},
		{
			name:    "header exceeds limit",
			options: ParseOptions{MaxHeaderBytes: headerSize - 1},
			wantErr: "header size",
		},
		{
			name:    "header at exact limit passes",
			options: ParseOptions{MaxHeaderBytes: headerSize},
		},
		{
			name:    "body exceeds limit",
			options: ParseOptions{MaxBodyBytes: networkSize},
			wantErr: "body size",
		},
		{
			name:    "network exceeds limit",
			options: ParseOptions{MaxNetworkBytes: networkSize - 1},
			wantErr: "network data size",
		},
		{
			name:    "network at exact limit passes",
			options: ParseOptions{MaxNetworkBytes: networkSize},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			replay, err := ParseWithOptions(source.FromBytes(data), tt.options)
			if tt.wantErr != "" {
				if replay != nil || err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got (%v, %v), want error containing %q", replay, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if replay == nil {
				t.Fatal("expected non-nil replay")
			}
		})
	}

	t.Run("ParseFile streams and rejects oversized header without reading full file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "oversized.replay")
		// Write only the 4-byte header size claiming 10 MiB; if ParseFile tried to
		// buffer the file or read the header, it would read past byte 4 or fail differently.
		var prefix [4]byte
		binary.LittleEndian.PutUint32(prefix[:], 10<<20)
		if err := os.WriteFile(path, prefix[:], 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseFile(path, ParseOptions{MaxHeaderBytes: 1024}); err == nil || !strings.Contains(err.Error(), "header size") {
			t.Fatalf("got %v, want header size limit error", err)
		}
		if _, err := ParseFile("../samples/first.replay", ParseOptions{MaxHeaderBytes: 1}); err == nil || !strings.Contains(err.Error(), "header size") {
			t.Fatalf("got %v, want header size limit error on first.replay", err)
		}
	})

	t.Run("ParseReader stops before reading rejected section", func(t *testing.T) {
		counting := &countingReader{r: bytes.NewReader(data)}
		if _, err := ParseReader(counting, ParseOptions{MaxHeaderBytes: 1}); err == nil || !strings.Contains(err.Error(), "header size") {
			t.Fatalf("got %v, want header size limit error", err)
		}
		if counting.n != 4 {
			t.Fatalf("read %d bytes before rejecting header, want 4", counting.n)
		}
	})

	t.Run("ParseBytes and ParseReader enforce all size limits", func(t *testing.T) {
		if _, err := ParseBytes(data, ParseOptions{MaxHeaderBytes: headerSize - 1}); err == nil || !strings.Contains(err.Error(), "header size") {
			t.Fatalf("ParseBytes MaxHeaderBytes: got %v", err)
		}
		if _, err := ParseReader(bytes.NewReader(data), ParseOptions{MaxBodyBytes: networkSize}); err == nil || !strings.Contains(err.Error(), "body size") {
			t.Fatalf("ParseReader MaxBodyBytes: got %v", err)
		}
		if _, err := ParseReader(bytes.NewReader(data), ParseOptions{MaxNetworkBytes: networkSize - 1}); err == nil || !strings.Contains(err.Error(), "network data size") {
			t.Fatalf("ParseReader MaxNetworkBytes: got %v", err)
		}
	})
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func Test32BitSafeBoundsHelpers(t *testing.T) {
	// 256 MiB and 257 MiB would wrap len*8 negative on 32-bit int.
	const size256MiB = 256 << 20
	const size257MiB = 257 << 20

	if got := initialFrameCapacity(1, size256MiB); got != 1 {
		t.Fatalf("initialFrameCapacity(1, 256MiB) = %d, want 1", got)
	}
	if got := initialFrameCapacity(math.MaxInt32, size256MiB); got != maxInitialFrameCapacity {
		t.Fatalf("initialFrameCapacity(MaxInt32, 256MiB) = %d, want %d", got, maxInitialFrameCapacity)
	}
	if got := initialFrameCapacity(220000000, 1787500000); got != maxInitialFrameCapacity {
		t.Fatalf("initialFrameCapacity(220M, 1787500000) = %d, want %d", got, maxInitialFrameCapacity)
	}
	if got := initialFrameCapacity(500, 500*10); got != 500 {
		t.Fatalf("initialFrameCapacity(500, 5000) = %d, want 500", got)
	}
	if got := remainingWholeBytes(size257MiB, 0, 0); got != size257MiB {
		t.Fatalf("remainingWholeBytes(257MiB, 0, 0) = %d, want %d", got, size257MiB)
	}
	if got := remainingWholeBytes(size257MiB, 0, 1); got != size257MiB-1 {
		t.Fatalf("remainingWholeBytes(257MiB, 0, 1) = %d, want %d", got, size257MiB-1)
	}
	if got := remainingWholeBytes(16, 16, 0); got != 0 {
		t.Fatalf("remainingWholeBytes(16, 16, 0) = %d, want 0", got)
	}
	bbr := bitByteReader{reader: &bitReader{data: make([]byte, 10), byteOffset: 2, bitOffset: 3}}
	if got := bbr.Len(); got != 7 {
		t.Fatalf("bitByteReader.Len() = %d, want 7", got)
	}
}

func TestParseNetCacheTruncatedRecords(t *testing.T) {
	putInt32 := func(buf *bytes.Buffer, v int32) {
		var raw [4]byte
		binary.LittleEndian.PutUint32(raw[:], uint32(v))
		buf.Write(raw[:])
	}

	t.Run("truncated after entry ObjectIndex returns ErrUnexpectedEOF", func(t *testing.T) {
		var buf bytes.Buffer
		putInt32(&buf, 1)  // count
		putInt32(&buf, 42) // ObjectIndex only
		bp := &bodyParser{reader: bytes.NewReader(buf.Bytes())}
		_, err := bp.parseNetCache()
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %v, want io.ErrUnexpectedEOF", err)
		}
	})

	t.Run("truncated after entry ParentID returns ErrUnexpectedEOF", func(t *testing.T) {
		var buf bytes.Buffer
		putInt32(&buf, 1)  // count
		putInt32(&buf, 42) // ObjectIndex
		putInt32(&buf, 7)  // ParentID only
		bp := &bodyParser{reader: bytes.NewReader(buf.Bytes())}
		_, err := bp.parseNetCache()
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %v, want io.ErrUnexpectedEOF", err)
		}
	})

	t.Run("truncated after property ObjectIndex returns ErrUnexpectedEOF", func(t *testing.T) {
		var buf bytes.Buffer
		putInt32(&buf, 1)  // count
		putInt32(&buf, 42) // ObjectIndex
		putInt32(&buf, 0)  // ParentID
		putInt32(&buf, 1)  // CacheID
		putInt32(&buf, 1)  // propertyCount
		putInt32(&buf, 99) // property ObjectIndex only
		bp := &bodyParser{reader: bytes.NewReader(buf.Bytes())}
		_, err := bp.parseNetCache()
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %v, want io.ErrUnexpectedEOF", err)
		}
	})

	t.Run("empty before entry returns EOF", func(t *testing.T) {
		var buf bytes.Buffer
		putInt32(&buf, 1) // count
		bp := &bodyParser{reader: bytes.NewReader(buf.Bytes())}
		_, err := bp.parseNetCache()
		if !errors.Is(err, io.EOF) {
			t.Fatalf("got %v, want io.EOF", err)
		}
	})
}

type trailingErrorReader struct {
	data []byte
	err  error
}

func (r *trailingErrorReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		return n, r.err
	}
	return n, nil
}

func TestReadPreservesFinalNonEOFError(t *testing.T) {
	errReadChecksum := errors.New("stream checksum failed")
	body := emptyBody(t)
	if _, err := newBodyParser(CRCValidationAlways).parse(&trailingErrorReader{data: body, err: errReadChecksum}); !errors.Is(err, errReadChecksum) {
		t.Fatalf("got %v, want errors.Is(err, %v)", err, errReadChecksum)
	}
}

func TestBitReaderReadBytesEOFBoundaries(t *testing.T) {
	t.Run("zero whole bytes remaining returns io.EOF", func(t *testing.T) {
		writer := attributeTestWriter()
		writer.write(2, 8) // PlayStation system ID; 5 padding bits remain for 16-byte name
		decoder := attributeTestDecoder(writer, rocket.ReplayHeader{EngineVersion: 868, LicenseeVersion: 23, NetVersion: 10})
		_, err := decoder.readAttribute("Engine.PlayerReplicationInfo:UniqueId")
		if !errors.Is(err, io.EOF) {
			t.Fatalf("got %v, want io.EOF", err)
		}
	})

	t.Run("partial whole bytes remaining returns io.ErrUnexpectedEOF", func(t *testing.T) {
		writer := attributeTestWriter()
		writer.write(2, 8) // PlayStation system ID
		writer.write('A', 8)
		decoder := attributeTestDecoder(writer, rocket.ReplayHeader{EngineVersion: 868, LicenseeVersion: 23, NetVersion: 10})
		_, err := decoder.readAttribute("Engine.PlayerReplicationInfo:UniqueId")
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %v, want io.ErrUnexpectedEOF", err)
		}
	})

	t.Run("zero count succeeds at EOF", func(t *testing.T) {
		reader := newBitReader(nil)
		got, err := reader.readBytes(0)
		if err != nil || len(got) != 0 {
			t.Fatalf("got (%v, %v), want empty slice and nil error", got, err)
		}
	})
}

func BenchmarkParse(b *testing.B) {
	data, err := os.ReadFile("../samples/third.replay")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ParseWithOptions(source.FromBytes(data), ParseOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseDecodeNetwork(b *testing.B) {
	data, err := os.ReadFile("../samples/third.replay")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ParseWithOptions(source.FromBytes(data), ParseOptions{DecodeNetwork: true}); err != nil {
			b.Fatal(err)
		}
	}
}
