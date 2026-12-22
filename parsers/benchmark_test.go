package parsers

import (
	"os"
	"strings"
	"testing"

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
