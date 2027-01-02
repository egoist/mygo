package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/flate"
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
	"sync/atomic"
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
// index takes up to eight bytes per input byte. Larger files that change
// are included whole.
const maxDiff = 256 << 20

// stapledTicket is where stapling writes the notarization ticket of an app
// bundle. The archive's app has it, but an app installed from a disk image
// that mygo made before stapling the app it copies in (dmg.go) does not,
// so deltas include it whole, never as a copy or patch of the old app's.
const stapledTicket = "Contents/CodeResources"

type targetFile struct {
	entry deltaEntry
	data  []byte

	mu     sync.Mutex
	offset int
	blob   []byte
}

// deflatedSmaller returns the file compressed if it beats limit, or always
// for a zero limit. Compress fixed chunks only as far as needed. A later
// delta with more room resumes the very same stream, so a file sent whole
// has the same bytes whichever version asks for it first.
func (f *targetFile) deflatedSmaller(limit int) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for limit == 0 || len(f.blob) < limit {
		if f.blob != nil && f.offset == len(f.data) {
			return f.blob, true
		}
		end := f.offset + min(len(f.data)-f.offset, 1<<20)
		part := deflateParallel(f.data[f.offset:end], end == len(f.data))
		if f.blob == nil {
			f.blob = part
		} else {
			f.blob = append(f.blob, part...)
		}
		f.offset = end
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
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				sum := sha256.Sum256(data)
				tf.data = data
				tf.entry.Mode = uint32(archiveFileMode(tf.entry.Path, info.Mode().Perm(), executables))
				tf.entry.Size = int64(len(data))
				tf.entry.SHA256 = hex.EncodeToString(sum[:])
				t.byPath[tf.entry.Path] = tf
				t.sizeExists[tf.entry.Size] = true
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
	return t, nil
}

// An old app supplies copies (also for files that moved) and the bytes of
// changed files worth patching. Only files of a size in the new app need
// hashing, and only files at the same path can supply a patch.
type oldTree struct {
	files map[string]oldFile
	bySum map[string]string
}

type oldFile struct {
	sum  string
	data []byte
}

func newOldTree() *oldTree {
	return &oldTree{files: make(map[string]oldFile), bySum: make(map[string]string)}
}

func (old *oldTree) add(t *DeltaTarget, name string, size int64, r io.Reader) error {
	// The updater rewrites FileList, and the installed bundle may lack its
	// ticket. Neither is a source for a copy or patch.
	if name == stapledTicket || name == FileList {
		return nil
	}
	next := t.byPath[name]
	var f oldFile
	if next != nil && size > 0 && size <= maxDiff && next.entry.Size > 0 && next.entry.Size <= maxDiff {
		f.data = make([]byte, size)
		if _, err := io.ReadFull(r, f.data); err != nil {
			return err
		}
		r = bytes.NewReader(f.data)
	}
	if t.sizeExists[size] {
		h := sha256.New()
		if _, err := io.Copy(h, r); err != nil {
			return err
		}
		f.sum = hex.EncodeToString(h.Sum(nil))
		if prev, ok := old.bySum[f.sum]; !ok || name < prev {
			old.bySum[f.sum] = name
		}
	}
	if next != nil {
		if f.sum == next.entry.SHA256 {
			f.data = nil
		}
		old.files[name] = f
	}
	return nil
}

// WriteDeltaFromTar writes the delta from the verified tar stream r of
// version from to t. On macOS the delta covers the contents of the single
// .app bundle, whose name may have changed.
func (t *DeltaTarget) WriteDeltaFromTar(w io.Writer, from string, r io.Reader, bundle bool) error {
	old := newOldTree()
	tr := tar.NewReader(r)
	var written int64
	var bundleName string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if !fs.ValidPath(name) || name == "." {
			return fmt.Errorf("invalid path in update archive: %q", hdr.Name)
		}
		rel := name
		if bundle {
			top, rest, nested := strings.Cut(name, "/")
			if !strings.HasSuffix(top, ".app") || (bundleName != "" && top != bundleName) ||
				(!nested && hdr.Typeflag != tar.TypeDir) {
				return errors.New("its archive holds no app bundle")
			}
			bundleName, rel = top, rest
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeSymlink:
			if !safeLinkTarget(name, hdr.Linkname) {
				return fmt.Errorf("update archive link %q points outside the app", hdr.Name)
			}
			continue
		case tar.TypeReg:
		default:
			return fmt.Errorf("unsupported entry in update archive: %q", hdr.Name)
		}
		if hdr.Size < 0 || hdr.Size > MaxUnpackedSize-written {
			return fmt.Errorf("update archive unpacks to more than %d bytes", MaxUnpackedSize)
		}
		written += hdr.Size
		if err := old.add(t, rel, hdr.Size, tr); err != nil {
			return err
		}
	}
	if bundle && bundleName == "" {
		return errors.New("its archive holds no app bundle")
	}
	return t.writeDelta(w, from, old)
}

