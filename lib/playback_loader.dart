import 'core_bridge.dart';
import 'models.dart';
import 'vvc_transcode.dart';

class PlaybackLoader {
  PlaybackLoader(this.repository);

  final AppRepository repository;
  void Function(String stage)? onStage;
  int _generation = 0;
  bool _closed = false;

  Future<PlaybackPlan?> load(
    Drama drama,
    Episode episode, {
    int quality = 0,
    bool localOnly = false,
    bool online = false,
  }) =>
      _load(cacheKey: '${drama.id}_${episode.id}_${episode.number}', () async {
        if (online) {
          return repository.resolveOnline(drama, episode, quality: quality);
        }
        if (localOnly) {
          final plan = await repository.localPlayback(drama, episode);
          if (plan == null || !plan.local) {
            throw AppFailure('本地视频不可用，请重新下载或选择在线播放。', code: 'local_media');
          }
          return plan;
        }
        return repository.resolve(drama, episode, quality: quality);
      });

  Future<PlaybackPlan?> fallback(PlaybackPlan current) =>
      _load(() => repository.fallback(current));

  Future<PlaybackPlan?> use(PlaybackPlan prepared) =>
      _load(() async => prepared);

  Future<PlaybackPlan?> _load(
    Future<PlaybackPlan> Function() resolve, {
    String cacheKey = '',
  }) async {
    if (_closed) {
      return null;
    }
    final generation = ++_generation;
    try {
      await repository.cancelPlayback();
      if (_closed || generation != _generation) {
        return null;
      }
      var plan = await resolve();
      if (_closed || generation != _generation) {
        await repository.release(plan.session);
        return null;
      }
      if (plan.transcode) {
        final path = await VvcTranscodeService.ensureLocal(
          plan,
          cacheKey.isEmpty ? plan.session : cacheKey,
          onStage: onStage,
        );
        if (_closed || generation != _generation) {
          await repository.release(plan.session);
          return null;
        }
        plan = plan.transcoded(path);
      }
      return plan;
    } catch (_) {
      if (_closed || generation != _generation) {
        return null;
      }
      rethrow;
    }
  }

  Future<void> close() async {
    _closed = true;
    _generation++;
    await repository.cancelPlayback();
  }
}
