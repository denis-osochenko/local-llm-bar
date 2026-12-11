#!/bin/bash
# Checks the systemd unit, env example and that README's flags table matches `go run . -h`.
set -u
cd "$(dirname "$0")/.."
fail=0
bad() { echo "FAIL: $*"; fail=1; }

unit=deploy/local-llm-bar.service
[ -f "$unit" ] || bad "missing $unit"
[ -f deploy/local-llm-bar.env.example ] || bad "missing deploy/local-llm-bar.env.example"
[ -f README.md ] || bad "missing README.md"
[ "$fail" = 0 ] || exit 1

if command -v systemd-analyze >/dev/null 2>&1; then
  systemd-analyze verify "$unit" || bad "systemd-analyze verify"
else
  for k in '^ExecStart=' '^User=' '^NoNewPrivileges=yes'; do
    grep -q "$k" "$unit" || bad "unit lacks $k"
  done
fi
grep -q '^ARGS=' deploy/local-llm-bar.env.example || bad "env example lacks ARGS="

want=$(go run . -h 2>&1 | sed -n 's/^  -\([a-z-]*\).*/\1/p' | sort)
have=$(sed -n 's/^| `-\([a-z-]*\)`.*/\1/p' README.md | sort)
[ -n "$want" ] || bad "no flags parsed from -h"
if [ "$want" != "$have" ]; then
  bad "README flags differ from -h"
  echo "want: $want" | tr '\n' ' '; echo
  echo "have: $have" | tr '\n' ' '; echo
fi

[ "$fail" = 0 ] && echo PASS
exit "$fail"
