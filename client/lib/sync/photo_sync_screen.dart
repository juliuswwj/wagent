import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:photo_manager/photo_manager.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../app/providers.dart';
import '../ws/ws_client.dart';

/// Photo sync screen - uploads device photos to the server.
/// Tracks which photos have been synced to avoid duplicates.
class PhotoSyncScreen extends ConsumerStatefulWidget {
  const PhotoSyncScreen({super.key});

  @override
  ConsumerState<PhotoSyncScreen> createState() => _PhotoSyncScreenState();
}

class _PhotoSyncScreenState extends ConsumerState<PhotoSyncScreen> {
  bool _hasPermission = false;
  bool _syncing = false;
  int _totalPhotos = 0;
  int _syncedCount = 0;
  int _uploadedThisSession = 0;
  String _status = 'Waiting...';
  Set<String> _syncedIds = {};
  List<AssetEntity> _pendingAssets = [];

  @override
  void initState() {
    super.initState();
    _checkPermission();
  }

  Future<void> _checkPermission() async {
    final result = await PhotoManager.requestPermissionExtend();
    setState(() => _hasPermission = result.isAuth);
    if (_hasPermission) {
      await _loadSyncState();
      await _scanPhotos();
    }
  }

  Future<void> _loadSyncState() async {
    final prefs = await SharedPreferences.getInstance();
    final syncedList = prefs.getStringList('synced_photo_ids') ?? [];
    _syncedIds = syncedList.toSet();
  }

