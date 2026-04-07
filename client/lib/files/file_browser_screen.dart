import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../app/providers.dart';
import '../models/models.dart';
import '../ws/ws_client.dart';

class FileBrowserScreen extends ConsumerStatefulWidget {
  const FileBrowserScreen({super.key});

  @override
  ConsumerState<FileBrowserScreen> createState() => _FileBrowserScreenState();
}

class _FileBrowserScreenState extends ConsumerState<FileBrowserScreen> {
  final _pathStack = <String>[''];
  var _entries = <FileInfo>[];
  var _loading = true;
  StreamSubscription<WsMessage>? _sub;
  final _selectedPaths = <String>{};
  bool _selectMode = false;

  String get _currentPath => _pathStack.last;

  @override
  void initState() {
    super.initState();
    _sub = ref.read(wsClientProvider).messages.listen(_onMessage);
    _browse('');
  }

  @override
  void dispose() {
    _sub?.cancel();
    super.dispose();
  }

  void _browse(String path) {
    setState(() {
      _loading = true;
      _selectedPaths.clear();
      _selectMode = false;
    });
    final ws = ref.read(wsClientProvider);
    ws.send(WsMessage(
      type: 'file',
      action: path.isEmpty ? 'roots' : 'browse',
      payload: {'path': path},
    ));
  }

  void _onMessage(WsMessage msg) {
    if (msg.type != 'file') return;

    if (msg.action == 'browse' || msg.action == 'roots') {
      final payload = msg.payload!;
      final entries = (payload['entries'] as List?) ?? [];
      setState(() {
        _entries = entries
            .map((e) => FileInfo.fromJson(e as Map<String, dynamic>))
            .toList()
          ..sort((a, b) {
            if (a.isDir != b.isDir) return a.isDir ? -1 : 1;
            return a.name.toLowerCase().compareTo(b.name.toLowerCase());
          });
        _loading = false;
      });
    }
  }

  void _onTap(FileInfo entry) {
    if (_selectMode) {
      setState(() {
        if (_selectedPaths.contains(entry.path)) {
          _selectedPaths.remove(entry.path);
          if (_selectedPaths.isEmpty) _selectMode = false;
        } else {
          _selectedPaths.add(entry.path);
        }
      });
      return;
    }

    if (entry.isDir) {
      setState(() => _pathStack.add(entry.path));
      _browse(entry.path);
    } else if (entry.isVideo) {
      context.go('/media/video?path=${Uri.encodeComponent(entry.path)}&title=${Uri.encodeComponent(entry.name)}');
    } else if (entry.isAudio) {
      context.go('/media/audio?path=${Uri.encodeComponent(entry.path)}&title=${Uri.encodeComponent(entry.name)}');
    } else if (entry.isImage) {
      context.go('/media/video?path=${Uri.encodeComponent(entry.path)}&title=${Uri.encodeComponent(entry.name)}');
    }
  }

  void _onLongPress(FileInfo entry) {
    setState(() {
      _selectMode = true;
      _selectedPaths.add(entry.path);
    });
  }

  bool _goBack() {
    if (_pathStack.length > 1) {
      setState(() => _pathStack.removeLast());
      _browse(_currentPath);
      return true;
    }
    return false;
  }

  Future<void> _deleteSelected() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete'),
        content: Text('Delete ${_selectedPaths.length} items?'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Delete')),
        ],
      ),
    );
    if (confirmed != true) return;
    final ws = ref.read(wsClientProvider);
    ws.send(WsMessage(
      type: 'file',
      action: 'delete',
      payload: {'paths': _selectedPaths.toList()},
    ));
    setState(() {
      _selectedPaths.clear();
      _selectMode = false;
    });
    // Refresh
    Future.delayed(const Duration(milliseconds: 500), () => _browse(_currentPath));
  }

  Future<void> _renameEntry(FileInfo entry) async {
    final controller = TextEditingController(text: entry.name);
    final newName = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Rename'),
        content: TextField(controller: controller, autofocus: true),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          FilledButton(onPressed: () => Navigator.pop(ctx, controller.text), child: const Text('Rename')),
        ],
      ),
    );
    if (newName == null || newName.trim().isEmpty || newName == entry.name) return;
    final ws = ref.read(wsClientProvider);
    ws.send(WsMessage(
      type: 'file',
      action: 'rename',
      payload: {'path': entry.path, 'new_name': newName.trim()},
    ));
    Future.delayed(const Duration(milliseconds: 500), () => _browse(_currentPath));
  }

  @override
  Widget build(BuildContext context) {
    return PopScope(
      canPop: _pathStack.length <= 1,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) _goBack();
      },
      child: Scaffold(
        appBar: AppBar(
          leading: _pathStack.length > 1
              ? IconButton(icon: const Icon(Icons.arrow_back), onPressed: _goBack)
              : null,
          title: Text(_currentPath.isEmpty ? 'Files' : _currentPath.split('/').last),
          actions: [
            if (_selectMode) ...[
              IconButton(icon: const Icon(Icons.delete), onPressed: _deleteSelected),
              IconButton(
                icon: const Icon(Icons.close),
                onPressed: () => setState(() {
                  _selectMode = false;
                  _selectedPaths.clear();
                }),
              ),
            ],
          ],
        ),
        body: _loading
            ? const Center(child: CircularProgressIndicator())
            : _entries.isEmpty
                ? const Center(child: Text('Empty'))
                : ListView.builder(
                    itemCount: _entries.length,
                    itemBuilder: (context, index) {
                      final entry = _entries[index];
                      final selected = _selectedPaths.contains(entry.path);
                      return ListTile(
                        selected: selected,
                        leading: Icon(_iconFor(entry)),
                        title: Text(entry.name),
                        subtitle: entry.isDir
                            ? null
                            : Text(_formatSize(entry.size)),
                        trailing: entry.isDir
                            ? const Icon(Icons.chevron_right)
                            : PopupMenuButton<String>(
                                onSelected: (action) {
                                  if (action == 'rename') _renameEntry(entry);
                                },
                                itemBuilder: (ctx) => [
                                  const PopupMenuItem(value: 'rename', child: Text('Rename')),
                                ],
                              ),
                        onTap: () => _onTap(entry),
                        onLongPress: () => _onLongPress(entry),
                      );
                    },
                  ),
      ),
    );
  }

  IconData _iconFor(FileInfo entry) {
    if (entry.isDir) return Icons.folder;
    if (entry.isVideo) return Icons.movie;
    if (entry.isAudio) return Icons.music_note;
    if (entry.isImage) return Icons.image;
    return Icons.insert_drive_file;
  }

  String _formatSize(int bytes) {
    if (bytes < 1024) return '$bytes B';
    if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
    if (bytes < 1024 * 1024 * 1024) return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
    return '${(bytes / (1024 * 1024 * 1024)).toStringAsFixed(1)} GB';
  }
}
