//go:build unix

package parsers

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestParseFileStreamsOversizedHeaderBeforeEOF(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "oversized.replay")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}

	writerReady := make(chan *os.File, 1)
	writerErr := make(chan error, 1)
	go func() {
		// Open write end; blocks until ParseFile opens read end.
		w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			writerErr <- err
			return
		}
		var prefix [4]byte
		binary.LittleEndian.PutUint32(prefix[:], 10<<20)
		if _, err := w.Write(prefix[:]); err != nil {
			w.Close()
			writerErr <- err
			return
		}
		// Keep the write end open (no EOF) so an eager io.ReadAll would block.
		writerReady <- w
	}()

	parseDone := make(chan error, 1)
	go func() {
		_, err := ParseFile(fifo, ParseOptions{MaxHeaderBytes: 1024})
		parseDone <- err
	}()

	var w *os.File
	defer func() {
		if w != nil {
			w.Close()
		}
	}()

	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()

	for parseErrReceived := false; !parseErrReceived; {
		select {
		case err := <-writerErr:
			t.Fatalf("FIFO writer failed: %v", err)
		case wf := <-writerReady:
			w = wf
		case err := <-parseDone:
			parseErrReceived = true
			if err == nil || !strings.Contains(err.Error(), "header size") {
				t.Fatalf("got %v, want header size limit error", err)
			}
		case <-timeout.C:
			t.Fatal("ParseFile blocked waiting for EOF instead of rejecting oversized header immediately")
		}
	}
}
