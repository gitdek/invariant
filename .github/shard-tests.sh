#!/usr/bin/env bash
# Runs one shard of Go packages' tests, so a package whose tests take most of
# a job can run on several runners at once (#345).
#
#   .github/shard-tests.sh K/N [-tag TAG] [-run REGEXP] [GO TEST FLAGS...] -- PACKAGE...
#
# The packages' top-level tests are listed, dealt to the N shards by what
# they cost, and shard K runs its share (#990). -run narrows the list first.
# With -tag, only the tests that build tag adds are listed, and they're built
# with it, since a run without the tag runs the rest. A package that doesn't
# build fails the shard, rather than listing no tests.
#
# .github/test-costs.txt holds the heavy tests' seconds for each workflow job
# that runs this, by the job's id, which GitHub sets as GITHUB_JOB, since a
# test can take minutes in one job and skip in another. Every test the table
# doesn't name for the job counts 5 seconds. Heaviest first, then by package
# and name, each test goes to the shard where its package's share costs
# least so far, then to the one that costs least in all, then to the lowest
# K. Each package's share runs as a go test of its own, with its own
# -timeout, at once beside the others', so that's the share to even out. The
# deal depends on the list and the table alone, so every test runs in
# exactly one shard, a new test lands in one with no change to the workflow,
# and a stale table only costs balance. Outside GitHub Actions, set
# GITHUB_JOB to deal as a job does.
#
# The factory can't change .github/, so the table is refreshed by hand, from
# the job's shard logs of a few recent pull requests' runs. Each ends with
# the shard's slowest tests, in the seconds the table counts. Write each
# test whose median is 10 seconds or more.
set -euo pipefail
export LC_ALL=C

usage="usage: $0 K/N [-tag TAG] [-run REGEXP] [GO TEST FLAGS...] -- PACKAGE..."
shard=${1-}
[[ $shard =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] && [ "${BASH_REMATCH[1]}" -le "${BASH_REMATCH[2]}" ] || { echo "$usage" >&2; exit 2; }
k=${BASH_REMATCH[1]} n=${BASH_REMATCH[2]}
shift
tag="" run='.*' flags=()
while [ $# -gt 0 ] && [ "$1" != "--" ]; do
  case $1 in
    -tag) tag=$2; shift 2 ;;
    -run) run=$2; shift 2 ;;
    *) flags+=("$1"); shift ;;
  esac
