package alpaca

import (
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// handleNoRoute responds to an unmatched path. The ASCOM Alpaca specification
// returns HTTP 400 (a plain-text error, not the JSON envelope) for bad paths,
// unsupported API versions, invalid device types and nonexistent device numbers
// (ALP03/R06).
func handleNoRoute(c *gin.Context) {
	c.String(http.StatusBadRequest, "Bad request: unknown API path")
}

// handleNoMethod responds to an unsupported HTTP method on a known path. The
// ASCOM Alpaca specification does not define a distinct "method not allowed"
// response, so this returns 400 for consistency with the "bad request" category
// (ALP03/R06).
func handleNoMethod(c *gin.Context) {
	c.String(http.StatusBadRequest, "Bad request: unsupported method")
}

// admit performs shared request admission once, before any device handler:
//
//   - it limits the request body size, then validates the Content-Type before
//     parsing the body (R01/R04);
//   - it parses the request form and rejects a malformed query string or form
//     body (R03);
//   - it validates ClientID and ClientTransactionID in the method-specific
//     source (R01);
//   - it rejects ambiguous parameters — duplicate values, or, for query keys,
//     conflicting capitalization variants (R02).
//
// A rejected request returns HTTP 400 and never reaches a device handler.
func admit() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
		if msg, ok := validateContentType(c); !ok {
			c.String(http.StatusBadRequest, msg)
			c.Abort()
			return
		}
		if err := c.Request.ParseForm(); err != nil {
			c.String(http.StatusBadRequest, "Malformed request")
			c.Abort()
			return
		}
		if msg, ok := validateTransactionIDs(c); !ok {
			c.String(http.StatusBadRequest, msg)
			c.Abort()
			return
		}
		if msg, ok := validateAmbiguity(c.Request.URL.Query(), true); !ok {
			c.String(http.StatusBadRequest, msg)
			c.Abort()
			return
		}
		if msg, ok := validateAmbiguity(c.Request.PostForm, false); !ok {
			c.String(http.StatusBadRequest, msg)
			c.Abort()
			return
		}
		c.Next()
	}
}

// maxBodyBytes bounds a request body before form parsing. Alpaca PUT payloads are
// small (a handful of short parameters), so 1 MiB is a generous, conservative
// limit that prevents an unbounded body from being read (ALP06/R04).
const maxBodyBytes = 1 << 20

// validateContentType rejects a malformed, missing (for a PUT with a body) or
// unsupported request Content-Type. GET and other methods carry no form-body
// requirement; a parameterless PUT (no body) needs no Content-Type. A present
// Content-Type must be a well-formed application/x-www-form-urlencoded media
// type (media-type parameters such as charset are accepted).
func validateContentType(c *gin.Context) (string, bool) {
	if c.Request.Method != http.MethodPut {
		return "", true
	}
	ct := c.Request.Header.Get("Content-Type")
	if ct == "" {
		if c.Request.ContentLength != 0 {
			return "Missing Content-Type", false
		}
		return "", true
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return "Malformed Content-Type", false
	}
	if mt != "application/x-www-form-urlencoded" {
		return "Unsupported Content-Type", false
	}
	return "", true
}

// validateTransactionIDs validates the optional ClientID and ClientTransactionID
// in the method-specific source. A present identifier must be a single unsigned
// 32-bit integer; a duplicate or malformed value is rejected (R01/R04).
func validateTransactionIDs(c *gin.Context) (string, bool) {
	for _, key := range []string{"ClientID", "ClientTransactionID"} {
		values := transactionValues(c, key)
		if len(values) > 1 {
			return "Duplicate " + key, false
		}
		if len(values) == 1 {
			if _, err := strconv.ParseUint(values[0], 10, 32); err != nil {
				return "Invalid " + key, false
			}
		}
	}
	return "", true
}

// validateAmbiguity rejects a parameter set whose keys are ambiguous: when
// caseInsensitive, a key whose casing varies is rejected; in all cases a key with
// more than one value is rejected. This is a conservative communication
// robustness policy — the specification does not prescribe duplicate handling, so
// ambiguous requests are rejected rather than resolved by map iteration order.
func validateAmbiguity(form url.Values, caseInsensitive bool) (string, bool) {
	seen := make(map[string]string, len(form))
	for k, vs := range form {
		lk := k
		if caseInsensitive {
			lk = strings.ToLower(k)
			if prev, ok := seen[lk]; ok && prev != k {
				return "Conflicting parameter casing: " + prev + " / " + k, false
			}
		}
		if len(vs) > 1 {
			return "Duplicate parameter: " + k, false
		}
		seen[lk] = k
	}
	return "", true
}
