//go:build windows

package mygo

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSingleInstanceSocketWindows(t *testing.T) {
	path, _, err := singleInstanceSocket("MyGoTest-WindowsSocket")
	if err != nil {
		t.Fatal(err)
	}
	if len(path) >= 100 {
		t.Fatalf("socket path too long (%d bytes): %s", len(path), path)
	}
	if strings.HasPrefix(filepath.ToSlash(path), "/tmp/") {
		t.Fatalf("socket path fell back to Unix /tmp: %s", path)
	}
	if strings.Contains(filepath.Base(path), "mygo--1-") {
		t.Fatalf("socket filename still uses dummy uid -1: %s", path)
	}
}

func TestPeerUserWindowsSameUser(t *testing.T) {
	dir := shortTempDir(t)
	sock := filepath.Join(dir, "peer.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer os.Remove(sock)

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			accepted <- conn
		}
	}()

	client, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	server := <-accepted
	defer server.Close()

	if err := peerRefused(server, os.Getuid()); err != nil {
		t.Fatalf("same-user peer was refused: %v", err)
	}
}
