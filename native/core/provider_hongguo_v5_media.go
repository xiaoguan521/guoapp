// SPDX-License-Identifier: GPL-3.0-only
// 移植自 N3urda/hongguoTV d38668e (0.16.33) MobilePlayback 单集取流。
package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"time"

	hongguov5sign "duanjuapp/native/core/hongguo_v5_sign"
)

const hongguoV5MediaURL = "https://reading.snssdk.com/novel/player/video_model/v1/"

const hongguoV5MediaUA = "com.phoenix.read/73932 (Linux; U; Android 16; zh_CN; 25053RT47C; Build/BP2A.250605.031.A3; Cronet/TTNetVersion:04657795 2026-01-23 QuicVersion:c67e9834 2025-09-08)"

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

func (downloader *Downloader) resolveHongguoV5Media(ctx context.Context, videoID string) (providerMedia, error) {
	identity, err := downloader.hongguoPlaybackDevice(ctx)
	if err != nil {
		return providerMedia{}, err
	}
	body, err := hongguoV5MediaBody(videoID)
	if err != nil {
		return providerMedia{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, hongguoV5MediaURL, bytes.NewReader(body))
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
	if len(hongguoFallbackRows(model["video_list"])) > 0 {
		if media, err := selectHongguoAppMedia(model); err == nil {
			return media, nil
		}
	}
	if fallback, fallbackErr := hongguoFallbackAPI(model); fallbackErr == nil {
		data, err := downloader.fetchHongguoFallbackVideoData(ctx, fallback)
		if err != nil {
			return providerMedia{}, err
		}
		return hongguoMediaFromFallbackData(model, data)
	}
	return selectHongguoAppMedia(model)
}
