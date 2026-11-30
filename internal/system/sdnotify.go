package system

import (
	"fmt"
	"net"
	"strings"
)

// Ready is the sd_notify state that tells systemd a Type=notify service has started.
const Ready = "READY=1"

// Stopping is the sd_notify state that tells systemd the service is shutting down.
const Stopping = "STOPPING=1"

// Notify sends state to systemd's notify socket, the value of $NOTIFY_SOCKET; an empty socket is a no-op.
func Notify(socket, state string) error {
	if socket == "" {
		return nil
	}
	if strings.HasPrefix(socket, "@") {
		socket = "\x00" + socket[1:]
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: socket, Net: "unixgram"})
	if err != nil {
		return fmt.Errorf("sd_notify: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(state)); err != nil {
		return fmt.Errorf("sd_notify: %w", err)
	}
	return nil
}
