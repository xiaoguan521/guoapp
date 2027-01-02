// VVC (bytevc2/H.266) local transcode fallback, adapted from
// kuoluoss/zhenguojian 0.9.14 lib/vvc_transcode.dart.
import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:ffmpeg_kit_flutter_new_min_gpl/ffmpeg_kit.dart';
import 'package:ffmpeg_kit_flutter_new_min_gpl/return_code.dart';
import 'package:path_provider/path_provider.dart';

import 'core_bridge.dart';
import 'models.dart';

class VvcTranscodeService {
  static final Map<String, Future<String>> _running = {};

  static Future<String> ensureLocal(
    PlaybackPlan plan,
    String cacheKey, {
    void Function(String stage)? onStage,
  }) {
    final running = _running[cacheKey];
    if (running != null) return running;
    final future = _ensure(plan, cacheKey, onStage);
    _running[cacheKey] = future;
    future.whenComplete(() {
      if (identical(_running[cacheKey], future)) _running.remove(cacheKey);
    });
    return future;
  }

  static Future<String> _ensure(
    PlaybackPlan plan,
    String cacheKey,
    void Function(String stage)? onStage,
  ) async {
    final temp = await getTemporaryDirectory();
    final dir = Directory('${temp.path}/vvc_transcode');
    if (!await dir.exists()) await dir.create(recursive: true);
    final safe = cacheKey.replaceAll(RegExp(r'[^A-Za-z0-9_.-]'), '_');
    final output = '${dir.path}/$safe.mp4';
    final target = File(output);
    if (await target.exists() && await target.length() > 0) return output;

    final work = Directory('${dir.path}/work_$safe');
    if (await work.exists()) await work.delete(recursive: true);
    await work.create(recursive: true);
    try {
      onStage?.call('正在下载视频数据…');
      final encrypted = File('${work.path}/source.enc');
      await _download(plan, encrypted);

      final original = await encrypted.readAsBytes();
      final patched = _patchMp4(original);
      if (patched == null) throw AppFailure('视频封装格式不受支持，无法转换');
      final patchedFile = File('${work.path}/source.vvc1.mp4');
      await patchedFile.writeAsBytes(patched, flush: true);
      final rate = _videoFrameRate(original) ?? '30/1';
      final keyArgs = plan.decryptionKey.isEmpty
          ? const <String>[]
          : <String>['-decryption_key', plan.decryptionKey];

      onStage?.call('正在转换视频（VVC）…');
      final rawVideo = File('${work.path}/video.raw');
      final rawError = await _runFfmpeg([
        '-hide_banner',
        '-loglevel',
        'error',
        '-nostdin',
        '-y',
        ...keyArgs,
        '-i',
        patchedFile.path,
        '-map',
        '0:v:0',
        '-c:v',
        'copy',
        '-f',
        'vvc',
        rawVideo.path,
      ]);
      if (rawError != null) {
        throw AppFailure('视频封装解析失败$rawError，请重试');
      }

      final rawAudio = File('${work.path}/audio.aac');
      final audioError = await _runFfmpeg([
        '-hide_banner',
        '-loglevel',
        'error',
        '-nostdin',
        '-y',
        ...keyArgs,
        '-i',
        patchedFile.path,
        '-map',
        '0:a:0?',
        '-c:a',
        'copy',
        '-f',
        'adts',
        rawAudio.path,
      ]);
      final hasAudio =
          audioError == null &&
          await rawAudio.exists() &&
          await rawAudio.length() > 0;

      final raw = await rawVideo.readAsBytes();
      final annex = _toAnnexB(raw);
      if (annex == null) throw AppFailure('视频数据解析失败，请重试');
      final video = File('${work.path}/video.vvc');
      await video.writeAsBytes(annex, flush: true);

      onStage?.call('正在转换视频（VVC）…');
      final partial = '${work.path}/result.mp4';
      final args = <String>[
        '-hide_banner',
        '-loglevel',
        'error',
        '-nostdin',
        '-y',
        '-framerate',
        rate,
        '-f',
        'vvc',
        '-i',
        video.path,
        if (hasAudio) ...['-i', rawAudio.path],
        '-map',
        '0:v:0',
        if (hasAudio) ...['-map', '1:a:0', '-c:a', 'aac', '-b:a', '128k'],
        '-c:v',
        'libx264',
        '-preset',
        'ultrafast',
        '-crf',
        '25',
        '-pix_fmt',
        'yuv420p',
        '-movflags',
        '+faststart',
        '-f',
        'mp4',
        partial,
      ];
      final error = await _runFfmpeg(args);
      if (error != null) throw AppFailure('视频格式转换失败$error，请重试');
      final result = File(partial);
      if (!await result.exists() || await result.length() == 0) {
        throw AppFailure('视频格式转换失败，请重试');
      }
      if (await target.exists()) await target.delete();
      await result.rename(output);
      return output;
    } finally {
      try {
        if (await work.exists()) await work.delete(recursive: true);
      } catch (_) {}
    }
  }

  static Future<void> _download(PlaybackPlan plan, File destination) async {
    final client = HttpClient()
      ..connectionTimeout = const Duration(seconds: 20);
    try {
      final request = await client.getUrl(Uri.parse(plan.url));
      plan.headers.forEach((key, value) => request.headers.set(key, value));
      final response = await request.close();
      if (response.statusCode < 200 || response.statusCode >= 300) {
        await response.drain<void>();
        throw AppFailure('视频数据下载失败（${response.statusCode}），请重试');
      }
      final sink = destination.openWrite();
      await response.pipe(sink);
    } finally {
      client.close(force: true);
    }
  }

