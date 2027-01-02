package update

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// makeSyntheticExecutablePair produces a deterministic ~40 MiB pair of
// executable-like buffers with shifted sections and scattered small edits,
// causing Diff to emit many small bsdiff blocks.
func makeSyntheticExecutablePair() (oldData, newData []byte) {
	const size = 40 << 20
	r := rand.New(rand.NewPCG(42, 99))
	oldData = make([]byte, size)
	for i := 0; i < len(oldData); i += 8 {
		v := r.Uint64()
		oldData[i] = byte(v)
		oldData[i+1] = byte(v >> 8)
		oldData[i+2] = byte(v >> 16)
		oldData[i+3] = byte(v >> 24)
		oldData[i+4] = byte(v >> 32)
		oldData[i+5] = byte(v >> 40)
		oldData[i+6] = byte(v >> 48)
		oldData[i+7] = byte(v >> 56)
	}
	// Shift middle chunks and sprinkle small 1-byte edits every ~1 KiB to
	// mirror relocation/address changes across a recompiled binary.
	newData = slices.Clone(oldData)
	for i := 0; i < len(newData); i += 1024 {
		newData[i] += byte(1 + r.IntN(7))
	}
	shift := make([]byte, 4096)
	for i := range shift {
		shift[i] = byte(r.Uint32())
	}
	mid := size / 2
	newData = slices.Concat(newData[:mid], shift, newData[mid:len(newData)-len(shift)])
	return oldData, newData
}

func BenchmarkPatchFile(b *testing.B) {
	dir := b.TempDir()
	oldData, newData := makeSyntheticExecutablePair()
	patchData := Diff(oldData, newData)
	wantSum := sha256.Sum256(newData)

	oldPath := filepath.Join(dir, "old.bin")
	patchPath := filepath.Join(dir, "patch.bin")
	if err := os.WriteFile(oldPath, oldData, 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(patchPath, patchData, 0o644); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := range b.N {
		outPath := filepath.Join(dir, fmt.Sprintf("out-%d.bin", i))
		oldF, err := os.Open(oldPath)
		if err != nil {
			b.Fatal(err)
		}
		patchF, err := os.Open(patchPath)
		if err != nil {
			oldF.Close()
			b.Fatal(err)
		}
		outF, err := os.Create(outPath)
		if err != nil {
			oldF.Close()
			patchF.Close()
			b.Fatal(err)
		}
		h := sha256.New()
		out := &limitWriter{w: io.MultiWriter(outF, h), n: int64(len(newData))}
		err = Patch(out, int64(len(newData)), oldF, int64(len(oldData)), patchF, int64(len(patchData)))
		closeErr := outF.Close()
		oldF.Close()
		patchF.Close()
		if err != nil {
			b.Fatalf("Patch: %v", err)
		}
		if closeErr != nil {
			b.Fatalf("close output: %v", closeErr)
		}
		if got := h.Sum(nil); !bytes.Equal(got, wantSum[:]) {
			b.Fatalf("SHA-256 mismatch: got %x, want %x", got, wantSum)
		}
		b.StopTimer()
		_ = os.Remove(outPath)
		b.StartTimer()
	}
	b.ReportMetric(float64(len(patchData)), "patch-bytes")
}

func BenchmarkApplyDelta(b *testing.B) {
	const unchangedFiles = 12_000
	dir := b.TempDir()
	oldDir := filepath.Join(dir, "old")
	newDir := filepath.Join(dir, "new")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		b.Fatal(err)
	}

	oldBin, newBin := makeSyntheticExecutablePair()
	if err := os.WriteFile(filepath.Join(oldDir, "app.bin"), oldBin, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "app.bin"), newBin, 0o755); err != nil {
		b.Fatal(err)
	}

	r := rand.New(rand.NewPCG(7, 13))
	for i := range unchangedFiles {
		rel := filepath.Join("resources", fmt.Sprintf("pkg-%02d", i%40), fmt.Sprintf("sub-%02d", (i/40)%15), fmt.Sprintf("file-%04d.js", i))
		size := 1024 + r.IntN(3072)
		buf := make([]byte, size)
		for j := range buf {
			buf[j] = 'a' + byte(j%26)
		}
		buf[0] = byte(i)
		buf[1] = byte(i >> 8)
		for _, root := range []string{oldDir, newDir} {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				b.Fatal(err)
			}
			if err := os.WriteFile(p, buf, 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	// Include a couple of added and modified small files.
	if err := os.WriteFile(filepath.Join(newDir, "resources", "added.txt"), []byte("new file payload\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "resources", "config.json"), []byte(`{"version":"1.0.0"}`), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "resources", "config.json"), []byte(`{"version":"1.1.0"}`), 0o644); err != nil {
		b.Fatal(err)
	}

	deltaPath := filepath.Join(dir, "update.delta")
	df, err := os.Create(deltaPath)
	if err != nil {
		b.Fatal(err)
	}
	if err := WriteDelta(df, "1.0.0", "1.1.0", oldDir, newDir, nil); err != nil {
		df.Close()
		b.Fatal(err)
	}
	if err := df.Close(); err != nil {
		b.Fatal(err)
	}
	info, err := os.Stat(deltaPath)
	if err != nil {
		b.Fatal(err)
	}
	wantBinSum := sha256.Sum256(newBin)
	wantBinHex := hex.EncodeToString(wantBinSum[:])

	b.ResetTimer()
	for i := range b.N {
		outDir := filepath.Join(dir, fmt.Sprintf("applied-%d", i))
		f, err := os.Open(deltaPath)
		if err != nil {
			b.Fatal(err)
		}
		err = ApplyDelta(f, info.Size(), "1.0.0", "1.1.0", oldDir, outDir)
		f.Close()
		if err != nil {
			b.Fatalf("ApplyDelta: %v", err)
		}
		b.StopTimer()
		gotBin, err := os.ReadFile(filepath.Join(outDir, "app.bin"))
		if err != nil {
			b.Fatal(err)
		}
		sum := sha256.Sum256(gotBin)
		if hex.EncodeToString(sum[:]) != wantBinHex {
			b.Fatalf("app.bin SHA-256 mismatch")
		}
		_ = os.RemoveAll(outDir)
		b.StartTimer()
	}
	b.ReportMetric(float64(info.Size()), "delta-bytes")
}
