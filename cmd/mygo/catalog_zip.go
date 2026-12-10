package main

import (
	"archive/zip"
	"compress/flate"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/internal/i18ngen"
)

// catalogOverlay gives production builds a compressed copy of the original
// catalogs without writing build artifacts into the project.
func catalogOverlay(c *Config, work string, overlay map[string]string) error {
	if c.I18n == nil {
		return nil
	}
	dir := c.path(c.I18n.Dir)
	cat, diags, err := loadCatalogs(c)
	if err != nil {
		return err
	}
	if err := diags.Err(); err != nil {
		return err
	}
	pkg, err := i18ngen.PackageName(dir)
	if err != nil {
		return err
	}
	src, err := i18ngen.GoZip(cat, pkg)
	if err != nil {
		return err
	}
	zipTarget := filepath.Join(dir, i18ngen.CatalogZipFile)
	if _, err := os.Lstat(zipTarget); err == nil {
		return fmt.Errorf("%s is in the way of embedding the catalogs; rename it", zipTarget)
	} else if !os.IsNotExist(err) {
		return err
	}
	zipPath := filepath.Join(work, i18ngen.CatalogZipFile)
	names := slices.Sorted(maps.Keys(cat.Files))
	for i := range names {
		names[i] += ".json"
	}
	if err := writeCatalogZip(dir, zipPath, names); err != nil {
		return err
	}
	goPath := filepath.Join(work, i18ngen.GoFile)
	if err := os.WriteFile(goPath, src, 0o644); err != nil {
		return err
	}
	overlay[filepath.Join(dir, i18ngen.GoFile)] = goPath
	overlay[zipTarget] = zipPath
	return nil
}

// writeCatalogZip preserves the original JSON bytes, in catalog-name order.
func writeCatalogZip(dir, out string, names []string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestCompression)
	})
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			z.Close()
			f.Close()
			return err
		}
		w, err := z.Create(name)
		if err != nil {
			z.Close()
			f.Close()
			return err
		}
		if _, err := w.Write(data); err != nil {
			z.Close()
			f.Close()
			return err
		}
	}
	if err := z.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
