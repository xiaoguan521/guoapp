// SPDX-License-Identifier: GPL-3.0-only
// 移植自 N3urda/hongguoTV d38668e (0.16.33) MobilePlayback 单集取流与 video_tab 兜底。
// bytevc2-only 无兼容档位时继续轮换下一条线路，适配自 hongguoTV 1727044b (0.16.36)。
package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sort"
	"time"

	hongguov5sign "duanjuapp/native/core/hongguo_v5_sign"
)

const hongguoV5MediaURL = "https://reading.snssdk.com/novel/player/video_model/v1/"

const hongguoV5MediaPrimaryHost = "reading.snssdk.com"

const hongguoV5MediaLFHost = "api5-normal-lf.fqnovel.com"

func hongguoV5MediaURLForHost(host string) string {
	return "https://" + host + "/novel/player/video_model/v1/"
}

const hongguoV5MediaUA = "com.phoenix.read/73932 (Linux; U; Android 16; zh_CN; 25053RT47C; Build/BP2A.250605.031.A3; Cronet/TTNetVersion:04657795 2026-01-23 QuicVersion:c67e9834 2025-09-08)"

var hongguoV5VideoTabHosts = []string{
	"api5-normal-sinfonlineb.fqnovel.com",
	"api5-normal-hl.fqnovel.com",
}

func hongguoV5VideoTabURL(host string) string {
	return "https://" + host + "/reading/bookapi/video_tab/multi_video_model/v1/"
}

func hongguoV5VideoTabTag(host string) string {
	switch host {
	case "api5-normal-sinfonlineb.fqnovel.com":
		return "b"
	case "api5-normal-hl.fqnovel.com":
		return "hl"
	default:
		return host
	}
}

func hongguoV5MediaQuery(identity hongguoPlaybackIdentity) [][2]string {
	return [][2]string{
		{"aid", "8662"}, {"app_name", "novelread"},
		{"version_code", "74732"}, {"version_name", "7.4.7.32"},
		{"update_version_code", "74732"}, {"manifest_version_code", "74732"},
		{"os", "android"}, {"ssmix", "a"}, {"channel", "update_64"},
		{"device_platform", "android"}, {"device_type", "25053RT47C"},
		{"device_brand", "Redmi"}, {"os_version", "16"}, {"os_api", "36"},
		{"ac", "wifi"}, {"language", "zh"}, {"host_abi", "arm64-v8a"},
		{"iid", identity.installID}, {"cdid", identity.cdid}, {"device_id", identity.deviceID},
		{"_rticket", ""},
	}
}

func hongguoV5VideoTabQuery(identity hongguoPlaybackIdentity, videoID string) [][2]string {
	profile := hongguoV5MediaQuery(identity)
	pairs := make([][2]string, 0, len(profile)+9)
	pairs = append(pairs, profile[:len(profile)-1]...)
	pairs = append(pairs,
		[2]string{"video_id", videoID},
		[2]string{"video_id_type", "0"},
		[2]string{"device_level", "1"},
		[2]string{"need_all_video_definition", "1"},
		[2]string{"need_mp4_align", "0"},
		[2]string{"use_os_player", "0"},
		[2]string{"video_platform", "1024"},
		[2]string{"source", "0"},
		[2]string{"from_video_id", ""},
		[2]string{"_rticket", ""},
	)
	return pairs
}

type hongguoV5MediaPayload struct {
	VideoID                string `json:"video_id"`
	VideoIDType            int    `json:"video_id_type"`
	DeviceLevel            int    `json:"device_level"`
	NeedAllVideoDefinition bool   `json:"need_all_video_definition"`
	NeedMP4Align           bool   `json:"need_mp4_align"`
	UseOSPlayer            bool   `json:"use_os_player"`
	VideoPlatform          int    `json:"video_platform"`
	Source                 int    `json:"source"`
	FromVideoID            string `json:"from_video_id"`
}

