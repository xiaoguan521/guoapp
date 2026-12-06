// SPDX-License-Identifier: Apache-2.0

package hongguo_v5_sign

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SignGET builds the query string and portable signature headers for one GET.
// pairs are encoded in the given order. ts and _rticket are appended.
// A nil entropy draws fresh random fields. Header values are not logged here.
func SignGET(pairs [][2]string, nowMillis int64, deviceID, versionName string, entropy *Entropy) (string, map[string]string) {
	return signRequest("/reading/bookapi/search/tab/v", pairs, nowMillis, deviceID, versionName, nil, entropy)
}

// SignPOST signs one JSON body. The returned headers include the body stub.
// The caller must send the same body bytes that were signed.
func SignPOST(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy) (string, map[string]string) {
	return signRequest(path, pairs, nowMillis, deviceID, versionName, body, entropy)
}

func signRequest(path string, pairs [][2]string, nowMillis int64, deviceID, versionName string, body []byte, entropy *Entropy) (string, map[string]string) {
	ent := Entropy{}
	if entropy != nil {
		ent = *entropy
	} else {
		ent = drawEntropy(nowMillis)
	}
	hasBody := body != nil
	base := uint64(nowMillis)
	var query string
	var ticket uint64
	var khronos uint32
	var medusaIn medusaV5Input
	// x-medusa field 13 has 16 variants picked by a hash of the request; this
	// package implements two of them (5 and 12), so step _rticket by a
	// millisecond until the request picks one. Variant 12 is preferred
	// (hongguoTV 0.16.33 only ever emits 12); variant 5 is the fallback.
	// A request finds one within a few tries.
	variantAt := func(offset int64) (uint32, bool) {
		t := base + uint64(offset)
		k := uint32(t / 1000)
		withTicket := append([][2]string{}, pairs...)
		withTicket = append(withTicket,
			[2]string{"ts", strconv.FormatUint(uint64(k), 10)},
			[2]string{"_rticket", strconv.FormatUint(t, 10)},
		)
		_, variant, ok := newMedusaV5Input(encodeQuery(withTicket), body, k)
		return variant, ok
	}
	offset, found := searchF13Ticket(256, variantAt)
	if !found {
		offset = 255
	}
	ticket = base + uint64(offset)
	khronos = uint32(ticket / 1000)
	withTicket := append([][2]string{}, pairs...)
	withTicket = append(withTicket,
		[2]string{"ts", strconv.FormatUint(uint64(khronos), 10)},
		[2]string{"_rticket", strconv.FormatUint(ticket, 10)},
	)
	query = encodeQuery(withTicket)
	medusaIn, _, _ = newMedusaV5Input(query, body, khronos)
	if ent.NowSecs == 0 {
		ent.NowSecs = int64(khronos)
	}
	env := requestMedusaEnv(query, deviceID)
	headers := map[string]string{
		"Accept":                    "application/json; charset=utf-8,application/x-protobuf",
		"x-xs-from-web":             "0",
		"x-ss-req-ticket":           strconv.FormatUint(ticket, 10),
		"x-tt-request-tag":          "t=0;n=0",
		"sdk-version":               "2",
		"passport-sdk-version":      "50561",
		"x-vc-bdturing-sdk-version": "3.7.2.cn",
		"x-khronos":                 strconv.FormatUint(uint64(khronos), 10),
		"x-ladon":                   base64.StdEncoding.EncodeToString(be32(khronos)),
		"x-argus":                   base64.StdEncoding.EncodeToString(le32(khronos)),
		"x-gorgon":                  xGorgonFlags(query, body, hasBody, khronos, ent.GorgonRandom, env.flags()),
		"x-helios":                  heliosV5(khronos, ent.HeliosRandom),
		"x-medusa":                  assembleMedusaV5(medusaIn, deviceID, env, ent.medusaRandom()),
		"x-tt-dt":                   "",
	}
	if hasBody {
		headers["Content-Type"] = "application/json; charset=UTF-8"
		sum := md5Raw(body)
		headers["x-ss-stub"] = strings.ToUpper(hex.EncodeToString(sum[:]))
	}
	return query, headers
}

func encodeQuery(pairs [][2]string) string {
	parts := make([]string, len(pairs))
	for i, pair := range pairs {
		parts[i] = encodeComponent(pair[0]) + "=" + encodeComponent(pair[1])
	}
	return strings.Join(parts, "&")
}

func encodeComponent(s string) string {
	const unreserved = "-_.!~*'()"
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || strings.ContainsRune(unreserved, rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// medusaRandom maps the drawn entropy onto the three rand() values the SDK
// uses. rand() returns 31-bit values.
func (e Entropy) medusaRandom() MedusaRandom {
	return MedusaRandom{Message: e.MessageRandom & 0x7fffffff, Key: e.Random & 0x7fffffff, Packed: e.PackedRandom & 0x7fffffff}
}

var (
	medusaEnvOnce sync.Once
	medusaEnv     MedusaEnv
)

// processMedusaEnv is the environment this process reports, fixed at first use.
func processMedusaEnv() MedusaEnv {
	medusaEnvOnce.Do(func() {
		now := time.Now()
		medusaEnv = DefaultMedusaEnv(now.UnixMilli())
		// An app process and the zygote that forked it, not the emulator's
		// fixed pair.
		medusaEnv.PID = 3000 + now.UnixNano()%25000
		medusaEnv.PPID = 500 + (now.UnixNano()/25000)%700
	})
	return medusaEnv
}

// requestMedusaEnv is the process environment shaped as the device the
// signed query describes.
func requestMedusaEnv(query, deviceID string) MedusaEnv {
	env := processMedusaEnv()
	env.Device = medusaDeviceOf(query, deviceID)
	return env
}

func drawEntropy(nowMillis int64) Entropy {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	n := binary.LittleEndian.Uint64(buf[:8])
	return Entropy{
		EnvLaunch:     100 + int64(n%21),
		EnvPID:        10001 + int64(binary.LittleEndian.Uint16(buf[8:10])%2000),
		NowSecs:       nowMillis / 1000,
		MessageRandom: binary.LittleEndian.Uint32(buf[0:4]),
		Random:        binary.LittleEndian.Uint32(buf[4:8]),
		PackedRandom:  binary.LittleEndian.Uint32(buf[8:12]),
		GorgonRandom:  uint32(binary.LittleEndian.Uint16(buf[12:14])),
		HeliosRandom:  binary.LittleEndian.Uint32(buf[12:16]),
	}
}
