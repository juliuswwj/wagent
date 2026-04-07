import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'providers.dart';
import '../auth/login_screen.dart';
import '../channels/channel_list_screen.dart';
import '../channels/chat_screen.dart';
import '../files/file_browser_screen.dart';
import '../media/media_player_screen.dart';
import '../media/audio_player_screen.dart';
import '../sync/photo_sync_screen.dart';
import 'settings_screen.dart';
import 'shell_screen.dart';

final routerProvider = Provider<GoRouter>((ref) {
  final authState = ref.watch(authStateProvider);

  return GoRouter(
    initialLocation: '/channels',
    redirect: (context, state) {
      final isAuth = authState.status == AuthStatus.authenticated;
      final isLoginRoute = state.matchedLocation == '/login';

      if (!isAuth && !isLoginRoute) return '/login';
      if (isAuth && isLoginRoute) return '/channels';
      return null;
    },
    routes: [
      GoRoute(
        path: '/login',
        builder: (context, state) => const LoginScreen(),
      ),
      ShellRoute(
        builder: (context, state, child) => ShellScreen(child: child),
        routes: [
          GoRoute(
            path: '/channels',
            builder: (context, state) => const ChannelListScreen(),
          ),
          GoRoute(
            path: '/channels/:id',
            builder: (context, state) => ChatScreen(
              channelId: state.pathParameters['id']!,
            ),
          ),
          GoRoute(
            path: '/files',
            builder: (context, state) => const FileBrowserScreen(),
          ),
          GoRoute(
            path: '/media/video',
            builder: (context, state) {
              final path = state.uri.queryParameters['path']!;
              final title = state.uri.queryParameters['title'] ?? '';
              return MediaPlayerScreen(filePath: path, title: title);
            },
          ),
          GoRoute(
            path: '/media/audio',
            builder: (context, state) {
              final path = state.uri.queryParameters['path']!;
              final title = state.uri.queryParameters['title'] ?? '';
              return AudioPlayerScreen(filePath: path, title: title);
            },
          ),
          GoRoute(
            path: '/sync',
            builder: (context, state) => const PhotoSyncScreen(),
          ),
          GoRoute(
            path: '/settings',
            builder: (context, state) => const SettingsScreen(),
          ),
        ],
      ),
    ],
  );
});
