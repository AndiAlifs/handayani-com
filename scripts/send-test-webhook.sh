#!/usr/bin/env bash
set -euo pipefail

# Sends a signed WAHA `message` webhook to the local Go gateway for testing.
# Usage: ./scripts/send-test-webhook.sh <phone> <message-text>
# Env:   WAHA_HMAC_KEY (default: waha-hmac-secret), CORE_URL (default: http://localhost:8080)

if [[ $# -lt 2 ]]; then
  echo "Usage: $0 <phone> <text>" >&2
  exit 1
fi

PHONE="$1"
shift
TEXT="$*"
HMAC_KEY="${WAHA_HMAC_KEY:-waha-hmac-secret}"
CORE_URL="${CORE_URL:-http://localhost:8080}"
MSG_ID="test-$(date +%s)-$$-$RANDOM"
TS="$(date +%s)000"

# Safely JSON-escape TEXT using python if available, else basic sed fallback.
if command -v python3 >/dev/null 2>&1; then
  ESCAPED_TEXT="$(python3 -c 'import json,sys; print(json.dumps(sys.argv[1]))' "$TEXT")"
elif command -v python >/dev/null 2>&1; then
  ESCAPED_TEXT="$(python -c 'import json,sys; print(json.dumps(sys.argv[1]))' "$TEXT")"
else
  ESCAPED_TEXT="\"${TEXT//\"/\\\"}\""
fi

CHAT_ID="${PHONE}"
if [[ "$CHAT_ID" != *@* ]]; then
  CHAT_ID="${CHAT_ID}@c.us"
fi

BODY="{\"id\":\"evt-${MSG_ID}\",\"timestamp\":${TS},\"event\":\"message\",\"session\":\"default\",\"engine\":\"WEBJS\",\"payload\":{\"id\":\"${MSG_ID}\",\"from\":\"${CHAT_ID}\",\"to\":\"self@c.us\",\"fromMe\":false,\"body\":${ESCAPED_TEXT},\"hasMedia\":false}}"

SIG="$(printf '%s' "$BODY" | openssl dgst -sha512 -hmac "$HMAC_KEY" | awk '{print $NF}')"

curl -sS -i -X POST "${CORE_URL}/api/webhooks/whatsapp" \
  -H "Content-Type: application/json" \
  -H "X-Webhook-Hmac: ${SIG}" \
  --data-raw "$BODY"
echo
