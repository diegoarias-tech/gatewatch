package system

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestNotify(t *testing.T) {
	if err := Notify("", Ready); err != nil {
		t.Fatalf("empty socket: %v", err)
	}
	dir, err := os.MkdirTemp("", "gw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "n.sock")
	l, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := Notify(path, Ready); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, err := l.Read(buf)
	if err != nil || string(buf[:n]) != Ready {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	if err := Notify(filepath.Join(dir, "missing.sock"), Ready); err == nil {
		t.Fatal("want an error for a missing socket")
	}
}
