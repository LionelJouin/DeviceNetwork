#!/bin/bash

# Copyright 2026 The Kubernetes Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -o errexit
set -o nounset
set -o pipefail

cd "$(git rev-parse --show-toplevel)" || exit 1

# renovate: datasource=docker depName=ghcr.io/yannh/kubeconform
readonly VERSION="v0.8.0"
# renovate: datasource=docker depName=mikefarah/yq
readonly YQ_VERSION="4.54.3"
# renovate: datasource=github-releases depName=kubernetes/kubernetes
readonly KUBERNETES_VERSION="v1.37.4"

SCHEMAS="$(mktemp -d)"
chmod 755 "${SCHEMAS}"
trap 'rm -rf "${SCHEMAS}"' EXIT

# The schema of DeviceNetwork is taken from the CRD of this repository. The CRD
# itself is skipped: it is generated, and kubeconform has no schema for CRDs.
docker run --rm \
    -v "$(pwd):/app" \
    -w /app \
    "mikefarah/yq:${YQ_VERSION}" \
    -o=json ".spec.versions[0].schema.openAPIV3Schema" deployment/devicenetwork.io_devicenetworks.yaml \
    > "${SCHEMAS}/devicenetwork_v1alpha1.json"

docker run --rm \
    -v "$(pwd):/app" \
    -v "${SCHEMAS}:/schemas" \
    -w /app \
    "ghcr.io/yannh/kubeconform:${VERSION}" \
    -summary -strict \
    -skip CustomResourceDefinition \
    -kubernetes-version "${KUBERNETES_VERSION#v}" \
    -schema-location default \
    -schema-location "/schemas/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json" \
    deployment examples
