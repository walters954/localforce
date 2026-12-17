#!/usr/bin/env bash
# Run one shard of a Go test package.
#
# Usage: scripts/ci-shard-test.sh PACKAGE INDEX COUNT
#
# PACKAGE is a directory such as ./internal/vm. INDEX is zero-based and less
# than COUNT. The COUNT shards of a package together run every top-level Test,
# Example and Fuzz function exactly once.
#
# ./internal/apextest uses its own duration-balanced split
# (GLADE_APEXTEST_SHARD=INDEX/COUNT, see internal/apextest/shard_test.go).
# Every other package is split here: the test binary lists its tests, the
# sorted names are dealt round-robin, and the selected names run in chunks so
# no single -test.run argument grows past the kernel's argument size limit.
#
# GO_TEST_TIMEOUT (default 0, no limit) sets -test.timeout for each run.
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
binary="$work/package.test"
echo "+ go test -c -o $binary ./$package_dir"
go test -c -o "$binary" "./$package_dir"
if [[ ! -x "$binary" ]]; then
	echo "ci-shard-test: ./$package_dir has no test files" >&2
	exit 1
fi

(cd "$package_dir" && "$binary" -test.list '.*') |
	grep -E '^(Test|Example|Fuzz)' | LC_ALL=C sort >"$work/all.txt"
total="$(wc -l <"$work/all.txt" | tr -d ' ')"
awk -v n="$count" -v i="$index" '(NR - 1) % n == i' "$work/all.txt" >"$work/selected.txt"
selected="$(wc -l <"$work/selected.txt" | tr -d ' ')"
echo "ci-shard-test: ./$package_dir shard ${index}/${count} runs ${selected} of ${total} top-level tests"
if [[ "$selected" -eq 0 ]]; then
	exit 0
fi

# Each chunk's -test.run pattern stays under 64 KiB; Linux caps a single
# argument at 128 KiB.
awk -v limit=65536 '
	{
		if (size > 0 && size + length($0) + 1 > limit) { chunk++; size = 0 }
		print > (dir "/chunk-" chunk ".txt")
		size += length($0) + 1
	}
' dir="$work" chunk=0 size=0 "$work/selected.txt"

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
