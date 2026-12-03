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

# Run Renovate locally in dry-run mode against the working tree and print the
# dependencies it tracks with their available updates. Nothing is changed and
# no pull request is opened.
#
# Prerequisites: docker, jq. A GitHub token (GITHUB_TOKEN, or the one of the gh
# CLI) is passed to Renovate to look up releases on github.com.

set -o errexit
set -o nounset
set -o pipefail

cd "$(git rev-parse --show-toplevel)" || exit 1

# renovate: datasource=docker depName=renovate/renovate
readonly RENOVATE_VERSION="45.13.1"

GITHUB_TOKEN="${GITHUB_TOKEN:-$(gh auth token 2>/dev/null || echo '')}"
readonly CACHE_DIR="/tmp/devicenetwork-renovate-cache"
readonly REPORT="${CACHE_DIR}/report.json"
mkdir -p "${CACHE_DIR}"
chmod 777 "${CACHE_DIR}"
rm -f "${REPORT}"

echo "Running Renovate locally in dry-run mode to check for available updates..."

# Renovate writes what it found as a JSON report (REPORT), printed below.
docker run --rm \
    -v "$(pwd):/usr/src/app" \
    -v "${CACHE_DIR}:/tmp/renovate/cache" \
    -w /usr/src/app \
    -e RENOVATE_PLATFORM=local \
    -e RENOVATE_DRY_RUN=lookup \
    -e RENOVATE_REPORT_TYPE=file \
    -e RENOVATE_REPORT_PATH=/tmp/renovate/cache/report.json \
    -e GITHUB_COM_TOKEN="${GITHUB_TOKEN}" \
    -e LOG_LEVEL=warn \
    "renovate/renovate:${RENOVATE_VERSION}"

if [ ! -s "${REPORT}" ]; then
    echo "error: Renovate did not write a report to ${REPORT}" >/dev/stderr
    exit 1
fi

# One row per dependency Renovate tracks: file, name, current version, status.
echo
jq -r '
    [ .repositories[].packageFiles[][]
      | .packageFile as $file
      | .deps[]
      | select(.skipReason == null and .depName != null and .currentValue != null)
      | [ $file, .depName, .currentValue,
          ( if (.updates | length) > 0
            then "-> \(.updates[0].newValue) (\(.updates[0].updateType))"
            else "up to date" end ) ] ]
    | unique
    | (["FILE", "DEPENDENCY", "CURRENT", "STATUS"], .[])
    | @tsv
' "${REPORT}" | column -t -s "$(printf '\t')"

# Dependencies Renovate found but does not update, by reason.
echo
jq -r '
    [ .repositories[].packageFiles[][] | .packageFile as $file | .deps[] | . + {file: $file} ]
    | unique_by([.file, .depName, .currentValue, .skipReason]) as $deps
    | "Summary: \([$deps[] | select(.skipReason == null and (.updates | length) == 0)] | length) up to date, \([$deps[] | select((.updates | length) > 0)] | length) updates available.",
      ( [ $deps[] | select(.skipReason != null) ] | group_by(.skipReason)[]
        | "Not updated (\(.[0].skipReason)): \(length)" )
' "${REPORT}"

# Problems Renovate reported (e.g. a failed lookup) make the run fail.
PROBLEMS="$(jq -r '[.problems[], .repositories[].problems[]] | .[] | "  \(.message // .)"' "${REPORT}")"
if [ -n "${PROBLEMS}" ]; then
    echo "error: Renovate reported problems:" >/dev/stderr
    echo "${PROBLEMS}" >/dev/stderr
    exit 1
fi
