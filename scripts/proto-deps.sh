#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

googleapis_revision="7c52d7541980387692191a550850bc2fd9654b90"
source_url="https://raw.githubusercontent.com/googleapis/googleapis/$googleapis_revision"
target_dir="$PWD/third_party/google"
revision_file="$target_dir/.revision"

source_files=(
  "google/api/annotations.proto"
  "google/api/http.proto"
  "google/api/field_behavior.proto"
  "LICENSE"
)

cache_ready=true

if [[ ! -f "$revision_file" ]] || [[ "$(cat "$revision_file")" != "$googleapis_revision" ]]; then
  cache_ready=false
fi

for source_file in "${source_files[@]}"; do
  relative_path="${source_file#google/}"

  if [[ ! -s "$target_dir/$relative_path" ]]; then
    cache_ready=false
  fi
done

if [[ "$cache_ready" == true ]]; then
  exit 0
fi

if ! command -v curl >/dev/null 2>&1; then
  printf '%s\n' 'curl is required to download protobuf dependencies' >&2
  exit 1
fi

mkdir -p .tools

temporary_dir="$(mktemp -d "$PWD/.tools/proto-deps.XXXXXX")"
trap 'rm -rf -- "$temporary_dir"' EXIT

# Сначала загружаем весь набор, чтобы ошибка сети не оставила готовую отметку версии
for source_file in "${source_files[@]}"; do
  relative_path="${source_file#google/}"
  mkdir -p "$temporary_dir/$(dirname "$relative_path")"

  curl --fail --location --silent --show-error \
    --connect-timeout 10 --max-time 60 --retry 2 \
    "$source_url/$source_file" \
    --output "$temporary_dir/$relative_path"
done

for source_file in "${source_files[@]}"; do
  relative_path="${source_file#google/}"
  mkdir -p "$target_dir/$(dirname "$relative_path")"
  cp "$temporary_dir/$relative_path" "$target_dir/$relative_path"
done

printf 'Downloaded from https://github.com/googleapis/googleapis at %s (Apache-2.0)\n' \
  "$googleapis_revision" > "$target_dir/README.txt"

# Отметка появляется только после сохранения всех файлов закреплённой версии
printf '%s\n' "$googleapis_revision" > "$revision_file"
