package main

import (
	"compress/flate"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gobwas/httphead"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsflate"
	"github.com/gobwas/ws/wsutil"
)

var (
	addr    = flag.String("listen", ":9001", "addr to listen")
	connect = flag.String("connect", "", "url of a fuzzing server to test as a client instead of listening")
)

func main() {
	log.SetFlags(0)
	flag.Parse()

	if *connect != "" {
		if err := runClient(*connect); err != nil {
			log.Fatal(err)
		}
		return
	}

	http.HandleFunc("/ws", wsHandler)
	http.HandleFunc("/wsutil", wsutilHandler)
	http.HandleFunc("/wsflate", wsflateHandler)
	http.HandleFunc("/helpers/low", helpersLowLevelHandler)
	http.HandleFunc("/helpers/high", helpersHighLevelHandler)

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %q error: %v", *addr, err)
	}
	log.Printf("listening %s (%q)", ln.Addr(), *addr)

	var (
		s     = new(http.Server)
		serve = make(chan error, 1)
		sig   = make(chan os.Signal, 1)
	)
	signal.Notify(sig, syscall.SIGTERM)
	go func() { serve <- s.Serve(ln) }()

	select {
	case err := <-serve:
		log.Fatal(err)
	case sig := <-sig:
		const timeout = 5 * time.Second

		log.Printf("signal %q received; shutting down with %s timeout", sig, timeout)

		ctx, _ := context.WithTimeout(context.Background(), timeout)
		if err := s.Shutdown(ctx); err != nil {
			log.Fatal(err)
		}
	}
}

// writeFrame writes f to conn, masked if state is of the client side.
func writeFrame(conn net.Conn, state ws.State, f ws.Frame) error {
	if state.ClientSide() {
		f = ws.MaskFrameInPlace(f)
	}
	return ws.WriteFrame(conn, f)
}

func writeClose(conn net.Conn, state ws.State, code ws.StatusCode) error {
	return writeFrame(conn, state, ws.NewCloseFrame(
		ws.NewCloseFrameBody(code, ""),
	))
}

func helpersHighLevelHandler(w http.ResponseWriter, r *http.Request) {
	conn, _, _, err := ws.UpgradeHTTP(r, w)
	if err != nil {
		log.Printf("upgrade error: %s", err)
		return
	}
	defer conn.Close()
	echoHelpersHighLevel(conn, ws.StateServerSide)
}

func echoHelpersHighLevel(conn net.Conn, state ws.State) {
	for {
		bts, op, err := wsutil.ReadData(conn, state)
		if err != nil {
			log.Printf("read message error: %v", err)
			failConn(conn, state, err)
			return
		}
		err = wsutil.WriteMessage(conn, state, op, bts)
		if err != nil {
			log.Printf("write message error: %v", err)
			return
		}
	}
}

func helpersLowLevelHandler(w http.ResponseWriter, r *http.Request) {
	conn, _, _, err := ws.UpgradeHTTP(r, w)
	if err != nil {
		log.Printf("upgrade error: %s", err)
		return
	}
	defer conn.Close()
	echoHelpersLowLevel(conn, ws.StateServerSide)
}

func echoHelpersLowLevel(conn net.Conn, state ws.State) {
	msg := make([]wsutil.Message, 0, 4)

	for {
		var err error
		msg, err = wsutil.ReadMessage(conn, state, msg[:0])
		if err != nil {
			log.Printf("read message error: %v", err)
			failConn(conn, state, err)
			return
		}
		for _, m := range msg {
			if m.OpCode.IsControl() {
				err := wsutil.HandleControlMessage(conn, state, m)
				if err != nil {
					log.Printf("handle control error: %v", err)
					return
				}
				continue
			}
			err := wsutil.WriteMessage(conn, state, m.OpCode, m.Payload)
			if err != nil {
				log.Printf("write message error: %v", err)
				return
			}
		}
	}
}

