package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Huangdou binds membership to a deviceId: POST /login/device exchanges
// it for an issued token, sent as "{token}_{user_id}" in the request
// body. Tokens expire (error 2002, or silently downgraded to preview),
// so the durable value is the deviceId. The login endpoint rate-limits
// (101001), so automatic relogin is mutex-guarded with a cooldown.
// Synced from guoapp-modules/huangdou 2.0.0.

type huangdouAccountState struct {
	Version  int       `json:"version"`
	DeviceID string    `json:"deviceId"`
	Token    string    `json:"token"`
	UserID   string    `json:"userId"`
	VIP      bool      `json:"vip"`
	IssuedAt time.Time `json:"issuedAt"`
}

var huangdouAccount struct {
	sync.Mutex
	loaded        bool
	state         huangdouAccountState
	lastReloginAt time.Time
}

const huangdouReloginCooldown = time.Minute

var huangdouLoginMu sync.Mutex

func (d *Downloader) huangdouAccountFile() string {
	return filepath.Join(d.cfg.dataDir, "huangdou-account.json")
}

func (d *Downloader) loadHuangdouAccountLocked() {
	if huangdouAccount.loaded {
		return
	}
	huangdouAccount.loaded = true
	if configured := strings.TrimSpace(d.cfg.HuangdouDeviceID); configured != "" {
		huangdouAccount.state.DeviceID = configured
	}
	file, err := os.Open(d.huangdouAccountFile())
	if err != nil {
		return
	}
	defer file.Close()
	var state huangdouAccountState
	if json.NewDecoder(io.LimitReader(file, 16*1024)).Decode(&state) != nil || state.Version != 1 {
		return
	}
	if huangdouAccount.state.DeviceID != "" && state.DeviceID != huangdouAccount.state.DeviceID {
		// Configured deviceId changed; the stored token belongs to the old one.
		return
	}
	huangdouAccount.state = state
}

func (d *Downloader) saveHuangdouAccountLocked() {
	state := huangdouAccount.state
	state.Version = 1
	directory := d.cfg.dataDir
	if directory == "" || os.MkdirAll(directory, 0o700) != nil {
		return
	}
	file, err := os.CreateTemp(directory, ".huangdou-account-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	if json.NewEncoder(file).Encode(state) != nil {
		file.Close()
		return
	}
	if file.Close() != nil {
		return
	}
	_ = os.Rename(file.Name(), d.huangdouAccountFile())
}

// huangdouCredentials returns the persisted deviceId/token, logging in
// first when no token is stored. Login failure is not fatal: callers
// fall back to anonymous requests as before.
func (d *Downloader) huangdouCredentials(ctx context.Context, client *huangdouAPIClient) (deviceID, token string) {
	huangdouAccount.Lock()
	d.loadHuangdouAccountLocked()
	state := huangdouAccount.state
	huangdouAccount.Unlock()
	if state.Token != "" && state.DeviceID != "" {
		return state.DeviceID, state.Token
	}
	if err := d.huangdouLogin(ctx, client, false); err != nil {
		return state.DeviceID, ""
	}
	huangdouAccount.Lock()
	defer huangdouAccount.Unlock()
	return huangdouAccount.state.DeviceID, huangdouAccount.state.Token
}

// huangdouRelogin refreshes the token after expiry (2002 or a silent
// preview downgrade). At most one attempt per cooldown window.
func (d *Downloader) huangdouRelogin(ctx context.Context, client *huangdouAPIClient, failedToken string) bool {
	huangdouAccount.Lock()
	d.loadHuangdouAccountLocked()
	if failedToken != "" && huangdouAccount.state.Token != "" && huangdouAccount.state.Token != failedToken {
		huangdouAccount.Unlock()
		return true
	}
	huangdouAccount.Unlock()
	return d.huangdouLogin(ctx, client, true) == nil
}

func (d *Downloader) huangdouLogin(ctx context.Context, client *huangdouAPIClient, relogin bool) error {
	huangdouLoginMu.Lock()
	defer huangdouLoginMu.Unlock()
	huangdouAccount.Lock()
	d.loadHuangdouAccountLocked()
	if !huangdouAccount.lastReloginAt.IsZero() && time.Since(huangdouAccount.lastReloginAt) < huangdouReloginCooldown {
		huangdouAccount.Unlock()
		return errors.New("黄豆重登冷却中")
	}
	if huangdouAccount.state.DeviceID == "" {
		id := randomHex(16)
		if id == "" {
			huangdouAccount.Unlock()
			return errors.New("无法生成黄豆设备标识")
		}
		huangdouAccount.state.DeviceID = id
	}
	if !relogin && huangdouAccount.state.Token != "" {
		huangdouAccount.Unlock()
		return nil
	}
	deviceID := huangdouAccount.state.DeviceID
	huangdouAccount.lastReloginAt = time.Now()
	huangdouAccount.Unlock()

	loginClient := &huangdouAPIClient{d: d, host: client.host, sessionID: client.sessionID, deviceID: deviceID, anonymous: true}
	var decoded any
	if err := loginClient.call(ctx, "/login/device", nil, &decoded); err != nil {
		return err
	}
	row := huangdouDataMap(decoded)
	userID := mapString(row, "user_id", "userId", "id")
	issued := mapString(row, "token")
	if userID == "" || issued == "" {
		return errors.New("黄豆登录返回的信息不完整")
	}
	huangdouAccount.Lock()
	huangdouAccount.state = huangdouAccountState{
		DeviceID: deviceID,
		Token:    issued + "_" + userID,
		UserID:   userID,
		VIP:      strings.EqualFold(mapString(row, "is_vip", "isVip"), "y"),
		IssuedAt: time.Now(),
	}
	d.saveHuangdouAccountLocked()
	huangdouAccount.Unlock()
	client.host = loginClient.host
	return nil
}
