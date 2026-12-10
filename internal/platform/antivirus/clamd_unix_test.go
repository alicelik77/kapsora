//go:build linux

package antivirus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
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
	defer ln.Close()
	commands := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				command, err := r.ReadString(0)
				if err != nil {
					return
				}
				commands <- command
				switch command {
				case "zVERSION\x00":
					io.WriteString(conn, "ClamAV 1/123/date\x00")
				case "zPING\x00":
					io.WriteString(conn, "PONG\x00")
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
						io.CopyN(&body, r, int64(n))
					}
					if body.String() == "EICAR" {
						io.WriteString(conn, "stream: Eicar-Test-Signature FOUND\x00")
					} else {
						io.WriteString(conn, "stream: OK\x00")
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
	if err != ErrTooLarge || result.Outcome != OutcomeError {
		t.Fatalf("%+v %v", result, err)
	}
}