// failConn fails the WebSocket connection as RFC 6455 §7.1.7 asks when the
// read error is a protocol error: send a Close frame with the protocol error
// status, then close the TCP connection the way §7.1.1 describes: shut down
// the write side, read until the peer closes too, close.
//
// The read is what makes the close clean. close() on a socket that still holds
// unread data makes the kernel send RST and drop what is not sent yet, and the
// last echo may be exactly that: it was written right before the offending
// frame was read. Shutting down the write side first makes the peer answer
// with its own Close and FIN, so the read returns on EOF within a round trip;
// the deadline only guards against a peer that never does.
//
// Other errors (the peer went away, I/O error) leave nothing to fail cleanly
// and fall through to the deferred Close().
func failConn(conn net.Conn, state ws.State, err error) {
	if _, ok := err.(ws.ProtocolError); !ok {
		return
	}
	err = writeClose(conn, state, ws.StatusProtocolError)
	if err != nil {
		return
	}
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	}
	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	io.Copy(io.Discard, conn)
}

func wsutilHandler(res http.ResponseWriter, req *http.Request) {
	conn, _, _, err := ws.UpgradeHTTP(req, res)
	if err != nil {
		log.Printf("upgrade error: %s", err)
		return
	}
	defer conn.Close()
	echoWsutil(conn, ws.StateServerSide)
}

func echoWsutil(conn net.Conn, state ws.State) {
	ch := wsutil.ControlFrameHandler(conn, state)
	r := &wsutil.Reader{
		Source:         conn,
		State:          state,
		CheckUTF8:      true,
		OnIntermediate: ch,
	}
	w := wsutil.NewWriter(conn, state, 0)

	for {
		h, err := r.NextFrame()
		if err != nil {
			log.Printf("next frame error: %v", err)
			return
		}
		if h.OpCode.IsControl() {
			if err = ch(h, r); err != nil {
				log.Printf("handle control error: %v", err)
				return
			}
			continue
		}

		w.Reset(conn, state, h.OpCode)

		if _, err = io.Copy(w, r); err == nil {
			err = w.Flush()
		}
		if err != nil {
			log.Printf("echo error: %s", err)
			return
		}
	}
}

func wsflateHandler(w http.ResponseWriter, r *http.Request) {
	e := wsflate.Extension{
		Parameters: wsflate.Parameters{
			ServerNoContextTakeover: true,
			ClientNoContextTakeover: true,
		},
	}
	u := ws.HTTPUpgrader{
		Negotiate: e.Negotiate,
	}
	conn, _, _, err := u.Upgrade(r, w)
	if err != nil {
		log.Printf("upgrade error: %s", err)
		return
	}
	defer conn.Close()

	if _, ok := e.Accepted(); !ok {
		log.Printf("no accepted extension")
		return
	}
	echoWsflate(conn, ws.StateServerSide)
}

func echoWsflate(conn net.Conn, state ws.State) {
	// Using nil as a destination io.Writer since we will Reset() it in the
	// loop below.
	fw := wsflate.NewWriter(nil, func(w io.Writer) wsflate.Compressor {
		// As flat.NewWriter() docs says:
		//   If level is in the range [-2, 9] then the error returned will
		//   be nil.
		f, _ := flate.NewWriter(w, 9)
		return f
	})
	// Using nil as a source io.Reader since we will Reset() it in the loop
	// below.
	fr := wsflate.NewReader(nil, func(r io.Reader) wsflate.Decompressor {
		return flate.NewReader(r)
	})

	// MessageState implements wsutil.Extension and is used to check whether
	// received WebSocket message is compressed. That is, it's generally
	// possible to receive uncompressed messaged even if compression extension
	// was negotiated.
	var msg wsflate.MessageState

	// Note that control frames are all written without compression.
	controlHandler := wsutil.ControlFrameHandler(conn, state)
	rd := wsutil.Reader{
		Source:         conn,
		State:          state | ws.StateExtended,
		CheckUTF8:      false,
		OnIntermediate: controlHandler,
		Extensions:     []wsutil.RecvExtension{&msg},
	}

	wr := wsutil.NewWriter(conn, state|ws.StateExtended, 0)
	wr.SetExtensions(&msg)

	for {
		h, err := rd.NextFrame()
		if err != nil {
			log.Printf("next frame error: %v", err)
			return
		}
		if h.OpCode.IsControl() {
			if err := controlHandler(h, &rd); err != nil {
				log.Printf("handle control frame error: %v", err)
				return
			}
			continue
		}

		wr.ResetOp(h.OpCode)

		var (
			src io.Reader = &rd
			dst io.Writer = wr
		)
		if msg.IsCompressed() {
			fr.Reset(src)
			fw.Reset(dst)
			src = fr
			dst = fw
		}
		// Copy incoming bytes right into writer, probably through decompressor
		// and compressor.
		if _, err = io.Copy(dst, src); err != nil {
			log.Fatal(err)
		}
		if msg.IsCompressed() {
			// Flush the flate writer.
			if err = fw.Close(); err != nil {
				log.Fatal(err)
			}
		}
		// Flush WebSocket fragment writer. We could send multiple fragments
		// for large messages.
		if err = wr.Flush(); err != nil {
			log.Fatal(err)
		}
	}
}