done
[ "${1-}" = "--" ] && [ $# -gt 1 ] || { echo "$usage" >&2; exit 2; }
shift

# tests PACKAGE [GO TEST FLAGS...] prints the package's tests that -run
# matches, a line each, as "PACKAGE TEST".
tests() {
  local pkg=$1 out
  shift
  out=$(go test "$@" -list "$run" "$pkg") || { printf '%s\n' "$out" >&2; return 1; }
  printf '%s\n' "$out" | { grep -E '^(Test|Fuzz|Example)' || true; } | sort | sed "s|^|$pkg |"
}

# dir PACKAGE prints the package as the table names it: its directory from
# the module's root, without ./ or a trailing slash.
dir() {
  local p=${1#./}
  printf '%s\n' "${p%/}"
}

all=""
for pkg in "$@"; do
  plain=$(tests "$pkg")
  if [ -n "$tag" ]; then
    tagged=$(tests "$pkg" -tags "$tag")
    plain=$(comm -13 <(printf '%s\n' "$plain") <(printf '%s\n' "$tagged"))
  fi
  all+="$plain"$'\n'
done

# Each test is weighed, as "SECONDS PACKAGE TEST", sorted heaviest first, then
# by package and name, and dealt.
costs=$(dirname "${BASH_SOURCE[0]}")/test-costs.txt
mine=$(printf '%s' "$all" | awk -v job="${GITHUB_JOB-}" -v table="$costs" '
  function dir(p) { sub(/^\.\//, "", p); sub(/\/+$/, "", p); return p }
  BEGIN {
    while ((getline line < table) > 0) {
      sub(/#.*/, "", line)
      if (split(line, f) == 4 && f[1] == job) cost[dir(f[2]), f[3]] = f[4] + 0
    }
  }
  NF {
    c = 5
    if ((dir($1), $2) in cost) c = cost[dir($1), $2]
    print c, $1, $2
  }
' | sort -k1,1nr -k2,2 -k3,3 | awk -v n="$n" -v k="$k" '
  {
    best = 1
    for (s = 2; s <= n; s++)
      if (share[$2, s] + 0 < share[$2, best] + 0 || (share[$2, s] + 0 == share[$2, best] + 0 && total[s] + 0 < total[best] + 0)) best = s
    share[$2, best] += $1
    total[best] += $1
    if (best == k) print $2, $3
  }')
echo "Shard $shard runs $(printf '%s\n' "$mine" | grep -c . || true) of $(printf '%s' "$all" | grep -c . || true) tests."

# Each package's share writes go test's JSON, which keeps every event's time.
# Its output, build output included, is printed as go test would print it,
# and then the shard's slowest tests, so a test that grows shows in CI's log
# (#436): the 20 slowest, any other of 10 seconds or more, and any that
# hadn't finished when its package stopped, as a timeout stops it, in the
# seconds the table counts. A test's seconds run from its start to the line
# that gives its result, its parallel subtests included and any wait to run
# beside others left out, and top-level tests that run in parallel split the
# time they took together in proportion. The JSON's result for a test comes
# only with the line after that one, which for a parallel test can be long
# after it ended. A test that hasn't finished counts to its package's last
# event, and one still waiting to run beside others isn't listed.
events=$(mktemp -d)
trap 'rm -rf "$events"' EXIT
pids=() pkgs=()
for pkg in "$@"; do
  names=$(printf '%s\n' "$mine" | awk -v p="$pkg" '$1 == p { print $2 }' | paste -sd '|' -)
  [ -n "$names" ] || continue
  pkgs+=("$pkg")
  go test -json ${tag:+-tags "$tag"} ${flags[@]+"${flags[@]}"} -run "^($names)\$" "$pkg" > "$events/${#pkgs[@]}.json" &
  pids+=($!)
done
status=0
for pid in ${pids[@]+"${pids[@]}"}; do
  wait "$pid" || status=1
done
i=0
while [ "$i" -lt "${#pkgs[@]}" ]; do
  i=$((i + 1))
  jq -rj 'select(.Action == "output" or .Action == "build-output") | .Output // empty' "$events/$i.json"
done
# shellcheck disable=SC2016 # jq's program, with jq's variables
seconds='
  def secs: (.[0:19] + "Z" | fromdateiso8601) + ((capture("^.{19}[.](?<f>[0-9]+)") | "0." + .f | tonumber) // 0);
  (map(.Time // empty) | last) as $last
  | [.[] | select(.Test != null and (.Test | contains("/") | not))]
  | group_by(.Test)
  | map(.[0].Test as $test
      | reduce .[] as $e ({test: $test};
          if $e.Action == "run" then .run //= ($e.Time | secs)
          elif $e.Action == "pause" then .pause //= ($e.Time | secs)
          elif $e.Action == "cont" then .cont //= ($e.Time | secs)
          elif $e.Action == "pass" or $e.Action == "fail" or $e.Action == "skip" then .end = ($e.Time | secs) | .action = $e.Action
          elif $e.Action == "output" and ($e.Output // "" | startswith("--- PASS: " + $test + " ") or startswith("--- FAIL: " + $test + " ") or startswith("--- SKIP: " + $test + " ")) then .reported = ($e.Time | secs)
          else . end)
      | select(.run != null)
      | if .action != null then .end = (.reported // .end)
        elif .pause != null and .cont == null then empty
        else .end = ($last | secs) | .action = "unfinished" end
      | .parallel = (.pause != null and .cont != null)
      | .span = .end - .run - (if .parallel then .cont - .pause else 0 end))
  | map(select(.parallel)) as $parallel
  | (($parallel | map(.span) | add) // 0) as $sum
  | (if $sum > 0 then (($parallel | map(.end) | max) - ($parallel | map(.cont) | min)) / $sum else 1 end) as $part
  | .[]
  | "\((if .parallel then .span * $part else .span end) * 100 | round / 100)\t\(.action)\t\($pkg)\t\(.test)"'
if [ "${#pkgs[@]}" -gt 0 ]; then
  echo "The shard's slowest tests, in seconds:"
  # awk reads all its input, where head would close the pipe on sort, which
  # Ubuntu 26.04's sort reports as a failure (#482). The report is only
  # read, so a report that can't be made doesn't fail tests that passed,
  # and it says so when any package's part of it can't be.
  {
    i=0 made=0
    while [ "$i" -lt "${#pkgs[@]}" ]; do
      i=$((i + 1))
      jq -rs --arg pkg "$(dir "${pkgs[i - 1]}")" "$seconds" "$events/$i.json" && made=$((made + 1))
    done
    [ "$made" -eq "${#pkgs[@]}" ]
  } | sort -t $'\t' -k1,1nr -k3,3 -k4,4 | awk 'NR <= 20 || $1 >= 10 || $2 == "unfinished"' || echo "The shard's slowest tests couldn't all be read." >&2
fi
exit $status