  static Future<String?> _runFfmpeg(List<String> args) async {
    final finished = Completer<String?>();
    await FFmpegKit.executeWithArgumentsAsync(args, (result) async {
      if (finished.isCompleted) return;
      try {
        final code = await result.getReturnCode();
        if (ReturnCode.isSuccess(code)) {
          finished.complete(null);
          return;
        }
        String detail = '';
        try {
          final outputText = await result.getOutput() ?? '';
          final lines = outputText
              .split('\n')
              .map((line) => line.trim())
              .where((line) => line.isNotEmpty)
              .toList();
          if (lines.isNotEmpty) {
            final tail = lines.length > 6
                ? lines.sublist(lines.length - 6)
                : lines;
            final text = tail.join(' | ');
            detail = '（${text.length > 500 ? text.substring(0, 500) : text}）';
          }
        } catch (_) {}
        finished.complete(
          detail.isEmpty ? '（${code?.getValue() ?? -1}）' : detail,
        );
      } catch (_) {
        if (!finished.isCompleted) finished.complete('（转换进程异常）');
      }
    });
    return finished.future;
  }

  static Uint8List? _patchMp4(Uint8List bytes) {
    final moov = _moovRange(bytes);
    if (moov == null) return null;
    final copy = Uint8List.fromList(bytes);
    var changed = false;
    for (var i = moov.$1; i + 4 <= moov.$2; i++) {
      if (copy[i] == 0x62 && copy[i + 1] == 0x76 && copy[i + 2] == 0x63) {
        final fourth = copy[i + 3];
        if (fourth == 0x32 || fourth == 0x43) {
          copy[i] = 0x76;
          copy[i + 3] = fourth == 0x32 ? 0x31 : 0x43;
          changed = true;
        }
      }
    }
    return changed ? copy : null;
  }

  static Uint8List? _toAnnexB(Uint8List bytes) {
    final data = ByteData.sublistView(bytes);
    final builder = BytesBuilder(copy: false);
    var offset = 0;
    var count = 0;
    while (offset + 4 <= bytes.length) {
      final size = data.getUint32(offset);
      if (size <= 0 || offset + 4 + size > bytes.length) return null;
      builder.add(const [0, 0, 0, 1]);
      builder.add(Uint8List.sublistView(bytes, offset + 4, offset + 4 + size));
      offset += 4 + size;
      count++;
    }
    if (offset != bytes.length || count == 0) return null;
    return builder.takeBytes();
  }

  static (int, int)? _moovRange(Uint8List bytes) {
    var offset = 0;
    while (offset + 8 <= bytes.length) {
      final size = _u32(bytes, offset);
      if (size < 8 || offset + size > bytes.length) return null;
      if (_fourcc(bytes, offset + 4) == 'moov') {
        return (offset + 8, offset + size);
      }
      offset += size;
    }
    return null;
  }

  static String? _videoFrameRate(Uint8List bytes) {
    final moov = _moovRange(bytes);
    if (moov == null) return null;
    (int, int)? track;
    _walk(bytes, moov.$1, moov.$2, (type, start, end) {
      if (type == 'trak' && track == null) track = (start, end);
    });
    if (track == null) return null;
    int? timescale;
    int? delta;
    _walk(bytes, track!.$1, track!.$2, (type, start, end) {
      if (type == 'mdhd' && timescale == null) {
        final version = bytes[start];
        final offset = version == 1 ? start + 20 : start + 12;
        if (offset + 4 <= end) timescale = _u32(bytes, offset);
      } else if (type == 'stts' && delta == null) {
        final count = _u32(bytes, start + 4);
        var best = 0;
        var bestDelta = 0;
        for (var i = 0; i < count; i++) {
          final pos = start + 8 + i * 8;
          if (pos + 8 > end) break;
          final n = _u32(bytes, pos);
          final d = _u32(bytes, pos + 4);
          if (n > best && d > 0) {
            best = n;
            bestDelta = d;
          }
        }
        if (bestDelta > 0) {
          delta = bestDelta;
        }
      }
    });
    if (timescale == null || delta == null || delta == 0) return null;
    final fps = timescale! / delta!;
    if (fps < 10 || fps > 120) return null;
    var a = timescale!;
    var b = delta!;
    while (b != 0) {
      final t = a % b;
      a = b;
      b = t;
    }
    return '${timescale! ~/ a}/${delta! ~/ a}';
  }

  static void _walk(
    Uint8List bytes,
    int start,
    int end,
    void Function(String type, int start, int end) visit,
  ) {
    var offset = start;
    while (offset + 8 <= end) {
      var size = _u32(bytes, offset);
      var header = 8;
      if (size == 1) {
        if (offset + 16 > end) return;
        size = _u32(bytes, offset + 12);
        header = 16;
      }
      if (size < header || offset + size > end) return;
      final type = _fourcc(bytes, offset + 4);
      visit(type, offset + header, offset + size);
      if (type == 'trak' ||
          type == 'mdia' ||
          type == 'minf' ||
          type == 'stbl' ||
          type == 'moov') {
        _walk(bytes, offset + header, offset + size, visit);
      }
      offset += size;
    }
  }

  static int _u32(Uint8List bytes, int offset) =>
      (bytes[offset] << 24) |
      (bytes[offset + 1] << 16) |
      (bytes[offset + 2] << 8) |
      bytes[offset + 3];

  static String _fourcc(Uint8List bytes, int offset) =>
      String.fromCharCodes(bytes, offset, offset + 4);
}
