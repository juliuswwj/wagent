import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:just_audio/just_audio.dart';
import '../app/providers.dart';

/// Audio player screen with streaming, seeking, and background playback support.
class AudioPlayerScreen extends ConsumerStatefulWidget {
  final String filePath;
  final String title;

  const AudioPlayerScreen({
    super.key,
    required this.filePath,
    required this.title,
  });

  @override
  ConsumerState<AudioPlayerScreen> createState() => _AudioPlayerScreenState();
}

class _AudioPlayerScreenState extends ConsumerState<AudioPlayerScreen> {
  late final AudioPlayer _player;
  bool _loading = true;
  String? _error;
  Duration _duration = Duration.zero;
  Duration _position = Duration.zero;
  bool _isPlaying = false;
  StreamSubscription<Duration>? _positionSub;
  StreamSubscription<PlayerState>? _stateSub;
  StreamSubscription<Duration?>? _durationSub;

  @override
  void initState() {
    super.initState();
    _player = AudioPlayer();
    _initPlayer();
  }

  Future<void> _initPlayer() async {
    try {
      final serverUrl = ref.read(serverUrlProvider);
      final authService = ref.read(authServiceProvider);
      final token = authService.token;

      final streamUrl =
          '$serverUrl/media/stream?path=${Uri.encodeComponent(widget.filePath)}';

      await _player.setUrl(
        streamUrl,
        headers: {
          if (token != null) 'Authorization': 'Bearer $token',
        },
      );

      _durationSub = _player.durationStream.listen((d) {
        if (d != null && mounted) setState(() => _duration = d);
      });

      _positionSub = _player.positionStream.listen((p) {
        if (mounted) setState(() => _position = p);
      });

      _stateSub = _player.playerStateStream.listen((state) {
        if (mounted) {
          setState(() {
            _isPlaying = state.playing;
          });
        }
      });

      await _player.play();
      if (mounted) setState(() => _loading = false);
    } catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e.toString();
        });
      }
    }
  }

  @override
  void dispose() {
    _positionSub?.cancel();
    _stateSub?.cancel();
    _durationSub?.cancel();
    _player.dispose();
    super.dispose();
  }

  String _formatDuration(Duration d) {
    final h = d.inHours;
    final m = d.inMinutes.remainder(60).toString().padLeft(2, '0');
    final s = d.inSeconds.remainder(60).toString().padLeft(2, '0');
    if (h > 0) return '$h:$m:$s';
    return '$m:$s';
  }

  @override
  Widget build(BuildContext context) {
    final colorScheme = Theme.of(context).colorScheme;

    return Scaffold(
      appBar: AppBar(title: Text(widget.title)),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
              ? Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(Icons.error_outline, size: 48, color: Colors.red),
                      const SizedBox(height: 16),
                      Text('Failed to play audio'),
                      const SizedBox(height: 8),
                      Text(_error!, style: TextStyle(color: colorScheme.onSurface.withValues(alpha: 0.6))),
                      const SizedBox(height: 16),
                      FilledButton(
                        onPressed: () {
                          setState(() {
                            _loading = true;
                            _error = null;
                          });
                          _initPlayer();
                        },
                        child: const Text('Retry'),
                      ),
                    ],
                  ),
                )
              : Padding(
                  padding: const EdgeInsets.all(32),
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      // Album art placeholder
                      Container(
                        width: 200,
                        height: 200,
                        decoration: BoxDecoration(
                          color: colorScheme.primaryContainer,
                          borderRadius: BorderRadius.circular(20),
                        ),
                        child: Icon(
                          Icons.music_note,
                          size: 80,
                          color: colorScheme.onPrimaryContainer,
                        ),
                      ),
                      const SizedBox(height: 32),

                      // Title
                      Text(
                        widget.title,
                        style: Theme.of(context).textTheme.titleLarge,
                        textAlign: TextAlign.center,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                      ),
                      const SizedBox(height: 32),

                      // Progress slider
                      Slider(
                        value: _duration.inMilliseconds > 0
                            ? _position.inMilliseconds.toDouble().clamp(0, _duration.inMilliseconds.toDouble())
                            : 0,
                        max: _duration.inMilliseconds > 0 ? _duration.inMilliseconds.toDouble() : 1,
                        onChanged: (value) {
                          _player.seek(Duration(milliseconds: value.toInt()));
                        },
                      ),

                      // Time labels
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 16),
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Text(_formatDuration(_position)),
                            Text(_formatDuration(_duration)),
                          ],
                        ),
                      ),
                      const SizedBox(height: 24),

                      // Controls
                      Row(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          // Rewind 10s
                          IconButton(
                            iconSize: 36,
                            icon: const Icon(Icons.replay_10),
                            onPressed: () {
                              final newPos = _position - const Duration(seconds: 10);
                              _player.seek(newPos < Duration.zero ? Duration.zero : newPos);
                            },
                          ),
                          const SizedBox(width: 16),

                          // Play/Pause
                          IconButton.filled(
                            iconSize: 48,
                            icon: Icon(_isPlaying ? Icons.pause : Icons.play_arrow),
                            onPressed: () {
                              if (_isPlaying) {
                                _player.pause();
                              } else {
                                _player.play();
                              }
                            },
                          ),
                          const SizedBox(width: 16),

                          // Forward 30s
                          IconButton(
                            iconSize: 36,
                            icon: const Icon(Icons.forward_30),
                            onPressed: () {
                              final newPos = _position + const Duration(seconds: 30);
                              _player.seek(newPos > _duration ? _duration : newPos);
                            },
                          ),
                        ],
                      ),

                      const SizedBox(height: 24),

                      // Speed control
                      Row(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          const Text('Speed: '),
                          for (final speed in [0.5, 1.0, 1.5, 2.0])
                            Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 4),
                              child: ChoiceChip(
                                label: Text('${speed}x'),
                                selected: _player.speed == speed,
                                onSelected: (_) => _player.setSpeed(speed),
                              ),
                            ),
                        ],
                      ),
                    ],
                  ),
                ),
    );
  }
}
