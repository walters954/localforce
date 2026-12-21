#!/usr/bin/env bash
# Run one shard of a Go test package.
#
# Usage: scripts/ci-shard-test.sh PACKAGE INDEX COUNT
#
# PACKAGE is a directory such as ./internal/vm. INDEX is zero-based and less
# than COUNT. The COUNT shards of a package together run every top-level Test
# and Fuzz function exactly once.
#
# ./internal/apextest uses its own duration-balanced split
# (GLADE_APEXTEST_SHARD=INDEX/COUNT, see internal/apextest/shard_test.go).
# Every other package is planned by scripts/internal/cishard from the test
# binary's -test.list output, weighted by the package's checked-in
# testdata/shard_durations.json when it has one. The selected names run in
# chunks so no single -test.run argument grows past the kernel's argument
# size limit.
#
# GO_TEST_TIMEOUT (default 0, no limit) sets the test timeout.
set -euo pipefail

if [[ "$#" -ne 3 ]]; then
	echo "usage: scripts/ci-shard-test.sh PACKAGE INDEX COUNT" >&2
	exit 2
fi
package="$1"
index="$2"
count="$3"
if ! [[ "$index" =~ ^[0-9]+$ && "$count" =~ ^[1-9][0-9]*$ ]] || ((index >= count)); then
	echo "ci-shard-test: invalid shard ${index}/${count}" >&2
	exit 2
fi

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
timeout="${GO_TEST_TIMEOUT:-0}"
package_dir="${package#./}"
if [[ ! -d "$package_dir" ]]; then
	echo "ci-shard-test: no package directory $package" >&2
	exit 2
fi

if [[ "$package_dir" == "internal/apextest" ]]; then
	echo "+ GLADE_APEXTEST_SHARD=${index}/${count} go test -count=1 -timeout=${timeout} ./internal/apextest"
	GLADE_APEXTEST_SHARD="${index}/${count}" exec go test -count=1 -timeout="$timeout" ./internal/apextest
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
import_path="$(go list "./$package_dir")"
binary="$work/package.test"
echo "+ go test -c -o $binary ./$package_dir"
go test -c -o "$binary" "./$package_dir"
if [[ ! -x "$binary" ]]; then
	echo "ci-shard-test: ./$package_dir has no test files" >&2
	exit 1
fi

(cd "$package_dir" && "$binary" -test.list '.*') >"$work/listed.txt"
grep -E '^(Test|Fuzz)' "$work/listed.txt" | LC_ALL=C sort >"$work/all.txt" || true
if grep -Ev '^(Test|Fuzz|Benchmark)' "$work/listed.txt" | grep -q .; then
	echo "ci-shard-test: ./$package_dir lists top-level names this script does not shard:" >&2
	grep -Ev '^(Test|Fuzz|Benchmark)' "$work/listed.txt" >&2
	exit 1
fi

plan_args=(--package "$import_path" --shards "$count" --index "$index" --tests "$work/all.txt")
table="$package_dir/testdata/shard_durations.json"
if [[ -f "$table" ]]; then
	# cishard reads history files; a checked-in duration table has the same
	# test rows, so wrap it as a complete history.
	python3 - "$table" "$work/history.json" <<'PY'
import json, sys
table = json.load(open(sys.argv[1], encoding="utf-8"))
history = {"version": 1, "package": table["package"], "complete": True, "tests": table["tests"]}
json.dump(history, open(sys.argv[2], "w", encoding="utf-8"))
PY
	plan_args+=(--history "$work/history.json")
fi
go run ./scripts/internal/cishard "${plan_args[@]}" >"$work/plan.json"
python3 -c 'import json, sys; print("\n".join(json.load(open(sys.argv[1]))["tests"]))' "$work/plan.json" | grep . >"$work/selected.txt" || true

total="$(wc -l <"$work/all.txt" | tr -d ' ')"
selected="$(wc -l <"$work/selected.txt" | tr -d ' ')"
echo "ci-shard-test: ./$package_dir shard ${index}/${count} runs ${selected} of ${total} top-level tests"
if [[ "$selected" -eq 0 ]]; then
	exit 0
fi

# Each chunk's -test.run pattern stays under 64 KiB; Linux caps a single
# argument at 128 KiB.
awk -v limit=65536 -v dir="$work" '
	BEGIN { chunk = 0; size = 0 }
	{
		if (size > 0 && size + length($0) + 1 > limit) { chunk++; size = 0 }
		print > (dir "/chunk-" chunk ".txt")
		size += length($0) + 1
	}
' "$work/selected.txt"

status=0
for chunk in "$work"/chunk-*.txt; do
	pattern="^($(paste -sd'|' "$chunk"))\$"
	names="$(wc -l <"$chunk" | tr -d ' ')"
	echo "+ (cd $package_dir && package.test -test.count=1 -test.timeout=${timeout} -test.run <${names} names>)"
	if ! (cd "$package_dir" && "$binary" -test.count=1 -test.timeout="$timeout" -test.run "$pattern"); then
		status=1
	fi
done
exit "$status"
