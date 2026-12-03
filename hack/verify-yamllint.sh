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

# renovate: datasource=docker depName=python
readonly PYTHON_VERSION="3.15-alpine"
# renovate: datasource=pypi depName=yamllint
readonly VERSION="1.38.0"

# The rules are in .yamllint.yaml.
docker run --rm \
    -v "$(pwd):/app" \
    -w /app \
    "python:${PYTHON_VERSION}" \
    sh -c "pip install --quiet --root-user-action=ignore --disable-pip-version-check yamllint==${VERSION} && yamllint --strict ."
