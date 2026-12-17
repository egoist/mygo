package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Linux configures Linux packaging.
type Linux struct {
	// Maintainer of the Debian and RPM packages and of the PKGBUILD,
	// "Name <email>" (default: the author in package.json, else the app's
	// name).
	Maintainer string `json:"maintainer"`
	// Comment is a short description of the app, for its desktop entry and
	// its packages.
	Comment string `json:"comment"`
	// Categories of the desktop entry (default Utility).
	Categories []string `json:"categories"`
	// Depends lists packages the app needs besides GTK and WebKitGTK, by
	// package format or as a list of Debian packages mapped to Arch Linux
	// and RPM where known.
	Depends linuxDepends `json:"depends"`
	// WebView false says that the app shows no web page, in a window or a
	// ui.WebView, as an app of native UI: its packages depend on GTK
	// alone, and install.sh does not ask for WebKitGTK, which the app then
	// never loads (default true).
	WebView *bool `json:"webview"`
	// GTK3 builds the Linux app against GTK 3 (the tag mygo_gtk3), which
	// older desktop systems such as Kylin V10 SP1 have, instead of GTK 4.
	// Its packages depend on GTK 3, and install.sh checks for GTK 3.
	GTK3 bool `json:"gtk3"`
	// Command is the name of a command that runs the app, or a list of
	// names, as ["my-app", "ma"], which adds a short one: a link in
	// /usr/bin from the Debian and RPM packages and the PKGBUILD, and in
	// ~/.local/bin from install.sh, for each, which says to run the app
	// by the first it links. Empty means none, and the app opens from the
	// applications menu.
	Command commandNames `json:"command"`
	// Formats lists the packages mygo build writes: "deb", "rpm" and
	// "pkgbuild" (default all three). The archive with install.sh is
	// always written, as install.sh updates the app from it and the
	// PKGBUILD packages it; an empty list writes it alone.
	Formats []string `json:"formats"`
}

// linuxFormats are the packages linux.formats chooses from.
var linuxFormats = []string{"deb", "rpm", "pkgbuild"}

// builds reports whether mygo build writes the package of format, which
// linux.formats lists, or every one when it is left out.
func (l *Linux) builds(format string) bool {
	return l.Formats == nil || slices.Contains(l.Formats, format)
}

// commandNames are the names of linux.command, which takes one name, as
// "my-app", or a list of them, as ["my-app", "ma"].
type commandNames []string

func (n *commandNames) UnmarshalJSON(b []byte) error {
	var name string
	if json.Unmarshal(b, &name) == nil {
		*n = nil
		if name != "" {
			*n = commandNames{name}
		}
		return nil
	}
	var names []string
	if json.Unmarshal(b, &names) != nil {
		return fmt.Errorf("linux.command is a command name, or a list of them, not %s", b)
	}
	*n = names
	return nil
}

// linuxDepends holds extra Linux package dependencies for each package format.
// Unmarshaling a JSON string array populates Deb and sets legacy to true so
// archDepends and rpmDepends map those Debian package names through
// archPackages and rpmPackages.
type linuxDepends struct {
	Deb    []string `json:"deb"`
	RPM    []string `json:"rpm"`
	Arch   []string `json:"arch"`
	legacy bool     // true when unmarshaled from a JSON string array
}

func (d *linuxDepends) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*d = linuxDepends{}
		return nil
	}
	var list []string
	if err := json.Unmarshal(b, &list); err == nil {
		*d = linuxDepends{
			Deb:    list,
			legacy: len(list) > 0,
		}
		return nil
	}
	type raw linuxDepends
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var r raw
	if err := dec.Decode(&r); err != nil {
		return fmt.Errorf("linux.depends is a list of packages, or an object with deb, rpm and arch lists, not %s", b)
	}
	*d = linuxDepends(r)
	return nil
}

// webView reports whether the app may show web pages, which need
// WebKitGTK.
func (l *Linux) webView() bool { return l.WebView == nil || *l.WebView }

