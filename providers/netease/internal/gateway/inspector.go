package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
	"github.com/buger/jsonparser"
)

func InspectUpstreamResponse(transportCode float64, body []byte) error {
	_, err := InspectAndExtractCode(transportCode, body)
	return err
}

func InspectUpstreamResponseAllowing(transportCode float64, body []byte, allowedCodes ...int) error {
	_, err := InspectAndExtractCode(transportCode, body, allowedCodes...)
	return err
}

func InspectAndExtractCode(transportCode float64, body []byte, allowedCodes ...int) (int, error) {
	tCode := normalizeTransportCode(transportCode)
	bodyCode, extractErr := ExtractRootCode(body)
	if extractErr != nil {
		if isNeedLoginCode(tCode) {
			return tCode, rpc.NewError(contract.ErrCodeNeedLogin, "upstream login session required")
		}
		if isRateLimitedCode(tCode) {
			return tCode, rpc.NewError(contract.ErrCodeRateLimited, "upstream rate limited")
		}
		return 0, extractErr
	}

	upstreamMsg := ExtractUpstreamMessage(body)
	if isNeedLoginCode(tCode) || isNeedLoginCode(bodyCode) {
		code := bodyCode
		if isNeedLoginCode(tCode) {
			code = tCode
		}
		msg := formatUpstreamError("upstream login session required", code, upstreamMsg)
		return code, rpc.NewError(contract.ErrCodeNeedLogin, msg)
	}

	if isRateLimitedCode(tCode) || isRateLimitedCode(bodyCode) {
		code := bodyCode
		if isRateLimitedCode(tCode) {
			code = tCode
		}
		msg := formatUpstreamError("upstream risk control or rate limited", code, upstreamMsg)
		return code, rpc.NewError(contract.ErrCodeRateLimited, msg)
	}

	bodyAllowed := isAllowedBusinessCode(bodyCode, allowedCodes)
	transportAllowed := tCode == 0 || isAllowedBusinessCode(tCode, allowedCodes)
	if bodyAllowed && transportAllowed {
		return bodyCode, nil
	}

	errCodeVal := bodyCode
	if errCodeVal == 200 && tCode != 0 {
		errCodeVal = tCode
	}
	msg := formatUpstreamError("upstream rejected request", errCodeVal, upstreamMsg)
	return errCodeVal, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, msg)
}

func ExtractRootCode(body []byte) (int, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return 0, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response is not a valid json object",
		)
	}
	rawVal, dataType, _, err := jsonparser.Get(trimmed, "code")
	if err != nil || dataType != jsonparser.Number {
		return 0, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response missing numeric root code",
		)
	}
	rawText := strings.TrimSpace(string(rawVal))
	if intVal, intErr := strconv.ParseInt(rawText, 10, 64); intErr == nil {
		return int(intVal), nil
	}
	floatVal, fltErr := strconv.ParseFloat(rawText, 64)
	if fltErr != nil || math.IsNaN(floatVal) || math.IsInf(floatVal, 0) {
		return 0, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response contains invalid numeric code",
		)
	}
	if math.Trunc(floatVal) != floatVal {
		return 0, rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response code must be an integer",
		)
	}
	return int(floatVal), nil
}

func ExtractUpstreamMessage(body []byte) string {
	candidates := [][]string{
		{"message"},
		{"msg"},
		{"data", "message"},
		{"data", "msg"},
	}
	for _, path := range candidates {
		if val := strings.TrimSpace(ParseStringField(body, path...)); val != "" {
			return val
		}
	}
	return ""
}

func ParseStringField(body []byte, keys ...string) string {
	if len(body) == 0 || len(keys) == 0 {
		return ""
	}
	val, err := jsonparser.GetString(body, keys...)
	if err != nil {
		return ""
	}
	return val
}

func ParseInt64Field(body []byte, keys ...string) (int64, bool) {
	if len(body) == 0 || len(keys) == 0 {
		return 0, false
	}
	if val, err := jsonparser.GetInt(body, keys...); err == nil {
		return val, true
	}
	if flt, err := jsonparser.GetFloat(body, keys...); err == nil && !math.IsNaN(flt) && !math.IsInf(flt, 0) {
		return int64(flt), true
	}
	return 0, false
}

func ParseBoolField(body []byte, keys ...string) (bool, bool) {
	if len(body) == 0 || len(keys) == 0 {
		return false, false
	}
	val, err := jsonparser.GetBoolean(body, keys...)
	if err != nil {
		return false, false
	}
	return val, true
}

func DecodeJSON(body []byte, dst any) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return rpc.NewError(
			contract.ErrCodeUpstreamInvalidResponse,
			"upstream response is not valid json",
		)
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return rpc.NewErrorf(
			contract.ErrCodeUpstreamInvalidResponse,
			"failed to decode upstream json: %v",
			err,
		)
	}
	return nil
}

func normalizeTransportCode(code float64) int {
	if math.IsNaN(code) || math.IsInf(code, 0) {
		return 0
	}
	return int(code)
}

func isNeedLoginCode(code int) bool {
	switch code {
	case 301, 302, 20001:
		return true
	default:
		return false
	}
}

func isRateLimitedCode(code int) bool {
	switch code {
	case -462, -460, 429:
		return true
	default:
		return false
	}
}

func isAllowedBusinessCode(code int, extra []int) bool {
	if code == 200 {
		return true
	}
	for _, allowed := range extra {
		if code == allowed {
			return true
		}
	}
	return false
}

func formatUpstreamError(prefix string, code int, detail string) string {
	if detail != "" {
		return fmt.Sprintf("%s (code=%d): %s", prefix, code, detail)
	}
	return fmt.Sprintf("%s (code=%d)", prefix, code)
}
