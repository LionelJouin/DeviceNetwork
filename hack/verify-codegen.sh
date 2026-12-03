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

# The code is generated in a copy of the repository, which is then compared
# with the working tree.
COPY="$(mktemp -d)"
trap 'rm -rf "${COPY}"' EXIT

tar --exclude=./.git --exclude=./_output -cf - . | tar -xf - -C "${COPY}"

(cd "${COPY}" && hack/update-codegen.sh)

if ! diff -Naupr . "${COPY}" --exclude=.git --exclude=_output; then
    echo "error: codegen is out of date. Please run hack/update-codegen.sh" >&2
    exit 1
fi

if ! go mod tidy -diff; then
    echo "error: go.mod or go.sum is out of date. Please run go mod tidy" >&2
    exit 1
fi
