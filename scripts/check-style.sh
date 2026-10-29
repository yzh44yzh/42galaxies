#!/usr/bin/env bash
set -euo pipefail

mapfile -d '' files < <(git ls-files -z --cached --others --exclude-standard -- '*.go')

unformatted=$(gofmt -l "${files[@]}")
if [[ -n "$unformatted" ]]; then
    printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
    exit 1
fi

for file in "${files[@]}"; do
    expand -t 8 "$file" | awk -v file="$file" '
        length($0) > 100 {
            printf "%s:%d: %d columns (maximum 100)\n", file, NR, length($0)
            failed = 1
        }
        END { exit failed }
    '
done
