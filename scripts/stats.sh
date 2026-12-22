#!/bin/sh
# Save release download counts, and tap clone counts if allowed, as CSV.
# Usage: scripts/stats.sh <output-dir>
# Needs gh. TRAFFIC_TOKEN, if set, is used to read the tap's clone traffic.
set -eu

out=${1:?usage: stats.sh <output-dir>}
repo=${GITHUB_REPOSITORY:-Priyadharshan0903/SkillLab}
tap=${repo%%/*}/homebrew-tap
today=$(date -u +%Y-%m-%d)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$out"

# Download counts are running totals: one row per asset per day.
gh api "repos/$repo/releases" --paginate --jq \
  ".[] | .tag_name as \$t | .assets[] | select(.name | endswith(\".tar.gz\"))
   | [\"$today\", \$t, .name, .download_count] | @csv" >"$tmp/new"
{
  echo "date,tag,asset,downloads"
  if [ -f "$out/downloads.csv" ]; then
    awk -F, -v day="\"$today\"" 'NR > 1 && $1 != day' "$out/downloads.csv"
  fi
  cat "$tmp/new"
} >"$tmp/downloads.csv"
mv "$tmp/downloads.csv" "$out/downloads.csv"

# GitHub keeps only 14 days of traffic, so merge each run into the history.
if [ -z "${TRAFFIC_TOKEN:-}" ]; then
  echo "TRAFFIC_TOKEN is not set: skipping tap clones."
  exit 0
fi
GH_TOKEN=$TRAFFIC_TOKEN gh api "repos/$tap/traffic/clones" --jq \
  '.clones[] | [.timestamp[0:10], .count, .uniques] | @csv' >"$tmp/clones"
{
  echo "date,clones,unique_cloners"
  {
    cat "$tmp/clones"
    if [ -f "$out/clones.csv" ]; then tail -n +2 "$out/clones.csv"; fi
  } | awk -F, '!seen[$1]++' | sort
} >"$tmp/clones.csv"
mv "$tmp/clones.csv" "$out/clones.csv"
