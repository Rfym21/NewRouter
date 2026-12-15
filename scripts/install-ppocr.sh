#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || -z ${1:-} || ( $1 != --download && ! -d $1 ) ]]; then
  printf 'usage: %s LOCAL_MODEL_DIRECTORY | --download\n' "$0" >&2
  exit 2
fi

source_dir=$1
target_dir=${PPOCR_DIR:-data/pp-ocr}
detector=https://huggingface.co/PaddlePaddle/PP-OCRv6_small_det_onnx/resolve/28fe5895c24fd108c19eb3e8479f4ab385fbfc62
recognizer=https://huggingface.co/PaddlePaddle/PP-OCRv6_small_rec_onnx/resolve/b8f84f0b80c529de40b4fbb3544b84fa7233a513

if command -v sha256sum >/dev/null; then
  sha256=(sha256sum)
else
  sha256=(shasum -a 256)
fi

mkdir -p -- "$target_dir"
stage_dir=$(mktemp -d "$target_dir/.pp-ocr.XXXXXX")
trap 'rm -rf -- "$stage_dir"' EXIT
staged=()

stage_asset() {
  local name=$1 size=$2 digest=$3 url=$4 path=$stage_dir/$1
  if [[ -d $target_dir/$name || -L $target_dir/$name ]]; then
    printf 'refusing to replace a directory or symlink: %s\n' "$name" >&2
    exit 1
  fi
  if [[ $source_dir == --download ]]; then
    curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
      --connect-timeout 15 --max-time 300 --retry 2 --max-filesize "$size" \
      --output "$path" "$url"
  else
    if [[ ! -f $source_dir/$name || -L $source_dir/$name ]]; then
      printf 'missing PP-OCRv6 asset: %s\n' "$name" >&2
      exit 1
    fi
    cp -- "$source_dir/$name" "$path"
  fi
  if [[ $(wc -c < "$path") -ne $size || $("${sha256[@]}" < "$path" | cut -d ' ' -f 1) != "$digest" ]]; then
    printf 'PP-OCRv6 asset integrity check failed: %s\n' "$name" >&2
    exit 1
  fi
  chmod 0644 "$path"
  staged+=("$name")
}

stage_asset det.onnx 9880512 d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e "$detector/inference.onnx"
stage_asset rec.onnx 21159378 5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634 "$recognizer/inference.onnx"
stage_asset rec.yml 150579 ab078671bb49f06228eadccd34f1bb501e157f7a047095ffb943ba81512c77d1 "$recognizer/inference.yml"
if [[ $source_dir == --download || -e $source_dir/LICENSE-Apache-2.0.txt ]]; then
  stage_asset LICENSE-Apache-2.0.txt 11358 cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30 https://www.apache.org/licenses/LICENSE-2.0.txt
fi

for name in "${staged[@]}"; do
  mv -f -- "$stage_dir/$name" "$target_dir/$name"
done
printf 'Installed PP-OCRv6 at %s\n' "$target_dir"
