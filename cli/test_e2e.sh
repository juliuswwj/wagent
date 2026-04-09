#!/usr/bin/env bash
# End-to-end tests for wagent CLI against t1 server.
# Usage: bash test_e2e.sh [server-url]
set -uo pipefail

SERVER="${1:-http://t1:8080}"
JWT_SECRET="test-secret-key-for-wagent-deploy"
CLI="./wagent"
PASS=0
FAIL=0

red()   { echo -e "\033[31m$*\033[0m"; }
green() { echo -e "\033[32m$*\033[0m"; }

assert_ok() {
    local desc="$1"
    shift
    local out
    out=$("$@" 2>&1)
    local rc=$?
    if [[ $rc -eq 0 ]]; then
        green "  PASS: $desc"
        PASS=$((PASS + 1))
    else
        red "  FAIL: $desc (exit=$rc)"
        echo "    output: $out"
        FAIL=$((FAIL + 1))
    fi
    echo "$out"
}

assert_contains() {
    local desc="$1" expected="$2" actual="$3"
    if [[ "$actual" == *"$expected"* ]]; then
        green "  PASS: $desc"
        PASS=$((PASS + 1))
    else
        red "  FAIL: $desc (expected '$expected' in output)"
        FAIL=$((FAIL + 1))
    fi
}

assert_fail() {
    local desc="$1"
    shift
    local out
    out=$("$@" 2>&1)
    local rc=$?
    if [[ $rc -ne 0 ]]; then
        green "  PASS: $desc (expected failure, exit=$rc)"
        PASS=$((PASS + 1))
    else
        red "  FAIL: $desc (expected failure but got exit=0)"
        FAIL=$((FAIL + 1))
    fi
}

# --- Generate JWT ---
generate_jwt() {
    local user_id="$1" email="$2" name="$3" role="$4"
    local now=$(date +%s)
    local exp=$((now + 86400))
    local header='{"alg":"HS256","typ":"JWT"}'
    local payload=$(printf '{"sub":"%s","email":"%s","name":"%s","role":"%s","iat":%d,"exp":%d,"jti":"%s"}' \
        "$user_id" "$email" "$name" "$role" "$now" "$exp" "cli-test-$(date +%s)")
    local h=$(echo -n "$header" | base64 -w0 | tr '+/' '-_' | tr -d '=')
    local p=$(echo -n "$payload" | base64 -w0 | tr '+/' '-_' | tr -d '=')
    local sig=$(echo -n "${h}.${p}" | openssl dgst -sha256 -hmac "$JWT_SECRET" -binary | base64 -w0 | tr '+/' '-_' | tr -d '=')
    echo "${h}.${p}.${sig}"
}

echo "========================================"
echo "  WAgent CLI End-to-End Tests"
echo "  Server: $SERVER"
echo "========================================"
echo ""

# Ensure test user exists on server
USER_ID="cli-test-user"
ssh root@t1 "sqlite3 /opt/wagent/data/wagent.db \"INSERT OR REPLACE INTO users (id, email, name, avatar_url, role, created_at) VALUES ('$USER_ID', 'cli@wagent.dev', 'CLI Tester', '', 'admin', $(date +%s));\"" 2>/dev/null
ssh root@t1 "sqlite3 /opt/wagent/data/wagent.db \"INSERT OR REPLACE INTO file_permissions (user_id, path_prefix, actions) VALUES ('$USER_ID', '/opt/wagent/data', '[\\\"browse\\\",\\\"read\\\",\\\"write\\\",\\\"rename\\\",\\\"delete\\\"]');\"" 2>/dev/null

TOKEN=$(generate_jwt "$USER_ID" "cli@wagent.dev" "CLI Tester" "admin")
FLAGS="--server $SERVER --token $TOKEN --no-color"

# ==========================================
echo "--- 1. Login ---"
OUT=$(assert_ok "wagent login" $CLI login $FLAGS)
assert_contains "login shows user" "CLI Tester" "$OUT"

# ==========================================
echo "--- 2. Me ---"
OUT=$(assert_ok "wagent me" $CLI me $FLAGS)
assert_contains "me shows email" "cli@wagent.dev" "$OUT"
assert_contains "me shows role" "admin" "$OUT"

# ==========================================
echo "--- 3. Channel Create ---"
OUT=$(assert_ok "wagent channel create" $CLI channel create --name "cli-test-channel" $FLAGS)
assert_contains "create shows channel name" "cli-test-channel" "$OUT"