// Process files in tree order. Versions and the chunks of a large patch
// already run in parallel, and each additional patch needs its own index.
func (t *DeltaTarget) writeDelta(w io.Writer, from string, old *oldTree) error {
	index := deltaIndex{From: from, Version: t.version, Entries: make([]deltaEntry, len(t.entries))}
	var blobs [][]byte
	for i, f := range t.entries {
		e := f.entry
		if e.isFile() {
			prev := old.files[e.Path]
			src := old.bySum[e.SHA256]
			switch {
			case prev.sum == e.SHA256:
				e.From = e.Path
			case src != "":
				e.From = src
			default:
				var patch []byte
				if prev.data != nil {
					patch = Diff(prev.data, f.data)
				}
				blob, smaller := f.deflatedSmaller(len(patch))
				if !smaller {
					e.From, blob = e.Path, patch
				}
				e.Data = int64(len(blob))
				blobs = append(blobs, blob)
			}
		}
		index.Entries[i] = e
	}
	js, err := json.Marshal(index)
	if err != nil {
		return err
	}
	js = deflateChunk(js, true)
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
	old := newOldTree()
	err = filepath.WalkDir(oldDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return old.add(target, relPath(oldDir, p), info.Size(), f)
	})
	if err != nil {
		return err
	}
	return target.writeDelta(w, from, old)
}

func relPath(dir, p string) string {
	rel, _ := filepath.Rel(dir, p)
	return filepath.ToSlash(rel)
}

// maxDeltaIndex limits the index of a delta that an app reads.
const maxDeltaIndex = 16 << 20

// defaultDeltaWorkers bounds concurrent file copies/patches during ApplyDelta.
const defaultDeltaWorkers = 4

type fileJob struct {
	entry  deltaEntry
	offset int64
}

var errDamagedDelta = errors.New("damaged delta update")

// ApplyDelta makes in newDir, which must not exist, the app that the delta
// of size bytes read from r makes of the app in oldDir. The delta must
// update version from to version to, and every file it makes must have
// the size and SHA-256 its index gives.
func ApplyDelta(r io.ReaderAt, size int64, from, to, oldDir, newDir string) error {
	if size < 0 {
		return errDamagedDelta
	}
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
			if !safeLinkTarget(e.Path, e.Link) {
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
	createdDirs := map[string]bool{".": true}
	ensureDir := func(dir string) error {
		if createdDirs[dir] {
			return nil
		}
		if err := newRoot.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for d := dir; d != "." && !createdDirs[d]; d = filepath.Dir(d) {
			createdDirs[d] = true
		}
		return nil
	}
	var jobs []fileJob
	for _, e := range index.Entries {
		name := filepath.FromSlash(e.Path)
		if dir := filepath.Dir(name); dir != "." {
			if err := ensureDir(dir); err != nil {
				return err
			}
		}
		switch {
		case e.Dir:
			if err := ensureDir(name); err != nil {
				return err
			}
		case e.Link != "":
			if err := newRoot.Symlink(filepath.FromSlash(e.Link), name); err != nil {
				return err
			}
		default:
			jobs = append(jobs, fileJob{entry: e, offset: offset})
			offset += e.Data
		}
	}
	return applyDeltaFiles(r, jobs, oldRoot, newRoot, min(runtime.GOMAXPROCS(0), defaultDeltaWorkers))
}

func applyDeltaFiles(r io.ReaderAt, jobs []fileJob, oldRoot, newRoot *os.Root, workers int) error {
	if len(jobs) == 0 {
		return nil
	}
	workers = max(1, min(workers, len(jobs)))
	if workers == 1 {
		copyBuf := make([]byte, 256<<10)
		for _, job := range jobs {
			if err := applyFile(job.entry, io.NewSectionReader(r, job.offset, job.entry.Data), oldRoot, newRoot, copyBuf); err != nil {
				return err
			}
		}
		return nil
	}
	var (
		next     atomic.Int64
		failed   atomic.Bool
		errOnce  sync.Once
		firstErr error
		wg       sync.WaitGroup
	)
	for range workers {
		wg.Go(func() {
			copyBuf := make([]byte, 256<<10)
			for {
				if failed.Load() {
					return
				}
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				job := jobs[i]
				if err := applyFile(job.entry, io.NewSectionReader(r, job.offset, job.entry.Data), oldRoot, newRoot, copyBuf); err != nil {
					failed.Store(true)
					errOnce.Do(func() { firstErr = err })
					return
				}
			}
		})
	}
	wg.Wait()
	return firstErr
}

// applyFile makes the file of e from data, its data in the delta.
func applyFile(e deltaEntry, data *io.SectionReader, oldRoot, newRoot *os.Root, copyBuf []byte) error {
	mode := fs.FileMode(e.Mode).Perm()
	f, err := newRoot.OpenFile(filepath.FromSlash(e.Path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o200)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	out := &limitWriter{w: io.MultiWriter(f, h), n: e.Size}
	if e.From == "" {
		var zr io.Reader = data
		if e.Data > 4096 {
			zr = bufio.NewReaderSize(data, int(min(e.Data, 64<<10)))
		}
		_, err = io.CopyBuffer(out, flate.NewReader(zr), copyBuf)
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
			_, err = io.CopyBuffer(out, src, copyBuf)
		default:
			err = Patch(out, e.Size, src, info.Size(), data, e.Data)
		}
	}
	if err == nil && out.n == 0 && hex.EncodeToString(h.Sum(nil)) == e.SHA256 {
		// On Windows, OpenFile already left the file writable; Chmod only toggles read-only.
		if runtime.GOOS != "windows" || mode&0o200 == 0 {
			err = f.Chmod(mode)
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == errDamagedPatch || err == errTooLong || err == nil {
		// Most likely, the app is not the one the delta was made from.
		return fmt.Errorf("the delta update made %s wrong", e.Path)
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
