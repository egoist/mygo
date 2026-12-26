//go:build (darwin && !ios) || (linux && !android) || windows

package terminal

import (
	"net"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/plugins/terminal/internal/pty"
)

// outlivesHangup, set to an address, has TestOutlivesHangup stand in for a
// program that a hangup does not end; it dials the address once that is so.
const outlivesHangup = "TERMINAL_TEST_OUTLIVES_HANGUP"

func TestOutlivesHangup(t *testing.T) {
	address := os.Getenv(outlivesHangup)
	if address == "" {
		t.Skip("run by TestCloseWhileStarting")
	}
	ignoreHangup()
	if _, err := net.Dial("tcp", address); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Minute) // longer than the test waits
}

// A terminal closed while its program starts ends the program as Close does
// one that runs, also one that the hangup does not end.
func TestCloseWhileStarting(t *testing.T) {
	loadLib(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var term *Terminal
	created, started := make(chan struct{}), make(chan *pty.PTY, 1)
	original := startPTY
	defer func() { startPTY = original }()
	startPTY = func(o pty.Options) (*pty.PTY, error) {
		<-created
		proc, err := pty.Start(o)
		if err == nil {
			if conn, err := l.Accept(); err == nil {
				defer conn.Close()
			}
			term.Close()
			started <- proc
		}
		return proc, err
	}
	term, err = New(Options{Command: []string{self, "-test.run=^TestOutlivesHangup$"}, Env: []string{outlivesHangup + "=" + l.Addr().String()}})
	if err != nil {
		t.Fatal(err)
	}
	close(created)
	proc := wait.For(t, "the program to start", started)
	defer proc.Kill()
	wait.For(t, "the program to end with its terminal", proc.Exited())
	wait.For(t, "Done", term.Done())
}
