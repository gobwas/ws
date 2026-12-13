package wsflate

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/gobwas/ws"
)

func TestHelperWriteAndRead(t *testing.T) {
	const text = "hello, wsflate!"
	f := ws.NewTextFrame([]byte(text))
	c, err := CompressFrame(f)
	if err != nil {
		t.Fatalf("can't compress frame: %v", err)
	}
	d, err := DecompressFrame(c)
	if err != nil {
		t.Fatalf("can't decompress frame: %v", err)
	}
	if f.Header != d.Header {
		t.Fatalf("original and decompressed headers are not equal")
	}
	if !bytes.Equal(f.Payload, d.Payload) {
		t.Fatalf("original and decompressed payload are not equal")
	}
}

func TestHelperMaxInflatedSize(t *testing.T) {
	// A megabyte of zeros compresses to about a kilobyte.
	msg := make([]byte, 1<<20)
	compressed, err := DefaultHelper.Compress(msg)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		limit int64
		err   error
	}{
		{
			limit: 0,
		},
		{
			limit: int64(len(msg)),
		},
		{
			limit: int64(len(msg)) - 1,
			err:   ErrInflatedTooLarge,
		},
		{
			limit: 64 << 10,
			err:   ErrInflatedTooLarge,
		},
	} {
		t.Run(fmt.Sprint(test.limit), func(t *testing.T) {
			h := DefaultHelper
			h.MaxInflatedSize = test.limit
			var buf bytes.Buffer
			err := h.DecompressTo(&buf, compressed)
			if err != test.err {
				t.Fatalf(
					"DecompressTo() error = %v; want %v",
					err, test.err,
				)
			}
			if err == nil && !bytes.Equal(buf.Bytes(), msg) {
				t.Fatal("inflated message differs from the original")
			}
			// An oversized message must be detected without being inflated
			// in full.
			if err != nil && int64(buf.Len()) > test.limit+1 {
				t.Fatalf(
					"inflated %d bytes against a limit of %d",
					buf.Len(), test.limit,
				)
			}
		})
	}
}
