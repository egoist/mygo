package update

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"io"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// Binary patches follow Colin Percival's bsdiff: the new file is made of
// blocks, each adding bytes of the old file to difference bytes, which are
// mostly zeros where code moved and its addresses changed, followed by
// extra bytes that are new. A patch is
//
//	the number of blocks, then the lengths of the first two streams (uvarints),
//	the control stream: per block, the lengths of its difference and extra
//	bytes (uvarints) and how far the old position moves after it (a varint),
//	the difference bytes of all blocks, and their extra bytes,
//
// each stream compressed with DEFLATE on its own, as it compresses best
// alone, and read in order: the updater patches from the delta file.

// FlateWriter is the DEFLATE compressor interface used when building deltas.
type FlateWriter interface {
	io.WriteCloser
	Flush() error
	Reset(io.Writer)
}

// NewFlateWriter creates a DEFLATE compressor at the given level.
// Defaults to the standard library; cmd/mygo registers a faster encoder
// so built apps do not link it.
var NewFlateWriter = func(w io.Writer, level int) (FlateWriter, error) {
	return flate.NewWriter(w, level)
}

const (
	diffKeyBytes  = 8
	diffHashMul   = 0x9e3779b97f4a7c15
	diffMaxChain  = 32
	diffGoodMatch = 512
	diffLevel     = flate.BestCompression
	extraLevel    = flate.BestCompression
	probeFlateLvl = 3
)

// bigDiff is the size of the old files whose patches are made one at a
// time: the index of old takes up to twelve bytes a byte of it, so that
// the deltas mygo build makes at once could otherwise take gigabytes.
const bigDiff = 64 << 20

var (
	bigDiffs   sync.Mutex
	zeroChunk  [32 << 10]byte
	diffSem    = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)))
	flatePools [10]sync.Pool
	int32Pool  sync.Pool
)

func getFlateWriter(dst io.Writer, level int) FlateWriter {
	if level >= 0 && level < len(flatePools) {
		if w, ok := flatePools[level].Get().(FlateWriter); ok {
			w.Reset(dst)
			return w
		}
	}
	w, err := NewFlateWriter(dst, level)
	if err != nil {
		w, _ = flate.NewWriter(dst, level)
	}
	return w
}

func putFlateWriter(w FlateWriter, level int) {
	if w != nil && level >= 0 && level < len(flatePools) {
		w.Reset(io.Discard)
		flatePools[level].Put(w)
	}
}

func getInt32Slice(n int, zero bool) []int32 {
	if p, ok := int32Pool.Get().(*[]int32); ok {
		s := *p
		if cap(s) >= n {
			s = s[:n]
			if zero {
				clear(s)
			}
			return s
		}
		// Put smaller slice back? No, let GC collect if undersized.
	}
	return make([]int32, n)
}

func putInt32Slice(s []int32) {
	if cap(s) > 0 && cap(s) <= 16<<20 {
		int32Pool.Put(&s)
	}
}

type diffBlock struct {
	diff, extra int
	seek        int
}

type hashIndex struct {
	old   []byte
	head  []int32
	prev  []int32
	shift uint
}

func buildHashIndex(old []byte) hashIndex {
	n := len(old)
	if n < diffKeyBytes {
		return hashIndex{old: old}
	}
	// Every position of old is indexed: indexing every few bytes only, as
	// a faster index would, misses the short matches that make most of
	// what an executable's patch saves, making deltas a third larger.
	nSlots := n - diffKeyBytes + 1
	tableSize := 1024
	for tableSize < nSlots {
		tableSize <<= 1
	}
	shift := uint(64 - bits.TrailingZeros(uint(tableSize)))
	head := getInt32Slice(tableSize, true)
	prev := getInt32Slice(nSlots, false)
	var prevV uint64
	hasPrev := false
	for idx := range nSlots {
		v := binary.LittleEndian.Uint64(old[idx:])
		if hasPrev && v == prevV {
			// Skip consecutive identical 8-byte words (zero padding, NOP sleds)
			// so repetitive regions do not flood hash chains.
			continue
		}
		prevV, hasPrev = v, true
		h := (v * diffHashMul) >> shift
		prev[idx] = head[h]
		head[h] = int32(idx + 1)
	}
	return hashIndex{
		old:   old,
		head:  head,
		prev:  prev,
		shift: shift,
	}
}

