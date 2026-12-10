//go:build linux

package antivirus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClamdUnixStreamAndLimit(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "clamd.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	commands := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				// A failed reply write is observed by the client under test as a
				// scan or ping error, so the fake server itself only stops.
				reply := func(s string) { _, _ = io.WriteString(conn, s) }
				r := bufio.NewReader(conn)
				command, err := r.ReadString(0)
				if err != nil {
					return
				}
				commands <- command
				switch command {
				case "zVERSION\x00":
					reply("ClamAV 1/123/date\x00")
				case "zPING\x00":
					reply("PONG\x00")
				case "zINSTREAM\x00":
					var body bytes.Buffer
					for {
						var hdr [4]byte
						if _, err := io.ReadFull(r, hdr[:]); err != nil {
							return
						}
						n := binary.BigEndian.Uint32(hdr[:])
						if n == 0 {
							break
						}
						if _, err := io.CopyN(&body, r, int64(n)); err != nil {
							return
						}
					}
					if body.String() == "EICAR" {
						reply("stream: Eicar-Test-Signature FOUND\x00")
					} else {
						reply("stream: OK\x00")
					}
				}
			}()
		}
	}()
	c, err := NewClamd(ClamdOptions{Socket: socket, MaxStreamBytes: 5, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := c.Scan(context.Background(), strings.NewReader("EICAR"))
	if err != nil || result.Outcome != OutcomeInfected || result.Finding != "Eicar-Test-Signature" {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = c.Scan(context.Background(), strings.NewReader("sixsix"))
	if !errors.Is(err, ErrTooLarge) || result.Outcome != OutcomeError {
		t.Fatalf("%+v %v", result, err)
	}
}
