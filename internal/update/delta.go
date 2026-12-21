package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Delta updates, as Sparkle's: a delta turns the app of an earlier version
// into the new one, and holds only what changed. Its index lists the tree
// of the new app: directories, links, and files with their size and
// SHA-256, each a copy of a file of the old app, a patch of one
// (bsdiff.go), or new. A delta is
//
//	deltaMagic, the length of the index (uvarint), the index (JSON, DEFLATE),
//	the data of the files, in the order of the index: a patch, or the
//	file compressed with DEFLATE,
//
// and is signed like an archive. The data is read from the delta file in
// place, and applying it checks every file it makes, so that a delta
// applied to another app than the one it was made from fails: the updater
// then downloads the archive.

const deltaMagic = "mygo delta 1\n"

// NewGzipReader creates a gzip reader when unpacking archives to make deltas.
// Defaults to the standard library; cmd/mygo registers a faster decoder
// so built apps do not link it.
var NewGzipReader = func(r io.Reader) (io.ReadCloser, error) {
	return gzip.NewReader(r)
}

type deltaIndex struct {
	// From and Version are the versions of the app the delta updates and
	// makes.
	From    string       `json:"from"`
	Version string       `json:"version"`
	Entries []deltaEntry `json:"entries"`
}

// deltaEntry is a directory, a link or a file of the new app. Paths are
// relative to the app: its bundle on macOS, its directory elsewhere.
type deltaEntry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitzero"`
	// Link is the target of a symbolic link.
	Link string `json:"link,omitzero"`
	// Mode holds the permissions of a file.
	Mode   uint32 `json:"mode,omitzero"`
	Size   int64  `json:"size,omitzero"`
	SHA256 string `json:"sha256,omitzero"`
	// From is the file of the old app that the file copies, or patches
	// with its Data. Without From, Data is the file, compressed.
	From string `json:"from,omitzero"`
	Data int64  `json:"data,omitzero"`
}

func (e *deltaEntry) isFile() bool { return !e.Dir && e.Link == "" }

// maxDiff is the size of the largest files that deltas patch: making the
// patch takes about fifteen times as much memory. Larger files that
// changed are included whole.
const maxDiff = 256 << 20

// stapledTicket is where stapling writes the notarization ticket of an app
// bundle. The archive's app has it, but an app installed from a disk image
// that mygo made before stapling the app it copies in (dmg.go) does not,
// so deltas include it whole, never as a copy or patch of the old app's.
const stapledTicket = "Contents/CodeResources"

type targetFile struct {
	entry         deltaEntry
	data          []byte
	mu            sync.Mutex
	fullBlob      []byte
	hasFullBlob   bool
	minKnownLimit int
}

// deflatedSmaller returns the DEFLATE-compressed file and true if its size is
// strictly smaller than limit (or always when limit <= 0), caching results
// across deltas sharing the same DeltaTarget.
func (f *targetFile) deflatedSmaller(limit int) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hasFullBlob {
		if limit <= 0 || len(f.fullBlob) < limit {
			return f.fullBlob, true
		}
		return nil, false
	}
	if limit > 0 && f.minKnownLimit >= limit {
		return nil, false
	}
	// When probing a large file, check slightly past limit (up to 2x) so
	// concurrent deltas with slightly larger patches reuse the lower bound
	// without re-compressing the file prefix.
	probeLimit := limit
	if limit > 0 && len(f.data) > 64<<10 && limit*2 < len(f.data)/2 {
		probeLimit = limit * 2
	}
	blob, ok := deflateLimit(f.data, probeLimit)
	if ok {
		f.fullBlob = blob
		f.hasFullBlob = true
		if limit <= 0 || len(blob) < limit {
			return blob, true
		}
		return nil, false
	}
	if probeLimit > f.minKnownLimit {
		f.minKnownLimit = probeLimit
	}
	return nil, false
}

// DeltaTarget holds the pre-loaded tree of the new app version so that
// multiple deltas from different earlier versions can be built concurrently
// without repeatedly reading, hashing, or compressing the new files.
type DeltaTarget struct {
	version    string
	entries    []*targetFile
	byPath     map[string]*targetFile
	sizeExists map[int64]bool
}

