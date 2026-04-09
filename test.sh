#!/usr/bin/env bash
set -uo pipefail

BASE="http://localhost:8080"
PASS=0
FAIL=0
JWT_SECRET="test-secret-key-for-wagent-deploy"

red()   { echo -e "\033[31m$*\033[0m"; }
green() { echo -e "\033[32m$*\033[0m"; }

assert_eq() {
    local desc="$1" expected="$2" actual="$3"
    if [[ "$actual" == *"$expected"* ]]; then
        green "  PASS: $desc"
        PASS=$((PASS + 1))
    else
        red "  FAIL: $desc (expected '$expected', got '$actual')"
        FAIL=$((FAIL + 1))
    fi
}

assert_code() {
    local desc="$1" expected="$2" actual="$3"
    if [[ "$actual" == "$expected" ]]; then
        green "  PASS: $desc (HTTP $actual)"
        PASS=$((PASS + 1))
    else
        red "  FAIL: $desc (expected HTTP $expected, got HTTP $actual)"
        FAIL=$((FAIL + 1))
    fi
}

# --- Generate JWT token for test user ---
generate_jwt() {
    local user_id="$1" email="$2" name="$3" role="$4"
    local now=$(date +%s)
    local exp=$((now + 86400))

    # JWT header and payload
    local header='{"alg":"HS256","typ":"JWT"}'
    local payload=$(printf '{"sub":"%s","email":"%s","name":"%s","role":"%s","iat":%d,"exp":%d,"jti":"%s"}' \
        "$user_id" "$email" "$name" "$role" "$now" "$exp" "test-$(date +%s)")

    # Base64url encode
    local h=$(echo -n "$header" | base64 -w0 | tr '+/' '-_' | tr -d '=')
    local p=$(echo -n "$payload" | base64 -w0 | tr '+/' '-_' | tr -d '=')

    # HMAC-SHA256 signature
    local sig=$(echo -n "${h}.${p}" | openssl dgst -sha256 -hmac "$JWT_SECRET" -binary | base64 -w0 | tr '+/' '-_' | tr -d '=')

    echo "${h}.${p}.${sig}"
}

echo "========================================"
echo "  WAgent Integration Tests"
echo "========================================"
echo ""

# ==========================================
echo "--- 1. Health Check ---"
RESP=$(curl -sf "$BASE/health" 2>&1 || echo "FAIL")
assert_eq "GET /health returns ok" '"status":"ok"' "$RESP"

# ==========================================
echo "--- 2. Auth: Unauthenticated Access ---"
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$BASE/api/me")
assert_code "GET /api/me without token → 401" "401" "$CODE"

CODE=$(curl -s -o /dev/null -w "%{http_code}" "$BASE/api/channels")
assert_code "GET /api/channels without token → 401" "401" "$CODE"

# ==========================================
echo "--- 3. Seed test user in DB ---"
# Insert test user directly into SQLite
USER_ID="test-user-001"
sqlite3 /opt/wagent/data/wagent.db "INSERT OR REPLACE INTO users (id, email, name, avatar_url, role, created_at) VALUES ('$USER_ID', 'test@wagent.dev', 'Test User', '', 'admin', $(date +%s));"
echo "   Seeded user: $USER_ID"

# Generate JWT
TOKEN=$(generate_jwt "$USER_ID" "test@wagent.dev" "Test User" "admin")
AUTH="Authorization: Bearer $TOKEN"
echo "   Generated JWT token"

# ==========================================
echo "--- 4. Auth: Authenticated Access ---"
RESP=$(curl -sf -H "$AUTH" "$BASE/api/me" 2>&1)
assert_eq "GET /api/me returns user email" "test@wagent.dev" "$RESP"
assert_eq "GET /api/me returns user name" "Test User" "$RESP"

# ==========================================
echo "--- 5. Channels CRUD ---"

# Create channel
RESP=$(curl -sf -X POST -H "$AUTH" -H "Content-Type: application/json" \
    -d '{"name":"test-channel-1"}' "$BASE/api/channels" 2>&1)
assert_eq "POST /api/channels creates channel" "test-channel-1" "$RESP"
CH_ID=$(echo "$RESP" | grep -o '"id":"[^"]*"' | head -1 | cut -d'"' -f4)
echo "   Created channel: $CH_ID"

# List channels
RESP=$(curl -sf -H "$AUTH" "$BASE/api/channels" 2>&1)
assert_eq "GET /api/channels lists channels" "$CH_ID" "$RESP"

# Get single channel
RESP=$(curl -sf -H "$AUTH" "$BASE/api/channels/$CH_ID" 2>&1)
assert_eq "GET /api/channels/:id returns channel" "$CH_ID" "$RESP"

# Create second user and add as member
USER2_ID="test-user-002"
sqlite3 /opt/wagent/data/wagent.db "INSERT OR REPLACE INTO users (id, email, name, avatar_url, role, created_at) VALUES ('$USER2_ID', 'user2@wagent.dev', 'User Two', '', 'user', $(date +%s));"
CODE=$(curl -s -o /dev/null -w "%{http_code}" -X POST -H "$AUTH" -H "Content-Type: application/json" \
    -d "{\"user_id\":\"$USER2_ID\",\"role\":\"member\"}" "$BASE/api/channels/$CH_ID/members")
