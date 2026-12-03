#!/usr/bin/env bash
# OCR every image and every video frame under the given paths, then scan the recognised text for
# banned terms and for leaks (paths, host names, tokens, emails; terminals are canvases, so only
# OCR reads them). /Users/dev/ is the documented fictional home. Shared by the record job (shots and clips) and the build job (committed website media).
#
# usage: ocr-scan-media.sh <termcheck> <out-dir> <min-words> <path>...
#   <out-dir>    receives one Tesseract TSV per image or frame; also the directory termcheck scans
#   <min-words>  the scan fails when OCR recognised fewer words than this in total (an OCR run that
#                reads nothing finds nothing); each image or video also needs
#                OCR_MIN_WORDS_PER_SOURCE words (default 5)
#   <path>       a directory or file; absent paths are skipped, but at least one image or video must exist
set -euo pipefail
shopt -s nullglob

if [[ $# -lt 4 ]]; then
  echo "usage: $0 <termcheck> <out-dir> <min-words> <path>..." >&2
  exit 2
fi
termcheck="$1" out="$2" min_words="$3"
shift 3

mkdir -p "$out"
work="$(mktemp -d)"
image="$work/image.png"
trap 'rm -rf "$work"' EXIT

# Frames per clip: one every FRAME_EVERY_S seconds, capped so a long clip cannot stall the shard.
frame_every_s="${OCR_FRAME_EVERY_S:-3}"
min_words_per_source="${OCR_MIN_WORDS_PER_SOURCE:-5}"
max_frames="${OCR_MAX_FRAMES:-30}"

ocr_png() { # <png> <name>
  tesseract "$1" "$out/$2" tsv >/dev/null
}

sources=0
for root in "$@"; do
  [[ -e "$root" ]] || continue
  base="$(basename "$root")"
  while IFS= read -r file; do
    rel="${file#"$root"}"
    rel="${rel#/}"
    # <root>__<name>--<ext>: termcheck takes <name> as the ocr-allowlist.txt key.
    if [[ -z "$rel" ]]; then name="${base%.*}"; else name="$base/${rel%.*}"; fi
    ext="${file##*.}"
    name="${name//\//__}--${ext,,}"
    sources=$((sources + 1))
    case "${file,,}" in
      *.webm | *.mp4)
        ffmpeg -nostdin -y -loglevel error -i "$file" -vf "fps=1/$frame_every_s" -frames:v "$max_frames" "$work/frame-%03d.png"
        frames=("$work"/frame-*.png)
        if [[ ${#frames[@]} -eq 0 ]]; then
          echo "::error::no frames could be read from a video under $base" >&2
          exit 1
        fi
        for frame in "${frames[@]}"; do
          ocr_png "$frame" "${name}--$(basename "${frame%.png}")"
          rm -f "$frame"
        done
        ;;
      *)
        ffmpeg -nostdin -y -loglevel error -i "$file" "$image"
        ocr_png "$image" "$name"
        rm -f "$image"
        ;;
    esac
  done < <(find "$root" -type f \( -iname '*.png' -o -iname '*.webp' -o -iname '*.jpg' -o -iname '*.jpeg' -o -iname '*.webm' -o -iname '*.mp4' \) | sort)
done

if [[ "$sources" -eq 0 ]]; then
  echo "::error::OCR had no images or videos to read under: $*" >&2
  exit 1
fi
if ! compgen -G "$out/*.tsv" >/dev/null; then
  echo "::error::OCR produced no output for $sources images and videos" >&2
  exit 1
fi
"$termcheck" -redact -mode=media-text -min-words "$min_words" -min-words-per-source "$min_words_per_source" -dir "$out"
# No slashes around the fictional home: OCR garbles them.
"$termcheck" -redact -patterns=leak -leak-ignore Users/dev -dir "$out"
