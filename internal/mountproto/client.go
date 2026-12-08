package mountproto

import (
	"context"
	"fmt"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/events"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// Client talks to the mount over the CSV CDC-ACM protocol. It wraps the shared CSV
// transport with the mount command contract and the connection handshake.
type Client struct {
	*proto.CSVClient

	identity HandshakeIdentity
}

// HandshakeIdentity is the connection identity the handshake reports.
type HandshakeIdentity struct {
	Proto           int
	DeviceType      uint8
	DeviceID        string
	FirmwareVersion string
	BootID          uint32
}

// knownDeviceIDs are the three firmware profiles the gateway recognises.
var knownDeviceIDs = map[string]bool{"nrm-ha": true, "bft": true, "monturita": true}

// maxDeviceID is the decoded bound on the device_id text (mount §9).
const maxDeviceID = 16

// maxName is the decoded bound on the capabilities display name (mount §9).
const maxName = 16

// maxFirmwareVersion is the decoded bound on the firmware_version text.
const maxFirmwareVersion = 32

// handshake performs the mandatory protocol handshake and validates the reply: the
// compatible payload (proto, device_type, device_id, firmware_version, boot_id), the
// incompatible-version payload (reported proto only), and the text bounds. Both
// expected and received versions are reported on mismatch.
func (c *Client) handshake() error {
	resp, err := c.RoundTrip(context.Background(), CmdHandshake, []string{strconv.Itoa(ProtoVersion)})
	if err != nil {
		return err
	}

	switch resp.Result {
	case ResultOK:
		// Compatible handshake; payload validated below.
	case ResultIncompatibleProtocol:
		if len(resp.Fields) != 1 {
			return fmt.Errorf("incompatible handshake arity %d != 1", len(resp.Fields))
		}
		var ps parseState
		got := ps.U32(resp.Fields[0], "proto")
		if ps.Err() != nil {
			return fmt.Errorf("incompatible handshake proto %q: %w", resp.Fields[0], ps.Err())
		}
		return fmt.Errorf("incompatible protocol: firmware %d, gateway %d", got, ProtoVersion)
	default:
		return errorForResult(resp.Result)
	}

	if len(resp.Fields) != 5 {
		return fmt.Errorf("handshake arity %d != 5", len(resp.Fields))
	}

	var ps parseState
	protoVer := ps.U32(resp.Fields[0], "proto")
	deviceType := ps.U8(resp.Fields[1], "device_type")
	bootID := ps.U32(resp.Fields[4], "boot_id")
	if ps.Err() != nil {
		return fmt.Errorf("handshake: %w", ps.Err())
	}

	if protoVer != ProtoVersion {
		return fmt.Errorf("incompatible protocol: firmware %d, gateway %d", protoVer, ProtoVersion)
	}
	if deviceType != 0 {
		return fmt.Errorf("not a mount (device_type %d)", deviceType)
	}

	// The identity and version text are percent-decoded and validated (E200).
	deviceID, err := proto.DecodeText(resp.Fields[2], maxDeviceID)
	if err != nil {
		return fmt.Errorf("device_id: %w", err)
	}
	if !knownDeviceIDs[deviceID] {
		return fmt.Errorf("unrecognized device_id %q", deviceID)
	}
	firmwareVersion, err := proto.DecodeText(resp.Fields[3], maxFirmwareVersion)
	if err != nil {
		return fmt.Errorf("firmware_version: %w", err)
	}

	c.identity = HandshakeIdentity{
		Proto:           int(protoVer),
		DeviceType:      deviceType,
		DeviceID:        deviceID,
		FirmwareVersion: firmwareVersion,
		BootID:          bootID,
	}
	return nil
}

// Identity returns the connection identity from the handshake.
func (c *Client) Identity() HandshakeIdentity {
	return c.identity
}

// RequestHooks carries the optional admission predicate and outcome hook for a
// single request. Both are invoked inside the transport's serialized lifecycle
// (E214): Admit under reqMu before the write (a non-nil error vetoes the
// request), and OnResponse under reqMu after the response is received and before
// reqMu is released. The zero value disables both.
type RequestHooks struct {
	Admit      func() error
	OnResponse func(*proto.CSVResponse)
}

// request performs a round trip, audits the command and response, validates the
// exact response arity and result code, and parses the typed response. It rejects
// unknown result codes and malformed responses as protocol errors (E199), never
// substituting zero values for malformed telemetry (E198). The returned response
// carries the allocated id, so a command that must expose its transaction id (e.g.
// MoveAxis) can read it. The optional hooks are passed through to the transport
// unchanged.
func (c *Client) request(ctx context.Context, cmd uint32, fields []string, payload any, parse func(*proto.CSVResponse) (any, error), hooks ...RequestHooks) (*proto.CSVResponse, any, error) {
	var h RequestHooks
	if len(hooks) > 0 {
		h = hooks[0]
	}
	family := commandFamily[cmd]
	// The transport allocates the id inside its serialized lifecycle (E214) and
	// invokes the audit hook before the write, so a command that never completes
	// still leaves a trail (E202).
	resp, err := c.RoundTripRequest(ctx, cmd, fields, func(id uint32) {
		events.Record(events.Event{
			Type:          events.TypeMountCommand,
			Source:        events.SourceMount,
			Subject:       family,
			CorrelationID: strconv.FormatUint(uint64(id), 10),
			Details:       commandDetails(family, id, payload),
		})
	}, h.Admit, h.OnResponse)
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
		// An error response carries no success fields, except the handshake's
		// incompatible case which reports the firmware protocol.
		wantErr := 0
		if cmd == CmdHandshake && resp.Result == ResultIncompatibleProtocol {
			wantErr = 1
		}
		if len(resp.Fields) != wantErr {
			return nil, nil, &ProtocolError{Msg: fmt.Sprintf("error response arity %d != %d", len(resp.Fields), wantErr)}
		}
		recordResponse(family, resp.ID, resp.Result, nil)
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
			return nil, nil, err
		}
	}
	recordResponse(family, resp.ID, resp.Result, out)
	return resp, out, nil
}
