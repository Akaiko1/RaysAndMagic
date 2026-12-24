#!/usr/bin/env bash
set -euo pipefail

# Every discovered top-level test, example and fuzz seed of internal/game and
# every other package belongs to exactly one shard, planned by measured race time
# (race-shard-plan.py) so the heavy ones spread out. Keep subtests with their
# parent and preserve Go's execution order.
if [[ $# != 2 || ! $1 =~ ^(0|[1-9][0-9]*)$ || ! $2 =~ ^[1-9][0-9]*$ ]]; then
  echo "Usage: $0 SHARD_INDEX SHARD_COUNT (zero-based index)" >&2
  exit 2
fi
shard=$1
shards=$2
if (( shard >= shards )); then
  echo "Shard index must be smaller than shard count" >&2
  exit 2
fi

# The YAML parser itself is not watched for races: reading text byte by byte is
# ten times slower under the detector, and all it shares between goroutines is
# one locked cache. Everything our code does with the result stays watched.
race_test=(go test -race "-gcflags=gopkg.in/yaml.v3=-race=false")
game_package=./internal/game
script_dir=$(cd "$(dirname "$0")" && pwd)
weights=${RACE_TEST_WEIGHTS:-$script_dir/race-test-seconds.txt}
listing=$("${race_test[@]}" -list '^(Test|Example|Fuzz)' "$game_package")
if ! grep -qE '^(Test|Example|Fuzz)' <<< "$listing"; then
  echo "No game tests discovered" >&2
  exit 1
fi
# Resolve import paths instead of hardcoding the module name. Discovery must
# succeed before starting tests, so a failed go list cannot drop coverage.
game_import=$(go list "$game_package")
package_listing=$(go list ./...)
other_packages=$(awk -v game="$game_import" 'NF && $0 != game { print "pkg:" $0 }' <<< "$package_listing")
selected=$(printf '%s\n' "$listing" "$other_packages" | python3 "$script_dir/race-shard-plan.py" "$shard" "$shards" "$weights")
if [[ -z $selected ]]; then
  echo "Nothing selected for shard $shard/$shards" >&2
  exit 1
fi

tests=()
packages=()
while IFS= read -r item; do
  if [[ $item == pkg:* ]]; then
    packages+=("${item#pkg:}")
  else
    tests+=("$item")
  fi
done <<< "$selected"
echo "Running shard $shard/$shards (${#tests[@]} top-level game tests, ${#packages[@]} other packages)"
if (( ${#tests[@]} )); then
  pattern="^($(IFS='|'; echo "${tests[*]}"))$"
  "${race_test[@]}" -count=1 -timeout 15m -run "$pattern" "$game_package"
fi
if (( ${#packages[@]} )); then
  "${race_test[@]}" -count=1 -timeout 15m "${packages[@]}"
fi
