package fanproto

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// Client talks to the fan over the CSV CDC-ACM protocol. It wraps the shared CSV
// transport with the fan command contract and the connection handshake.
type Client struct {
	*proto.CSVClient

	identity HandshakeIdentity

	// caps holds the last validated capabilities, cached so the STATE parser can
	// apply capability-derived bounds (FAN03). It is guarded by capsMu and belongs
	// to this session.
	capsMu sync.Mutex
	caps   *CapabilitiesResponse
}

// HandshakeIdentity is the connection identity the handshake reports.
type HandshakeIdentity struct {
	Proto           int
	DeviceType      uint8
	DeviceID        string
	FirmwareVersion string
	BootID          uint32
}

// maxDeviceID is the decoded bound on device_id text (FAN spec §10).
const maxDeviceID = 16

// maxFirmwareVersion is the decoded bound on firmware_version text.
const maxFirmwareVersion = 32

// Open connects to the given serial port and performs the CSV handshake.
func Open(name string) (*Client, error) {
	c, err := proto.OpenCSV(name)
	if err != nil {
		return nil, err
	}
	client := &Client{CSVClient: c}
	if err := client.handshake(); err != nil {
		c.Close()
		return nil, err
	}
	return client, nil
}

// handshake performs the mandatory protocol handshake and validates the reply:
// proto (equality-only), device_type == ACCESSORY (1), device_id == "fan",
// firmware_version (identity text) and boot_id (decimal uint32, zero valid).
// Malformed responses, unknown result codes and bad arity are ProtocolError; a
// known result code is a domain rejection. Both expected and received versions
// are reported on mismatch (FAN04).
func (c *Client) handshake() error {
	resp, err := c.RoundTrip(context.Background(), CmdHandshake, []string{strconv.Itoa(ProtoVersion)})
	if err != nil {
		return err
	}
	if resp.Malformed {
		return &ProtocolError{Msg: fmt.Sprintf("malformed handshake response (correlated id %d)", resp.ID)}
	}

	switch resp.Result {
	case ResultOK:
		// Compatible handshake; payload validated below.
	case ResultIncompatibleProtocol:
		if len(resp.Fields) != 1 {
			return &ProtocolError{Msg: fmt.Sprintf("incompatible handshake arity %d != 1", len(resp.Fields))}
		}
		if _, err := proto.StrictUint(resp.Fields[0], 32); err != nil {
			return &ProtocolError{Msg: fmt.Sprintf("incompatible handshake proto %q: %v", resp.Fields[0], err)}
		}
		return fmt.Errorf("incompatible protocol: firmware %s, gateway %d", resp.Fields[0], ProtoVersion)
	default:
		if resultNames[resp.Result] == "" {
			return &ProtocolError{Msg: fmt.Sprintf("unknown result code %d", resp.Result)}
		}
		if len(resp.Fields) != 0 {
			return &ProtocolError{Msg: fmt.Sprintf("handshake error response arity %d != 0", len(resp.Fields))}
		}
		return errorForResult(resp.Result)
	}

	if len(resp.Fields) != 5 {
		return &ProtocolError{Msg: fmt.Sprintf("handshake arity %d != 5", len(resp.Fields))}
	}

	protoVer, err := proto.StrictUint(resp.Fields[0], 32)
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("handshake proto: %v", err)}
	}
	deviceType, err := proto.StrictUint(resp.Fields[1], 8)
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("handshake device_type: %v", err)}
	}
	bootID, err := proto.StrictUint(resp.Fields[4], 32)
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("handshake boot_id: %v", err)}
	}

	if protoVer != ProtoVersion {
		return fmt.Errorf("incompatible protocol: firmware %d, gateway %d", protoVer, ProtoVersion)
	}
	if deviceType != 1 {
		return fmt.Errorf("not an accessory (device_type %d)", deviceType)
	}

	deviceID, err := proto.DecodeText(resp.Fields[2], maxDeviceID)
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("device_id: %v", err)}
	}
	if deviceID != "fan" {
		return fmt.Errorf("not a fan (device_id %q)", deviceID)
	}
	firmwareVersion, err := proto.DecodeText(resp.Fields[3], maxFirmwareVersion)
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("firmware_version: %v", err)}
	}

	c.identity = HandshakeIdentity{
		Proto:           int(protoVer),
		DeviceType:      uint8(deviceType),
		DeviceID:        deviceID,
		FirmwareVersion: firmwareVersion,
		BootID:          uint32(bootID),
	}
	return nil
}

// Identity returns the connection identity from the handshake.
func (c *Client) Identity() HandshakeIdentity {
	return c.identity
}

// request performs a round trip, validates the exact response arity and result
// code, and parses the typed response. Unknown result codes, wrong arity and
// malformed fields all surface as ProtocolError (FAN08), never as a fabricated
// value.
func (c *Client) request(ctx context.Context, cmd uint32, fields []string, parse func(*proto.CSVResponse) (any, error)) (*proto.CSVResponse, any, error) {
	resp, err := c.RoundTrip(ctx, cmd, fields)
	if err != nil {
		return nil, nil, err
	}

	if resp.Malformed {
		return nil, nil, &ProtocolError{Msg: fmt.Sprintf("malformed response for command %d (correlated id %d)", cmd, resp.ID)}
	}

	if resp.Result != ResultOK {
		if resultNames[resp.Result] == "" {
			return nil, nil, &ProtocolError{Msg: fmt.Sprintf("unknown result code %d", resp.Result)}
		}
		// An error response carries no success fields.
		if len(resp.Fields) != 0 {
			return nil, nil, &ProtocolError{Msg: fmt.Sprintf("error response arity %d != 0 for command %d", len(resp.Fields), cmd)}
		}
		return nil, nil, errorForResult(resp.Result)
	}

	want, ok := responseArity[cmd]
	if !ok {
		return nil, nil, fmt.Errorf("no arity registered for command %d", cmd)
	}
	if len(resp.Fields) != want {
		return nil, nil, &ProtocolError{Msg: fmt.Sprintf("response arity %d != %d for command %d", len(resp.Fields), want, cmd)}
	}

	var out any
	if parse != nil {
		if out, err = parse(resp); err != nil {
			return nil, nil, &ProtocolError{Msg: err.Error()}
		}
	}
	return resp, out, nil
}
