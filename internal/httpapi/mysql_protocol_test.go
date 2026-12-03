package httpapi

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// unappliedMySQLFixture lets the executable query one read-only schema state
// without a database installation. It accepts only ping and the status SELECT.
func unappliedMySQLFixture(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var connections sync.WaitGroup
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Go(func() { serveUnappliedMySQL(t, conn) })
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		<-acceptDone
		connections.Wait()
	})
	return "probe@tcp(" + listener.Addr().String() + ")/dk_verify"
}

func serveUnappliedMySQL(t *testing.T, conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	write := func(sequence byte, payload string) bool {
		_, err := io.WriteString(conn, string([]byte{byte(len(payload)), 0, 0, sequence})+payload)
		return err == nil
	}
	read := func() ([]byte, error) {
		var header [4]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return nil, err
		}
		payload := make([]byte, int(header[0])|int(header[1])<<8|int(header[2])<<16)
		_, err := io.ReadFull(conn, payload)
		return payload, err
	}
	// MySQL protocol v10, protocol 4.1 capability, native auth with a test challenge.
	const greeting = "\x0a8.4.0-test\x00\x01\x00\x00\x00abcdefgh\x00\x09\x82\x2d\x02\x00\x08\x00\x15" +
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00ijklmnopqrst\x00mysql_native_password\x00"
	const ok = "\x00\x00\x00\x02\x00\x00\x00"
	if !write(0, greeting) {
		return
	}
	if _, err := read(); err != nil || !write(2, ok) {
		return
	}
	for {
		command, err := read()
		if err != nil || len(command) == 0 {
			return
		}
		switch string(command) {
		case "\x01": // COM_QUIT
			return
		case "\x0e": // COM_PING
			if !write(1, ok) {
				return
			}
		case "\x03SELECT version, dirty FROM schema_migrations LIMIT 1": // COM_QUERY, ER_NO_SUCH_TABLE
			if !write(1, "\xff\x7a\x04#42S02migration table absent") {
				return
			}
		default:
			t.Error("writer exclusion fixture received an unexpected database command")
			return
		}
	}
}
