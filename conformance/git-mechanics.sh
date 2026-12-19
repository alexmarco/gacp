#!/usr/bin/env bash
# GACP v0.1 - Git mechanics conformance checks.
#
# This is NOT a GACP client. It verifies, against a local bare repository, the
# Git behaviours that the specification (spec/gacp-0.1.md) relies on.
# Usage: bash conformance/git-mechanics.sh
set -u

export GIT_AUTHOR_NAME=gacp GIT_AUTHOR_EMAIL=gacp@gacp.invalid
export GIT_COMMITTER_NAME=gacp GIT_COMMITTER_EMAIL=gacp@gacp.invalid

WORK=$(mktemp -d "${TMPDIR:-/tmp}/gacp.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
cd "$WORK" || exit 2

PASS=0
FAIL=0
pass() { PASS=$((PASS + 1)); echo "PASS $1"; }
fail() { FAIL=$((FAIL + 1)); echo "FAIL $1"; }
expect() { local desc=$1; shift; if "$@" >/dev/null 2>&1; then pass "$desc"; else fail "$desc"; fi; }
expect_not() { local desc=$1; shift; if "$@" >/dev/null 2>&1; then fail "$desc"; else pass "$desc"; fi; }
expect_eq() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (expected '$2', got '$3')"; fi; }

REFROOT=refs/heads/gacp/agents
EP1=$REFROOT/agent-a/e000001
EP2=$REFROOT/agent-a/e000002

# publish <repo> <ref> <name=content>...
# Builds one batch (delta tree) and a commit on top of <ref>, without a working tree.
publish() {
  local repo=$1 ref=$2
  shift 2
  export GIT_INDEX_FILE="$WORK/$repo/.git/gacp-index.tmp"
  rm -f "$GIT_INDEX_FILE"
  local kv name blob tree parent commit
  for kv in "$@"; do
    name=${kv%%=*}
    blob=$(printf '%s\n' "${kv#*=}" | git -C "$WORK/$repo" hash-object -w --stdin)
    git -C "$WORK/$repo" update-index --add --cacheinfo "100644,$blob,messages/$name.json"
  done
  tree=$(git -C "$WORK/$repo" write-tree)
  parent=$(git -C "$WORK/$repo" rev-parse -q --verify "$ref" || true)
  # shellcheck disable=SC2086
  commit=$(git -C "$WORK/$repo" commit-tree "$tree" ${parent:+-p $parent} -m "gacp: batch")
  if [ -n "$parent" ]; then
    git -C "$WORK/$repo" update-ref "$ref" "$commit" "$parent"
  else
    git -C "$WORK/$repo" update-ref "$ref" "$commit" ""
  fi
  unset GIT_INDEX_FILE
}

# read_range <repo> <rev-range-or-tip>
# Prints message file names, oldest batch first (first-parent), reading each commit tree.
read_range() {
  local repo=$1 range=$2 c
  for c in $(git -C "$WORK/$repo" rev-list --reverse --first-parent $range); do
    git -C "$WORK/$repo" ls-tree --name-only "$c" messages/ | sed 's#^messages/##'
  done
}

# reconcile <repo> <ref>
# Re-creates the local-only commits of <ref> on top of the remote tip, keeping each tree.
reconcile() {
  local repo=$1 ref=$2 tip pending new c tree
  git -C "$WORK/$repo" fetch -q origin "+$ref:refs/remotes/o/tip"
  tip=$(git -C "$WORK/$repo" rev-parse refs/remotes/o/tip)
  pending=$(git -C "$WORK/$repo" rev-list --reverse --first-parent "refs/remotes/o/tip..$ref")
  new=$tip
  for c in $pending; do
    tree=$(git -C "$WORK/$repo" rev-parse "$c^{tree}")
    new=$(git -C "$WORK/$repo" commit-tree "$tree" -p "$new" -m "gacp: batch (reparented)")
  done
  git -C "$WORK/$repo" update-ref "$ref" "$new"
}

git init -q --bare hub.git
git clone -q hub.git a 2>/dev/null
git clone -q hub.git b 2>/dev/null

echo "== C01 delta-tree batches without a working tree"
publish a $EP1 m1=one m2=two m3=three
publish a $EP1 m4=four
tip=$(git -C a rev-parse $EP1)
first=$(git -C a rev-list --max-parents=0 $EP1)
expect_eq "C01a first batch tree has 3 messages" 3 "$(git -C a ls-tree -r --name-only "$first" | wc -l | tr -d ' ')"
expect_eq "C01b second batch tree has only its own message" 1 "$(git -C a ls-tree -r --name-only "$tip" | wc -l | tr -d ' ')"
expect_eq "C01c second batch has the first as parent" "$first" "$(git -C a rev-parse "$tip^")"

echo "== C02 push is idempotent"
expect "C02a first push succeeds" git -C a push -q origin $EP1:$EP1
expect "C02b repeated push of the same commit succeeds" git -C a push -q origin $EP1:$EP1
expect_eq "C02c remote ref equals local tip" "$tip" "$(git -C a ls-remote origin $EP1 | cut -f1)"

echo "== C03 incremental read with a cursor"
git -C b fetch -q origin "+$REFROOT/*:refs/remotes/gacp/agents/*"
rtip=refs/remotes/gacp/agents/agent-a/e000001
expect_eq "C03a cursor at first batch yields only the second" "m4.json" "$(read_range b "$first..$rtip" | tr '\n' ' ' | sed 's/ $//')"
expect_eq "C03b no cursor yields all 4 messages" 4 "$(read_range b "$rtip" | wc -l | tr -d ' ')"

echo "== C04 non-fast-forward rejection and conflict-free reconciliation"
git clone -q hub.git x 2>/dev/null
git clone -q hub.git y 2>/dev/null
git -C x fetch -q origin "+$EP1:$EP1"
git -C y fetch -q origin "+$EP1:$EP1"
publish x $EP1 mx=from-x
publish y $EP1 my=from-y
expect "C04a first writer pushes" git -C x push -q origin $EP1:$EP1
expect_not "C04b second writer is rejected (non-fast-forward)" git -C y push -q origin $EP1:$EP1
reconcile y $EP1
expect "C04c second writer pushes after reconciliation" git -C y push -q origin $EP1:$EP1
git -C b fetch -q origin "+$REFROOT/*:refs/remotes/gacp/agents/*"
expect_eq "C04d no message lost or duplicated" 6 "$(read_range b "$rtip" | sort -u | wc -l | tr -d ' ')"

echo "== C05 ref naming: a stream ref and its epoch refs cannot share a prefix"
c=$(git -C a rev-parse $EP1)
expect "C05a flat ref gacp/agents/z can be created" git -C a update-ref $REFROOT/z "$c"
expect_not "C05b gacp/agents/z/e000001 cannot coexist with gacp/agents/z" git -C a update-ref $REFROOT/z/e000001 "$c"

echo "== C06 shallow clones do not provide a snapshot of delta-tree streams"
git clone -q --depth 1 --no-single-branch "file://$WORK/hub.git" shallow 2>/dev/null
git -C shallow fetch -q --depth 1 origin "$EP1:refs/remotes/s/e1"
expect_eq "C06a depth-1 fetch exposes only the last batch" 1 "$(git -C shallow ls-tree -r --name-only refs/remotes/s/e1 | wc -l | tr -d ' ')"

echo "== C07 append-only enforcement with generic server-side settings"
git -C hub.git config receive.denyNonFastForwards true
git -C hub.git config receive.denyDeletes true
git -C a fetch -q origin "+$EP1:$EP1"
rewritten=$(git -C a commit-tree "$(git -C a rev-parse "$EP1^{tree}")" -m "rewritten history")
expect_not "C07a force push over an existing stream is rejected" git -C a push -q --force origin "$rewritten:$EP1"
expect_not "C07b deleting a stream ref is rejected" git -C a push -q origin ":$EP1"
publish a $EP1 m5=five
expect "C07c a fast-forward publish is still accepted" git -C a push -q origin $EP1:$EP1

echo "== C08 epoch rotation"
git -C a fetch -q origin "+$EP1:$EP1"
old_tip=$(git -C a rev-parse $EP1)
publish a $EP2 header="epoch.opened previous=$old_tip"
expect "C08a a new epoch ref coexists with the old one" git -C a push -q origin $EP2:$EP2
expect_eq "C08b both epochs are listed by ls-remote" 2 "$(git -C a ls-remote origin "$REFROOT/agent-a/*" | wc -l | tr -d ' ')"

echo
echo "Result: $PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
