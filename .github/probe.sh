# Runs each worker's test for 12 minutes and prints its failures.
root=$PWD
out=$RUNNER_TEMP/probe
mkdir -p "$out"
end=$((SECONDS + 720))
worker() { # name, directory, command...
  local name=$1 dir=$2 runs=0 bad=0
  shift 2
  cd "$root/$dir" || exit 1
  while [ $SECONDS -lt $end ]; do
    runs=$((runs + 1))
    if ! "$@" > "$out/$name.log" 2>&1; then
      bad=$((bad + 1))
      [ $bad -le 6 ] && mv "$out/$name.log" "$out/$name.fail$bad"
    fi
  done
  echo "$name: $bad of $runs runs failed" > "$out/$name.sum"
}
worker md-all ui/markdown "$root/md.exe" -test.count=1 &
worker md-one ui/markdown "$root/md.exe" -test.run TestViewFollowsFontSize -test.count=5 &
worker md-nogc ui/markdown env GOGC=off "$root/md.exe" -test.run TestViewFollowsFontSize -test.count=2 &
worker audio examples/audio-capture "$root/audio.exe" -test.count=5 &
wait
cat "$out"/*.sum
for f in "$out"/*.fail*; do
  [ -f "$f" ] || continue
  echo "===== $f"
  cut -c1-600 "$f" | head -260
done
