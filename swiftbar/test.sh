#!/bin/bash
# Tests for swiftbar/local-llm-bar.2s.sh. A fake curl first on PATH stands in for the box.
cd "$(dirname "$0")" || exit 1
PLUGIN="$(pwd)/local-llm-bar.2s.sh"
FIXED="GPU 61C 120W 45% | tok/s 23.4"

TMP=$(mktemp -d) || exit 1
trap 'rm -rf "$TMP"' EXIT
BIN="$TMP/bin"
LOG="$TMP/curl.log"
mkdir -p "$BIN"
cat > "$BIN/curl" <<'EOF'
#!/bin/bash
printf '%s\n' "$*" >> "$CURL_LOG"
if [ "$FAKE_CURL" = up ]; then
  printf '%s\n' "$FIXED_LINE"
  exit 0
fi
exit 7
EOF
chmod +x "$BIN/curl"

FAILS=0

# run_plugin VAR=val ...: BOX is always unset first, then the given vars are set.
run_plugin() {
  : > "$LOG"
  OUT=$(env -u BOX PATH="$BIN:$PATH" CURL_LOG="$LOG" FIXED_LINE="$FIXED" "$@" \
    bash "$PLUGIN" 2>"$TMP/err")
  RC=$?
}

check() { # check NAME TEST-EXPRESSION: PASS when the expression is true
  if eval "$2"; then
    echo "PASS $1"
  else
    echo "FAIL $1"
    FAILS=$((FAILS + 1))
  fi
}

# Case 1: box down (curl exits 7) -> empty stdout, exit 0.
run_plugin FAKE_CURL=down BOX=h:1
check "box down: stdout empty" "[ -z \"\$OUT\" ]"
check "box down: exit 0" "[ $RC -eq 0 ]"

# Case 2: box up -> stdout is the fixed line, exit 0.
run_plugin FAKE_CURL=up BOX=h:1
check "box up: stdout == fixed line" "[ \"\$OUT\" = \"\$FIXED\" ]"
check "box up: exit 0" "[ $RC -eq 0 ]"

# Case 3: BOX unset -> empty stdout, exit 0, curl not called.
run_plugin FAKE_CURL=up
check "BOX unset: stdout empty" "[ -z \"\$OUT\" ]"
check "BOX unset: exit 0" "[ $RC -eq 0 ]"
check "BOX unset: curl not called" "[ ! -s \"\$LOG\" ]"

# Case 4: curl args include --max-time 1 and the swiftbar URL.
run_plugin FAKE_CURL=up BOX=h:1
check "args: --max-time 1" "grep -qF -- '--max-time 1' \"\$LOG\""
check "args: http://h:1/swiftbar" "grep -qF -- 'http://h:1/swiftbar' \"\$LOG\""

echo
if [ "$FAILS" -eq 0 ]; then
  echo "ALL PASS"
else
  echo "$FAILS FAILED"
fi
[ "$FAILS" -eq 0 ]