func (idx *hashIndex) release() {
	putInt32Slice(idx.head)
	putInt32Slice(idx.prev)
	idx.head, idx.prev = nil, nil
}

func (idx *hashIndex) search(b []byte, hint int) (bestLen, bestPos int) {
	if len(b) < diffKeyBytes || len(idx.head) == 0 {
		return 0, 0
	}
	old := idx.old
	v := binary.LittleEndian.Uint64(b)
	h := (v * diffHashMul) >> idx.shift
	cur := idx.head[h]
	for steps := 0; cur != 0 && steps < diffMaxChain; steps++ {
		pos := int(cur - 1)
		cur = idx.prev[pos]
		if binary.LittleEndian.Uint64(old[pos:]) != v {
			continue
		}
		if bestLen >= diffKeyBytes && (pos+bestLen >= len(old) || bestLen >= len(b) || old[pos+bestLen] != b[bestLen]) {
			continue
		}
		m := diffKeyBytes + matchLen(old[pos+diffKeyBytes:], b[diffKeyBytes:])
		if m > bestLen || (m == bestLen && absInt(pos-hint) < absInt(bestPos-hint)) {
			bestLen, bestPos = m, pos
			if m >= diffGoodMatch {
				break
			}
		}
	}
	return bestLen, bestPos
}

type diffChunkResult struct {
	blocks    []diffBlock
	diffC     []byte
	extra     []byte
	endOldPos int
}

func writeDiffBytes(w io.Writer, scratch, srcN, srcO []byte) {
	i := 0
	n := len(srcN)
	for i < n {
		// Fast-path: stream long equal runs directly from the read-only zeroChunk.
		if i+8 <= n && binary.LittleEndian.Uint64(srcN[i:]) == binary.LittleEndian.Uint64(srcO[i:]) {
			z := 8 + matchLen(srcN[i+8:], srcO[i+8:])
			i += z
			for z > 0 {
				k := min(z, len(zeroChunk))
				_, _ = w.Write(zeroChunk[:k])
				z -= k
			}
			continue
		}
		// Compute diff bytes into scratch until the next >=64-byte equal run or buffer full.
		out := 0
		for i < n && out < len(scratch) {
			if i+64 <= n && binary.LittleEndian.Uint64(srcN[i:]) == binary.LittleEndian.Uint64(srcO[i:]) &&
				binary.LittleEndian.Uint64(srcN[i+8:]) == binary.LittleEndian.Uint64(srcO[i+8:]) {
				break
			}
			scratch[out] = srcN[i] - srcO[i]
			out++
			i++
		}
		if out > 0 {
			_, _ = w.Write(scratch[:out])
		}
	}
}

