// SPDX-License-Identifier: GPL-3.0-only
package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"

	hongguov5sign "duanjuapp/native/core/hongguo_v5_sign"
)

func hongguoV5MediaTestIdentity() hongguoPlaybackIdentity {
	return hongguoPlaybackIdentity{
		deviceID:  "7100000000000001",
		installID: "7100000000000002",
		cdid:      "00000000-0000-4000-8000-000000000000",
	}
}

func TestHongguoV5MediaQueryOrder(t *testing.T) {
	pairs := hongguoV5MediaQuery(hongguoV5MediaTestIdentity())
	want := [][2]string{
		{"aid", "8662"}, {"app_name", "novelread"},
		{"version_code", "74732"}, {"version_name", "7.4.7.32"},
		{"update_version_code", "74732"}, {"manifest_version_code", "74732"},
		{"os", "android"}, {"ssmix", "a"}, {"channel", "update_64"},
		{"device_platform", "android"}, {"device_type", "25053RT47C"},
		{"device_brand", "Redmi"}, {"os_version", "16"}, {"os_api", "36"},
		{"ac", "wifi"}, {"language", "zh"}, {"host_abi", "arm64-v8a"},
		{"iid", "7100000000000002"}, {"cdid", "00000000-0000-4000-8000-000000000000"},
		{"device_id", "7100000000000001"}, {"_rticket", ""},
	}
	if len(pairs) != len(want) {
		t.Fatalf("query has %d pairs, want %d: %v", len(pairs), len(want), pairs)
	}
	for i, pair := range want {
		if pairs[i] != pair {
			t.Fatalf("query pair %d = %v, want %v (query %v)", i, pairs[i], pair, pairs)
		}
	}
}

func TestHongguoV5MediaEndpointAndUA(t *testing.T) {
	if hongguoV5MediaURL != "https://reading.snssdk.com/novel/player/video_model/v1/" {
		t.Fatalf("endpoint = %s", hongguoV5MediaURL)
	}
	if !strings.HasPrefix(hongguoV5MediaUA, "com.phoenix.read/73932 ") {
		t.Fatalf("UA = %s", hongguoV5MediaUA)
	}
}

