package alpaca

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"os"
	"strconv"
	"sync"
	"syscall"
)

// defaultDiscoveryPort is the ASCOM Alpaca Discovery Protocol default UDP port.
const defaultDiscoveryPort = 32227

// discoveryPort is the configured Discovery UDP port. It defaults to 32227 and is
// overridable via the ALPACA_DISCOVERY_PORT environment variable; an invalid value
// logs a warning and falls back to the default (ALP41).
var discoveryPort = resolveDiscoveryPort()

func resolveDiscoveryPort() int {
	if v := os.Getenv("ALPACA_DISCOVERY_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p >= 1 && p <= 65535 {
			return p
		}
		log.Printf("WARN Discovery: invalid ALPACA_DISCOVERY_PORT %q; using default %d", v, defaultDiscoveryPort)
	}
	return defaultDiscoveryPort
}

// discoveryPrefix is the fixed ASCII prefix of every Alpaca discovery request
// (15 bytes). Byte 15 is the ASCII protocol version; bytes 16..63 are reserved
// by ASCOM for future expansion.
const discoveryPrefix = "alpacadiscovery"

// discoveryListenConfig sets the ASCOM Alpaca Discovery port-sharing socket
// options (SO_REUSEADDR on Windows; SO_REUSEADDR + SO_REUSEPORT on Linux/macOS)
// before binding (ALP42). The options are applied in the platform-specific
// setReuseOptions function.
var discoveryListenConfig = net.ListenConfig{
	Control: func(network, address string, c syscall.RawConn) error {
		var setErr error
		if err := c.Control(func(fd uintptr) {
			setErr = setReuseOptions(int(fd))
		}); err != nil {
			return err
		}
		return setErr
	},
}

// startDiscovery launches the Alpaca Discovery listener (UDP) in the background.
// It returns a ready channel (closed once the listener is bound or its startup
// has failed) and a stop function that closes the listener and waits for its
// receive loop to terminate. A client sends the discovery request and receives a
// JSON payload carrying the Alpaca HTTP port.
func startDiscovery() (ready <-chan struct{}, stop func()) {
	readyCh := make(chan struct{})
	stopCh := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	stop = func() {
		once.Do(func() {
			close(stopCh)
			<-done
		})
	}

	go func() {
		defer close(done)
		addr := net.JoinHostPort(Host, strconv.Itoa(discoveryPort))
		pc, err := discoveryListenConfig.ListenPacket(context.Background(), "udp", addr)
		if err != nil {
			log.Printf("WARN Discovery: UDP discovery unavailable on %s: %v", addr, err)
			close(readyCh)
			return
		}
		close(readyCh)

		conn := pc.(*net.UDPConn)
		defer conn.Close()

		// Closing the conn on stop unblocks the read loop below.
		go func() {
			<-stopCh
			_ = conn.Close()
		}()

		buf := make([]byte, 128)
		for {
			n, remote, err := conn.ReadFromUDP(buf)
			if err != nil {
				select {
				case <-stopCh:
					// Normal termination.
				default:
					// A UDP read error is permanent; terminate, do not retry.
					log.Printf("WARN Discovery: read: %v", err)
				}
				return
			}
			if !isDiscoveryRequest(buf[:n]) {
				continue
			}
			if _, err := conn.WriteToUDP(discoveryResponse(), remote); err != nil {
				log.Printf("WARN Discovery: write: %v", err)
			}
		}
	}()
	return readyCh, stop
}

// isDiscoveryRequest reports whether b is a valid Alpaca discovery request for
// protocol version 1: the 15-byte "alpacadiscovery" prefix followed by the
// version byte '1'. The ASCOM-reserved expansion bytes that may follow the
// version are ignored. The server answers regardless of the physical device
// state — discovery reflects the server's own availability, not the MOUNT, EAF,
// FAN or AMB connection (ALP07).
func isDiscoveryRequest(b []byte) bool {
	if len(b) < len(discoveryPrefix)+1 {
		return false
	}
	if string(b[:len(discoveryPrefix)]) != discoveryPrefix {
		return false
	}
	return b[len(discoveryPrefix)] == '1'
}

func discoveryResponse() []byte {
	resp := struct {
		AlpacaPort       int    `json:"AlpacaPort"`
		ServerName       string `json:"ServerName"`
		Version          string `json:"Version"`
		InterfaceVersion int    `json:"InterfaceVersion"`
	}{
		AlpacaPort:       Port,
		ServerName:       ServerName,
		Version:          "v1",
		InterfaceVersion: InterfaceVersion,
	}
	b, _ := json.Marshal(resp)
	return b
}
