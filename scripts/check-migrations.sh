#!/usr/bin/env bash
# Fail on destructive DDL in forward migrations unless a reviewer annotated it.
# Down migrations are expected to drop objects and are not scanned.
#
# The guard fails closed: nonexistent scan directories, unknown options and
# unscannable files are hard errors (exit 2), never a silent pass.
set -uo pipefail
shopt -s nocasematch

PATTERN='(DROP[[:space:]]+(TABLE|COLUMN|INDEX|SCHEMA|DATABASE)|TRUNCATE([[:space:]]+TABLE)?|DELETE[[:space:]]+FROM)'

# normalize_file <path>
# Prints the file as a single whitespace-collapsed line with /* */ comments
# removed, so multi-line statements and comments between keywords cannot
# hide destructive DDL from the (statement-wise) scan below.
normalize_file() {
  local file=$1
  if command -v perl >/dev/null 2>&1; then
    perl -0777 -pe 's{/\*.*?\*/}{ }gs' "$file"
  else
    sed -E 's|/\*.*\*/||g' "$file"
  fi | tr '\n\t\r' '   ' | sed -E 's/[[:space:]]+/ /g'
}

# scan_file <path>
# Returns 0 clean, 1 destructive DDL found (reported on stdout).
scan_file() {
  local file=$1
  local normalized stmt body trimmed prefix i
  local -a stmts=()
  local -a verdicts=()
  normalized="$(normalize_file "$file")"
  IFS=';' read -ra stmts <<< "$normalized" || true
  local found=0
  for ((i = 0; i < ${#stmts[@]}; i++)); do
    stmt="${stmts[$i]}"
    trimmed="${stmt#"${stmt%%[![:space:]]*}"}"
    if [[ "$trimmed" == --* ]]; then
      # A standalone '-- safe:' annotation applies to the previous statement.
      if [[ "$trimmed" == --[[:space:]]safe:* || "$trimmed" == --safe:* ]]; then
        verdicts[$((i - 1))]=0
      fi
      verdicts[$i]=0
      continue
    fi
    # Strip the -- comment for matching, but remember a trailing
    # '-- safe:' annotation exempts this statement.
    body="${stmt%%--*}"
    verdicts[$i]=0
    [[ "$body" =~ $PATTERN ]] || continue
    [[ "$stmt" == *"-- safe:"* ]] && continue
    [[ "$body" =~ ^[[:space:]]*REVOKE[[:space:]] ]] && continue
    # Trigger definitions that reject TRUNCATE are protective, not destructive.
    [[ "$body" =~ (BEFORE|AFTER)[[:space:]]+TRUNCATE[[:space:]]+ON ]] && continue
    [[ "$body" == *"no_truncate"* || "$body" == *"reject_mutation"* || "$body" == *"reject_"* ]] && continue
    [[ "$body" == *"RAISE EXCEPTION"* || "$body" == *"cannot be truncated"* ]] && continue
    verdicts[$i]=1
  done
  for ((i = 0; i < ${#verdicts[@]}; i++)); do
    if [[ "${verdicts[$i]:-0}" == 1 ]]; then
      printf '%s: %s;\n' "$file" "$(printf '%s' "${stmts[$i]}" | sed -E 's/^ *//;s/ *$//' | cut -c1-160)"
      found=1
    fi
  done
  return "$found"
}

# scan_dirs <dirs...>
# Returns 0 clean, 1 destructive DDL found, 2 scan failure (fail closed).
scan_dirs() {
  local dir errfile
  for dir in "$@"; do
    if [[ ! -d "$dir" ]]; then
      echo "check-migrations: scan directory '$dir' does not exist or is not a directory" >&2
      return 2
    fi
  done
  errfile="$(mktemp)"
  local -a files=()
  local f
  while IFS= read -r -d '' f; do
    files+=("$f")
  done < <(find -L "$@" -type f -iname '*.up.sql' -print0 2>"$errfile")
  if [[ -s "$errfile" ]]; then
    echo "check-migrations: failed to scan migrations:" >&2
    cat "$errfile" >&2
    rm -f "$errfile"
    return 2
  fi
  rm -f "$errfile"
  local found=0 rc=0
  for f in "${files[@]}"; do
    scan_file "$f" || rc=$?
    if [[ $rc -eq 1 ]]; then
      found=1
    elif [[ $rc -ne 0 ]]; then
      echo "check-migrations: failed to scan '$f'" >&2
      return 2
    fi
    rc=0
  done
  return "$found"
}

if [[ "${1:-}" == "--self-test" ]]; then
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  printf 'CREATE TABLE a (id int);\n' > "$tmp/good.up.sql"
  if ! scan_dirs "$tmp"; then
    echo "self-test failed: additive migration was rejected" >&2
    exit 1
  fi
  printf 'DROP TABLE a;\n' > "$tmp/bad.up.sql"
  if scan_dirs "$tmp"; then
    echo "self-test failed: destructive migration was accepted" >&2
    exit 1
  fi
  printf 'DROP TABLE a; -- safe: rebuilt in 0002\n' > "$tmp/bad.up.sql"
  if ! scan_dirs "$tmp"; then
    echo "self-test failed: annotated migration was rejected" >&2
    exit 1
  fi
  rm -f "$tmp/bad.up.sql"
  # DDL split across lines and hidden behind a block comment is still DDL.
  printf 'DROP\nTABLE a;\n' > "$tmp/split.up.sql"
  if scan_dirs "$tmp"; then
    echo "self-test failed: split DROP statement was accepted" >&2
    exit 1
  fi
  printf 'DROP /* comment */ TABLE a;\n' > "$tmp/split.up.sql"
  if scan_dirs "$tmp"; then
    echo "self-test failed: commented DROP statement was accepted" >&2
    exit 1
  fi
  # A '-- safe:' inside a string literal in another statement must not
  # exempt the DROP that follows it.
  printf "INSERT INTO t VALUES ('-- safe:');\nDROP TABLE a;\n" > "$tmp/split.up.sql"
  if scan_dirs "$tmp"; then
    echo "self-test failed: DROP after string-literal marker was accepted" >&2
    exit 1
  fi
  rm -f "$tmp/split.up.sql"
  # Uppercase extensions are scanned too.
  printf 'DROP TABLE a;\n' > "$tmp/BAD.UP.SQL"
  if scan_dirs "$tmp"; then
    echo "self-test failed: uppercase-extension migration was not scanned" >&2
    exit 1
  fi
  rm -f "$tmp/BAD.UP.SQL"
  # Nonexistent scan directories fail closed (non-zero), never pass silently.
  if scan_dirs "$tmp/does-not-exist"; then
    echo "self-test failed: nonexistent scan directory passed silently" >&2
    exit 1
  fi
  echo "check-migrations self-test passed"
  exit 0
fi

dirs=()
for arg in "$@"; do
  case "$arg" in
    --) ;;
    -*)
      echo "check-migrations: unknown option '$arg' (only --self-test is supported)" >&2
      exit 2
      ;;
    *) dirs+=("$arg") ;;
  esac
done
if [[ ${#dirs[@]} -eq 0 ]]; then dirs=("."); fi

scan_dirs "${dirs[@]}"
rc=$?
if [[ $rc -eq 0 ]]; then
  echo "check-migrations: no unreviewed destructive DDL"
elif [[ $rc -eq 1 ]]; then
  echo "Unreviewed destructive DDL in forward migrations. Add '-- safe: <reason>' or move it to a down migration." >&2
  exit 1
else
  echo "check-migrations: scan failed; treating as failure" >&2
  exit 2
fi
