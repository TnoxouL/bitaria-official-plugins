package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateQualityTierAndSearchCategory(t *testing.T) {
	for _, valid := range []string{
		"standard", "higher", "exhigh", "lossless", "hires",
		"jyeffect", "sky", "vivid", "dolby", "jymaster",
	} {
		got, err := ValidateQualityTier(valid)
		if err != nil || got != valid {
			t.Fatalf("expected %s to pass, got=%s err=%v", valid, got, err)
		}
	}
	for _, invalid := range []string{"unknown", "spatial", ""} {
		if _, err := ValidateQualityTier(invalid); err == nil {
			t.Fatalf("expected %q to be rejected", invalid)
		}
	}
	for _, cat := range []string{"track", "album", "artist", "playlist", "podcast"} {
		if _, err := ValidateSearchCategory(cat); err != nil {
			t.Fatalf("expected category %s to pass: %v", cat, err)
		}
	}
	if _, err := ValidateSearchCategory("video"); err == nil {
		t.Fatalf("expected unsupported category to fail")
	}
}

func TestJsonRpcResponsePreservesNullResultAndValidatesWire(t *testing.T) {
	okNull, err := NewOkResponse(9, nil)
	if err != nil {
		t.Fatalf("NewOkResponse nil failed: %v", err)
	}
	rawNull, err := json.Marshal(okNull)
	if err != nil {
		t.Fatalf("marshal okNull failed: %v", err)
	}
	if !strings.Contains(string(rawNull), `"result":null`) {
		t.Fatalf("expected explicit result:null on wire, got %s", string(rawNull))
	}
	var decoded JsonRpcResponse
	if err := json.Unmarshal(rawNull, &decoded); err != nil {
		t.Fatalf("unmarshal okNull failed: %v", err)
	}
	if !decoded.HasRes || decoded.Error != nil {
		t.Fatalf("unexpected decoded null result state: %+v", decoded)
	}

	errResp := NewErrorResponse(11, ErrCodeRateLimited, "risk -462")
	rawErr, err := json.Marshal(errResp)
	if err != nil {
		t.Fatalf("marshal errResp failed: %v", err)
	}
	var decodedErr JsonRpcResponse
	if err := json.Unmarshal(rawErr, &decodedErr); err != nil {
		t.Fatalf("unmarshal errResp failed: %v", err)
	}
	if decodedErr.Error == nil || decodedErr.Error.Code != ErrCodeRateLimited {
		t.Fatalf("unexpected decoded error: %+v", decodedErr)
	}

	var bad JsonRpcResponse
	if err := json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":1}`), &bad); err == nil {
		t.Fatalf("expected empty response without result/error to fail")
	}
}

func TestCrossLanguagePayloadsRoundTripCleanly(t *testing.T) {
	stream := ResolvedAudioStream{
		URL:       "https://m8.music.126.net/sample.flac",
		Headers:   []HeaderPair{{Name: "Referer", Value: "https://music.163.com/"}},
		OriginTag: NewFreeTrialOriginTag(0, 30000),
	}
	raw, err := json.Marshal(stream)
	if err != nil {
		t.Fatalf("marshal stream failed: %v", err)
	}
	var streamBack ResolvedAudioStream
	if err := json.Unmarshal(raw, &streamBack); err != nil {
		t.Fatalf("unmarshal stream failed: %v", err)
	}
	if streamBack.OriginTag.Kind != "free_trial_preview" || streamBack.OriginTag.EndMs == nil {
		t.Fatalf("unexpected origin tag: %+v", streamBack.OriginTag)
	}

	poll := NewAuthorizedQrPollState("")
	rawPoll, err := json.Marshal(poll)
	if err != nil {
		t.Fatalf("marshal poll failed: %v", err)
	}
	if !strings.Contains(string(rawPoll), `"cookie_snapshot":""`) {
		t.Fatalf("expected cookie_snapshot field preserved even when empty: %s", string(rawPoll))
	}
}
