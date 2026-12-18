#!/usr/bin/env bash
# Records cmd/tusk-php/default.pgo, the CPU profile release builds are
# optimised with (Go's profile-guided optimisation). It builds the server with
# -tags pgoprofile, runs lspbench over the reference apps (indexing at startup,
# then every case of each suite), and merges the profiles of every run.
#
# Needs the reference apps (make reference-apps). WORKSPACES=sylius,filament
# picks fewer; REPEAT sets lspbench's timed calls per case (default 5).
set -euo pipefail
cd "$(dirname "$0")/.."

workspaces=${WORKSPACES:-filament,sylius,woocommerce,mageos}
out=cmd/tusk-php/default.pgo
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

go build -tags pgoprofile -trimpath -o build/tusk-php ./cmd/tusk-php/
TUSK_PHP_CPUPROFILE_DIR="$dir" go run ./bench/lspbench -servers tusk-php \
    -workspaces "$workspaces" -repeat "${REPEAT:-5}" -out "$dir/bench"

# A chunk cut short when the process exited is empty or truncated: skip it.
profiles=()
for f in "$dir"/cpu-*.pprof; do
    if go tool pprof -raw "$f" >/dev/null 2>&1; then
        profiles+=("$f")
    fi
done
if [ ${#profiles[@]} -eq 0 ]; then
    echo "no profiles recorded" >&2
    exit 1
fi
go tool pprof -proto "${profiles[@]}" > "$out"
echo "wrote $out from ${#profiles[@]} profiles ($(du -h "$out" | cut -f1))"
# build/tusk-php is the profiling build: replace it with a normal one.
rm -f build/tusk-php
