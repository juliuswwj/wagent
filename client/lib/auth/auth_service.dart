import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';
import '../models/models.dart';

class AuthService {
  final String baseUrl;
  String? _token;
  User? _user;

  String? get token => _token;
  User? get user => _user;
  bool get isLoggedIn => _token != null;

  AuthService({required this.baseUrl});

  Future<void> init() async {
    final prefs = await SharedPreferences.getInstance();
    _token = prefs.getString('auth_token');
    if (_token != null) {
      await _fetchMe();
    }
  }

  Future<String?> getLoginUrl() async {
    // Return the OAuth login URL for the server
    return '$baseUrl/auth/login';
  }

  Future<bool> loginWithToken(String token) async {
    _token = token;
    final success = await _fetchMe();
    if (success) {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setString('auth_token', token);
    } else {
      _token = null;
    }
    return success;
  }

  Future<bool> _fetchMe() async {
    try {
      final resp = await http.get(
        Uri.parse('$baseUrl/api/me'),
        headers: {'Authorization': 'Bearer $_token'},
      );
      if (resp.statusCode == 200) {
        _user = User.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
        return true;
      }
    } catch (e) {
      debugPrint('Auth fetchMe error: $e');
    }
    return false;
  }

  Map<String, String> get authHeaders => {
        if (_token != null) 'Authorization': 'Bearer $_token',
      };

  Future<void> logout() async {
    _token = null;
    _user = null;
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove('auth_token');
  }
}
