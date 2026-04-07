import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../auth/auth_service.dart';
import '../ws/ws_client.dart';

// Server base URL - configurable and persisted
const kDefaultServerUrl = 'http://localhost:8080';
const _kServerUrlKey = 'server_url';

final serverUrlProvider = StateNotifierProvider<ServerUrlNotifier, String>((ref) {
  return ServerUrlNotifier();
});

class ServerUrlNotifier extends StateNotifier<String> {
  ServerUrlNotifier() : super(kDefaultServerUrl) {
    _load();
  }

  Future<void> _load() async {
    final prefs = await SharedPreferences.getInstance();
    final saved = prefs.getString(_kServerUrlKey);
    if (saved != null && saved.isNotEmpty) {
      state = saved;
    }
  }

  Future<void> setUrl(String url) async {
    state = url;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kServerUrlKey, url);
  }
}

final authServiceProvider = Provider<AuthService>((ref) {
  final url = ref.watch(serverUrlProvider);
  return AuthService(baseUrl: url);
});

final wsClientProvider = Provider<WsClient>((ref) {
  final url = ref.watch(serverUrlProvider);
  final client = WsClient(baseUrl: url);
  ref.onDispose(() => client.dispose());
  return client;
});

final isConnectedProvider = StreamProvider<bool>((ref) {
  final ws = ref.watch(wsClientProvider);
  return ws.connectionState;
});

final wsMessagesProvider = StreamProvider<WsMessage>((ref) {
  final ws = ref.watch(wsClientProvider);
  return ws.messages;
});

// Auth state
final authStateProvider = StateNotifierProvider<AuthStateNotifier, AuthState>((ref) {
  final authService = ref.watch(authServiceProvider);
  return AuthStateNotifier(authService);
});

enum AuthStatus { unknown, authenticated, unauthenticated }

class AuthState {
  final AuthStatus status;
  final String? token;

  const AuthState({this.status = AuthStatus.unknown, this.token});
}

class AuthStateNotifier extends StateNotifier<AuthState> {
  final AuthService _authService;

  AuthStateNotifier(this._authService) : super(const AuthState());

  Future<void> init() async {
    await _authService.init();
    if (_authService.isLoggedIn) {
      state = AuthState(status: AuthStatus.authenticated, token: _authService.token);
    } else {
      state = const AuthState(status: AuthStatus.unauthenticated);
    }
  }

  Future<bool> login(String token) async {
    final success = await _authService.loginWithToken(token);
    if (success) {
      state = AuthState(status: AuthStatus.authenticated, token: token);
    }
    return success;
  }

  Future<void> logout() async {
    await _authService.logout();
    state = const AuthState(status: AuthStatus.unauthenticated);
  }
}
