package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/gobwas/httphead"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsflate"
	"github.com/gobwas/ws/wsutil"
)

// clientAgents are the client counterparts of the server handlers: they run
// the same echo loops over dialed connections.
var clientAgents = []struct {
	name       string
	extensions []httphead.Option
	echo       func(net.Conn, ws.State)
}{
	{
		name: "ws",
		echo: echoWs,
	},
	{
		name: "wsutil",
		echo: echoWsutil,
	},
	{
		name: "helpers/low",
		echo: echoHelpersLowLevel,
	},
	{
		name: "helpers/high",
		echo: echoHelpersHighLevel,
	},
	{
		name: "wsflate",
		extensions: []httphead.Option{
			wsflate.Parameters{
				ServerNoContextTakeover: true,
				ClientNoContextTakeover: true,
			}.Option(),
		},
		echo: echoWsflate,
	},
}

// runClient runs all the cases of the Autobahn fuzzing server at addr with
// every client agent and makes the server write its report.
//
// A case that did not get to the echo loop is missing in the report and thus
// is not seen as failed there, so any dial error stops the run.
func runClient(addr string) error {
	n, err := caseCount(addr)
	if err != nil {
		return fmt.Errorf(
			"get case count: %w",
			err,
		)
	}
	for _, a := range clientAgents {
		d := ws.Dialer{
			Timeout:    10 * time.Second,
			Extensions: a.extensions,
		}
		agent := url.QueryEscape(a.name)
		for i := 1; i <= n; i++ {
			conn, hs, err := dial(d, fmt.Sprintf(
				"%s/runCase?case=%d&agent=%s",
				addr, i, agent,
			))
			if err != nil {
				return fmt.Errorf(
					"agent %q case #%d: %w",
					a.name, i, err,
				)
			}
			if len(hs.Extensions) == len(a.extensions) {
				a.echo(conn, ws.StateClientSide)
			} else {
				log.Printf("no accepted extension")
			}
			conn.Close()
		}
		conn, _, err := dial(d, addr+"/updateReports?agent="+agent)
		if err != nil {
			return fmt.Errorf(
				"agent %q update reports: %w",
				a.name, err,
			)
		}
		// The server closes the connection when the report is written.
		_, _, err = wsutil.ReadServerData(conn)
		conn.Close()
		if !errors.As(err, new(wsutil.ClosedError)) {
			return fmt.Errorf(
				"agent %q update reports: %w",
				a.name, err,
			)
		}
	}
	return nil
}

// caseCount returns the number of cases the server has. It is the first
// request of the run, so it waits for the server to start.
func caseCount(addr string) (int, error) {
	const timeout = 30 * time.Second

	var (
		conn net.Conn
		err  error
	)
	for start := time.Now(); time.Since(start) < timeout; time.Sleep(time.Second) {
		conn, _, err = dial(ws.Dialer{Timeout: time.Second}, addr+"/getCaseCount")
		if err == nil {
			break
		}
		log.Printf("waiting for the server: %v", err)
	}
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	bts, err := wsutil.ReadServerText(conn)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(bts))
}

func dial(d ws.Dialer, urlstr string) (net.Conn, ws.Handshake, error) {
	conn, br, hs, err := d.Dial(context.Background(), urlstr)
	if err != nil {
		return nil, hs, err
	}
	if br != nil {
		conn = &bufferedConn{
			Conn: conn,
			br:   br,
		}
	}
	return conn, hs, nil
}

// bufferedConn reads the frames which the server sent right after the
// handshake and [ws.Dialer] has buffered, and then the connection itself.
type bufferedConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	if c.br != nil {
		if c.br.Buffered() > 0 {
			return c.br.Read(p)
		}
		ws.PutReader(c.br)
		c.br = nil
	}
	return c.Conn.Read(p)
}

// CloseWrite keeps the method of the TCP connection visible for failConn.
func (c *bufferedConn) CloseWrite() error {
	cw, ok := c.Conn.(interface{ CloseWrite() error })
	if !ok {
		return nil
	}
	return cw.CloseWrite()
}