  Future<void> _saveSyncState() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setStringList('synced_photo_ids', _syncedIds.toList());
  }

  Future<void> _scanPhotos() async {
    setState(() => _status = 'Scanning photos...');

    final albums = await PhotoManager.getAssetPathList(
      type: RequestType.image,
      hasAll: true,
    );

    if (albums.isEmpty) {
      setState(() {
        _status = 'No photo albums found';
        _totalPhotos = 0;
      });
      return;
    }

    // Use the "All" album
    final allAlbum = albums.first;
    final count = await allAlbum.assetCountAsync;
    final assets = await allAlbum.getAssetListRange(start: 0, end: count);

    // Filter out already synced
    _pendingAssets = assets.where((a) => !_syncedIds.contains(a.id)).toList();

    setState(() {
      _totalPhotos = assets.length;
      _syncedCount = _syncedIds.length;
      _status = '${_pendingAssets.length} photos pending sync';
    });
  }

  Future<void> _startSync() async {
    if (_syncing || _pendingAssets.isEmpty) return;

    setState(() {
      _syncing = true;
      _uploadedThisSession = 0;
    });

    final serverUrl = ref.read(serverUrlProvider);
    final authService = ref.read(authServiceProvider);
    final token = authService.token;

    for (var i = 0; i < _pendingAssets.length; i++) {
      if (!_syncing) break;

      final asset = _pendingAssets[i];
      setState(() {
        _status = 'Uploading ${i + 1}/${_pendingAssets.length}: ${asset.title ?? asset.id}';
      });

      try {
        final file = await asset.file;
        if (file == null) continue;

        final bytes = await file.readAsBytes();
        final fileName = asset.title ?? '${asset.id}.jpg';

        // Upload via chunked WebSocket write or HTTP
        // Using HTTP multipart for simplicity and reliability
        final success = await _uploadFile(
          serverUrl: serverUrl,
          token: token,
          fileName: fileName,
          bytes: bytes,
          createDate: asset.createDateTime,
        );

        if (success) {
          _syncedIds.add(asset.id);
          setState(() {
            _syncedCount++;
            _uploadedThisSession++;
          });

          // Persist sync state periodically
          if (_uploadedThisSession % 10 == 0) {
            await _saveSyncState();
          }
        }
      } catch (e) {
        debugPrint('Photo sync error for ${asset.id}: $e');
      }
    }

    await _saveSyncState();
    setState(() {
      _syncing = false;
      _status = 'Sync complete! Uploaded $_uploadedThisSession photos.';
    });
  }

  Future<bool> _uploadFile({
    required String serverUrl,
    required String? token,
    required String fileName,
    required Uint8List bytes,
    required DateTime createDate,
  }) async {
    // Upload via WebSocket file write (base64 chunked)
    final ws = ref.read(wsClientProvider);
    final destPath = '/data/media/photos/${createDate.year}/${createDate.month.toString().padLeft(2, '0')}/$fileName';

    // For files <= 512KB, send in one chunk
    // For larger files, chunk at 512KB
    const chunkSize = 512 * 1024;
    final totalChunks = (bytes.length / chunkSize).ceil();

    for (var chunk = 0; chunk < totalChunks; chunk++) {
      final start = chunk * chunkSize;
      final end = (start + chunkSize > bytes.length) ? bytes.length : start + chunkSize;
      final chunkData = bytes.sublist(start, end);
      final isLast = chunk == totalChunks - 1;

      ws.send(WsMessage(
        type: 'file',
        action: 'write',
        payload: {
          'path': destPath,
          'data': base64Encode(chunkData),
          'done': isLast,
        },
      ));

      // Small delay between chunks to avoid overwhelming
      if (!isLast) {
        await Future.delayed(const Duration(milliseconds: 50));
      }
    }

    return true;
  }

  void _stopSync() {
    setState(() {
      _syncing = false;
      _status = 'Sync paused';
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Photo Sync')),
      body: !_hasPermission
          ? Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(Icons.photo_library, size: 64),
                  const SizedBox(height: 16),
                  const Text('Photo access required'),
                  const SizedBox(height: 16),
                  FilledButton(
                    onPressed: _checkPermission,
                    child: const Text('Grant Permission'),
                  ),
                ],
              ),
            )
          : Padding(
              padding: const EdgeInsets.all(24),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  // Stats card
                  Card(
                    child: Padding(
                      padding: const EdgeInsets.all(16),
                      child: Column(
                        children: [
                          _statRow('Total photos', '$_totalPhotos'),
                          _statRow('Already synced', '$_syncedCount'),
                          _statRow('Pending', '${_pendingAssets.length}'),
                          if (_syncing)
                            _statRow('Uploaded this session', '$_uploadedThisSession'),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 16),

                  // Status
                  Card(
                    child: Padding(
                      padding: const EdgeInsets.all(16),
                      child: Row(
                        children: [
                          if (_syncing)
                            const Padding(
                              padding: EdgeInsets.only(right: 12),
                              child: SizedBox(
                                width: 20,
                                height: 20,
                                child: CircularProgressIndicator(strokeWidth: 2),
                              ),
                            ),
                          Expanded(child: Text(_status)),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 16),

                  // Progress bar
                  if (_syncing && _pendingAssets.isNotEmpty)
                    LinearProgressIndicator(
                      value: _uploadedThisSession / _pendingAssets.length,
                    ),
                  const SizedBox(height: 24),

                  // Actions
                  if (!_syncing)
                    FilledButton.icon(
                      onPressed: _pendingAssets.isEmpty ? null : _startSync,
                      icon: const Icon(Icons.cloud_upload),
                      label: Text(_pendingAssets.isEmpty
                          ? 'All photos synced!'
                          : 'Start Sync (${_pendingAssets.length} photos)'),
                    )
                  else
                    OutlinedButton.icon(
                      onPressed: _stopSync,
                      icon: const Icon(Icons.pause),
                      label: const Text('Pause Sync'),
                    ),

                  const SizedBox(height: 12),

                  OutlinedButton.icon(
                    onPressed: _syncing ? null : _scanPhotos,
                    icon: const Icon(Icons.refresh),
                    label: const Text('Rescan'),
                  ),
                ],
              ),
            ),
    );
  }

  Widget _statRow(String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Text(label),
          Text(value, style: const TextStyle(fontWeight: FontWeight.bold)),
        ],
      ),
    );
  }
}