// GTK 4.14 is the earliest GTK MyGo runs on (internal/linux): its package
// as each packaging names it, with that version. Arch Linux's gtk4 has an
// epoch, and an RPM depends on Fedora's gtk4 or openSUSE's libgtk-4-1, as
// a rich dependency, beside the library's SONAME, which has no version.
const (
	debGTK  = "libgtk-4-1 (>= 4.14)"
	archGTK = "gtk4>=1:4.14"
	rpmGTK  = "(gtk4 >= 4.14 or libgtk-4-1 >= 4.14)"
)

// debGTK3 is the Debian package of GTK 3, which linux.gtk3 builds load
// instead of GTK 4 (libgtk-3-0t64 provides the same library on newer
// releases).
const debGTK3 = "libgtk-3-0 | libgtk-3-0t64"

// debDepends returns the Debian packages the app depends on: GTK 4.14 or
// later (GTK 3 with linux.gtk3), WebKitGTK when it shows web pages, and
// linux.depends.
func (l *Linux) debDepends() []string {
	depends := []string{debGTK}
	webkit := "libwebkitgtk-6.0-4"
	if l.GTK3 {
		depends = []string{debGTK3}
		webkit = "libwebkit2gtk-4.1-0"
	}
	if l.webView() {
		depends = append(depends, webkit)
	}
	return append(depends, l.Depends.Deb...)
}

// debRecommends are the Debian packages every app recommends: the system
// keyring for its secrets. Tray icons need no library: the backend serves
// them on the session bus (internal/linux/tray.go).
var debRecommends = []string{"libsecret-1-0"}

// commandRe matches the names linux.command may take.
var commandRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// debArch maps GOARCH to Debian architectures.
var debArch = map[string]string{"amd64": "amd64", "arm64": "arm64", "386": "i386", "arm": "armhf", "loong64": "loong64", "riscv64": "riscv64"}

// debVersion turns a semantic version into a Debian one: a pre-release
// sorts before its release with "~".
func debVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v = v[:i] + "~" + strings.ReplaceAll(v[i+1:], "-", ".")
	}
	return strings.ReplaceAll(v, "+", "~")
}

