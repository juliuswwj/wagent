import 'dart:async';
import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:uuid/uuid.dart';
import '../app/providers.dart';
import '../models/models.dart';
import '../ws/ws_client.dart';

class ChatScreen extends ConsumerStatefulWidget {
  final String channelId;
  const ChatScreen({super.key, required this.channelId});

  @override
  ConsumerState<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends ConsumerState<ChatScreen> {
  final _controller = TextEditingController();
  final _scrollController = ScrollController();
  final _messages = <Message>[];
  StreamSubscription<WsMessage>? _sub;
  String _streamingContent = '';
  bool _isStreaming = false;

  @override
  void initState() {
    super.initState();
    _loadHistory();
    _sub = ref.read(wsClientProvider).messages.listen(_onMessage);
  }

  @override
  void dispose() {
    _sub?.cancel();
    _controller.dispose();
    _scrollController.dispose();
    super.dispose();
  }

  void _loadHistory() {
    final ws = ref.read(wsClientProvider);
    ws.send(WsMessage(
      type: 'chat',
      action: 'history',
      channelId: widget.channelId,
      payload: {'limit': 50, 'offset': 0},
    ));
  }

  void _onMessage(WsMessage msg) {
    if (msg.channelId != widget.channelId) return;

    if (msg.type == 'chat' && msg.action == 'history') {
      final payload = msg.payload!;
      final list = (payload['messages'] as List?) ?? [];
      setState(() {
        _messages.clear();
        for (final m in list) {
          _messages.add(Message.fromJson(m is Map<String, dynamic> ? m : jsonDecode(jsonEncode(m))));
        }
      });
      _scrollToBottom();
      return;
    }

    if (msg.type == 'chat' && msg.action == 'reply') {
      final payload = msg.payload!;
      final streaming = payload['streaming'] as bool? ?? false;
      final done = payload['done'] as bool? ?? false;
      final content = payload['content'] as String? ?? '';

      if (streaming && !done) {
        setState(() {
          _isStreaming = true;
          _streamingContent += content;
        });
      } else {
        setState(() {
          _isStreaming = false;
          _messages.add(Message(
            id: msg.id,
            channelId: widget.channelId,
            sender: payload['sender'] as String? ?? 'agent',
            contentType: payload['content_type'] as String? ?? 'text',
            content: _streamingContent.isNotEmpty ? _streamingContent : content,
            createdAt: msg.ts,
          ));
          _streamingContent = '';
        });
        _scrollToBottom();
      }
      return;
    }

    // Incoming chat message (from another device or echo)
    if (msg.type == 'chat' && msg.action == 'send') {
      final payload = msg.payload!;
      setState(() {
        _messages.add(Message(
          id: msg.id,
          channelId: widget.channelId,
          sender: payload['sender'] as String? ?? '',
          contentType: payload['content_type'] as String? ?? 'text',
          content: payload['content'] as String? ?? '',
          createdAt: msg.ts,
        ));
      });
      _scrollToBottom();
    }
  }

  void _sendMessage() {
    final text = _controller.text.trim();
    if (text.isEmpty) return;

    final ws = ref.read(wsClientProvider);
    final msgId = const Uuid().v4();
    ws.send(WsMessage(
      id: msgId,
      type: 'chat',
      action: 'send',
      channelId: widget.channelId,
      payload: {'content_type': 'text', 'content': text},
    ));

    setState(() {
      _messages.add(Message(
        id: msgId,
        channelId: widget.channelId,
        sender: 'me',
        contentType: 'text',
        content: text,
        createdAt: DateTime.now().millisecondsSinceEpoch ~/ 1000,
      ));
    });

    _controller.clear();
    _scrollToBottom();
  }

  void _scrollToBottom() {
    Future.delayed(const Duration(milliseconds: 100), () {
      if (_scrollController.hasClients) {
        _scrollController.animateTo(
          _scrollController.position.maxScrollExtent,
          duration: const Duration(milliseconds: 200),
          curve: Curves.easeOut,
        );
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text('Channel ${widget.channelId.substring(0, 8)}')),
      body: Column(
        children: [
          Expanded(
            child: ListView.builder(
              controller: _scrollController,
              padding: const EdgeInsets.all(8),
              itemCount: _messages.length + (_isStreaming ? 1 : 0),
              itemBuilder: (context, index) {
                if (index == _messages.length && _isStreaming) {
                  return _buildBubble('agent', _streamingContent, isStreaming: true);
                }
                final msg = _messages[index];
                return _buildBubble(msg.sender, msg.content);
              },
            ),
          ),
          _buildInput(),
        ],
      ),
    );
  }

  Widget _buildBubble(String sender, String content, {bool isStreaming = false}) {
    final isMe = sender == 'me';
    return Align(
      alignment: isMe ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        margin: const EdgeInsets.symmetric(vertical: 4),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        constraints: BoxConstraints(maxWidth: MediaQuery.of(context).size.width * 0.75),
        decoration: BoxDecoration(
          color: isMe
              ? Theme.of(context).colorScheme.primaryContainer
              : Theme.of(context).colorScheme.surfaceContainerHighest,
          borderRadius: BorderRadius.circular(12),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (!isMe)
              Text(sender, style: TextStyle(
                fontWeight: FontWeight.bold,
                fontSize: 12,
                color: Theme.of(context).colorScheme.primary,
              )),
            Text(content),
            if (isStreaming)
              const SizedBox(
                height: 12,
                width: 12,
                child: CircularProgressIndicator(strokeWidth: 1.5),
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildInput() {
    return Container(
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: Theme.of(context).colorScheme.surface,
        border: Border(top: BorderSide(color: Theme.of(context).dividerColor)),
      ),
      child: Row(
        children: [
          Expanded(
            child: TextField(
              controller: _controller,
              decoration: const InputDecoration(
                hintText: 'Type a message...',
                border: OutlineInputBorder(),
                contentPadding: EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              ),
              onSubmitted: (_) => _sendMessage(),
            ),
          ),
          const SizedBox(width: 8),
          IconButton.filled(
            onPressed: _sendMessage,
            icon: const Icon(Icons.send),
          ),
        ],
      ),
    );
  }
}
