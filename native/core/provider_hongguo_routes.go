// SPDX-License-Identifier: GPL-3.0-only
// 路由轮换移植自 N3urda/hongguoTV d38668e (0.16.33) PlaybackRoutes 与 PlayRetryPlan。
package core

import (
	"context"
	"errors"
	"sync"
	"time"
)

const hongguoV5LadderTimeout = 8 * time.Second

const hongguoV5RouteEmptyCooldown = 30 * time.Second

const hongguoV5RouteFailureCooldown = 5 * time.Second

const hongguoV5IdentityRotateCooldown = 30 * time.Second

type hongguoV5RouteHealth struct {
	mu        sync.Mutex
	coolUntil map[string]time.Time
}

func newHongguoV5RouteHealth() *hongguoV5RouteHealth {
	return &hongguoV5RouteHealth{coolUntil: map[string]time.Time{}}
}

func (health *hongguoV5RouteHealth) cooling(host string) bool {
	health.mu.Lock()
	defer health.mu.Unlock()
	return time.Now().Before(health.coolUntil[host])
}

func (health *hongguoV5RouteHealth) recordEmpty(host string) {
	health.cool(host, hongguoV5RouteEmptyCooldown)
}

func (health *hongguoV5RouteHealth) recordFailure(host string) {
	health.cool(host, hongguoV5RouteFailureCooldown)
}

func (health *hongguoV5RouteHealth) recordAttempt(host string, err error) {
	if errors.Is(err, errHongguoPlaybackEmpty) {
		health.recordEmpty(host)
		return
	}
	health.recordFailure(host)
}

func (health *hongguoV5RouteHealth) recordSuccess(host string) {
	health.mu.Lock()
	defer health.mu.Unlock()
	delete(health.coolUntil, host)
}

func (health *hongguoV5RouteHealth) cool(host string, duration time.Duration) {
	health.mu.Lock()
	defer health.mu.Unlock()
	until := time.Now().Add(duration)
	if current, ok := health.coolUntil[host]; !ok || until.After(current) {
		health.coolUntil[host] = until
	}
}

func (health *hongguoV5RouteHealth) order(hosts []string) []string {
	health.mu.Lock()
	defer health.mu.Unlock()
	now := time.Now()
	ordered := make([]string, 0, len(hosts))
	for _, host := range hosts {
		if !now.Before(health.coolUntil[host]) {
			ordered = append(ordered, host)
		}
	}
	for _, host := range hosts {
		if now.Before(health.coolUntil[host]) {
			ordered = append(ordered, host)
		}
	}
	return ordered
}

func hongguoV5ShouldRotateIdentity(succeeded bool, lastRotated, now time.Time) bool {
	return succeeded && !now.Before(lastRotated.Add(hongguoV5IdentityRotateCooldown))
}

func (downloader *Downloader) hongguoV5Routes() *hongguoV5RouteHealth {
	client := downloader.hongguoClient()
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.v5Routes == nil {
		client.v5Routes = newHongguoV5RouteHealth()
	}
	return client.v5Routes
}

func (downloader *Downloader) hongguoV5MarkIdentitySucceeded() {
	client := downloader.hongguoClient()
	client.mu.Lock()
	defer client.mu.Unlock()
	client.v5IdentitySucceeded = true
}

func (downloader *Downloader) hongguoV5RotateIdentity(ctx context.Context) (hongguoPlaybackIdentity, bool) {
	client := downloader.hongguoClient()
	client.mu.Lock()
	if !hongguoV5ShouldRotateIdentity(client.v5IdentitySucceeded, client.v5IdentityRotatedAt, time.Now()) {
		client.mu.Unlock()
		return hongguoPlaybackIdentity{}, false
	}
	client.playbackDevice = nil
	client.v5IdentityRotatedAt = time.Now()
	client.mu.Unlock()
	identity, err := downloader.hongguoPlaybackDevice(ctx)
	if err != nil {
		return hongguoPlaybackIdentity{}, false
	}
	return identity, true
}
