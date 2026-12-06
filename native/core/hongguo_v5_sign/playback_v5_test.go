// SPDX-License-Identifier: Apache-2.0

package hongguo_v5_sign

import (
	"strconv"
	"strings"
	"testing"
)

func TestPlaybackV5SignKeepsTheTicketSlot(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	body := []byte("gzip bytes")
	query, headers, err := s.Sign([][2]string{{"a", "1"}, {"_rticket", ""}, {"device_id", "7100000000000001"}}, 1_794_000_000_123, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(query, "a=1&_rticket=") || !strings.HasSuffix(query, "&device_id=7100000000000001") || strings.Count(query, "_rticket=") != 1 {
		t.Fatalf("query = %s", query)
	}
	if headers["x-medusa"] == "" || headers["x-helios"] == "" || headers["x-ss-stub"] == "" {
		t.Fatalf("headers = %v", headers)
	}
	query, _, err = s.Sign([][2]string{{"a", "1"}, {"device_id", "7100000000000001"}}, 1_794_000_000_123, body, nil)
	if err != nil || !strings.HasPrefix(query, "a=1&device_id=7100000000000001&_rticket=") {
		t.Fatalf("appended ticket query = %s err %v", query, err)
	}
}

// Playback signing steps _rticket past an early variant 5 to reach a
// variant 12: the old first-supported-wins loop would have stopped at 5.
func TestPlaybackV5SignPrefersBranchTwelve(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	body := []byte("gzip bytes")
	pairs := [][2]string{{"a", "1"}, {"device_id", "7100000000000001"}}
	bodyMD5 := md5Raw(body)
	variantAt := func(base, offset int64) uint32 {
		withTicket := append([][2]string{}, pairs...)
		withTicket = append(withTicket, [2]string{"_rticket", strconv.FormatInt(base+offset, 10)})
		return f13V5Variant(sm3Sum([]byte(encodeQuery(withTicket))), bodyMD5, uint32(base/1000))
	}
	var nowMillis int64 = -1
	for base := int64(1_794_000_000_000); base < 1_794_000_001_000 && nowMillis < 0; base++ {
		first5, first12 := -1, -1
		for offset := int64(0); offset < 1024; offset++ {
			v := variantAt(base, offset)
			if !f13V5Supported(v) {
				continue
			}
			if v == 12 && first12 < 0 {
				first12 = int(offset)
			}
			if v == 5 && first5 < 0 {
				first5 = int(offset)
			}
			if first5 >= 0 && first12 >= 0 {
				break
			}
		}
		if first5 >= 0 && first12 > first5 {
			nowMillis = base
		}
	}
	if nowMillis < 0 {
		t.Fatal("no request time with variant 5 before 12 in range")
	}
	query, _, err := s.Sign(pairs, nowMillis, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := f13V5Variant(sm3Sum([]byte(query)), bodyMD5, uint32(nowMillis/1000)); got != 12 {
		t.Fatalf("signed query selects variant %d, want 12 (query %s)", got, query)
	}
}