# ==========================================
echo "--- 4. Channel List ---"
OUT=$(assert_ok "wagent channel list" $CLI channel list $FLAGS)
assert_contains "list shows channel" "cli-test-channel" "$OUT"

# Extract channel ID from DB (most reliable)
CH_ID=$(ssh root@t1 "sqlite3 /opt/wagent/data/wagent.db \"SELECT id FROM channels WHERE name='cli-test-channel' ORDER BY created_at DESC LIMIT 1;\"" 2>/dev/null)

if [[ -n "$CH_ID" ]]; then
    echo "   Channel ID: $CH_ID"

    # ==========================================
    echo "--- 5. Channel Info ---"
    OUT=$(assert_ok "wagent channel info" $CLI channel info "$CH_ID" $FLAGS)
    assert_contains "info shows channel" "cli-test-channel" "$OUT"

    # ==========================================
    echo "--- 6. History (empty) ---"
    OUT=$(assert_ok "wagent history" $CLI history "$CH_ID" --limit 10 $FLAGS)
    # Might be empty or have messages from previous runs
    green "  OK: history command completed"
else
    red "  SKIP: Could not get channel ID"
fi

# ==========================================
echo "--- 7. File Roots ---"
OUT=$(assert_ok "wagent file roots" $CLI file roots $FLAGS)
assert_contains "roots shows Documents" "Documents" "$OUT"
assert_contains "roots shows Media" "Media" "$OUT"

# ==========================================
echo "--- 8. File Ls ---"
# Create a test file first
ssh root@t1 "echo 'cli-test-content' > /opt/wagent/data/documents/cli-test.txt" 2>/dev/null
OUT=$(assert_ok "wagent file ls" $CLI file ls /opt/wagent/data/documents $FLAGS)
assert_contains "ls shows test file" "cli-test.txt" "$OUT"

# ==========================================
echo "--- 9. File Cat ---"
OUT=$(assert_ok "wagent file cat" $CLI file cat /opt/wagent/data/documents/cli-test.txt $FLAGS)
assert_contains "cat shows content" "cli-test-content" "$OUT"

# ==========================================
echo "--- 10. File Rename ---"
OUT=$(assert_ok "wagent file rename" $CLI file rename /opt/wagent/data/documents/cli-test.txt cli-renamed.txt $FLAGS)
# Verify renamed
OUT2=$($CLI file ls /opt/wagent/data/documents $FLAGS 2>&1)
assert_contains "rename worked" "cli-renamed.txt" "$OUT2"

# ==========================================
echo "--- 11. File Rm ---"
OUT=$(assert_ok "wagent file rm" $CLI file rm /opt/wagent/data/documents/cli-renamed.txt $FLAGS)

# ==========================================
echo "--- 12. Upload ---"
echo "upload-test-data-12345" > /tmp/wagent-upload-test.txt
OUT=$(assert_ok "wagent upload" $CLI upload /tmp/wagent-upload-test.txt /opt/wagent/data/documents/uploaded.txt $FLAGS)
assert_contains "upload complete" "Upload complete" "$OUT"

# ==========================================
echo "--- 13. Download ---"
rm -f /tmp/wagent-download-test.txt
OUT=$(assert_ok "wagent download" $CLI download /opt/wagent/data/documents/uploaded.txt /tmp/wagent-download-test.txt $FLAGS)
if [[ -f /tmp/wagent-download-test.txt ]]; then
    CONTENT=$(cat /tmp/wagent-download-test.txt)
    assert_contains "download content matches" "upload-test-data-12345" "$CONTENT"
else
    red "  FAIL: downloaded file not found"
    FAIL=$((FAIL + 1))
fi

# ==========================================
echo "--- 14. Error Handling ---"
assert_fail "invalid token rejected" $CLI me --server "$SERVER" --token "bad-token" --no-color
assert_fail "missing server rejected" $CLI me --server "http://nonexistent-host-12345:9999" --token "$TOKEN" --no-color

# Cleanup
rm -f /tmp/wagent-upload-test.txt /tmp/wagent-download-test.txt
ssh root@t1 "rm -f /opt/wagent/data/documents/uploaded.txt /opt/wagent/data/documents/cli-test.txt /opt/wagent/data/documents/cli-renamed.txt" 2>/dev/null

echo ""
echo "========================================"
echo "  Results: $PASS passed, $FAIL failed"
echo "========================================"

if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
