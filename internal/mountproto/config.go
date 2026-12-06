package mountproto

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// ConfigResponse is the current configuration echoed by the mount.
type ConfigResponse struct {
	ConfigRev uint32
	Utc       string
	Config    struct {
		Lat          float64
		Lon          float64
		Elevation    int
		GuideRateRa  float64
		GuideRateDec float64
	}
}

// ConfigRequest carries the optional fields of a config write; a nil pointer
// leaves that field untouched. Each group (site, guide rates, UTC) is one atomic
// command.
type ConfigRequest struct {
	Lat          *float64
	Lon          *float64
	Elevation    *int
	GuideRateRa  *float64
	GuideRateDec *float64
	Utc          *string
}

// ConfigGet reads the current configuration.
func (c *Client) ConfigGet() (*ConfigResponse, error) {
	_, out, err := c.request(context.Background(), CmdConfigGet, nil, nil, c.parseConfig)
	if err != nil {
		return nil, err
	}
	return out.(*ConfigResponse), nil
}

// maxUtc is the decoded bound on the UTC text (mount §9).
const maxUtc = 40

// parseConfig parses the CONFIG_GET success fields into the typed response,
// enforcing the coordinate, guide-rate and elevation ranges (E198) and decoding
// the UTC text (E200).
func (c *Client) parseConfig(resp *proto.CSVResponse) (any, error) {
	f := resp.Fields

	var ps parseState
	out := &ConfigResponse{
		ConfigRev: ps.U32(f[0], "config_rev"),
		Utc:       ps.utc(f[6], maxUtc, "utc"),
	}
	out.Config.Lat = ps.rangeF(f[1], -90, 90, "lat")
	out.Config.Lon = ps.rangeF(f[2], -180, 180, "lon")
	out.Config.Elevation = ps.I32(f[3], "elevation")
	out.Config.GuideRateRa = ps.rangeF(f[4], 0, 1, "guide_rate_ra")
	out.Config.GuideRateDec = ps.rangeF(f[5], 0, 1, "guide_rate_dec")
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return out, nil
}

// parseConfigRev validates a CONFIG_SITE/CONFIG_GUIDE write response payload: a
// single uint32 config_rev field (E199).
func parseConfigRev(resp *proto.CSVResponse) (any, error) {
	var ps parseState
	ps.U32(resp.Fields[0], "config_rev")
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return nil, nil
}

// parseConfigUTC validates a CONFIG_UTC write response payload: a single valid
// UTC date/time field (E199, E200).
func parseConfigUTC(resp *proto.CSVResponse) (any, error) {
	var ps parseState
	ps.utc(resp.Fields[0], maxUtc, "utc")
	if ps.Err() != nil {
		return nil, ps.Err()
	}
	return nil, nil
}

// ConfigSet writes the requested configuration groups and returns the updated
// configuration. Single-field site/guide writes are read-modify-write, and the
// whole sequence is serialised so concurrent callers cannot interleave.
func (c *Client) ConfigSet(req ConfigRequest) (*ConfigResponse, error) {
	c.configMu.Lock()
	defer c.configMu.Unlock()

	if req.Lat != nil || req.Lon != nil || req.Elevation != nil {
		cur, err := c.ConfigGet()
		if err != nil {
			return nil, err
		}
		lat, lon, elev := cur.Config.Lat, cur.Config.Lon, cur.Config.Elevation
		if req.Lat != nil {
			lat = *req.Lat
		}
		if req.Lon != nil {
			lon = *req.Lon
		}
		if req.Elevation != nil {
			elev = *req.Elevation
		}
		latS, err := f64(lat)
		if err != nil {
			return nil, err
		}
		lonS, err := f64(lon)
		if err != nil {
			return nil, err
		}
		elevS, err := i32s(elev)
		if err != nil {
			return nil, err
		}
		if _, _, err := c.request(context.Background(), CmdConfigSite,
			[]string{latS, lonS, elevS},
			ConfigRequest{Lat: &lat, Lon: &lon, Elevation: &elev}, parseConfigRev); err != nil {
			return nil, err
		}
	}

	if req.GuideRateRa != nil || req.GuideRateDec != nil {
		cur, err := c.ConfigGet()
		if err != nil {
			return nil, err
		}
		ra, dec := cur.Config.GuideRateRa, cur.Config.GuideRateDec
		if req.GuideRateRa != nil {
			ra = *req.GuideRateRa
		}
		if req.GuideRateDec != nil {
			dec = *req.GuideRateDec
		}
		raS, err := f64(ra)
		if err != nil {
			return nil, err
		}
		decS, err := f64(dec)
		if err != nil {
			return nil, err
		}
		if _, _, err := c.request(context.Background(), CmdConfigGuide,
			[]string{raS, decS},
			ConfigRequest{GuideRateRa: &ra, GuideRateDec: &dec}, parseConfigRev); err != nil {
			return nil, err
		}
	}

	if req.Utc != nil {
		utc, err := textField(*req.Utc, 40)
		if err != nil {
			return nil, err
		}
		if _, _, err := c.request(context.Background(), CmdConfigUTC,
			[]string{utc},
			ConfigRequest{Utc: req.Utc}, parseConfigUTC); err != nil {
			return nil, err
		}
	}

	return c.ConfigGet()
}
