#!/bin/bash
# A probe, not to be merged: runs the recycle bin's tests over and over, on an
# idle machine and on a busy one, and prints the failures.
exe=$RUNNER_TEMP/w.test.exe
out=$RUNNER_TEMP/probe
mkdir -p "$out"
root=$PWD
cd internal/windows || exit 1
echo "===== held"
"$exe" -test.v -test.run TestZZHeld 2>&1 | cut -c1-900
repeat() { # name, seconds, pattern
  local runs=0 bad=0 end=$((SECONDS + $2))
  while [ $SECONDS -lt $end ]; do
    runs=$((runs + 1))
    if ! "$exe" -test.v -test.run "$3" > "$out/log" 2>&1; then
      bad=$((bad + 1))
      [ $bad -le 5 ] && { echo "----- $1, run $runs"; grep -v '^=== ' "$out/log" | cut -c1-900 | head -60; }
    fi
  done
  echo "SUM $1: $bad of $runs runs failed"
}
repeat idle 240 '^TestTrashItem$'
echo "===== many, one process"
"$exe" -test.v -test.timeout 20m -test.run TestZZMany 2>&1 | cut -c1-900 | tail -120
(cd "$root" && while :; do go build -a ./internal/... ./ui > /dev/null 2>&1; done) &
load=$!
repeat busy 540 '^TestTrashItem$'
repeat busy-all 300 'Trash'
kill $load
exit 0