func hongguoV5MediaBody(videoID string) ([]byte, error) {
	plain, err := json.Marshal(hongguoV5MediaPayload{
		VideoID: videoID, VideoIDType: 0, DeviceLevel: 4,
		NeedAllVideoDefinition: true, NeedMP4Align: false, UseOSPlayer: false,
		VideoPlatform: 1024, Source: 4, FromVideoID: "",
	})
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(plain); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func hongguoV5MediaSign(identity hongguoPlaybackIdentity, nowMillis int64, body []byte, entropy *hongguov5sign.Entropy) (string, map[string]string, error) {
	signer := hongguov5sign.NewPlaybackV5Signer(nowMillis)
	return signer.Sign(hongguoV5MediaQuery(identity), nowMillis, body, entropy)
}

func hongguoV5VideoTabSign(identity hongguoPlaybackIdentity, videoID string, nowMillis int64, entropy *hongguov5sign.Entropy) (string, map[string]string, error) {
	signer := hongguov5sign.NewPlaybackV5Signer(nowMillis)
	query, headers, err := signer.Sign(hongguoV5VideoTabQuery(identity, videoID), nowMillis, []byte{}, entropy)
	if err != nil {
		return "", nil, err
	}
	delete(headers, "Content-Type")
	delete(headers, "x-ss-stub")
	return query, headers, nil
}

func hongguoV5VideoTabWorthTrying(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errHongguoPlaybackEmpty) {
		return true
	}
	if errors.Is(err, errHongguoNoCompatibleMedia) {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

func hongguoV5VideoTabModel(result map[string]any, videoID string) (map[string]any, error) {
	data := nestedMap(result, "data")
	if model, err := hongguoVideoModel(data); err == nil {
		return model, nil
	}
	entries := nestedMap(data, "video_model_data")
	if len(entries) == 0 {
		entries = data
	}
	entry := nestedMap(entries, videoID)
	if len(entry) == 0 {
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if row, ok := entries[key].(map[string]any); ok && len(row) > 0 {
				entry = row
				break
			}
		}
	}
	if len(entry) == 0 {
		return nil, errors.New("红果 video_tab 接口未返回所选分集")
	}
	return hongguoVideoModel(entry)
}

func (downloader *Downloader) hongguoV5MediaFromModel(ctx context.Context, model map[string]any) (providerMedia, error) {
	var directErr error
	if len(hongguoFallbackRows(model["video_list"])) > 0 {
		media, err := selectHongguoAppMedia(model)
		if err == nil {
			return media, nil
		}
		directErr = err
	}
	if fallback, fallbackErr := hongguoFallbackAPI(model); fallbackErr == nil {
		data, err := downloader.fetchHongguoFallbackVideoData(ctx, fallback)
		if err != nil {
			if errors.Is(directErr, errHongguoNoCompatibleMedia) {
				return providerMedia{}, directErr
			}
			return providerMedia{}, err
		}
		media, err := hongguoMediaFromFallbackData(model, data)
		if err != nil && errors.Is(directErr, errHongguoNoCompatibleMedia) && !errors.Is(err, errHongguoNoCompatibleMedia) {
			return providerMedia{}, directErr
		}
		return media, err
	}
	if directErr != nil {
		return providerMedia{}, directErr
	}
	return selectHongguoAppMedia(model)
}

func (downloader *Downloader) resolveHongguoV5Media(ctx context.Context, videoID string) (providerMedia, error) {
	ladderCtx, cancel := context.WithTimeout(ctx, hongguoV5LadderTimeout)
	defer cancel()
	media, err := downloader.resolveHongguoV5Ladder(ladderCtx, videoID, nil)
	if err == nil {
		downloader.hongguoV5MarkIdentitySucceeded()
		return media, nil
	}
	if ladderCtx.Err() != nil {
		return providerMedia{}, err
	}
	identity, rotated := downloader.hongguoV5RotateIdentity(ladderCtx)
	if !rotated {
		return providerMedia{}, err
	}
	media, rotatedErr := downloader.resolveHongguoV5Ladder(ladderCtx, videoID, &identity)
	if rotatedErr == nil {
		downloader.hongguoV5MarkIdentitySucceeded()
		return media, nil
	}
	return providerMedia{}, err
}

func (downloader *Downloader) resolveHongguoV5Ladder(ctx context.Context, videoID string, identity *hongguoPlaybackIdentity) (providerMedia, error) {
	if identity == nil {
		resolved, err := downloader.hongguoPlaybackDevice(ctx)
		if err != nil {
			return providerMedia{}, err
		}
		identity = &resolved
	}
	body, err := hongguoV5MediaBody(videoID)
	if err != nil {
		return providerMedia{}, err
	}
	routes := downloader.hongguoV5Routes()
	var lastErr error
	if !routes.cooling(hongguoV5MediaPrimaryHost) {
		media, err := downloader.requestHongguoV5SinglePost(ctx, videoID, *identity, hongguoV5MediaPrimaryHost, body)
		if err == nil {
			routes.recordSuccess(hongguoV5MediaPrimaryHost)
			return media, nil
		}
		routes.recordAttempt(hongguoV5MediaPrimaryHost, err)
		if !hongguoV5VideoTabWorthTrying(err) {
			return providerMedia{}, err
		}
		lastErr = err
	}
	media, err := downloader.resolveHongguoV5VideoTab(ctx, videoID, *identity)
	if err == nil {
		return media, nil
	}
	if !hongguoV5VideoTabWorthTrying(err) {
		return providerMedia{}, err
	}
	lastErr = err
	if !routes.cooling(hongguoV5MediaLFHost) {
		media, err := downloader.requestHongguoV5SinglePost(ctx, videoID, *identity, hongguoV5MediaLFHost, body)
		if err == nil {
			routes.recordSuccess(hongguoV5MediaLFHost)
			return media, nil
		}
		routes.recordAttempt(hongguoV5MediaLFHost, err)
		lastErr = err
	}
	if lastErr == nil {
		return providerMedia{}, errors.New("红果 V5 取流未返回结果")
	}
	return providerMedia{}, lastErr
}

func (downloader *Downloader) requestHongguoV5SinglePost(ctx context.Context, videoID string, identity hongguoPlaybackIdentity, host string, body []byte) (providerMedia, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, hongguoV5MediaURLForHost(host), bytes.NewReader(body))
	if err != nil {
		return providerMedia{}, err
	}
	request.Header.Set("User-Agent", hongguoV5MediaUA)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Encoding", "gzip")
	result, err := downloader.hongguoPlaybackJSON(request, func(prepared *http.Request) error {
		now := time.Now()
		query, headers, err := hongguoV5MediaSign(identity, now.UnixMilli(), body, nil)
		if err != nil {
			return err
		}
		prepared.URL.RawQuery = query
		for name, value := range headers {
			prepared.Header.Set(name, value)
		}
		return nil
	})
	if err != nil {
		return providerMedia{}, err
	}
	model, err := hongguoVideoModel(nestedMap(result, "data"))
	if err != nil {
		return providerMedia{}, err
	}
	return downloader.hongguoV5MediaFromModel(ctx, model)
}

