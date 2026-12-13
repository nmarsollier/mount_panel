package alpaca

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// parseForm ensures the request form (query string + URL-encoded body) is
// available. The admission middleware parses it and checks for errors first;
// this call is idempotent.
func parseForm(c *gin.Context) {
	_ = c.Request.ParseForm()
}

// Param returns a device or transaction parameter from the method's required
// source: GET parameters come from the query string (case-insensitive keys); PUT
// parameters come from the URL-encoded form body (API-defined casing,
// case-sensitive). The parameter value casing is preserved.
func Param(c *gin.Context, key string) string {
	v, _ := lookupParam(c, key)
	return v
}

// ParamRaw returns a parameter string and whether it was actually present. An
// absent parameter returns ("", false); a present parameter returns its value
// (possibly empty) and true.
func ParamRaw(c *gin.Context, key string) (string, bool) {
	return lookupParam(c, key)
}

// ClientTransactionID extracts and strictly parses the ClientTransactionID from
// the method-specific source (query for GET, form body for PUT). It returns 0
// when absent; a malformed value is rejected earlier by the admission middleware
// and is treated as 0 here.
func ClientTransactionID(c *gin.Context) uint32 {
	v := Param(c, "ClientTransactionID")
	if v == "" {
		return 0
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

// lookupParam returns the value of key from the method-specific source and
// whether it was present. The admission middleware rejects ambiguous requests,
// so at most one casing and one value is present here.
func lookupParam(c *gin.Context, key string) (string, bool) {
	parseForm(c)
	if c.Request.Method == http.MethodGet {
		for k, vs := range c.Request.URL.Query() {
			if strings.EqualFold(k, key) {
				if len(vs) == 0 {
					return "", true
				}
				return vs[0], true
			}
		}
		return "", false
	}
	vs, ok := c.Request.PostForm[key]
	if !ok {
		return "", false
	}
	if len(vs) == 0 {
		return "", true
	}
	return vs[0], true
}

// queryValues returns every value for key across all casings of the query form.
// It is used by the admission middleware to detect a duplicate transaction
// identifier.
func queryValues(q url.Values, key string) []string {
	var out []string
	for k, vs := range q {
		if strings.EqualFold(k, key) {
			out = append(out, vs...)
		}
	}
	return out
}

// transactionValues returns every value for a transaction identifier from the
// method-specific source: query for GET, form body for PUT.
func transactionValues(c *gin.Context, key string) []string {
	if c.Request.Method == http.MethodGet {
		return queryValues(c.Request.URL.Query(), key)
	}
	return c.Request.PostForm[key]
}

// ParamFloat parses a finite float parameter.
func ParamFloat(c *gin.Context, key string) (float64, bool) {
	v := Param(c, key)
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// ParamInt parses an integer parameter.
func ParamInt(c *gin.Context, key string) (int, bool) {
	v := Param(c, key)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}

// ParamBool parses a boolean parameter ("true"/"false", case-insensitive, or
// "1"/"0"). A malformed value is rejected, not treated as false.
func ParamBool(c *gin.Context, key string) (bool, bool) {
	switch strings.ToLower(Param(c, key)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}
