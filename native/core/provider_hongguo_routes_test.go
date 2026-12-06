// SPDX-License-Identifier: GPL-3.0-only
package core

import (
	"strings"
	"testing"
	"time"
)

func TestHongguoV5MediaRouteHosts(t *testing.T) {
	if hongguoV5MediaURLForHost(hongguoV5MediaPrimaryHost) != hongguoV5MediaURL {
		t.Fatalf("primary URL = %s, want %s", hongguoV5MediaURLForHost(hongguoV5MediaPrimaryHost), hongguoV5MediaURL)
	}
	if hongguoV5MediaURLForHost(hongguoV5MediaLFHost) != "https://api5-normal-lf.fqnovel.com/novel/player/video_model/v1/" {
		t.Fatalf("LF URL = %s", hongguoV5MediaURLForHost(hongguoV5MediaLFHost))
	}
}

func TestHongguoV5MediaRouteHealthOrder(t *testing.T) {
	health := newHongguoV5RouteHealth()
	hosts := []string{hongguoV5MediaPrimaryHost, hongguoV5MediaLFHost}
	if got := health.order(hosts); len(got) != 2 || got[0] != hongguoV5MediaPrimaryHost {
		t.Fatalf("fresh order = %v", got)
	}
	health.recordEmpty(hongguoV5MediaPrimaryHost)
	if !health.cooling(hongguoV5MediaPrimaryHost) {
		t.Fatal("empty response must cool the host")
	}
	if got := health.order(hosts); got[0] != hongguoV5MediaLFHost {
		t.Fatalf("cooling order = %v", got)
	}
	health.recordSuccess(hongguoV5MediaPrimaryHost)
	if health.cooling(hongguoV5MediaPrimaryHost) {
		t.Fatal("success must clear the cooldown")
	}
	health.coolUntil[hongguoV5MediaLFHost] = time.Now().Add(-time.Second)
	if health.cooling(hongguoV5MediaLFHost) {
		t.Fatal("expired cooldown must not count")
	}
	health.recordFailure(hongguoV5MediaLFHost)
	if !health.cooling(hongguoV5MediaLFHost) {
		t.Fatal("failure must cool the host")
	}
}

func TestHongguoV5MediaShouldRotateIdentity(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		succeeded bool
		last      time.Time
		want      bool
	}{
		{"never succeeded", false, time.Time{}, false},
		{"succeeded long ago", true, now.Add(-31 * time.Second), true},
		{"rotated recently", true, now.Add(-10 * time.Second), false},
		{"never rotated", true, time.Time{}, true},
	}
	for _, tc := range cases {
		if got := hongguoV5ShouldRotateIdentity(tc.succeeded, tc.last, now); got != tc.want {
			t.Fatalf("%s: rotate = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHongguoV5MediaFallbackCodecCandidates(t *testing.T) {
	base := "https://api5-normal-sinfonlineb.fqnovel.com/novel/player/multi_video_model/v1/?a=1"
	candidates := hongguoFallbackCodecCandidates(base)
	if len(candidates) != 3 || candidates[0] != base {
		t.Fatalf("candidates = %v", candidates)
	}
	if !strings.Contains(candidates[1], "codec_type=1") || !strings.Contains(candidates[2], "codec_type=3") {
		t.Fatalf("candidates = %v", candidates)
	}
	if !strings.Contains(candidates[1], "a=1") {
		t.Fatalf("candidates must keep the original query: %v", candidates)
	}
	fixed := hongguoFallbackCodecCandidates(base + "&codec_type=2")
	if len(fixed) != 1 || fixed[0] != base+"&codec_type=2" {
		t.Fatalf("fixed codec candidates = %v", fixed)
	}
}
