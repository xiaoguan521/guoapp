// SPDX-License-Identifier: Apache-2.0

package hongguo_v5_sign

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

const deviceQuery = "device_platform=android&device_type=23127PN0CC&device_brand=Xiaomi&os_version=14&version_name=7.4.3.32&device_id=1234567890123456"

func TestMedusaDeviceOfReadsTheQuery(t *testing.T) {
	if d := medusaDeviceOf("aid=8662&device_id=1234567890123456", "1234567890123456"); d != nil {
		t.Fatalf("query without a model gave %+v", d)
	}
	d := medusaDeviceOf(deviceQuery, "1234567890123456")
	if d == nil || d.Model != "23127PN0CC" || d.Brand != "Xiaomi" || d.OSVersion != "14" || d.AppVersion != "7.4.3.32" {
		t.Fatalf("device = %+v", d)
	}
	if again := medusaDeviceOf(deviceQuery, "1234567890123456"); *again != *d {
		t.Fatalf("one device ID gave two devices: %+v, %+v", d, again)
	}
	if other := medusaDeviceOf(deviceQuery, "1234567890123457"); other.InstallMillis == d.InstallMillis && other.StorageFreeGB == d.StorageFreeGB {
		t.Fatal("two device IDs gave the same derived values")
	}
	if d.InstallMillis >= medusaInstallAnchor || d.StorageFreeGB >= d.StorageGB || d.MemoryFreeGB >= d.MemoryGB {
		t.Fatalf("implausible device: %+v", d)
	}
}

// A device-shaped message carries what the request states and the flags of
// a real device; the emulator's layout is unchanged without a device.
func TestMedusaV5MessageDeviceLayout(t *testing.T) {
	const deviceID = "1234567890123456"
	in, _, _ := newMedusaV5Input(deviceQuery, nil, 1763460000) // the digest variant does not matter here
	env := DefaultMedusaEnv(1763459000000)
	emulator := medusaV5Message(in, deviceID, env, MedusaRandom{})
	env.Device = medusaDeviceOf(deviceQuery, deviceID)
	// A fixed token so the message is deterministic in this test.
	env.DeviceToken = "A123456789012345678901234"
	device := medusaV5Message(in, deviceID, env, MedusaRandom{})

	for name, want := range map[string][]byte{
		"app version":   protoString(7, "7.4.3.32"),
		"flags":         protoBytes(10, medusaDeviceFlags),
		"status":        protoSInt(21, medusaDeviceStatus),
		"model":         protoString(30, "23127PN0CC"),
		"brand":         protoString(31, "Xiaomi"),
		"os version":    protoString(22, "14"),
		"uptime":        protoSInt(1, 1000),
		"no permission": protoString(6, noPerm),
		// Fixed counters from hongguoTV 0.16.33 (305, 4, 694367, 1621072674).
		"counters": protoBytes(15, concat(protoSInt(1, 305), protoSInt(2, 4), protoSInt(3, 694367), protoSInt(5, 1621072674))),
		// Device token: message field 16 and device-block field 5.
		"device token": protoString(16, "A123456789012345678901234"),
		// Fixed JSON blob from hongguoTV 0.16.33.
		"JSON blob": []byte(medusaV5DeviceJSON),
	} {
		if !bytes.Contains(device, want) {
			t.Errorf("device message lacks %s", name)
		}
	}
	// Environment fields 2/3/5/13 from hongguoTV 0.16.33.
	envBytes := medusaV5Env(1763460000, deviceID, env, MedusaRandom{})
	for name, want := range map[string][]byte{
		"env field 2": protoSInt(2, 247235599),
		"env field 3": protoSInt(3, 247235596),
		"env field 5": protoSInt(5, 7),
		"env field 13": protoBytes(13, concat(protoSInt(1, 1763460000), protoSInt(2, -2), protoSInt(4, 200))),
	} {
		if !bytes.Contains(envBytes, want) {
			t.Errorf("device env lacks %s", name)
		}
	}
	if !bytes.Contains(emulator, protoBytes(10, medusaEmulatorFlags)) || bytes.Contains(emulator, []byte("23127PN0CC")) {
		t.Error("emulator layout changed")
	}
	if n := strings.Count(string(device), notSet); n >= strings.Count(string(emulator), notSet) {
		t.Errorf("device message has %d placeholders", n)
	}
	// The counters are fixed now, so the same inputs sign identically.
	first := medusaV5Message(in, deviceID, env, MedusaRandom{})
	second := medusaV5Message(in, deviceID, env, MedusaRandom{})
	if !bytes.Equal(first, second) {
		t.Error("same inputs signed differently")
	}
}