func (downloader *Downloader) resolveHongguoV5VideoTab(ctx context.Context, videoID string, identity hongguoPlaybackIdentity) (providerMedia, error) {
	routes := downloader.hongguoV5Routes()
	var lastErr error
	for _, host := range routes.order(hongguoV5VideoTabHosts) {
		if err := ctx.Err(); err != nil {
			return providerMedia{}, err
		}
		media, err := downloader.requestHongguoV5VideoTab(ctx, videoID, identity, host)
		if err == nil {
			routes.recordSuccess(host)
			downloader.recordDiagnostic(diagnosticEvent{Event: "hongguo.playback.v5_video_tab_resolved", Level: "info", Source: sourceHongguo, Host: hongguoV5VideoTabTag(host), RequestedQuality: media.Quality})
			return media, nil
		}
		routes.recordAttempt(host, err)
		lastErr = err
		if !hongguoV5VideoTabWorthTrying(err) {
			return providerMedia{}, err
		}
	}
	return providerMedia{}, lastErr
}

func (downloader *Downloader) requestHongguoV5VideoTab(ctx context.Context, videoID string, identity hongguoPlaybackIdentity, host string) (providerMedia, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, hongguoV5VideoTabURL(host), nil)
	if err != nil {
		return providerMedia{}, err
	}
	request.Header.Set("User-Agent", hongguoV5MediaUA)
	request.Header.Set("Accept", "application/json; charset=utf-8")
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	result, err := downloader.hongguoPlaybackJSON(request, func(prepared *http.Request) error {
		now := time.Now()
		query, headers, err := hongguoV5VideoTabSign(identity, videoID, now.UnixMilli(), nil)
		if err != nil {
			return err
		}
		prepared.URL.RawQuery = query
		for name, value := range headers {
			prepared.Header.Set(name, value)
		}
		return nil
	})
	if err != nil {
		return providerMedia{}, err
	}
	model, err := hongguoV5VideoTabModel(result, videoID)
	if err != nil {
		return providerMedia{}, err
	}
	return downloader.hongguoV5MediaFromModel(ctx, model)
}