assert_code "POST /api/channels/:id/members adds member" "204" "$CODE"

# ==========================================
echo "--- 6. WebSocket Connection ---"

# Test WebSocket handshake (upgrade request)
CODE=$(curl -s -o /dev/null -w "%{http_code}" \
    -H "Connection: Upgrade" -H "Upgrade: websocket" \
    -H "Sec-WebSocket-Version: 13" -H "Sec-WebSocket-Key: dGVzdA==" \
    "$BASE/ws?token=$TOKEN")
# Should get 101 (upgrade) or at least not 401/404
if [[ "$CODE" == "101" || "$CODE" == "426" ]]; then
    green "  PASS: WebSocket endpoint accepts upgrade (HTTP $CODE)"
    PASS=$((PASS + 1))
else
    # curl without proper WS can't fully handshake, check it's not auth error
    if [[ "$CODE" != "401" && "$CODE" != "404" ]]; then
        green "  PASS: WebSocket endpoint reachable (HTTP $CODE)"
        PASS=$((PASS + 1))
    else
        red "  FAIL: WebSocket endpoint (HTTP $CODE)"
        FAIL=$((FAIL + 1))
    fi
fi

# Test WS without token
CODE=$(curl -s -o /dev/null -w "%{http_code}" \
    -H "Connection: Upgrade" -H "Upgrade: websocket" \
    -H "Sec-WebSocket-Version: 13" -H "Sec-WebSocket-Key: dGVzdA==" \
    "$BASE/ws")
# Without token should fail in some way (server may read the WS but close it)
echo "   WebSocket without token: HTTP $CODE (server validates at WS level)"

# ==========================================
echo "--- 7. File Operations Setup ---"

# Create test files
echo "Hello WAgent" > /opt/wagent/data/documents/test.txt
mkdir -p /opt/wagent/data/documents/subdir
echo "Nested file" > /opt/wagent/data/documents/subdir/nested.txt
echo "Binary test" > /opt/wagent/data/media/sample.txt

# Grant file permissions to test user
sqlite3 /opt/wagent/data/wagent.db "INSERT OR REPLACE INTO file_permissions (user_id, path_prefix, actions) VALUES ('$USER_ID', '/opt/wagent/data/documents', '[\"browse\",\"read\",\"write\",\"rename\",\"delete\"]');"
sqlite3 /opt/wagent/data/wagent.db "INSERT OR REPLACE INTO file_permissions (user_id, path_prefix, actions) VALUES ('$USER_ID', '/opt/wagent/data/media', '[\"browse\",\"read\",\"write\",\"rename\",\"delete\"]');"
green "  OK: Test files and permissions created"

# ==========================================
echo "--- 8. Media Streaming ---"

# Create a test media file
dd if=/dev/urandom bs=1024 count=10 of=/opt/wagent/data/media/test.bin 2>/dev/null
CODE=$(curl -s -o /dev/null -w "%{http_code}" -H "$AUTH" "$BASE/media/stream?path=/opt/wagent/data/media/test.bin")
assert_code "GET /media/stream serves file" "200" "$CODE"

# Range request
CODE=$(curl -s -o /dev/null -w "%{http_code}" -H "$AUTH" -H "Range: bytes=0-511" \
    "$BASE/media/stream?path=/opt/wagent/data/media/test.bin")
assert_code "GET /media/stream with Range header" "206" "$CODE"

# Unauthorized media access
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$BASE/media/stream?path=/opt/wagent/data/media/test.bin")
assert_code "GET /media/stream without auth → 401" "401" "$CODE"

# ==========================================
echo "--- 9. OAuth2 Redirect ---"
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$BASE/auth/login")
assert_code "GET /auth/login redirects to Google" "307" "$CODE"

# ==========================================
echo "--- 10. Edge Cases ---"

# Invalid JWT
CODE=$(curl -s -o /dev/null -w "%{http_code}" -H "Authorization: Bearer invalid.token.here" "$BASE/api/me")
assert_code "Invalid JWT → 401" "401" "$CODE"

# Non-existent channel
CODE=$(curl -s -o /dev/null -w "%{http_code}" -H "$AUTH" "$BASE/api/channels/nonexistent-id")
if [[ "$CODE" == "404" || "$CODE" == "403" ]]; then
    green "  PASS: Non-existent channel → HTTP $CODE"
    PASS=$((PASS + 1))
else
    red "  FAIL: Non-existent channel (expected 404/403, got $CODE)"
    FAIL=$((FAIL + 1))
fi

# Missing request body
CODE=$(curl -s -o /dev/null -w "%{http_code}" -X POST -H "$AUTH" "$BASE/api/channels")
assert_code "POST /api/channels without body → 400" "400" "$CODE"

# CORS headers
CORS=$(curl -sf -I -X OPTIONS "$BASE/health" 2>&1 | grep -i "access-control-allow-origin" || echo "")
if [[ -n "$CORS" ]]; then
    green "  PASS: CORS headers present"
    PASS=$((PASS + 1))
else
    red "  FAIL: CORS headers missing"
    FAIL=$((FAIL + 1))
fi

# ==========================================
echo ""
echo "========================================"
echo "  Results: $PASS passed, $FAIL failed"
echo "========================================"

if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
