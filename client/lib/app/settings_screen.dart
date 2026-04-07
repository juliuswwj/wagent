import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'providers.dart';

class SettingsScreen extends ConsumerStatefulWidget {
  const SettingsScreen({super.key});

  @override
  ConsumerState<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends ConsumerState<SettingsScreen> {
  late final TextEditingController _urlController;

  @override
  void initState() {
    super.initState();
    _urlController = TextEditingController(text: ref.read(serverUrlProvider));
  }

  @override
  void dispose() {
    _urlController.dispose();
    super.dispose();
  }

  Future<void> _saveUrl() async {
    final url = _urlController.text.trim();
    if (url.isEmpty) return;

    await ref.read(serverUrlProvider.notifier).setUrl(url);

    // Reconnect WebSocket with new URL
    final authState = ref.read(authStateProvider);
    if (authState.token != null) {
      final ws = ref.read(wsClientProvider);
      ws.dispose();
      // Provider will recreate with new URL on next read
    }

    if (mounted) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Server URL saved. Reconnecting...')),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final currentUrl = ref.watch(serverUrlProvider);
    final connAsync = ref.watch(isConnectedProvider);
    final authState = ref.watch(authStateProvider);

    return Scaffold(
      appBar: AppBar(title: const Text('Settings')),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          // Connection status
          Card(
            child: ListTile(
              leading: Icon(
                connAsync.when(
                  data: (connected) => connected ? Icons.cloud_done : Icons.cloud_off,
                  loading: () => Icons.cloud_queue,
                  error: (_, _) => Icons.cloud_off,
                ),
                color: connAsync.when(
                  data: (connected) => connected ? Colors.green : Colors.red,
                  loading: () => Colors.orange,
                  error: (_, _) => Colors.red,
                ),
              ),
              title: const Text('Connection'),
              subtitle: Text(connAsync.when(
                data: (connected) => connected ? 'Connected' : 'Disconnected',
                loading: () => 'Connecting...',
                error: (_, _) => 'Error',
              )),
            ),
          ),
          const SizedBox(height: 16),

          // Server URL
          Text('Server', style: Theme.of(context).textTheme.titleMedium),
          const SizedBox(height: 8),
          TextField(
            controller: _urlController,
            decoration: InputDecoration(
              labelText: 'Server URL',
              hintText: 'http://host:port',
              border: const OutlineInputBorder(),
              prefixIcon: const Icon(Icons.dns),
              suffixIcon: IconButton(
                icon: const Icon(Icons.save),
                onPressed: _saveUrl,
              ),
            ),
            onSubmitted: (_) => _saveUrl(),
          ),
          const SizedBox(height: 4),
          Text(
            'Current: $currentUrl',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 24),

          // Account
          Text('Account', style: Theme.of(context).textTheme.titleMedium),
          const SizedBox(height: 8),
          Card(
            child: Column(
              children: [
                if (authState.status == AuthStatus.authenticated) ...[
                  ListTile(
                    leading: const Icon(Icons.person),
                    title: Text(ref.read(authServiceProvider).user?.name ?? 'User'),
                    subtitle: Text(ref.read(authServiceProvider).user?.email ?? ''),
                  ),
                  const Divider(height: 1),
                ],
                ListTile(
                  leading: const Icon(Icons.logout, color: Colors.red),
                  title: const Text('Logout', style: TextStyle(color: Colors.red)),
                  onTap: () => ref.read(authStateProvider.notifier).logout(),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
