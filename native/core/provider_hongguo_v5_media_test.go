// SPDX-License-Identifier: GPL-3.0-only
package core

import (
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/hex"
	"io"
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