func diffChunk(idx *hashIndex, subNew []byte, isLast bool) diffChunkResult {
	old := idx.old
	blocks := make([]diffBlock, 0, max(16, len(subNew)>>14))
	extra := make([]byte, 0, min(len(subNew)>>4, 256<<10))

	var diffBuf bytes.Buffer
	var diffW FlateWriter
	var scratch [32 << 10]byte
	wroteDiff := false
	ensureDiffWriter := func() FlateWriter {
		if diffW == nil {
			diffW = getFlateWriter(&diffBuf, diffLevel)
		}
		return diffW
	}
	defer func() {
		if diffW != nil {
			putFlateWriter(diffW, diffLevel)
		}
	}()

	var scan, pos, length int
	var lastScan, lastPos, lastOffset int

	for scan < len(subNew) {
		oldScore := 0
		scan += length
		scsc := scan
		for scan < len(subNew) {
			if oPos := scan + lastOffset; oPos >= 0 && oPos+8 <= len(old) && scan+8 <= len(subNew) {
				if binary.LittleEndian.Uint64(old[oPos:]) == binary.LittleEndian.Uint64(subNew[scan:]) {
					m := 8 + matchLen(old[oPos+8:], subNew[scan+8:])
					if m >= 12 {
						length, pos = m, oPos
						scsc = scan + m
						oldScore = m
						break
					}
				} else if oPos+16 <= len(old) && scan+16 <= len(subNew) &&
					binary.LittleEndian.Uint64(old[oPos+8:]) == binary.LittleEndian.Uint64(subNew[scan+8:]) {
					// A 1..8 byte relocation inside an otherwise matching region:
					// stay on lastOffset without probing the hash table.
					m := 8 + matchLen(old[oPos+16:], subNew[scan+16:])
					if m >= 12 {
						scan += 8
						length, pos = m, oPos+8
						scsc = scan + m
						oldScore = m
						break
					}
				}
			}
			length, pos = idx.search(subNew[scan:], scan+lastOffset)
			for ; scsc < scan+length; scsc++ {
				if oPos := scsc + lastOffset; oPos >= 0 && oPos < len(old) && old[oPos] == subNew[scsc] {
					oldScore++
				}
			}
			if (length == oldScore && length != 0) || length > oldScore+8 {
				break
			}
			if oPos := scan + lastOffset; oPos >= 0 && oPos < len(old) && old[oPos] == subNew[scan] {
				oldScore--
			}
			scan++
		}
		if length == oldScore && scan != len(subNew) {
			continue
		}

		// Extend the previous match forwards and this one backwards, as
		// long as at least half of the bytes match.
		lenF := 0
		if maxF := min(scan-lastScan, len(old)-lastPos); maxF > 0 {
			s, best, i := 0, 0, 0
			for i+8 <= maxF {
				if binary.LittleEndian.Uint64(old[lastPos+i:]) == binary.LittleEndian.Uint64(subNew[lastScan+i:]) {
					s += 8
					i += 8
					if s*2-i > best*2-lenF {
						best, lenF = s, i
					}
					continue
				}
				for k := range 8 {
					if old[lastPos+i+k] == subNew[lastScan+i+k] {
						s++
					}
					if s*2-(i+k+1) > best*2-lenF {
						best, lenF = s, i+k+1
					}
				}
				i += 8
			}
			for i < maxF {
				if old[lastPos+i] == subNew[lastScan+i] {
					s++
				}
				i++
				if s*2-i > best*2-lenF {
					best, lenF = s, i
				}
			}
		}
		lenB := 0
		if scan < len(subNew) {
			if maxB := min(scan-lastScan, pos); maxB > 0 {
				s, best, i := 0, 0, 0
				for i+8 <= maxB {
					if binary.LittleEndian.Uint64(old[pos-i-8:]) == binary.LittleEndian.Uint64(subNew[scan-i-8:]) {
						s += 8
						i += 8
						if s*2-i > best*2-lenB {
							best, lenB = s, i
						}
						continue
					}
					for k := 1; k <= 8; k++ {
						if old[pos-(i+k)] == subNew[scan-(i+k)] {
							s++
						}
						if s*2-(i+k) > best*2-lenB {
							best, lenB = s, i+k
						}
					}
					i += 8
				}
				for i < maxB {
					i++
					if old[pos-i] == subNew[scan-i] {
						s++
					}
					if s*2-i > best*2-lenB {
						best, lenB = s, i
					}
				}
			}
		}
		if overlap := lastScan + lenF - (scan - lenB); overlap > 0 {
			s, best, lenS := 0, 0, 0
			for i := range overlap {
				if subNew[lastScan+lenF-overlap+i] == old[lastPos+lenF-overlap+i] {
					s++
				}
				if subNew[scan-lenB+i] == old[pos-lenB+i] {
					s--
				}
				if s > best {
					best, lenS = s, i+1
				}
			}
			lenF += lenS - overlap
			lenB -= lenS
		}

		if lenF > 0 {
			writeDiffBytes(ensureDiffWriter(), scratch[:], subNew[lastScan:lastScan+lenF], old[lastPos:lastPos+lenF])
			wroteDiff = true
		}
		extra = append(extra, subNew[lastScan+lenF:scan-lenB]...)
		b := diffBlock{lenF, scan - lenB - (lastScan + lenF), pos - lenB - (lastPos + lenF)}
		if b.diff == 0 && b.extra == 0 && len(blocks) > 0 {
			// Only a move: the previous block makes it, so that every block
			// but the first makes bytes (Patch relies on it).
			blocks[len(blocks)-1].seek += b.seek
		} else {
			blocks = append(blocks, b)
		}
		lastScan, lastPos, lastOffset = scan-lenB, pos-lenB, pos-scan
	}

	var diffC []byte
	if wroteDiff || isLast {
		w := ensureDiffWriter()
		if isLast {
			_ = w.Close()
		} else {
			_ = w.Flush()
		}
		diffC = diffBuf.Bytes()
	}
	return diffChunkResult{
		blocks:    blocks,
		diffC:     diffC,
		extra:     extra,
		endOldPos: lastPos,
	}
}