// x-gorgon carries the first two flag bytes and is keyed by them.
func TestGorgonFlags(t *testing.T) {
	emulator := xGorgon("a=1", nil, false, 1763460000, 0x1234)
	if got := xGorgonFlags("a=1", nil, false, 1763460000, 0x1234, medusaEmulatorFlags); got != emulator {
		t.Fatalf("emulator flags changed x-gorgon: %s != %s", got, emulator)
	}
	device, _ := hex.DecodeString(xGorgonFlags("a=1", nil, false, 1763460000, 0x1234, medusaDeviceFlags))
	if device[4] != 0x04 || device[5] != 0x05 {
		t.Fatalf("flag bytes = %x", device[4:6])
	}
	if hex.EncodeToString(device[6:]) == emulator[12:] {
		t.Fatal("flags do not key the cipher")
	}
}

func TestSignedRequestsUseTheDeviceLayout(t *testing.T) {
	pairs := [][2]string{{"device_type", "23127PN0CC"}, {"device_brand", "Xiaomi"}, {"os_version", "14"}, {"version_name", "7.4.3.32"}, {"device_id", "1234567890123456"}}
	_, headers := SignGET(pairs, 1763460000138, "1234567890123456", "7.4.3.32", nil)
	if g := headers["x-gorgon"]; g[8:12] != "0405" {
		t.Fatalf("x-gorgon = %s", g)
	}
}

// Zero flags is the playback mode: 8 zero bytes in message field 10. The
// legacy {04,05} device flags stay available as the legacy mode.
func TestMedusaZeroFlags(t *testing.T) {
	const deviceID = "1234567890123456"
	in, _, _ := newMedusaV5Input(deviceQuery, nil, 1763460000) // the digest variant does not matter here
	env := DefaultMedusaEnv(1763459000000)
	env.Device = medusaDeviceOf(deviceQuery, deviceID)
	env.DeviceToken = "A123456789012345678901234"

	legacy := medusaV5Message(in, deviceID, env, MedusaRandom{})
	if !bytes.Contains(legacy, protoBytes(10, medusaDeviceFlags)) {
		t.Fatal("legacy device message lacks {04,05} flags")
	}
	env.FlagsMode = MedusaFlagsZero
	zero := medusaV5Message(in, deviceID, env, MedusaRandom{})
	if !bytes.Contains(zero, protoBytes(10, medusaZeroFlags)) {
		t.Fatal("zero-flags message lacks 8 zero flag bytes")
	}
	if bytes.Contains(zero, protoBytes(10, medusaDeviceFlags)) {
		t.Fatal("zero-flags message still carries legacy flags")
	}
	if bytes.Equal(legacy, zero) {
		t.Fatal("flags did not change the message")
	}
	// The sealed outputs differ and each is deterministic.
	env.FlagsMode = MedusaFlagsLegacy
	legacySealed := assembleMedusaV5(in, deviceID, env, MedusaRandom{})
	if legacySealed != assembleMedusaV5(in, deviceID, env, MedusaRandom{}) {
		t.Fatal("legacy seal is not deterministic")
	}
	env.FlagsMode = MedusaFlagsZero
	zeroSealed := assembleMedusaV5(in, deviceID, env, MedusaRandom{})
	if zeroSealed != assembleMedusaV5(in, deviceID, env, MedusaRandom{}) {
		t.Fatal("zero-flags seal is not deterministic")
	}
	if legacySealed == zeroSealed {
		t.Fatal("flags did not change the sealed output")
	}
	// Zero flags also applies to the emulator's layout.
	emulator := DefaultMedusaEnv(1763459000000)
	emulator.FlagsMode = MedusaFlagsZero
	if got := medusaV5Message(in, deviceID, emulator, MedusaRandom{}); !bytes.Contains(got, protoBytes(10, medusaZeroFlags)) {
		t.Fatal("zero flags did not apply to the emulator layout")
	}
}

// The device token is one per-process random value: 'A' plus a 24-character
// base64url nonce, 25 characters in total, stable within the process and
// never copied from another device.
func TestProcessDeviceToken(t *testing.T) {
	token := processDeviceToken()
	if len(token) != 25 || token[0] != 'A' {
		t.Fatalf("token = %q, want 25 characters starting with 'A'", token)
	}
	for _, c := range token[1:] {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			t.Fatalf("token = %q, not base64url", token)
		}
	}
	if processDeviceToken() != token {
		t.Fatal("token changed within the process")
	}
	env := DefaultMedusaEnv(0)
	env.DeviceToken = "A000000000000000000000000"
	if env.deviceToken() != "A000000000000000000000000" {
		t.Fatal("explicit DeviceToken did not win")
	}
	// The token lands in both the message field 16 and the device-block
	// field 5 of the same signature.
	const deviceID = "1234567890123456"
	in, _, _ := newMedusaV5Input(deviceQuery, nil, 1763460000)
	env.Device = medusaDeviceOf(deviceQuery, deviceID)
	msg := medusaV5Message(in, deviceID, env, MedusaRandom{})
	if !bytes.Contains(msg, protoString(16, "A000000000000000000000000")) {
		t.Fatal("message lacks field 16 token")
	}
	block := medusaV5DeviceBlock(deviceID, env, 1763460000000)
	if !bytes.Contains(block, protoString(5, "A000000000000000000000000")) {
		t.Fatal("device block lacks field 5 token")
	}
}
