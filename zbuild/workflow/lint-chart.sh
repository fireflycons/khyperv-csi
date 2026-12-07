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

echo "== default StorageClass"
# Only hv-block-storage is the default, and only while defaultStorageClass is true.
for default in true false; do
    count=$(helm template "${required[@]}" --set "defaultStorageClass=$default" "$chart" |
        grep -c 'storageclass.kubernetes.io/is-default-class: "true"' || true)
    expected=0
    if [[ "$default" == true ]]; then
        expected=1
    fi
    if [[ "$count" != "$expected" ]]; then
        echo "FAIL: defaultStorageClass=$default marked $count StorageClasses as default, expected $expected" >&2
        exit 1
    fi
    echo "ok: defaultStorageClass=$default marks $count StorageClass as default"
done

snapshot_api=snapshot.storage.k8s.io/v1
# Schemas of CRDs, such as the VolumeSnapshotClass, which the Kubernetes
# schemas don't include
crd_schemas='https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'

echo "== kubeconform"
# Without and with a CA certificate, and with the snapshot API, as a cluster
# with the CRDs of external-snapshotter has.
for variant in plain ca snapshots; do
    args=("${required[@]}")
    case "$variant" in
    ca) args+=(--set controller.caCert=x) ;;
    snapshots) args+=(--api-versions "$snapshot_api") ;;
    esac
    # Render for each version, because the chart enables some features only
    # on newer clusters.
    for version in $K8S_VERSIONS; do
        helm template "${args[@]}" --kube-version "$version" "$chart" > "$work/rendered.yaml"
        # kubeconform passes on empty input, so make sure something was rendered.
        if ! grep -q '^kind:' "$work/rendered.yaml"; then
            echo "FAIL: helm template rendered no resources (Kubernetes $version, $variant)" >&2
            exit 1
        fi
        # The snapshot resources need the snapshot API.
        snapshot_kinds=$(grep -cE '^kind: VolumeSnapshotClass$|name: csi-snapshotter$' "$work/rendered.yaml" || true)
        expected=0
        if [[ "$variant" == snapshots ]]; then
            expected=2
        fi
        if [[ "$snapshot_kinds" != "$expected" ]]; then
            echo "FAIL: rendered $snapshot_kinds of the snapshot class and sidecar, expected $expected (Kubernetes $version, $variant)" >&2
            exit 1
        fi
        printf 'Kubernetes %s, %s: ' "$version" "$variant"
        "$KUBECONFORM" -strict -summary -kubernetes-version "$version" \
            -schema-location default -schema-location "$crd_schemas" "$work/rendered.yaml"
    done
done
