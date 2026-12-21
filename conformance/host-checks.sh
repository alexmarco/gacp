#!/usr/bin/env bash
# GACP v0.1 - Git host checks (requirements H1, H4 and H5 of spec/gacp-0.1.md, section 16).
#
# Pushes throw-away orphan branches to a REAL remote and deletes them afterwards.
# Safety rules enforced by this script:
#   - it only pushes or deletes refs named refs/heads/gacp/members/zz-check-*;
#   - it never clones or fetches the remote and never touches any other ref;
#   - it compares all other refs before and after and reports any difference.
#
# Usage: bash conformance/host-checks.sh <remote-url>
# H2 and H3 (own account per member, per-member write permissions) need a second
# identity and host administration; they are reported as NOT TESTED.
set -u

URL=${1:?usage: host-checks.sh <remote-url>}
export GIT_AUTHOR_NAME=gacp GIT_AUTHOR_EMAIL=gacp@gacp.invalid
export GIT_COMMITTER_NAME=gacp GIT_COMMITTER_EMAIL=gacp@gacp.invalid
export GIT_SSH_COMMAND="${GIT_SSH_COMMAND:-ssh -o BatchMode=yes -o ConnectTimeout=20}"

MEMBER="zz-check-$(date +%s)-$RANDOM"
PREFIX="refs/heads/gacp/members/$MEMBER"
EP1="$PREFIX/e000001"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/gacp-host.XXXXXX")
cd "$WORK" || exit 2
git init -q .

OK=0
BAD=0
res() { echo "$1 $2"; }

# guarded push: refuses anything outside the test namespace
gpush() {
  local refspec=$1 dst=${1##*:}
  case "$dst" in
    "$PREFIX"|"$PREFIX"/*) ;;
    *) echo "REFUSED to push outside test namespace: $dst" >&2; return 99 ;;
  esac
  shift
  git push -q "$@" "$URL" "$refspec" >/dev/null 2>&1
}

others() { git ls-remote --heads "$URL" 2>/dev/null | grep -v 'refs/heads/gacp/members/zz-check-' | sort; }

cleanup() {
  local r
  for r in $(git ls-remote "$URL" "$PREFIX*" 2>/dev/null | cut -f2); do
    gpush ":$r" || true
  done
  echo
  echo "== Cleanup"
  left=$(git ls-remote "$URL" "$PREFIX*" 2>/dev/null | wc -l | tr -d ' ')
  echo "test refs left on the remote: $left"
  if [ "$left" -gt 0 ]; then
    echo "A delete restriction is probably active (H5). Remove it, then delete these refs:"
    git ls-remote "$URL" "$PREFIX*" 2>/dev/null | cut -f2
  fi
  if [ "$(others | sha256sum)" = "$BEFORE" ]; then
    echo "all other refs unchanged"
  else
    echo "WARNING: other refs differ from the initial snapshot"
  fi
  cd / && rm -rf "$WORK"
}
trap cleanup EXIT

BEFORE=$(others | sha256sum)
EMPTY=$(git mktree </dev/null)
C1=$(git commit-tree "$EMPTY" -m "gacp host check 1")
C2=$(git commit-tree "$EMPTY" -p "$C1" -m "gacp host check 2")
REWRITTEN=$(git commit-tree "$EMPTY" -m "gacp host check rewritten")
git update-ref refs/heads/local "$C1"

echo "Remote: $URL"
echo "Test member: $MEMBER"
echo

echo "== H1 branches under gacp/members/<member>/<epoch>"
if gpush "$C1:$EP1"; then res PASS "H1a nested branch created"; OK=$((OK+1)); else res FAIL "H1a nested branch created"; BAD=$((BAD+1)); fi
if gpush "$C2:$EP1"; then res PASS "H1b fast-forward publish accepted"; OK=$((OK+1)); else res FAIL "H1b fast-forward publish accepted"; BAD=$((BAD+1)); fi
if gpush "$C2:$EP1"; then res PASS "H1c repeated push of the same commit is harmless"; OK=$((OK+1)); else res FAIL "H1c repeated push of the same commit is harmless"; BAD=$((BAD+1)); fi
tip=$(git ls-remote "$URL" "$EP1" | cut -f1)
if [ "$tip" = "$C2" ]; then res PASS "H1d ls-remote glob returns the published tip"; OK=$((OK+1)); else res FAIL "H1d ls-remote glob returns the published tip"; BAD=$((BAD+1)); fi
if gpush "$C1:$PREFIX"; then res FAIL "H1e flat ref cannot coexist with its epoch refs"; BAD=$((BAD+1)); else res PASS "H1e flat ref cannot coexist with its epoch refs"; OK=$((OK+1)); fi

echo "== H4 non-fast-forward updates"
if gpush "$REWRITTEN:$EP1" --force; then res "NOT ENFORCED" "H4 force push is accepted: add a branch restriction for gacp/members/*"; else res PASS "H4 force push rejected"; OK=$((OK+1)); fi

echo "== H5 branch deletion"
if gpush ":$EP1"; then res "NOT ENFORCED" "H5 deleting a stream branch is accepted: add a delete restriction for gacp/members/*"; else res PASS "H5 deletion rejected"; OK=$((OK+1)); fi

echo "== H2 / H3"
res "NOT TESTED" "H2 own account per member"
res "NOT TESTED" "H3 write access limited to the member's account"

echo
echo "Result: $OK passed, $BAD failed (H4/H5 'NOT ENFORCED' means the host has no such restriction configured)"
[ "$BAD" -eq 0 ]
