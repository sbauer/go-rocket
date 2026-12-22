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

	done := make(chan struct{})
	writerDone := make(chan struct{})
	writerErr := make(chan error, 1)
	go func() {
		defer close(writerDone)
		// Open write end; blocks until ParseFile opens read end.
		w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			writerErr <- err
			return
		}
		defer w.Close()

		var prefix [4]byte
		binary.LittleEndian.PutUint32(prefix[:], 10<<20)
		if _, err := w.Write(prefix[:]); err != nil {
			writerErr <- err
			return
		}
		// Keep the write end open (no EOF) until the test completes so an eager io.ReadAll would block.
		<-done
	}()
	defer func() {
		close(done)
		select {
		case <-writerDone:
		default:
			// Unblock OpenFile(O_WRONLY) if ParseFile exited without opening the FIFO.
			if r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
				r.Close()
			}
			<-writerDone
		}
	}()

	parseDone := make(chan error, 1)
	go func() {
		_, err := ParseFile(fifo, ParseOptions{MaxHeaderBytes: 1024})
		parseDone <- err
	}()

	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()

	select {
	case err := <-writerErr:
		t.Fatalf("FIFO writer failed: %v", err)
	case err := <-parseDone:
		if err == nil || !strings.Contains(err.Error(), "header size") {
			t.Fatalf("got %v, want header size limit error", err)
		}
	case <-timeout.C:
		t.Fatal("ParseFile blocked waiting for EOF instead of rejecting oversized header immediately")
	}
}
