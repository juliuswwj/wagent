class User {
  final String id;
  final String email;
  final String name;
  final String avatarUrl;
  final String role;
  final int createdAt;

  User({
    required this.id,
    required this.email,
    required this.name,
    required this.avatarUrl,
    required this.role,
    required this.createdAt,
  });

  factory User.fromJson(Map<String, dynamic> json) => User(
        id: json['id'] as String,
        email: json['email'] as String,
        name: json['name'] as String? ?? '',
        avatarUrl: json['avatar_url'] as String? ?? '',
        role: json['role'] as String? ?? 'user',
        createdAt: json['created_at'] as int? ?? 0,
      );
}

class Channel {
  final String id;
  final String name;
  final String ownerId;
  final int createdAt;

  Channel({
    required this.id,
    required this.name,
    required this.ownerId,
    required this.createdAt,
  });

  factory Channel.fromJson(Map<String, dynamic> json) => Channel(
        id: json['id'] as String,
        name: json['name'] as String,
        ownerId: json['owner_id'] as String? ?? '',
        createdAt: json['created_at'] as int? ?? 0,
      );
}

class Message {
  final String id;
  final String channelId;
  final String sender;
  final String contentType;
  final String content;
  final int createdAt;

  Message({
    required this.id,
    required this.channelId,
    required this.sender,
    required this.contentType,
    required this.content,
    required this.createdAt,
  });

  factory Message.fromJson(Map<String, dynamic> json) => Message(
        id: json['id'] as String,
        channelId: json['channel_id'] as String? ?? '',
        sender: json['sender'] as String,
        contentType: json['content_type'] as String,
        content: json['content'] as String,
        createdAt: json['created_at'] as int? ?? 0,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'channel_id': channelId,
        'sender': sender,
        'content_type': contentType,
        'content': content,
        'created_at': createdAt,
      };
}

class FileInfo {
  final String name;
  final String path;
  final bool isDir;
  final int size;
  final int modTime;

  FileInfo({
    required this.name,
    required this.path,
    required this.isDir,
    required this.size,
    required this.modTime,
  });

  factory FileInfo.fromJson(Map<String, dynamic> json) => FileInfo(
        name: json['name'] as String,
        path: json['path'] as String,
        isDir: json['is_dir'] as bool? ?? false,
        size: json['size'] as int? ?? 0,
        modTime: json['mod_time'] as int? ?? 0,
      );

  bool get isMedia {
    final ext = name.split('.').last.toLowerCase();
    return _mediaExtensions.contains(ext);
  }

  bool get isImage {
    final ext = name.split('.').last.toLowerCase();
    return _imageExtensions.contains(ext);
  }

  bool get isVideo {
    final ext = name.split('.').last.toLowerCase();
    return _videoExtensions.contains(ext);
  }

  bool get isAudio {
    final ext = name.split('.').last.toLowerCase();
    return _audioExtensions.contains(ext);
  }

  static const _videoExtensions = {'mp4', 'mkv', 'avi', 'mov', 'webm', 'flv', 'wmv'};
  static const _audioExtensions = {'mp3', 'flac', 'wav', 'aac', 'ogg', 'm4a', 'wma', 'opus'};
  static const _imageExtensions = {'jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp', 'svg'};
  static const _mediaExtensions = {..._videoExtensions, ..._audioExtensions, ..._imageExtensions};
}
