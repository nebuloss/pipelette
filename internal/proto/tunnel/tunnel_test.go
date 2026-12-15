package tunnel

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// pair is two ends of a loopback TCP connection.
func pair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

// A client that sends its request and half-closes still gets the whole
// answer: the echo server answers after the end of its input.
func TestHalfClose(t *testing.T) {
	user, client := pair(t)
	target, server := pair(t)
	go func() {
		b, _ := io.ReadAll(server)
		server.Write(b)
		server.Close()
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		Pipe(context.Background(), client, []byte("early "), target)
	}()
	user.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(user, "hello")
	user.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(user)
	if err != nil || string(got) != "early hello" {
		t.Errorf("answer %q, %v", got, err)
	}
	<-done
}

// Either side closing ends the tunnel.
func TestTargetCloses(t *testing.T) {
	user, client := pair(t)
	target, server := pair(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Pipe(context.Background(), client, nil, target)
	}()
	server.Close()
	user.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(user); err != nil {
		t.Error(err)
	}
	<-done
}