func wsHandler(w http.ResponseWriter, r *http.Request) {
	u := ws.HTTPUpgrader{
		Extension: func(opt httphead.Option) bool {
			log.Printf("extension: %s", opt)
			return false
		},
	}
	conn, _, _, err := u.Upgrade(r, w)
	if err != nil {
		log.Printf("upgrade error: %s", err)
		return
	}
	defer conn.Close()
	echoWs(conn, ws.StateServerSide)
}

func echoWs(conn net.Conn, state ws.State) {
	textPending := false
	utf8Reader := wsutil.NewUTF8Reader(nil)
	cipherReader := wsutil.NewCipherReader(nil, [4]byte{0, 0, 0, 0})

	for {
		header, err := ws.ReadHeader(conn)
		if err != nil {
			log.Printf("read header error: %s", err)
			break
		}
		if err = ws.CheckHeader(header, state); err != nil {
			log.Printf("header check error: %s", err)
			writeClose(conn, state, ws.StatusProtocolError)
			return
		}

		cipherReader.Reset(
			io.LimitReader(conn, header.Length),
			header.Mask,
		)

		var utf8Fin bool
		var r io.Reader = cipherReader

		switch header.OpCode {
		case ws.OpPing:
			payload := make([]byte, header.Length)
			if _, err = io.ReadFull(cipherReader, payload); err != nil {
				log.Printf("read ping payload error: %s", err)
				return
			}
			writeFrame(conn, state, ws.NewPongFrame(payload))
			continue

		case ws.OpPong:
			io.CopyN(io.Discard, conn, header.Length)
			continue

		case ws.OpClose:
			utf8Fin = true

		case ws.OpContinuation:
			if textPending {
				utf8Reader.Source = cipherReader
				r = utf8Reader
			}
			if header.Fin {
				state = state.Clear(ws.StateFragmented)
				textPending = false
				utf8Fin = true
			}

		case ws.OpText:
			utf8Reader.Reset(cipherReader)
			r = utf8Reader

			if !header.Fin {
				state = state.Set(ws.StateFragmented)
				textPending = true
			} else {
				utf8Fin = true
			}

		case ws.OpBinary:
			if !header.Fin {
				state = state.Set(ws.StateFragmented)
			}
		}

		payload := make([]byte, header.Length)
		_, err = io.ReadFull(r, payload)
		if err == nil && utf8Fin && !utf8Reader.Valid() {
			err = wsutil.ErrInvalidUTF8
		}
		if err != nil {
			log.Printf("read payload error: %s", err)
			if err == wsutil.ErrInvalidUTF8 {
				writeClose(conn, state, ws.StatusInvalidFramePayloadData)
			} else {
				writeFrame(conn, state, ws.NewCloseFrame(nil))
			}
			return
		}

		if header.OpCode == ws.OpClose {
			code, reason := ws.ParseCloseFrameData(payload)
			log.Printf("close frame received: %v %v", code, reason)

			if !code.Empty() {
				switch {
				case code.IsProtocolSpec() && !code.IsProtocolDefined():
					err = fmt.Errorf("close code from spec range is not defined")
				default:
					err = ws.CheckCloseFrameData(code, reason)
				}
				if err != nil {
					log.Printf("invalid close data: %s", err)
					writeClose(conn, state, ws.StatusProtocolError)
				} else {
					writeClose(conn, state, code)
				}
				return
			}

			writeFrame(conn, state, ws.NewCloseFrame(nil))
			return
		}

		header.Masked = false
		writeFrame(conn, state, ws.Frame{
			Header:  header,
			Payload: payload,
		})
	}
}