// LoadDeltaTarget reads the app tree of version to in newDir (the named
// entries, or all of newDir when entries is nil) into a reusable DeltaTarget.
func LoadDeltaTarget(to, newDir string, entries []string, executables ...string) (*DeltaTarget, error) {
	if entries == nil {
		all, err := os.ReadDir(newDir)
		if err != nil {
			return nil, err
		}
		for _, e := range all {
			entries = append(entries, e.Name())
		}
	}

	t := &DeltaTarget{
		version:    to,
		byPath:     map[string]*targetFile{},
		sizeExists: map[int64]bool{},
	}
	type fileTask struct {
		tf   *targetFile
		path string
		perm fs.FileMode
	}
	var fileTasks []fileTask

	for _, top := range entries {
		err := filepath.WalkDir(filepath.Join(newDir, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			tf := &targetFile{entry: deltaEntry{Path: relPath(newDir, p)}}
			switch {
			case d.IsDir():
				tf.entry.Dir = true
			case d.Type()&fs.ModeSymlink != 0:
				link, err := os.Readlink(p)
				if err != nil {
					return err
				}
				tf.entry.Link = filepath.ToSlash(link)
			case d.Type().IsRegular():
				info, err := d.Info()
				if err != nil {
					return err
				}
				fileTasks = append(fileTasks, fileTask{tf: tf, path: p, perm: info.Mode().Perm()})
			default:
				return fmt.Errorf("%s is not a file, directory or link", p)
			}
			t.entries = append(t.entries, tf)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	readOne := func(task fileTask) error {
		b, err := os.ReadFile(task.path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		mode := archiveFileMode(task.tf.entry.Path, task.perm, executables)
		task.tf.entry.Mode = uint32(mode)
		task.tf.entry.Size = int64(len(b))
		task.tf.entry.SHA256 = hex.EncodeToString(sum[:])
		task.tf.data = b
		return nil
	}

	if len(fileTasks) <= 1 {
		for _, task := range fileTasks {
			if err := readOne(task); err != nil {
				return nil, err
			}
		}
	} else {
		workers := min(len(fileTasks), runtime.GOMAXPROCS(0))
		ch := make(chan fileTask, len(fileTasks))
		for _, task := range fileTasks {
			ch <- task
		}
		close(ch)
		var (
			wg       sync.WaitGroup
			errMu    sync.Mutex
			firstErr error
		)
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for task := range ch {
					if err := readOne(task); err != nil {
						errMu.Lock()
						if firstErr == nil {
							firstErr = err
						}
						errMu.Unlock()
						return
					}
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
	}

	for _, task := range fileTasks {
		t.byPath[task.tf.entry.Path] = task.tf
		t.sizeExists[task.tf.entry.Size] = true
	}
	return t, nil
}

type oldFileEntry struct {
	sum  string // SHA-256 hex, empty if no new file shares this size
	size int64
	data []byte // populated only when needed for Diff
	path string // on-disk path when loaded from a directory without preloading
}

// OldTree holds the indexed regular files of an earlier app version.
type OldTree struct {
	files map[string]oldFileEntry
	bySum map[string]string
}

func loadOldTreeFromDir(oldDir string, target *DeltaTarget) (*OldTree, error) {
	old := &OldTree{
		files: map[string]oldFileEntry{},
		bySum: map[string]string{},
	}
	err := filepath.WalkDir(oldDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		// The FileList too is included whole: the updater rewrites the
		// installed app's, which may then differ from the archive's.
		rel := relPath(oldDir, p)
		if rel == stapledTicket || rel == FileList {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size := info.Size()
		var sumHex string
		if target == nil || target.sizeExists[size] {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			h := sha256.New()
			size, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return err
			}
			sumHex = hex.EncodeToString(h.Sum(nil))
			if prev, ok := old.bySum[sumHex]; !ok || rel < prev {
				old.bySum[sumHex] = rel
			}
		}
		old.files[rel] = oldFileEntry{sum: sumHex, size: size, path: p}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return old, nil
}

// LoadOldTreeFromArchive reads an earlier version's .tar.gz update archive
// directly into an OldTree in memory without extracting it to disk. When
// bundle is true (macOS), the archive must hold a single top-level .app
// directory whose prefix is stripped from entry paths.
func LoadOldTreeFromArchive(r io.Reader, bundle bool, target *DeltaTarget) (*OldTree, error) {
	gz, err := NewGzipReader(r)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	old := &OldTree{
		files: map[string]oldFileEntry{},
		bySum: map[string]string{},
	}
	var (
		written     int64
		bundleName  string
		bundleIsDir bool
		topNames    = map[string]struct{}{}
	)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := path.Clean(hdr.Name)
		if !fs.ValidPath(name) || name == "." {
			return nil, fmt.Errorf("invalid path in update archive: %q", hdr.Name)
		}
		top, rest, hasRest := strings.Cut(name, "/")
		topNames[top] = struct{}{}
		if bundle {
			if len(topNames) > 1 || !strings.HasSuffix(top, ".app") {
				return nil, errors.New("its archive holds no app bundle")
			}
			bundleName = top
			if hasRest || hdr.Typeflag == tar.TypeDir {
				bundleIsDir = true
			}
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeSymlink:
			resolved := path.Join(path.Dir(name), hdr.Linkname)
			if path.IsAbs(hdr.Linkname) || !fs.ValidPath(resolved) {
				return nil, fmt.Errorf("update archive link %q points outside the app", hdr.Name)
			}
			continue
		case tar.TypeReg:
		default:
			return nil, fmt.Errorf("unsupported entry in update archive: %q", hdr.Name)
		}

		if hdr.Size < 0 || hdr.Size > MaxUnpackedSize-written {
			return nil, fmt.Errorf("update archive unpacks to more than %d bytes", MaxUnpackedSize)
		}
		written += hdr.Size

		rel := name
		if bundle {
			if !hasRest {
				return nil, errors.New("its archive holds no app bundle")
			}
			rel = rest
		}
		if rel == stapledTicket || rel == FileList {
			continue
		}

		needHash := target == nil || target.sizeExists[hdr.Size]
		tf := target.byPath[rel]
		needData := tf != nil && hdr.Size > 0 && hdr.Size <= maxDiff && tf.entry.Size <= maxDiff

		if needData {
			buf := make([]byte, hdr.Size)
			if _, err := io.ReadFull(tr, buf); err != nil {
				return nil, err
			}
			var sumHex string
			if needHash {
				sum := sha256.Sum256(buf)
				sumHex = hex.EncodeToString(sum[:])
				if prev, ok := old.bySum[sumHex]; !ok || rel < prev {
					old.bySum[sumHex] = rel
				}
				if tf.entry.SHA256 == sumHex {
					// Identical file: no diff needed, release the buffer immediately.
					buf = nil
				}
			}
			old.files[rel] = oldFileEntry{sum: sumHex, size: hdr.Size, data: buf}
		} else if needHash {
			h := sha256.New()
			if _, err := io.Copy(h, tr); err != nil {
				return nil, err
			}
			sumHex := hex.EncodeToString(h.Sum(nil))
			if prev, ok := old.bySum[sumHex]; !ok || rel < prev {
				old.bySum[sumHex] = rel
			}
			old.files[rel] = oldFileEntry{sum: sumHex, size: hdr.Size}
		} else if tf != nil {
			old.files[rel] = oldFileEntry{size: hdr.Size}
		}
	}

	if bundle && (len(topNames) != 1 || !bundleIsDir || !strings.HasSuffix(bundleName, ".app")) {
		return nil, errors.New("its archive holds no app bundle")
	}
	return old, nil
}

// WriteDelta writes to w the delta turning old (of version from) into t.
func (t *DeltaTarget) WriteDelta(w io.Writer, from string, old *OldTree) error {
	index := deltaIndex{
		From:    from,
		Version: t.version,
		Entries: make([]deltaEntry, len(t.entries)),
	}
	type blobJob struct {
		entryIdx int
		tf       *targetFile
		o        oldFileEntry
	}
	var jobs []blobJob

	for i, tf := range t.entries {
		e := tf.entry
		if e.isFile() {
			o := old.files[e.Path]
			if o.sum != "" && o.sum == e.SHA256 {
				e.From = e.Path
			} else if src, ok := old.bySum[e.SHA256]; ok {
				e.From = src // moved, or copied
			} else {
				jobs = append(jobs, blobJob{entryIdx: i, tf: tf, o: o})
			}
		}
		index.Entries[i] = e
	}

	blobs := make([][]byte, len(jobs))
	fromPaths := make([]string, len(jobs))

	runJob := func(j int) error {
		job := jobs[j]
		tf := job.tf
		o := job.o
		if o.size > 0 && o.size <= maxDiff && len(tf.data) <= maxDiff {
			prev := o.data
			if prev == nil && o.path != "" {
				var err error
				prev, err = os.ReadFile(o.path)
				if err != nil {
					return err
				}
			}
			if prev != nil {
				patch := Diff(prev, tf.data)
				if blob, smaller := tf.deflatedSmaller(len(patch)); smaller {
					blobs[j] = blob
				} else {
					fromPaths[j] = tf.entry.Path
					blobs[j] = patch
				}
				return nil
			}
		}
		blob, _ := tf.deflatedSmaller(0)
		blobs[j] = blob
		return nil
	}

	if len(jobs) <= 1 {
		for j := range jobs {
			if err := runJob(j); err != nil {
				return err
			}
		}
	} else {
		workers := min(len(jobs), runtime.GOMAXPROCS(0))
		ch := make(chan int, len(jobs))
		for j := range jobs {
			ch <- j
		}
		close(ch)
		var (
			wg       sync.WaitGroup
			errMu    sync.Mutex
			firstErr error
		)
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for j := range ch {
					if err := runJob(j); err != nil {
						errMu.Lock()
						if firstErr == nil {
							firstErr = err
						}
						errMu.Unlock()
						return
					}
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return firstErr
		}
	}

	for j, job := range jobs {
		index.Entries[job.entryIdx].From = fromPaths[j]
		index.Entries[job.entryIdx].Data = int64(len(blobs[j]))
	}

	js, err := json.Marshal(index)
	if err != nil {
		return err
	}
	js = deflateChunk(js, flate.BestCompression, true)
	bw := bufio.NewWriterSize(w, 64<<10)
	head := binary.AppendUvarint([]byte(deltaMagic), uint64(len(js)))
	if _, err := bw.Write(head); err != nil {
		return err
	}
	if _, err := bw.Write(js); err != nil {
		return err
	}
	for _, b := range blobs {
		if _, err := bw.Write(b); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// WriteDelta writes the delta that turns the app in oldDir, of version from,
// into the app in newDir, of version to: the entries of newDir, or all of
// it when entries is nil. The names in executables are regular files that
// get mode 0755 whatever their mode on disk, as in WriteArchive.
func WriteDelta(w io.Writer, from, to, oldDir, newDir string, entries []string, executables ...string) error {
	target, err := LoadDeltaTarget(to, newDir, entries, executables...)
	if err != nil {
		return err
	}
	old, err := loadOldTreeFromDir(oldDir, target)
	if err != nil {
		return err
	}
	return target.WriteDelta(w, from, old)
}

func relPath(dir, p string) string {
	rel, _ := filepath.Rel(dir, p)
	return filepath.ToSlash(rel)
}

// maxDeltaIndex limits the index of a delta that an app reads.
const maxDeltaIndex = 16 << 20

var errDamagedDelta = errors.New("damaged delta update")

// ApplyDelta makes in newDir, which must not exist, the app that the delta
// of size bytes read from r makes of the app in oldDir. The delta must
// update version from to version to, and every file it makes must have
// the size and SHA-256 its index gives.
func ApplyDelta(r io.ReaderAt, size int64, from, to, oldDir, newDir string) error {
	var head [len(deltaMagic) + binary.MaxVarintLen64]byte
	n, _ := r.ReadAt(head[:min(size, int64(len(head)))], 0)
	if !bytes.HasPrefix(head[:n], []byte(deltaMagic)) {
		return errors.New("not a delta update")
	}
	var indexLen uint64
	k, ok := uvarints(head[len(deltaMagic):n], &indexLen)
	start := int64(len(deltaMagic)) + k
	if !ok || indexLen > uint64(size-start) {
		return errDamagedDelta
	}
	js, err := io.ReadAll(io.LimitReader(flate.NewReader(io.NewSectionReader(r, start, int64(indexLen))), maxDeltaIndex+1))
	if err != nil || len(js) > maxDeltaIndex {
		return errDamagedDelta
	}
	var index deltaIndex
	if err := json.Unmarshal(js, &index); err != nil {
		return errDamagedDelta
	}
	if index.From != from || index.Version != to {
		return fmt.Errorf("the delta updates %s to %s, not %s to %s", index.From, index.Version, from, to)
	}

	// Check the index before making anything.
	offset := start + int64(indexLen)
	seen := map[string]bool{}
	for _, e := range index.Entries {
		if !fs.ValidPath(e.Path) || e.Path == "." || seen[e.Path] || e.Size < 0 || e.Data < 0 || e.Data > size-offset ||
			e.Dir && e.Link != "" || !e.isFile() && (e.Size != 0 || e.Data != 0 || e.From != "") ||
			e.From != "" && !fs.ValidPath(e.From) || e.isFile() && e.From == "" && e.Data == 0 {
			return errDamagedDelta
		}
		if e.Link != "" {
			if target := path.Join(path.Dir(e.Path), e.Link); path.IsAbs(e.Link) || !fs.ValidPath(target) {
				return fmt.Errorf("delta update link %q points outside the app", e.Path)
			}
		}
		seen[e.Path] = true
		offset += e.Data
	}
	if offset != size {
		return errDamagedDelta
	}

	if err := os.Mkdir(newDir, 0o755); err != nil {
		return err
	}
	oldRoot, err := os.OpenRoot(oldDir)
	if err != nil {
		return err
	}
	defer oldRoot.Close()
	newRoot, err := os.OpenRoot(newDir)
	if err != nil {
		return err
	}
	defer newRoot.Close()
	offset = start + int64(indexLen)
	for _, e := range index.Entries {
		name := filepath.FromSlash(e.Path)
		if dir := filepath.Dir(name); dir != "." {
			if err := newRoot.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		switch {
		case e.Dir:
			err = newRoot.MkdirAll(name, 0o755)
		case e.Link != "":
			err = newRoot.Symlink(filepath.FromSlash(e.Link), name)
		default:
			err = applyFile(e, io.NewSectionReader(r, offset, e.Data), oldRoot, newRoot)
			offset += e.Data
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// applyFile makes the file of e from data, its data in the delta.
func applyFile(e deltaEntry, data *io.SectionReader, oldRoot, newRoot *os.Root) error {
	f, err := newRoot.OpenFile(filepath.FromSlash(e.Path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, fs.FileMode(e.Mode).Perm()|0o200)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	out := &limitWriter{w: io.MultiWriter(f, h), n: e.Size}
	if e.From == "" {
		_, err = io.Copy(out, flate.NewReader(data))
	} else {
		var src *os.File
		if src, err = oldRoot.Open(filepath.FromSlash(e.From)); err != nil {
			return err
		}
		defer src.Close()
		var info fs.FileInfo
		switch info, err = src.Stat(); {
		case err != nil:
		case !info.Mode().IsRegular():
			err = fmt.Errorf("%s is not a file", e.From)
		case e.Data == 0:
			_, err = io.Copy(out, src)
		default:
			err = Patch(out, e.Size, src, info.Size(), data, e.Data)
		}
	}
	if err == nil {
		err = f.Close()
	}
	if err == errDamagedPatch || err == errTooLong || err == nil && (out.n != 0 || hex.EncodeToString(h.Sum(nil)) != e.SHA256) {
		// Most likely, the app is not the one the delta was made from.
		return fmt.Errorf("the delta update made %s wrong", e.Path)
	}
	if err == nil {
		err = newRoot.Chmod(filepath.FromSlash(e.Path), fs.FileMode(e.Mode).Perm())
	}
	return err
}

var errTooLong = errors.New("too long")

// limitWriter fails writes past n bytes.
type limitWriter struct {
	w io.Writer
	n int64
}

func (l *limitWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > l.n {
		return 0, errTooLong
	}
	l.n -= int64(len(b))
	return l.w.Write(b)
}
