#!/usr/bin/env bash
set -euo pipefail

revision=7216b6a3b897ef903d4b1ba367ae6fb95b0fa5e4
base_url=https://huggingface.co/QuantumNous/astrlink-guard/resolve/$revision
target_dir=${ASTRLINK_GUARD_DIR:-data/astrlink-guard}

if [[ $# -ne 1 || -z ${1:-} || ( $1 == -* && $1 != --download ) ]]; then
  printf 'usage: %s LOCAL_MODEL_DIRECTORY | --download\n' "$0" >&2
  exit 2
fi

source_dir=$1
if [[ $source_dir != --download && ! -d $source_dir ]]; then
  printf 'model source directory does not exist\n' >&2
  exit 1
fi

if command -v sha256sum >/dev/null; then
  sha256=(sha256sum)
else
  sha256=(shasum -a 256)
fi

stage_parent=$target_dir
if [[ ! -d $target_dir ]]; then
  stage_parent=$(dirname -- "$target_dir")
  mkdir -p -- "$stage_parent"
fi
stage_dir=$(mktemp -d "$stage_parent/.astrlink-guard.XXXXXX")
trap 'rm -rf -- "$stage_dir"' EXIT

verify_and_stage() {
  local name=$1 size=$2 digest=$3 path=$stage_dir/$1 remote=${4:-int8/$1}
  if [[ -d $target_dir/$name || -L $target_dir/$name ]]; then
    printf 'refusing to replace a directory or symlink: %s\n' "$name" >&2
    exit 1
  fi
  if [[ $source_dir == --download ]]; then
    curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
      --connect-timeout 15 --max-time 300 --retry 2 --max-filesize "$size" \
      --output "$path" "$base_url/$remote"
  else
    if [[ ! -f $source_dir/$name || -L $source_dir/$name ]]; then
      printf 'model asset is missing or is not a regular file: %s\n' "$name" >&2
      exit 1
    fi
    cp -- "$source_dir/$name" "$path"
  fi
  if [[ $(wc -c < "$path") -ne $size ]]; then
    printf 'model asset has an unexpected size: %s\n' "$name" >&2
    exit 1
  fi
  if [[ $("${sha256[@]}" < "$path" | cut -d ' ' -f 1) != "$digest" ]]; then
    printf 'model asset failed SHA-256 verification: %s\n' "$name" >&2
    exit 1
  fi
  chmod 0644 "$path"
  staged+=("$name")
}

staged=()
verify_and_stage model_int8.onnx 330781 0a070d3113615e33ba3b84d6bd486f663a377c04c4b056e7381732179f51832a
verify_and_stage model_int8.onnx_data 37124608 0ba34216ceead01e0ae2dfd8e46d52b67e7aee80b04f722d9b758613a91c0067
verify_and_stage tokenizer.json 1502881 0cf3b235ef125658015a6c8026a5fe6f28088bf825101a990ec18a10200feef4
if [[ $source_dir == --download || -e $source_dir/LICENSE-AstrLink-Guard.txt || -e $source_dir/LICENSE-MiniLM.txt ]]; then
  verify_and_stage LICENSE-AstrLink-Guard.txt 11357 c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4 LICENSE
  verify_and_stage LICENSE-MiniLM.txt 1104 904dc4d8749877f1dba1cda48200d2462dccbeb7c134d5e4ef6fa75e0198c8fe licenses/MiniLM-MIT.txt
fi

mkdir -p -- "$target_dir"
for name in "${staged[@]}"; do
  mv -f -- "$stage_dir/$name" "$target_dir/$name"
done

printf 'Installed AstrLink Guard revision %s at %s\n' "$revision" "$target_dir"
