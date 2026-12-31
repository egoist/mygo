#!/bin/sh
# Makes the samples of TestMatroskaPlays with ffmpeg (libx264, libx265,
# libmp3lame, libopus) and mkvmerge, whose files differ from ffmpeg's:
# frames of sound laced, several to a block, and blocks in groups. Each is
# 1.2 s of 64×48 at 10 fps, 0.4 s red, then green, then blue, with B-frames
# across open GOPs, and a tone.
set -eu
cd "$(dirname "$0")"
rm -f ./*.mkv
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# $1: output, then ffmpeg's output options
make() {
	out=$1
	shift
	ffmpeg -v error -y -f lavfi -i sine=f=440:r=48000 -filter_complex \
		"color=c=red:s=64x48:r=10:d=0.4[r];color=c=lime:s=64x48:r=10:d=0.4[g];color=c=blue:s=64x48:r=10:d=0.4[b];[r][g][b]concat=n=3:v=1:a=0,format=yuv420p[v]" \
		-map '[v]' -map 0:a -t 1.2 "$@" "$out"
}
h264='-c:v libx264 -preset veryslow -x264-params bframes=2:b-adapt=0:open-gop=1:keyint=4:min-keyint=4:scenecut=0:log-level=error'
hevc='-c:v libx265 -x265-params bframes=2:b-adapt=0:open-gop=1:keyint=4:min-keyint=4:scenecut=0:log-level=error'
make "$tmp/h264_aac.mkv" $h264 -c:a aac -b:a 24k
make "$tmp/h264_mp3.mkv" $h264 -c:a libmp3lame -b:a 32k
make "$tmp/hevc_ac3.mkv" $hevc -c:a ac3 -b:a 64k
# --engage no_simpleblocks has each block in a group of its own.
mkvmerge -q -o h264_aac_laced.mkv "$tmp/h264_aac.mkv"
mkvmerge -q -o hevc_ac3_laced.mkv "$tmp/hevc_ac3.mkv"
mkvmerge -q --engage no_simpleblocks -o h264_mp3_groups.mkv "$tmp/h264_mp3.mkv"
# As it is written while it is recorded: no sizes, no index.
make h264_opus_live.mkv $h264 -c:a libopus -b:a 16k -live 1