func TestHongguoV5MediaBody(t *testing.T) {
	body, err := hongguoV5MediaBody("7100000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if len(body) < 2 || body[0] != 0x1f || body[1] != 0x8b {
		t.Fatalf("body is not gzip: %x", body[:2])
	}
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"video_id":"7100000000000001","video_id_type":0,"device_level":4,"need_all_video_definition":true,"need_mp4_align":false,"use_os_player":false,"video_platform":1024,"source":4,"from_video_id":""}`
	if string(plain) != want {
		t.Fatalf("body JSON = %s, want %s", plain, want)
	}
}

func TestHongguoV5MediaSign(t *testing.T) {
	identity := hongguoV5MediaTestIdentity()
	body, err := hongguoV5MediaBody("7100000000000001")
	if err != nil {
		t.Fatal(err)
	}
	var nowMillis int64 = 1_794_000_000_123
	entropy := &hongguov5sign.Entropy{
		EnvLaunch: 107, EnvPID: 10042, NowSecs: nowMillis / 1000,
		MessageRandom: 0x12345678, Random: 0x23456789, PackedRandom: 0x3456789a,
		GorgonRandom: 0x4567, HeliosRandom: 0x56789abc,
	}
	query, headers, err := hongguoV5MediaSign(identity, nowMillis, body, entropy)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(query, "aid=8662&app_name=novelread&version_code=74732&version_name=7.4.7.32") {
		t.Fatalf("signed query = %s", query)
	}
	marker := "&device_id=7100000000000001&_rticket="
	at := strings.Index(query, marker)
	if at < 0 || strings.Count(query, "_rticket=") != 1 || strings.Contains(query, "ts=") {
		t.Fatalf("signed query = %s", query)
	}
	ticket, err := strconv.ParseInt(query[at+len(marker):], 10, 64)
	if err != nil || ticket < nowMillis || ticket >= nowMillis+1024 {
		t.Fatalf("signed _rticket = %s", query[at+len(marker):])
	}
	if headers["x-khronos"] != strconv.FormatInt(nowMillis/1000, 10) {
		t.Fatalf("x-khronos = %s", headers["x-khronos"])
	}
	if headers["x-helios"] == "" || headers["x-medusa"] == "" {
		t.Fatalf("headers = %v", headers)
	}
	for _, name := range []string{"x-gorgon", "x-argus", "x-ladon"} {
		if _, ok := headers[name]; ok {
			t.Fatalf("v5 request must not carry %s", name)
		}
	}
	sum := md5.Sum(body)
	if headers["x-ss-stub"] != strings.ToUpper(hex.EncodeToString(sum[:])) {
		t.Fatalf("x-ss-stub = %s", headers["x-ss-stub"])
	}
	if headers["Content-Type"] != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %s", headers["Content-Type"])
	}
}

func TestHongguoV5MediaVideoTabHosts(t *testing.T) {
	if len(hongguoV5VideoTabHosts) != 2 {
		t.Fatalf("video_tab hosts = %v", hongguoV5VideoTabHosts)
	}
	if hongguoV5VideoTabHosts[0] != "api5-normal-sinfonlineb.fqnovel.com" || hongguoV5VideoTabHosts[1] != "api5-normal-hl.fqnovel.com" {
		t.Fatalf("video_tab hosts = %v", hongguoV5VideoTabHosts)
	}
	if hongguoV5VideoTabURL(hongguoV5VideoTabHosts[0]) != "https://api5-normal-sinfonlineb.fqnovel.com/reading/bookapi/video_tab/multi_video_model/v1/" {
		t.Fatalf("video_tab URL = %s", hongguoV5VideoTabURL(hongguoV5VideoTabHosts[0]))
	}
	if hongguoV5VideoTabURL(hongguoV5VideoTabHosts[1]) != "https://api5-normal-hl.fqnovel.com/reading/bookapi/video_tab/multi_video_model/v1/" {
		t.Fatalf("video_tab URL = %s", hongguoV5VideoTabURL(hongguoV5VideoTabHosts[1]))
	}
	if hongguoV5VideoTabTag(hongguoV5VideoTabHosts[0]) != "b" || hongguoV5VideoTabTag(hongguoV5VideoTabHosts[1]) != "hl" {
		t.Fatalf("video_tab tags = %s/%s", hongguoV5VideoTabTag(hongguoV5VideoTabHosts[0]), hongguoV5VideoTabTag(hongguoV5VideoTabHosts[1]))
	}
}

func TestHongguoV5MediaVideoTabQueryOrder(t *testing.T) {
	pairs := hongguoV5VideoTabQuery(hongguoV5MediaTestIdentity(), "7100000000000001")
	want := [][2]string{
		{"aid", "8662"}, {"app_name", "novelread"},
		{"version_code", "74732"}, {"version_name", "7.4.7.32"},
		{"update_version_code", "74732"}, {"manifest_version_code", "74732"},
		{"os", "android"}, {"ssmix", "a"}, {"channel", "update_64"},
		{"device_platform", "android"}, {"device_type", "25053RT47C"},
		{"device_brand", "Redmi"}, {"os_version", "16"}, {"os_api", "36"},
		{"ac", "wifi"}, {"language", "zh"}, {"host_abi", "arm64-v8a"},
		{"iid", "7100000000000002"}, {"cdid", "00000000-0000-4000-8000-000000000000"},
		{"device_id", "7100000000000001"},
		{"video_id", "7100000000000001"}, {"video_id_type", "0"},
		{"device_level", "1"}, {"need_all_video_definition", "1"},
		{"need_mp4_align", "0"}, {"use_os_player", "0"},
		{"video_platform", "1024"}, {"source", "0"}, {"from_video_id", ""},
		{"_rticket", ""},
	}
	if len(pairs) != len(want) {
		t.Fatalf("query has %d pairs, want %d: %v", len(pairs), len(want), pairs)
	}
	for i, pair := range want {
		if pairs[i] != pair {
			t.Fatalf("query pair %d = %v, want %v (query %v)", i, pairs[i], pair, pairs)
		}
	}
}

func TestHongguoV5MediaVideoTabSign(t *testing.T) {
	identity := hongguoV5MediaTestIdentity()
	var nowMillis int64 = 1_794_000_000_123
	entropy := &hongguov5sign.Entropy{
		EnvLaunch: 107, EnvPID: 10042, NowSecs: nowMillis / 1000,
		MessageRandom: 0x12345678, Random: 0x23456789, PackedRandom: 0x3456789a,
		GorgonRandom: 0x4567, HeliosRandom: 0x56789abc,
	}
	query, headers, err := hongguoV5VideoTabSign(identity, "7100000000000001", nowMillis, entropy)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "&video_id=7100000000000001&video_id_type=0&device_level=1&need_all_video_definition=1&need_mp4_align=0&use_os_player=0&video_platform=1024&source=0&from_video_id=&_rticket=") {
		t.Fatalf("signed query = %s", query)
	}
	if strings.Count(query, "_rticket=") != 1 || strings.Contains(query, "ts=") {
		t.Fatalf("signed query = %s", query)
	}
	marker := "&from_video_id=&_rticket="
	at := strings.Index(query, marker)
	ticket, err := strconv.ParseInt(query[at+len(marker):], 10, 64)
	if err != nil || ticket < nowMillis || ticket >= nowMillis+1024 {
		t.Fatalf("signed _rticket = %s", query[at+len(marker):])
	}
	if headers["x-khronos"] != strconv.FormatInt(nowMillis/1000, 10) {
		t.Fatalf("x-khronos = %s", headers["x-khronos"])
	}
	if headers["x-helios"] == "" || headers["x-medusa"] == "" {
		t.Fatalf("headers = %v", headers)
	}
	for _, name := range []string{"x-gorgon", "x-argus", "x-ladon", "Content-Type", "x-ss-stub", "Content-Encoding"} {
		if _, ok := headers[name]; ok {
			t.Fatalf("video_tab GET must not carry %s", name)
		}
	}
}

func TestHongguoV5MediaVideoTabEmptyDigest(t *testing.T) {
	identity := hongguoV5MediaTestIdentity()
	var nowMillis int64 = 1_794_000_000_123
	entropy := &hongguov5sign.Entropy{
		EnvLaunch: 107, EnvPID: 10042, NowSecs: nowMillis / 1000,
		MessageRandom: 0x12345678, Random: 0x23456789, PackedRandom: 0x3456789a,
		GorgonRandom: 0x4567, HeliosRandom: 0x56789abc,
	}
	signer := hongguov5sign.NewPlaybackV5Signer(nowMillis)
	_, emptyHeaders, err := signer.Sign(hongguoV5VideoTabQuery(identity, "7100000000000001"), nowMillis, []byte{}, entropy)
	if err != nil {
		t.Fatal(err)
	}
	if emptyHeaders["x-ss-stub"] != "D41D8CD98F00B204E9800998ECF8427E" {
		t.Fatalf("empty-body x-ss-stub = %s, want MD5 of empty bytes", emptyHeaders["x-ss-stub"])
	}
	_, nilHeaders, err := signer.Sign(hongguoV5VideoTabQuery(identity, "7100000000000001"), nowMillis, nil, entropy)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := nilHeaders["x-ss-stub"]; ok {
		t.Fatalf("nil-body request must not carry x-ss-stub: %v", nilHeaders)
	}
}

type hongguoV5TestTimeoutError struct{}

func (hongguoV5TestTimeoutError) Error() string   { return "timeout" }
func (hongguoV5TestTimeoutError) Timeout() bool   { return true }
func (hongguoV5TestTimeoutError) Temporary() bool { return true }

func TestHongguoV5MediaVideoTabTrigger(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"empty", errHongguoPlaybackEmpty, true},
		{"no-compatible", errHongguoNoCompatibleMedia, true},
		{"deadline", &url.Error{Op: "Get", URL: "https://example.invalid/", Err: context.DeadlineExceeded}, true},
		{"timeout", hongguoV5TestTimeoutError{}, true},
		{"other", errors.New("boom"), false},
		{"canceled", context.Canceled, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		if got := hongguoV5VideoTabWorthTrying(tc.err); got != tc.want {
			t.Fatalf("%s: worthTrying = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHongguoV5Bytevc2OnlyModelIsNoCompatibleMedia(t *testing.T) {
	model := map[string]any{
		"video_duration": "60",
		"video_list": []any{
			map[string]any{
				"main_url":   "https://media.example.test/bytevc2.mp4",
				"video_meta": map[string]any{"codec_type": "bytevc2", "definition": "2160p"},
			},
		},
	}
	if _, err := selectHongguoAppMedia(model); !errors.Is(err, errHongguoNoCompatibleMedia) {
		t.Fatalf("bytevc2-only model err = %v, want errHongguoNoCompatibleMedia", err)
	}
	downloader := &Downloader{}
	if _, err := downloader.hongguoV5MediaFromModel(context.Background(), model); !hongguoV5VideoTabWorthTrying(err) {
		t.Fatalf("bytevc2-only model without fallback_api must keep route rotation, err = %v", err)
	}
}

func TestHongguoBytevc2OnlyModelYieldsTranscodeCandidate(t *testing.T) {
	model := map[string]any{
		"video_duration": "60",
		"video_list": []any{
			map[string]any{
				"main_url":   "https://media.example.test/bytevc2-2160.mp4",
				"video_meta": map[string]any{"codec_type": "bytevc2", "definition": "2160p"},
			},
			map[string]any{
				"main_url":   "https://media.example.test/bytevc2-720.mp4",
				"video_meta": map[string]any{"codec_type": "bytevc2", "definition": "720p"},
			},
		},
	}
	_, err := selectHongguoAppMedia(model)
	if !errors.Is(err, errHongguoNoCompatibleMedia) {
		t.Fatalf("err = %v, want errHongguoNoCompatibleMedia", err)
	}
	candidate, ok := hongguoTranscodeCandidate(err)
	if !ok {
		t.Fatalf("err = %v, want transcode candidate", err)
	}
	if !candidate.Transcode || candidate.Quality != 720 || candidate.URL != "https://media.example.test/bytevc2-720.mp4" {
		t.Fatalf("candidate = %+v, want 720p transcode media", candidate)
	}
	if len(candidate.Variants) != 2 {
		t.Fatalf("candidate variants = %d, want 2", len(candidate.Variants))
	}
}

func TestHongguoCompatibleModelHasNoTranscodeCandidate(t *testing.T) {
	model := map[string]any{
		"video_duration": "60",
		"video_list": []any{
			map[string]any{
				"main_url":   "https://media.example.test/bytevc2.mp4",
				"video_meta": map[string]any{"codec_type": "bytevc2", "definition": "2160p"},
			},
			map[string]any{
				"main_url":   "https://media.example.test/h264.mp4",
				"video_meta": map[string]any{"codec_type": "h264", "definition": "720p"},
			},
		},
	}
	media, err := selectHongguoAppMedia(model)
	if err != nil {
		t.Fatal(err)
	}
	if media.Transcode || media.URL != "https://media.example.test/h264.mp4" {
		t.Fatalf("media = %+v, want compatible h264 media", media)
	}
	for _, variant := range media.Variants {
		if variant.Transcode {
			t.Fatalf("compatible variants must not include transcode media: %+v", variant)
		}
	}
}

func TestHongguoV5MediaVideoTabModel(t *testing.T) {
	videoID := "7100000000000001"
	model := map[string]any{"video_list": []any{}, "video_duration": "1"}
	keyed := map[string]any{
		"code": "0",
		"data": map[string]any{
			"video_model_data": map[string]any{videoID: map[string]any{"video_model": model}},
		},
	}
	got, err := hongguoV5VideoTabModel(keyed, videoID)
	if err != nil {
		t.Fatal(err)
	}
	if got["video_duration"] != "1" {
		t.Fatalf("video_model_data model = %v", got)
	}
	direct := map[string]any{"code": "0", "data": map[string]any{"video_model": model}}
	if got, err := hongguoV5VideoTabModel(direct, videoID); err != nil || got["video_duration"] != "1" {
		t.Fatalf("direct model = %v, err = %v", got, err)
	}
	byID := map[string]any{"code": "0", "data": map[string]any{videoID: map[string]any{"video_model": model}}}
	if got, err := hongguoV5VideoTabModel(byID, videoID); err != nil || got["video_duration"] != "1" {
		t.Fatalf("by-id model = %v, err = %v", got, err)
	}
	encoded := map[string]any{"code": "0", "data": map[string]any{videoID: map[string]any{"video_model": `{"video_list":[],"video_duration":"1"}`}}}
	if got, err := hongguoV5VideoTabModel(encoded, videoID); err != nil || got["video_duration"] != "1" {
		t.Fatalf("encoded model = %v, err = %v", got, err)
	}
	missing := map[string]any{"code": "0", "data": map[string]any{"video_model_data": map[string]any{}}}
	if _, err := hongguoV5VideoTabModel(missing, videoID); err == nil {
		t.Fatalf("missing entry must fail")
	}
}
