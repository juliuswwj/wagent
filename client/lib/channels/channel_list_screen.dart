import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:http/http.dart' as http;
import '../app/providers.dart';
import '../models/models.dart';

final channelsProvider = FutureProvider<List<Channel>>((ref) async {
  final authService = ref.watch(authServiceProvider);
  final serverUrl = ref.watch(serverUrlProvider);
  final resp = await http.get(
    Uri.parse('$serverUrl/api/channels'),
    headers: authService.authHeaders,
  );
  if (resp.statusCode == 200) {
    final list = jsonDecode(resp.body) as List;
    return list.map((e) => Channel.fromJson(e as Map<String, dynamic>)).toList();
  }
  return [];
});

class ChannelListScreen extends ConsumerWidget {
  const ChannelListScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final channelsAsync = ref.watch(channelsProvider);

    return Scaffold(
      appBar: AppBar(
        title: const Text('Channels'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            onPressed: () => ref.invalidate(channelsProvider),
          ),
          IconButton(
            icon: const Icon(Icons.logout),
            onPressed: () => ref.read(authStateProvider.notifier).logout(),
          ),
        ],
      ),
      body: channelsAsync.when(
        data: (channels) {
          if (channels.isEmpty) {
            return const Center(child: Text('No channels yet'));
          }
          return ListView.builder(
            itemCount: channels.length,
            itemBuilder: (context, index) {
              final ch = channels[index];
              return ListTile(
                leading: const Icon(Icons.chat_bubble_outline),
                title: Text(ch.name),
                onTap: () => context.go('/channels/${ch.id}'),
              );
            },
          );
        },
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => Center(child: Text('Error: $e')),
      ),
      floatingActionButton: FloatingActionButton(
        onPressed: () => _createChannel(context, ref),
        child: const Icon(Icons.add),
      ),
    );
  }

  Future<void> _createChannel(BuildContext context, WidgetRef ref) async {
    final nameController = TextEditingController();
    final name = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('New Channel'),
        content: TextField(
          controller: nameController,
          decoration: const InputDecoration(labelText: 'Channel name'),
          autofocus: true,
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, nameController.text),
            child: const Text('Create'),
          ),
        ],
      ),
    );
    if (name == null || name.trim().isEmpty) return;

    final serverUrl = ref.read(serverUrlProvider);
    final authService = ref.read(authServiceProvider);
    await http.post(
      Uri.parse('$serverUrl/api/channels'),
      headers: {
        ...authService.authHeaders,
        'Content-Type': 'application/json',
      },
      body: jsonEncode({'name': name.trim()}),
    );
    ref.invalidate(channelsProvider);
  }
}