// writeDeb packages the Linux app in stage, the executable name and the
// files next to it, as a Debian package: the app in /opt/<name>, a link in
// /usr/bin for each name of linux.command, its desktop entry and icons. It
// depends on the Linux packages the app's packages name in their manifests,
// and recommends the ones they recommend. It returns the package's path.
func writeDeb(c *Config, stage, name, goarch string, app []string, manifests []linuxManifest) (string, error) {
	arch, ok := debArch[goarch]
	if !ok {
		return "", fmt.Errorf("no Debian architecture for %s", goarch)
	}
	data := newTarGz()
	opt := "opt/" + name
	for _, dir := range []string{"opt", opt, "usr", "usr/share", "usr/share/applications"} {
		data.dir(dir)
	}
	size := int64(0)
	md5sums := &bytes.Buffer{}
	for _, entry := range optEntries(app, name) {
		err := filepath.WalkDir(filepath.Join(stage, entry), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(stage, p)
			target := opt + "/" + filepath.ToSlash(rel)
			info, err := d.Info()
			if err != nil {
				return err
			}
			switch {
			case d.IsDir():
				data.dir(target)
			case info.Mode()&fs.ModeSymlink != 0:
				link, err := os.Readlink(p)
				if err != nil {
					return err
				}
				data.link(target, link)
			default:
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				mode := linuxPackageMode(rel, name, info.Mode())
				data.file(target, b, mode)
				size += int64(len(b))
				fmt.Fprintf(md5sums, "%x  %s\n", md5.Sum(b), target)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	if len(c.Linux.Command) > 0 {
		data.dir("usr/bin")
	}
	for _, command := range c.Linux.Command {
		data.link("usr/bin/"+command, "../../"+opt+"/"+name)
	}
	if xml := mimePackage(c); xml != "" {
		// Types the app defines; the shared-mime-info trigger registers them.
		for _, d := range []string{"usr/share/mime", "usr/share/mime/packages"} {
			data.dir(d)
		}
		data.file("usr/share/mime/packages/"+name+".xml", []byte(xml), 0o644)
		fmt.Fprintf(md5sums, "%x  usr/share/mime/packages/%s.xml\n", md5.Sum([]byte(xml)), name)
	}
	// The entry runs the app by its path, with or without a command, and
	// names its icon by its path.
	desktop := []byte(linuxDesktopEntry(c, "/"+opt+"/"+name, linuxDesktopIcon(c, name)))
	data.file("usr/share/applications/"+name+".desktop", desktop, 0o644)
	fmt.Fprintf(md5sums, "%x  usr/share/applications/%s.desktop\n", md5.Sum(desktop), name)
	icons, err := linuxIcons(c)
	if err != nil {
		return "", err
	}
	for _, icon := range icons {
		dir := icon.dir()
		for _, d := range []string{"usr/share/icons", "usr/share/icons/hicolor", path.Dir(dir), dir} {
			data.dir(d)
		}
		data.file(dir+"/"+name+".png", icon.png, 0o644)
		fmt.Fprintf(md5sums, "%x  %s/%s.png\n", md5.Sum(icon.png), dir, name)
	}

	packages := mergeLinuxPackages(formatDeb, c.Linux.debDepends(), manifests, debRecommends)
	description := c.Linux.Comment
	if description == "" {
		description = c.Name
	}
	var control strings.Builder
	fmt.Fprintf(&control, "Package: %s\nVersion: %s\nArchitecture: %s\nMaintainer: %s\nInstalled-Size: %d\nDepends: %s\n",
		name, debVersion(c.Version), arch, c.Linux.Maintainer, (size+1023)/1024, strings.Join(packages.depends, ", "))
	if len(packages.recommends) > 0 {
		fmt.Fprintf(&control, "Recommends: %s\n", strings.Join(packages.recommends, ", "))
	}
	fmt.Fprintf(&control, "Section: utils\nPriority: optional\nDescription: %s\n %s is a desktop application.\n", description, c.Name)
	ctl := newTarGz()
	ctl.file("control", []byte(control.String()), 0o644)
	ctl.file("md5sums", md5sums.Bytes(), 0o644)
	ctl.file("postinst", []byte(debPostinst(name)), 0o755)
	ctl.file("postrm", []byte(debPostrm(name)), 0o755)

	controlTar, err := ctl.bytes()
	if err != nil {
		return "", err
	}
	dataTar, err := data.bytes()
	if err != nil {
		return "", err
	}
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	for _, m := range []struct {
		name string
		data []byte
	}{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", controlTar}, {"data.tar.gz", dataTar}} {
		fmt.Fprintf(&deb, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, time.Now().Unix(), 0, 0, "100644", len(m.data))
		deb.Write(m.data)
		if len(m.data)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	out := filepath.Join(stage, fmt.Sprintf("%s_%s_%s.deb", name, debVersion(c.Version), arch))
	return out, os.WriteFile(out, deb.Bytes(), 0o644)
}

// linuxPackageMode returns the permissions of a file of the app in its
// Linux packages: 0755 for the app's executable and for files executable on
// the build host, 0644 for the rest. A build on Windows leaves no
// executable bit on its files, so the executable is named rather than
// read from its mode.
func linuxPackageMode(rel, name string, mode fs.FileMode) int64 {
	if filepath.ToSlash(rel) == name || mode&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// debPostinst refreshes the desktop entry, icon and MIME caches after an
// install, and puts a launcher on the desktop of each user that has a
// desktop directory: desktops such as UKUI on Kylin V10 SP1 list an
// installed app in their menu, not on the desktop.
func debPostinst(name string) string {
	return `#!/bin/sh
set -e

# Menus and file managers read the desktop entries, the hicolor icon cache
# and the MIME database, which a package does not always refresh itself.
if command -v update-desktop-database >/dev/null 2>&1; then
	update-desktop-database -q /usr/share/applications >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
	gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor >/dev/null 2>&1 || true
fi
if command -v update-mime-database >/dev/null 2>&1 && [ -d /usr/share/mime ]; then
	update-mime-database /usr/share/mime >/dev/null 2>&1 || true
fi

entry=/usr/share/applications/` + name + `.desktop
[ -f "$entry" ] || exit 0
for home in /home/* /root; do
	[ -d "$home" ] || continue
	user=$(stat -c %U "$home" 2>/dev/null) || continue
	desktop=
	if [ -f "$home/.config/user-dirs.dirs" ]; then
		desktop=$(sed -n 's/^XDG_DESKTOP_DIR="\$HOME\/\(.*\)"$/\1/p' "$home/.config/user-dirs.dirs" | head -n 1)
		if [ "$desktop" = "." ]; then desktop=; fi
	fi
	if [ -n "$desktop" ] && [ -d "$home/$desktop" ]; then
		desktop="$home/$desktop"
	elif [ -d "$home/Desktop" ]; then
		desktop="$home/Desktop"
	elif [ -d "$home/桌面" ]; then
		desktop="$home/桌面"
	else
		continue
	fi
	shortcut="$desktop/` + name + `.desktop"
	install -m 0755 "$entry" "$shortcut" 2>/dev/null || continue
	chown "$user": "$shortcut" 2>/dev/null || true
	# GNOME and desktops that follow it launch a .desktop file marked
	# trusted without asking; UKUI launches executable ones.
	if command -v gio >/dev/null 2>&1; then
		su -s /bin/sh "$user" -c 'gio set "$1" metadata::trusted true' sh "$shortcut" >/dev/null 2>&1 || true
	fi
done
`
}

// debPostrm removes the launchers that debPostinst put on desktops when the
// package is removed, and refreshes the caches of the files it leaves.
func debPostrm(name string) string {
	return `#!/bin/sh
set -e

remove_shortcut() {
	shortcut="$1/` + name + `.desktop"
	[ -f "$shortcut" ] || return 0
	if grep -qF "/opt/` + name + `/` + name + `" "$shortcut" 2>/dev/null; then
		rm -f "$shortcut"
	fi
}

if [ "$1" = remove ] || [ "$1" = purge ]; then
	for home in /home/* /root; do
		[ -d "$home" ] || continue
		desktop=
		if [ -f "$home/.config/user-dirs.dirs" ]; then
			desktop=$(sed -n 's/^XDG_DESKTOP_DIR="\$HOME\/\(.*\)"$/\1/p' "$home/.config/user-dirs.dirs" | head -n 1)
			if [ "$desktop" = "." ]; then desktop=; fi
		fi
		if [ -n "$desktop" ]; then
			remove_shortcut "$home/$desktop"
		fi
		remove_shortcut "$home/Desktop"
		remove_shortcut "$home/桌面"
	done
fi

if command -v update-desktop-database >/dev/null 2>&1; then
	update-desktop-database -q /usr/share/applications >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
	gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor >/dev/null 2>&1 || true
fi
if command -v update-mime-database >/dev/null 2>&1 && [ -d /usr/share/mime ]; then
	update-mime-database /usr/share/mime >/dev/null 2>&1 || true
fi
`
}

// optEntries returns the entries of app, the executable name and the files
// next to it, that packages install in /opt/<name>: all but the desktop
// entry, the icon and the MIME package, which they install where desktops
// look for them.
func optEntries(app []string, name string) []string {
	var entries []string
	for _, entry := range app {
		if !strings.HasSuffix(entry, ".desktop") && entry != name+".png" && entry != name+".xml" {
			entries = append(entries, entry)
		}
	}
	return entries
}

// linuxIcon is the app's icon in one of the sizes packages install in the
// hicolor theme.
type linuxIcon struct {
	size int
	png  []byte
}

// dir is where the icon goes, relative to the root.
func (i linuxIcon) dir() string {
	return fmt.Sprintf("usr/share/icons/hicolor/%dx%d/apps", i.size, i.size)
}

// linuxDesktopIcon is the Icon= value of the desktop entries of the
// Debian package, the RPM and the PKGBUILD: the path of the 256 pixel
// icon the package installs, or "" without an icon. A path rather than the
// icon's name, because desktop shells whose icon cache does not list the
// name, as UKUI on Kylin V10 SP1 shows a generic icon when the hicolor
// cache is stale, load a path directly.
func linuxDesktopIcon(c *Config, name string) string {
	if c.Icon == "" {
		return ""
	}
	return "/" + linuxIcon{size: 256}.dir() + "/" + name + ".png"
}

// linuxIcons returns the icon of the app at 256 and 512 pixels, the sizes
// of the hicolor theme packages install it in, or none without an icon.
func linuxIcons(c *Config) ([]linuxIcon, error) {
	if c.Icon == "" {
		return nil, nil
	}
	src, err := os.ReadFile(c.path(c.Icon))
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("icon %s: %w", c.Icon, err)
	}
	var icons []linuxIcon
	for _, px := range []int{256, 512} {
		var b bytes.Buffer
		if err := png.Encode(&b, resize(img, px)); err != nil {
			return nil, err
		}
		icons = append(icons, linuxIcon{px, b.Bytes()})
	}
	return icons, nil
}

// mimePackage returns the shared-mime-info package defining the MIME types
// of the file associations, or "" when they all have one.
func mimePackage(c *Config) string {
	var b strings.Builder
	for _, fa := range c.FileAssociations {
		t, defined := c.mimeType(fa)
		if !defined {
			continue
		}
		fmt.Fprintf(&b, "  <mime-type type=\"%s\">\n", xmlEscape(t))
		if fa.Name != "" {
			fmt.Fprintf(&b, "    <comment>%s</comment>\n", xmlEscape(fa.Name))
		}
		for _, ext := range fa.Ext {
			fmt.Fprintf(&b, "    <glob pattern=\"*.%s\"/>\n", ext)
		}
		b.WriteString("  </mime-type>\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<mime-info xmlns=\"http://www.freedesktop.org/standards/shared-mime-info\">\n" + b.String() + "</mime-info>\n"
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// tarGz builds a gzip compressed tar archive in memory, with entries under
// "./" owned by root, as Debian packages have them.
type tarGz struct {
	buf  bytes.Buffer
	gz   *gzip.Writer
	tw   *tar.Writer
	dirs []string
	err  error
}

func newTarGz() *tarGz {
	t := &tarGz{}
	t.gz, _ = gzip.NewWriterLevel(&t.buf, gzip.BestCompression)
	t.tw = tar.NewWriter(t.gz)
	return t
}

func (t *tarGz) write(hdr *tar.Header, data []byte) {
	if t.err != nil {
		return
	}
	hdr.Name = "./" + hdr.Name
	hdr.ModTime = time.Now()
	hdr.Uname, hdr.Gname = "root", "root"
	if t.err = t.tw.WriteHeader(hdr); t.err == nil && data != nil {
		_, t.err = t.tw.Write(data)
	}
}

func (t *tarGz) dir(name string) {
	if slices.Contains(t.dirs, name) {
		return
	}
	t.dirs = append(t.dirs, name)
	t.write(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o755}, nil)
}

func (t *tarGz) file(name string, data []byte, mode int64) {
	t.write(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: mode, Size: int64(len(data))}, data)
}

func (t *tarGz) link(name, target string) {
	t.write(&tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: target, Mode: 0o777}, nil)
}

func (t *tarGz) bytes() ([]byte, error) {
	if t.err != nil {
		return nil, t.err
	}
	if err := t.tw.Close(); err != nil {
		return nil, err
	}
	if err := t.gz.Close(); err != nil {
		return nil, err
	}
	return t.buf.Bytes(), nil
}
