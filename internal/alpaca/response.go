package alpaca

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"sync/atomic"

	"github.com/gin-gonic/gin"
)

// Response is the Alpaca Response envelope. Value is raw JSON so numbers,
// booleans, strings and arrays are emitted exactly as built.
type Response struct {
	Value               json.RawMessage `json:"Value,omitempty"`
	ClientTransactionID uint32          `json:"ClientTransactionID"`
	ServerTransactionID uint32          `json:"ServerTransactionID"`
	ErrorNumber         int             `json:"ErrorNumber"`
	ErrorMessage        string          `json:"ErrorMessage"`
}

var serverTx uint32

// NextServerTx returns a monotonically increasing server transaction id.
func NextServerTx() uint32 {
	return atomic.AddUint32(&serverTx, 1)
}

// WriteValue sends a successful Response with a raw JSON value. An empty or
// invalid value is an internal serialization failure: it returns HTTP 500 rather
// than a fabricated successful response (ALP05/R05).
func WriteValue(c *gin.Context, raw json.RawMessage, cid, stx uint32) {
	if len(raw) == 0 || !json.Valid(raw) {
		c.String(http.StatusInternalServerError, "internal serialization failure")
		return
	}
	c.JSON(http.StatusOK, Response{
		Value:               raw,
		ClientTransactionID: cid,
		ServerTransactionID: stx,
	})
}

// WriteOK sends a successful Response with no value.
func WriteOK(c *gin.Context, cid, stx uint32) {
	c.JSON(http.StatusOK, Response{
		ClientTransactionID: cid,
		ServerTransactionID: stx,
	})
}

// WriteError sends an Alpaca error Response (always HTTP 200, like the spec).
func WriteError(c *gin.Context, number int, message string, cid, stx uint32) {
	c.JSON(http.StatusOK, Response{
		ClientTransactionID: cid,
		ServerTransactionID: stx,
		ErrorNumber:         number,
		ErrorMessage:        message,
	})
}

// WriteBool sends a boolean value.
func WriteBool(c *gin.Context, v bool, cid, stx uint32) {
	WriteValue(c, RawBool(v), cid, stx)
}

// WriteInt sends an integer value.
func WriteInt(c *gin.Context, v int, cid, stx uint32) {
	WriteValue(c, RawInt(v), cid, stx)
}

// WriteFloat sends a float value formatted with six decimals (%.6f).
func WriteFloat(c *gin.Context, v float64, cid, stx uint32) {
	WriteValue(c, RawFloat(v), cid, stx)
}

// WriteString sends a JSON string value.
func WriteString(c *gin.Context, s string, cid, stx uint32) {
	WriteValue(c, RawJSON(s), cid, stx)
}

// RawBool renders a boolean as a raw JSON value.
func RawBool(v bool) json.RawMessage {
	if v {
		return json.RawMessage("true")
	}
	return json.RawMessage("false")
}

// RawInt renders an integer as a raw JSON value.
func RawInt(v int) json.RawMessage {
	return json.RawMessage(strconv.Itoa(v))
}

// RawFloat renders a float with six decimals as a raw JSON value. A non-finite
// value (NaN/Inf) has no JSON representation: it returns an empty value so the
// caller can reject it, rather than emitting an invalid literal (ALP05/R05).
func RawFloat(v float64) json.RawMessage {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return json.RawMessage(strconv.FormatFloat(v, 'f', 6, 64))
}

// RawJSON marshals any value to its JSON representation. A marshaling error
// returns an empty value so the caller can reject it, rather than emitting a
// broken response (ALP05/R05).
func RawJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
