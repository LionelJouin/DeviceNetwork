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

# The image is built first: it is scanned by hack/verify-image-trivy.sh.
make build-image VERSION=verify
export IMAGE="devicenetwork:verify"

FAILED=""
for SCRIPT in hack/verify-*.sh; do
    if [ "${SCRIPT}" = "hack/verify-all.sh" ]; then
        continue
    fi
    echo "=== Running: ${SCRIPT}"
    "${SCRIPT}" || FAILED="${FAILED} ${SCRIPT}"
done

if [ -n "${FAILED}" ]; then
    echo "error: failed:${FAILED}" >&2
    exit 1
fi