// Diff returns the patch that turns old into new.
func Diff(old, new []byte) []byte {
	if len(new) == 0 {
		empty := deflateChunk(nil, extraLevel, true)
		patch := binary.AppendUvarint(nil, 0)
		patch = binary.AppendUvarint(patch, uint64(len(empty)))
		patch = binary.AppendUvarint(patch, uint64(len(empty)))
		return bytes.Join([][]byte{patch, empty, empty, empty}, nil)
	}

	if len(old) > bigDiff {
		bigDiffs.Lock()
		defer bigDiffs.Unlock()
	}
	idx := buildHashIndex(old)
	defer idx.release()

	numChunks := 1
	workers := runtime.GOMAXPROCS(0)
	if len(new) >= 512<<10 && workers > 1 {
		numChunks = min(16, max(workers, len(new)/(512<<10)))
	}
	chunkSize := (len(new) + numChunks - 1) / numChunks
	actualChunks := (len(new) + chunkSize - 1) / chunkSize
	results := make([]diffChunkResult, actualChunks)

	if actualChunks == 1 {
		results[0] = diffChunk(&idx, new, true)
	} else {
		var next atomic.Int32
		var wg sync.WaitGroup
		nW := min(workers, actualChunks)
		wg.Add(nW)
		for range nW {
			go func() {
				defer wg.Done()
				for {
					i := int(next.Add(1) - 1)
					if i >= actualChunks {
						return
					}
					diffSem <- struct{}{}
					s := i * chunkSize
					e := min(s+chunkSize, len(new))
					results[i] = diffChunk(&idx, new[s:e], i == actualChunks-1)
					<-diffSem
				}
			}()
		}
		wg.Wait()
	}

	// Stitch chunk blocks together: each chunk starts from oldPos=0, so the
	// last block of chunk i resets oldPos back to 0 (and merges any leading
	// seek-only block of chunk i+1 so Patch's block count bound always holds).
	totalBlocks, totalExtra := 0, 0
	diffParts := make([][]byte, 0, actualChunks)
	for _, r := range results {
		totalBlocks += len(r.blocks)
		totalExtra += len(r.extra)
		if len(r.diffC) > 0 {
			diffParts = append(diffParts, r.diffC)
		}
	}
	stitched := make([]diffBlock, 0, totalBlocks)
	for i, r := range results {
		if len(r.blocks) == 0 {
			continue
		}
		bs := r.blocks
		if i > 0 && len(stitched) > 0 && bs[0].diff == 0 && bs[0].extra == 0 {
			stitched[len(stitched)-1].seek += bs[0].seek
			bs = bs[1:]
		}
		stitched = append(stitched, bs...)
		if i < len(results)-1 && len(stitched) > 0 {
			stitched[len(stitched)-1].seek -= r.endOldPos
		}
	}

	ctrlRaw := make([]byte, 0, len(stitched)*8)
	for _, b := range stitched {
		ctrlRaw = binary.AppendUvarint(ctrlRaw, uint64(b.diff))
		ctrlRaw = binary.AppendUvarint(ctrlRaw, uint64(b.extra))
		ctrlRaw = binary.AppendVarint(ctrlRaw, int64(b.seek))
	}
	extraRaw := make([]byte, 0, totalExtra)
	for _, r := range results {
		extraRaw = append(extraRaw, r.extra...)
	}

	var ctrlC, extraC []byte
	if len(ctrlRaw)+len(extraRaw) >= 64<<10 {
		var wg sync.WaitGroup
		wg.Go(func() {
			ctrlC = deflateChunk(ctrlRaw, extraLevel, true)
		})
		extraC = deflateParallel(extraRaw, extraLevel, 4)
		wg.Wait()
	} else {
		ctrlC = deflateChunk(ctrlRaw, extraLevel, true)
		extraC = deflateChunk(extraRaw, extraLevel, true)
	}
	diffC := bytes.Join(diffParts, nil)

	patch := binary.AppendUvarint(nil, uint64(len(stitched)))
	patch = binary.AppendUvarint(patch, uint64(len(ctrlC)))
	patch = binary.AppendUvarint(patch, uint64(len(diffC)))
	return bytes.Join([][]byte{patch, ctrlC, diffC, extraC}, nil)
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func matchLen(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for ; i+8 <= n; i += 8 {
		if d := binary.LittleEndian.Uint64(a[i:]) ^ binary.LittleEndian.Uint64(b[i:]); d != 0 {
			return i + bits.TrailingZeros64(d)>>3
		}
	}
	for ; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func deflateChunk(b []byte, level int, final bool) []byte {
	var buf bytes.Buffer
	w := getFlateWriter(&buf, level)
	_, _ = w.Write(b)
	if final {
		_ = w.Close()
	} else {
		_ = w.Flush()
	}
	putFlateWriter(w, level)
	return buf.Bytes()
}

// deflateParallel compresses b at level using up to maxChunks independent
// RFC 1951 DEFLATE blocks flushed on byte boundaries when b is large.
func deflateParallel(b []byte, level, maxChunks int) []byte {
	workers := min(maxChunks, runtime.GOMAXPROCS(0))
	if len(b) < 256<<10 || workers <= 1 {
		return deflateChunk(b, level, true)
	}
	numChunks := min(workers, max(2, len(b)/(256<<10)))
	chunkSize := (len(b) + numChunks - 1) / numChunks
	actual := (len(b) + chunkSize - 1) / chunkSize
	parts := make([][]byte, actual)
	var wg sync.WaitGroup
	for i := range actual {
		s := i * chunkSize
		e := min(s+chunkSize, len(b))
		last := i == actual-1
		wg.Go(func() {
			parts[i] = deflateChunk(b[s:e], level, last)
		})
	}
	wg.Wait()
	return bytes.Join(parts, nil)
}

// deflate compresses b, using parallel DEFLATE blocks for large inputs.
func deflate(b []byte) []byte {
	if len(b) < 256<<10 || runtime.GOMAXPROCS(0) <= 1 {
		return deflateChunk(b, flate.BestCompression, true)
	}
	return deflateParallel(b, flate.BestCompression, runtime.GOMAXPROCS(0))
}

var errDeflateLimit = errors.New("deflate limit reached")

type limitBufWriter struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitBufWriter) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) >= l.limit {
		return 0, errDeflateLimit
	}
	return l.buf.Write(p)
}

