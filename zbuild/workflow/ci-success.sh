#!/usr/bin/env bash
# Decide the result of the ci-success gate job from the needs context.
# Input: NEEDS, the JSON from ${{ toJSON(needs) }}.
# Passes when precheck succeeded and every other job succeeded, or when
# precheck set skip=true (doc-only or NO_CI) and the other jobs were skipped.
# In that second case push.yml names the job ci-skipped, not ci-success, so
# the required check is not satisfied by a run that tested nothing.
set -euo pipefail

: "${NEEDS:?NEEDS must hold the needs context as JSON}"

jq -r 'to_entries[] | "\(.key): \(.value.result)"' <<< "$NEEDS"

precheck=$(jq -r '.precheck.result // "missing"' <<< "$NEEDS")
skip=$(jq -r '.precheck.outputs.skip // ""' <<< "$NEEDS")

if [[ "$precheck" != "success" ]]; then
    echo "::error::precheck did not succeed (result: $precheck)"
    exit 1
fi

if [[ "$skip" == "true" ]]; then
    allowed='["success","skipped"]'
else
    allowed='["success"]'
fi

failed=$(jq -r --argjson ok "$allowed" \
    'to_entries[] | select(.key != "precheck") | select(.value.result as $r | $ok | index($r) | not) | "\(.key) (\(.value.result))"' \
    <<< "$NEEDS")

if [[ -n "$failed" ]]; then
    while IFS= read -r job; do
        echo "::error::job did not succeed: $job"
    done <<< "$failed"
    exit 1
fi

echo "All required jobs passed."
