package mountaplaca

import (
	"encoding/json"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"log"
	"net"
	"strings"

	"github.com/nmarsollier/mount_panel/internal/mount"
)

// discoveryPort is the fixed ASCOM Alpaca Discovery Protocol port.
const discoveryPort = 32227

// startDiscovery launches the Alpaca Discovery listener (UDP 32227) in the
// background. A client sends the magic string "alpacadiscovery1" and receives
// a JSON payload carrying the Alpaca port.
func startDiscovery() {
	go discoveryLoop()
}

func discoveryLoop() {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(alpaca.Host), Port: discoveryPort})
	if err != nil {
		log.Printf("WARN Discovery: UDP discovery unavailable: %v", err)
		return
	}
	defer conn.Close()

	buf := make([]byte, 128)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		if !strings.Contains(string(buf[:n]), "alpacadiscovery1") {
			continue
		}
		// Suppress the response when the mount is in the error state, matching
		// the firmware's behaviour.
		if isErr, err := mount.Get().IsError(); err == nil && isErr {
			continue
		}
		_, _ = conn.WriteToUDP(discoveryResponse(), remote)
	}
}

func discoveryResponse() []byte {
	resp := struct {
		AlpacaPort       int    `json:"AlpacaPort"`
		ServerName       string `json:"ServerName"`
		Version          string `json:"Version"`
		InterfaceVersion int    `json:"InterfaceVersion"`
	}{
		AlpacaPort:       alpaca.Port,
		ServerName:       alpaca.ServerName,
		Version:          "v1",
		InterfaceVersion: alpaca.InterfaceVersion,
	}
	b, _ := json.Marshal(resp)
	return b
}
