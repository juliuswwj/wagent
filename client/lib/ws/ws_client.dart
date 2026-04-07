import 'dart:async';
import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'package:web_socket_channel/web_socket_channel.dart';
import 'package:uuid/uuid.dart';

class WsMessage {
  final String id;
  final String type;
  final String action;
  final String channelId;
  final Map<String, dynamic>? payload;
  final int ts;

  WsMessage({
    String? id,
    required this.type,
    required this.action,
    this.channelId = '',
    this.payload,
    int? ts,
  })  : id = id ?? const Uuid().v4(),
        ts = ts ?? DateTime.now().millisecondsSinceEpoch ~/ 1000;

  factory WsMessage.fromJson(Map<String, dynamic> json) => WsMessage(
        id: json['id'] as String,
        type: json['type'] as String,
        action: json['action'] as String,
        channelId: json['channel_id'] as String? ?? '',
        payload: json['payload'] is Map
            ? Map<String, dynamic>.from(json['payload'] as Map)
            : null,
        ts: json['ts'] as int? ?? 0,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'type': type,
        'action': action,
        if (channelId.isNotEmpty) 'channel_id': channelId,
        if (payload != null) 'payload': payload,
        'ts': ts,
      };
}

typedef MessageHandler = void Function(WsMessage msg);

class WsClient {
  final String baseUrl;
  String? _token;
  WebSocketChannel? _channel;
  Timer? _heartbeat;
  Timer? _reconnectTimer;
  bool _disposed = false;

  final _messageController = StreamController<WsMessage>.broadcast();
  Stream<WsMessage> get messages => _messageController.stream;

  final _connectionController = StreamController<bool>.broadcast();
  Stream<bool> get connectionState => _connectionController.stream;
  bool _connected = false;
  bool get isConnected => _connected;

  WsClient({required this.baseUrl});

  void setToken(String token) {
    _token = token;
  }

  Future<void> connect() async {
    if (_token == null || _disposed) return;

    final wsUrl = baseUrl
        .replaceFirst('http://', 'ws://')
        .replaceFirst('https://', 'wss://');
    final uri = Uri.parse('$wsUrl/ws?token=$_token');

    try {
      _channel = WebSocketChannel.connect(uri);
      await _channel!.ready;
      _connected = true;
      _connectionController.add(true);

      _channel!.stream.listen(
        (data) {
          if (data is String) {
            try {
              final json = jsonDecode(data) as Map<String, dynamic>;
              _messageController.add(WsMessage.fromJson(json));
            } catch (e) {
              debugPrint('WS parse error: $e');
            }
          }
        },
        onError: (error) {
          debugPrint('WS error: $error');
          _onDisconnect();
        },
        onDone: () => _onDisconnect(),
      );

      _startHeartbeat();
    } catch (e) {
      debugPrint('WS connect error: $e');
      _scheduleReconnect();
    }
  }

  void send(WsMessage msg) {
    if (_channel != null && _connected) {
      _channel!.sink.add(jsonEncode(msg.toJson()));
    }
  }

  void _startHeartbeat() {
    _heartbeat?.cancel();
    _heartbeat = Timer.periodic(const Duration(seconds: 30), (_) {
      if (_connected) {
        send(WsMessage(type: 'system', action: 'ping'));
      }
    });
  }

  void _onDisconnect() {
    _connected = false;
    _connectionController.add(false);
    _heartbeat?.cancel();
    _scheduleReconnect();
  }

  void _scheduleReconnect() {
    if (_disposed) return;
    _reconnectTimer?.cancel();
    _reconnectTimer = Timer(const Duration(seconds: 3), () => connect());
  }

  void dispose() {
    _disposed = true;
    _heartbeat?.cancel();
    _reconnectTimer?.cancel();
    _channel?.sink.close();
    _messageController.close();
    _connectionController.close();
  }
}
