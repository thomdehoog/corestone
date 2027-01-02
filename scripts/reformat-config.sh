#!/usr/bin/env bash
# Rewrites every configuration file of a repository through the server, so
# that all of them are stored in the one format (docs/CONFIGURATION.md):
# JSON indented with one value per line, icons with one element per line.
# Needed once for files that came in by a push, or were saved before the
# server formatted them. Files already in the format are left alone (no
# commit). Each rewritten file is one commit.
#
#   scripts/reformat-config.sh [http://127.0.0.1:8080]
#
# Signs in as an admin: CORESTONE_EMAIL and CORESTONE_PASSWORD, or asked for.
# Against a server without sign-in (-auth none) leave both empty.
set -euo pipefail
url="${1:-http://127.0.0.1:8080}"
jar="$(mktemp)"; trap 'rm -f "$jar"' EXIT

email="${CORESTONE_EMAIL-}"; password="${CORESTONE_PASSWORD-}"
if [ -z "${CORESTONE_EMAIL+x}" ]; then read -r -p "Admin email (empty: no sign-in): " email; fi
if [ -n "$email" ]; then
  if [ -z "$password" ]; then read -r -s -p "Password: " password; echo; fi
  python3 -c 'import json,sys; print(json.dumps({"email":sys.argv[1],"password":sys.argv[2]}))' "$email" "$password" |
    curl -sfS -c "$jar" -H 'Content-Type: application/json' -d @- "$url/api/auth/login" >/dev/null || { echo "sign-in failed" >&2; exit 1; }
fi

changed=0; same=0; failed=0
# fields are separated by a character that is no whitespace: the root's scope is empty
while IFS='|' read -r scope name etag; do
  q="scope=$(python3 -c 'import urllib.parse,sys; print(urllib.parse.quote(sys.argv[1], safe=""))' "$scope")&path=$(python3 -c 'import urllib.parse,sys; print(urllib.parse.quote(sys.argv[1], safe=""))' "$name")"
  body="$(mktemp)"
  curl -sfS -b "$jar" -o "$body" "$url/api/config?$q"
  new="$(curl -sS -b "$jar" -X PUT -H 'Content-Type: application/json' -H "If-Match: \"$etag\"" --data-binary @"$body" "$url/api/config?$q" |
    python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("etag") or "ERROR "+str(d.get("error")))')"
  rm -f "$body"
  where="${scope:-(root)}"
  case "$new" in
    ERROR*) echo "failed   $where  $name: ${new#ERROR }" >&2; failed=$((failed+1));;
    "$etag") same=$((same+1));;
    *) echo "formatted  $where  $name"; changed=$((changed+1));;
  esac
done < <(curl -sfS -b "$jar" "$url/api/config?all=true" |
  python3 -c 'import json,sys; [print(f["scope"], f["name"], f["etag"], sep="|") for f in json.load(sys.stdin)["files"] if f["valid"]]')
echo "$changed formatted, $same already in the format, $failed failed"
[ "$failed" -eq 0 ]
