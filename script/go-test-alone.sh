#!/usr/bin/env bash
# Runs each test of the given packages in a process of its own, twice.
#
#   bash script/go-test-alone.sh ./web/api/public ./web/router
#
# Tests that share a database can come to need what an earlier one left there. Such a test fails
# only when it comes first: a shuffled run hits that now and then, and repeating the tests in one
# process does not help. Here every test comes first. The second pass finds a test that trips over
# its own leftovers.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ $# -eq 0 ]; then
	echo "usage: bash script/go-test-alone.sh <package>..." >&2
	exit 2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

total=0
for package in "$@"; do
	name=${package#./}
	name=${name//\//-}
	directory=$(go list -f '{{.Dir}}' "$package")
	go test -c -o "$work/$name.test" "$package"
	if ! (cd "$directory" && "$work/$name.test" -test.list '^Test') 2> "$work/error" | grep '^Test' > "$work/tests"; then
		cat "$work/error" >&2
		echo "$package: no tests to run" >&2
		exit 1
	fi
	while read -r test; do
		printf '%s\0' "$directory" "$name" "$test" >> "$work/jobs"
		total=$((total + 1))
	done < "$work/tests"
done

# alone <directory> <name of the package> <test>: keeps the output if the test fails.
alone() {
	local log="$work/$2.$3.log"
	(cd "$1" && "$work/$2.test" -test.run "^$3\$" -test.count=2 -test.timeout=2m) > "$log" 2>&1 && rm "$log"
}
export work
export -f alone
status=0
xargs -0 -n 3 -P "$(nproc)" bash -c 'alone "$@"' _ < "$work/jobs" || status=$?

failed=0
shopt -s nullglob
for log in "$work"/*.log; do
	echo "=== $(basename "$log" .log) fails when it runs alone:"
	cat "$log"
	failed=$((failed + 1))
done
echo "$total tests ran alone, $failed failed"
exit "$status"