// deflateLimit compresses b and returns the compressed bytes and true if
// the result is strictly smaller than limit bytes. Otherwise it stops as
// soon as output reaches limit and returns nil, false. A large b is tried
// at a fast level, then compressed at the best one when it wins: the
// delta carries the file whole then, and its size is what users download.
func deflateLimit(b []byte, limit int) ([]byte, bool) {
	if limit <= 0 {
		return deflate(b), true
	}
	level := flate.BestCompression
	if len(b) > 64<<10 {
		level = probeFlateLvl
	}
	lw := &limitBufWriter{limit: limit}
	w := getFlateWriter(lw, level)
	defer putFlateWriter(w, level)
	const step = 64 << 10
	for off := 0; off < len(b); off += step {
		end := min(off+step, len(b))
		if _, err := w.Write(b[off:end]); err != nil {
			return nil, false
		}
	}
	if err := w.Close(); err != nil {
		return nil, false
	}
	if level != flate.BestCompression {
		if best := deflate(b); len(best) < lw.buf.Len() {
			return best, true
		}
	}
	return lw.buf.Bytes(), true
}

var errDamagedPatch = errors.New("damaged patch")

// Patch writes to w the file of size bytes that patch makes of old, a file
// of oldSize bytes. Patches come from signed updates, but a damaged one
// fails cleanly: it cannot make more than size bytes, bytes read out of
// old count as zeros, as in bspatch, and the caller checks the file made.
func Patch(w io.Writer, size int64, old io.ReaderAt, oldSize int64, patch io.ReaderAt, patchSize int64) error {
	var head [3 * binary.MaxVarintLen64]byte
	n, _ := patch.ReadAt(head[:min(patchSize, int64(len(head)))], 0)
	var blocks, ctrlLen, diffLen uint64
	start, ok := uvarints(head[:n], &blocks, &ctrlLen, &diffLen)
	if !ok || size < 0 || blocks > uint64(size)+1 ||
		ctrlLen > uint64(patchSize-start) || diffLen > uint64(patchSize-start)-ctrlLen {
		return errDamagedPatch
	}
	extraStart := start + int64(ctrlLen) + int64(diffLen)
	ctrl := bufio.NewReader(flate.NewReader(io.NewSectionReader(patch, start, int64(ctrlLen))))
	diff := flate.NewReader(io.NewSectionReader(patch, start+int64(ctrlLen), int64(diffLen)))
	extra := flate.NewReader(io.NewSectionReader(patch, extraStart, patchSize-extraStart))

	buf := make([]byte, 32<<10)
	oldBuf := make([]byte, len(buf))
	var oldPos, left int64 = 0, size
	for range blocks {
		d, err1 := binary.ReadUvarint(ctrl)
		e, err2 := binary.ReadUvarint(ctrl)
		seek, err3 := binary.ReadVarint(ctrl)
		if err1 != nil || err2 != nil || err3 != nil || d > uint64(left) || e > uint64(left)-d {
			return errDamagedPatch
		}
		left -= int64(d + e)
		for d > 0 {
			n := int(min(d, uint64(len(buf))))
			if _, err := io.ReadFull(diff, buf[:n]); err != nil {
				return errDamagedPatch
			}
			clear(oldBuf[:n])
			// Only the part of the block inside old is read.
			if from, to := max(oldPos, 0), min(oldPos+int64(n), oldSize); from < to {
				if _, err := old.ReadAt(oldBuf[from-oldPos:to-oldPos], from); err != nil {
					return err
				}
			}
			for i := range n {
				buf[i] += oldBuf[i]
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			oldPos += int64(n)
			d -= uint64(n)
		}
		if n, err := io.CopyN(w, extra, int64(e)); n != int64(e) {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return errDamagedPatch
			}
			return err
		}
		oldPos += seek
		if oldPos < -(1<<40) || oldPos > 1<<40 {
			return errDamagedPatch
		}
	}
	if left != 0 {
		return errDamagedPatch
	}
	return nil
}

// uvarints decodes uvarints from the start of b into vs and returns how
// many bytes they take.
func uvarints(b []byte, vs ...*uint64) (int64, bool) {
	n := 0
	for _, v := range vs {
		x, k := binary.Uvarint(b[n:])
		if k <= 0 {
			return 0, false
		}
		*v, n = x, n+k
	}
	return int64(n), true
}
