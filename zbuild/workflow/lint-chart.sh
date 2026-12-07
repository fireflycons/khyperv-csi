#!/usr/bin/env bash
# Lint the Helm chart and validate what it renders.
#
# helm lint ignores the chart's `fail` calls, so this also checks that
# rendering fails without the required values, and validates the rendered
# manifests against the Kubernetes API schemas with kubeconform.
#
# Environment (set by the Makefile):
#   KUBECONFORM       path to the kubeconform binary
#   K8S_VERSIONS      Kubernetes versions to validate against, e.g. "1.20.15 1.37.3"
#                     (each must have a schema in yannh/kubernetes-json-schema)
#   K8S_MIN_VERSION   the chart's minimum (Chart.yaml kubeVersion), e.g. 1.20.0
set -euo pipefail

: "${KUBECONFORM:?KUBECONFORM must be set}"
: "${K8S_VERSIONS:?K8S_VERSIONS must be set}"
: "${K8S_MIN_VERSION:?K8S_MIN_VERSION must be set}"

chart=chart
required=(--set controller.apiKey=x --set controller.serviceUrl=http://example.com)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "== helm lint --strict"
helm lint --strict "${required[@]}" "$chart"

# Rendering must fail, naming the value, when a required value is missing.
expect_fail() {
    local message=$1
    shift
    if helm template "$@" "$chart" > /dev/null 2> "$work/err"; then
        echo "FAIL: helm template $* succeeded; expected: $message" >&2
        return 1
    fi
    if ! grep -qF "$message" "$work/err"; then
        echo "FAIL: helm template $* failed without '$message':" >&2
        cat "$work/err" >&2
        return 1
    fi
    echo "ok: rendering fails as expected: $message"
}

echo "== required values and kubeVersion"
expect_fail "controller.apiKey must be provided" --set controller.serviceUrl=http://example.com
expect_fail "controller.serviceUrl must be provided" --set controller.apiKey=x
below_min=$(awk -F. '{ printf "%d.%d.0", $1, $2 - 1 }' <<< "$K8S_MIN_VERSION")
expect_fail "incompatible with Kubernetes" "${required[@]}" --kube-version "$below_min"

echo "== kubeconform"
for ca in no yes; do
    args=("${required[@]}")
    if [[ "$ca" == yes ]]; then
        args+=(--set controller.caCert=x)
    fi
    # Render for each version, because the chart enables some features only
    # on newer clusters.
    for version in $K8S_VERSIONS; do
        helm template "${args[@]}" --kube-version "$version" "$chart" > "$work/rendered.yaml"
        # kubeconform passes on empty input, so make sure something was rendered.
        if ! grep -q '^kind:' "$work/rendered.yaml"; then
            echo "FAIL: helm template rendered no resources (Kubernetes $version, caCert: $ca)" >&2
            exit 1
        fi
        printf 'Kubernetes %s, caCert %s: ' "$version" "$ca"
        "$KUBECONFORM" -strict -summary -kubernetes-version "$version" "$work/rendered.yaml"
    done
done
