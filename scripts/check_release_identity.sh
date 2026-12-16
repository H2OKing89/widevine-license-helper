#!/usr/bin/env bash
# GitHub's provenance records the workflow run SHA, not a later checkout.
# Refuse to attest a release built from any other commit.
set -eu
if [ "$#" -ne 2 ] || [ "$1" != "$2" ]; then
    echo 'Release tag must point to the workflow dispatch commit.' >&2
    exit 1
fi
