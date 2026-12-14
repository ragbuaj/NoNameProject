#!/bin/sh
set -eu

OUT="/usr/share/nginx/html/env-config.js"

json_escape() {
  printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr -d '\r\n'
}

AUTHORITY="${OIDC_AUTHORITY:-}"
CLIENT_ID="${OIDC_CLIENT_ID:-}"

if [ -n "$AUTHORITY" ] || [ -n "$CLIENT_ID" ]; then
  {
    printf 'window.__APP_CONFIG__ = {\n'
    if [ -n "$AUTHORITY" ] && [ -n "$CLIENT_ID" ]; then
      printf '  "VITE_OIDC_AUTHORITY": "%s",\n' "$(json_escape "$AUTHORITY")"
      printf '  "VITE_OIDC_CLIENT_ID": "%s"\n' "$(json_escape "$CLIENT_ID")"
    elif [ -n "$AUTHORITY" ]; then
      printf '  "VITE_OIDC_AUTHORITY": "%s"\n' "$(json_escape "$AUTHORITY")"
    else
      printf '  "VITE_OIDC_CLIENT_ID": "%s"\n' "$(json_escape "$CLIENT_ID")"
    fi
    printf '};\n'
  } > "$OUT"
fi
