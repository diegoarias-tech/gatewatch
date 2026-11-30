#!/bin/sh
# Draws docs/assets/cover.gif from the splash animation. Needs ffmpeg, gifsicle and JetBrains Mono (FONT=path to override).
set -eu

cd "$(dirname "$0")/.."
font=${FONT:-}
for candidate in "$HOME/Library/Fonts/JetBrainsMono-Regular.ttf" /Library/Fonts/JetBrainsMono-Regular.ttf \
	/usr/share/fonts/truetype/jetbrains-mono/JetBrainsMono-Regular.ttf "$HOME/.local/share/fonts/JetBrainsMono-Regular.ttf"; do
	[ -n "$font" ] && break
	[ -f "$candidate" ] && font=$candidate
done
[ -n "$font" ] || { echo "JetBrains Mono Regular not found; set FONT to its .ttf file" >&2; exit 1; }
frames=$(mktemp -d)
trap 'rm -rf "$frames"' EXIT

go test ./internal/tui -run '^TestReadmeCover$' -count=1 -args -readme-cover "$frames" -readme-cover-font "$font"

ffmpeg -loglevel error -y -framerate 20 -i "$frames/%03d.png" \
	-vf 'split[a][b];[a]palettegen=max_colors=256:stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle' \
	-loop 0 "$frames/cover.gif"
gifsicle -O3 "$frames/cover.gif" -o docs/assets/cover.gif
ls -l docs/assets/cover.gif
