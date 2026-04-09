#!/usr/bin/env bash
set -euo pipefail

# --- Config ---
REMOTE="root@t1"
REMOTE_DIR="/opt/wagent"
LOCAL_SERVER="server"
BINARY="wagent-server"

echo "=== 1. Building Go binary ==="
cd "$(dirname "$0")/$LOCAL_SERVER"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "../$BINARY" ./cmd/server/
cd ..
echo "   Built $BINARY ($(du -h $BINARY | cut -f1))"

echo "=== 2. Preparing test config ==="
cat > config-test.yaml <<'EOF'
server:
  host: "0.0.0.0"
  port: 8080

auth:
  google:
    client_id: "test-client-id"
    client_secret: "test-client-secret"
    redirect_url: "http://localhost:8080/auth/callback"
  jwt_secret: "test-secret-key-for-wagent-deploy"
  jwt_expiry: "24h"

database:
  path: "/opt/wagent/data/wagent.db"

redis:
  addr: "localhost:6379"
  password: ""
  db: 0

llm:
  - name: "Mock"
    type: "openai"
    base_url: "http://localhost:11434"
    api_key: ""
    model: "mock"

files:
  roots:
    - name: "Documents"
      path: "/opt/wagent/data/documents"
    - name: "Media"
      path: "/opt/wagent/data/media"
EOF

echo "=== 3. Setting up remote ==="
ssh "$REMOTE" "mkdir -p $REMOTE_DIR/data/documents $REMOTE_DIR/data/media $REMOTE_DIR/data/media/photos && \
  pkill -f wagent-server 2>/dev/null || true && sleep 0.5"

echo "=== 4. Uploading files ==="
scp -q "$BINARY" config-test.yaml test.sh "$REMOTE:$REMOTE_DIR/"
ssh "$REMOTE" "chmod +x $REMOTE_DIR/$BINARY $REMOTE_DIR/test.sh"

echo "=== 5. Starting server ==="
ssh "$REMOTE" "cd $REMOTE_DIR && WAGENT_CONFIG=config-test.yaml nohup ./$BINARY > server.log 2>&1 &"
sleep 1

# Check if server is up
if ssh "$REMOTE" "curl -sf http://localhost:8080/health" > /dev/null 2>&1; then
    echo "   Server is running!"
else
    echo "   ERROR: Server failed to start. Logs:"
    ssh "$REMOTE" "cat $REMOTE_DIR/server.log"
    exit 1
fi

echo "=== 6. Running tests ==="
ssh "$REMOTE" "cd $REMOTE_DIR && bash test.sh"

echo ""
echo "=== Done ==="
echo "Server running at $REMOTE:8080"
echo "Logs: ssh $REMOTE cat $REMOTE_DIR/server.log"
echo "Stop: ssh $REMOTE pkill -f wagent-server"

# Cleanup local artifacts
rm -f "$BINARY" config-test.yaml
