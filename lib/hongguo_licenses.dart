import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

void registerHongguoLicenses() {
  LicenseRegistry.addLicense(() async* {
    final license = await rootBundle.loadString(
      'native/licenses/hongguo-GPL-3.0.txt',
    );
    yield LicenseEntryWithLineBreaks(
      ['Hongguo native signing'],
      '''GPL-3.0-only

Signing and Spade algorithms adapted from woshishiq1/drpys
commit 22261adfa31435e3b3ef5a730b8a2a75bcaf1715, spider/js/红果果[短].js,
via N3urda/hongguoTV eea73e6a45569a2cbbb9440f7cd5290c459b0b70.

JavaScript reference: jackotom/hongguo-drama
74a8c7523790df69fbde721ea4dc8194b6412475, src/native/app-source.js.
Go port reference: limbia/guoapp
96d3a6407ade99be5b8fd2ce18206c66bda2d69a.

Anonymous playback registration and inline-model recovery reference:
jackotom/hongguo-drama 9eb1aaa532fab6c1ae2445853d15f0667a7ecfe4,
src/native/playback-device.js and src/native/app-source.js.
The registration protocol and ttEncrypt originate from
tsukiyo-zero/hongguoTV 388931852ddc614db8b00775a3dc54c5ede6307f,
kotlin-tv/core/src/main/kotlin/com/hongguotv/core/DeviceRegister.kt,
itself adapted from charlie901208/HGTV feat/phone-login (GPL-3.0-only).
Local registration changes: Go crypto/gzip, shared in-memory identity,
cancellation and bounded transport; no retained tokens or cookies.

V5 playback ladder (single-episode POST, video_tab fallback, route
rotation and codec_type negotiation) adapted from N3urda/hongguoTV
d38668ef872e7ee7208c15da4ecb6787353ea0aa (0.16.33), MobilePlayback.kt,
PlaybackRoutes.kt and PlayRetryPlan.kt, rewritten in Go (GPL-3.0-only).

Local changes: request preparation, F13 rolling state, identity generation,
bounded transport, source fallback, media variants and diagnostics.

$license''',
    );
  });
}
