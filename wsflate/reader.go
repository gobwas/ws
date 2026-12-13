package wsflate

import (
	"fmt"
	"io"
)

// ErrInflatedTooLarge is returned by [Reader] when the inflated message exceeds
// the limit set by [Reader.SetMaxInflatedSize].
var ErrInflatedTooLarge = fmt.Errorf("wsflate: inflated message is too large")

// Decompressor is an interface holding deflate decompression implementation.
type Decompressor interface {
	io.Reader
}

// ReadResetter is an optional interface that Decompressor can implement.
type ReadResetter interface {
	Reset(io.Reader)
}

// Reader implements decompression from an io.Reader object using Decompressor.
// Essentially Reader is a thin wrapper around Decompressor interface to meet
// PMCE specs.
//
// After all data has been written client should call Flush() method.
// If any error occurs after reading from Reader, all subsequent calls to
// Read() or Close() will return the error.
//
// Reader might be reused for different io.Reader objects after its Reset()
// method has been called.
type Reader struct {
	src  io.Reader
	ctor func(io.Reader) Decompressor
	d    Decompressor
	sr   suffixedReader
	max  int64 // Limit on the inflated size of a message; zero is no limit.
	n    int64 // Inflated bytes handed out so far.
	err  error
}

// NewReader returns a new Reader.
func NewReader(r io.Reader, ctor func(io.Reader) Decompressor) *Reader {
	ret := &Reader{
		src:  r,
		ctor: ctor,
		sr: suffixedReader{
			suffix: compressionReadTail,
		},
	}
	ret.Reset(r)
	return ret
}

// Reset resets Reader to decompress data from src. The decompressor
// constructor and the inflated size limit are kept; the stream state is
// discarded.
func (r *Reader) Reset(src io.Reader) {
	r.err = nil
	r.n = 0
	r.src = src
	r.sr.reset(src)

	if x, ok := r.d.(ReadResetter); ok {
		x.Reset(r.sr.iface())
	} else {
		r.d = r.ctor(r.sr.iface())
	}
}

// SetMaxInflatedSize sets the maximum size in bytes a message may inflate
// to; [Reader.Read] returns [ErrInflatedTooLarge] past it. Zero means no
// limit. The limit applies to every message until set again, [Reader.Reset]
// does not change it.
//
// Note that limits on the frames and messages read from the wire bound the
// compressed bytes only: DEFLATE inflates to up to about 1032 times that.
func (r *Reader) SetMaxInflatedSize(n int64) {
	r.max = n
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (n int, err error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.max > 0 {
		// Leave room for exactly one byte over the limit, so that an
		// oversized message is detected without being inflated in full.
		if rest := r.max - r.n + 1; int64(len(p)) > rest {
			p = p[:rest]
		}
	}
	n, r.err = r.d.Read(p)
	r.n += int64(n)
	if r.max > 0 && r.n > r.max {
		r.err = ErrInflatedTooLarge
	}
	return n, r.err
}

// Close closes Reader and a Decompressor instance used under the hood (if it
// implements io.Closer interface).
//
// As in compress/flate, io.EOF returned by Read() is the end of the stream,
// not an error for Close().
func (r *Reader) Close() error {
	if r.err != nil && r.err != io.EOF {
		return r.err
	}
	if c, ok := r.d.(io.Closer); ok {
		r.err = c.Close()
	} else {
		r.err = nil
	}
	return r.err
}

// Err returns the first non-EOF error happened during any operation.
func (r *Reader) Err() error {
	if r.err == io.EOF {
		return nil
	}
	return r.err
}
