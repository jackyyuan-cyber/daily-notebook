#!/bin/sh
# Checks that the sync engine loses no writing (see SKILL.md beside this file).
#
#   check.sh           3 edits, 2 syncs per device: about a minute
#   check.sh --quick   2 edits, 2 syncs per device: about ten seconds
#
# VERIFY_DEVICES, VERIFY_EDITS and VERIFY_SYNCS set other bounds.
#
# Exit status:
#   0  the property holds in both scopes
#   1  writing is lost, or the check did not run
root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel) || exit 1
cd "$root" || exit 1
if [ "$1" = "--quick" ]; then
	VERIFY_EDITS=${VERIFY_EDITS:-2}
	export VERIFY_EDITS
fi

out=$(go test -tags verify ./internal/syncer -run '^TestVerifyNoWritingLost$' -count=1 -v -timeout 60m 2>&1)
lines=$(printf '%s\n' "$out" | grep '^verify-sync:')
one=$(printf '%s\n' "$lines" | sed -n 's/^verify-sync: VERDICT one-at-a-time //p')
over=$(printf '%s\n' "$lines" | sed -n 's/^verify-sync: VERDICT overlapping //p')

if [ -z "$one" ] || [ -z "$over" ]; then
	printf '%s\n' "$out"
	echo "verify-sync: RESULT the check did not finish (build error or panic above)"
	exit 1
fi
printf '%s\n' "$lines"
case "$one/$over" in
PASS/PASS)
	echo "verify-sync: RESULT no writing is lost"
	exit 0
	;;
*)
	echo "verify-sync: RESULT writing is lost"
	exit 1
	;;
esac
