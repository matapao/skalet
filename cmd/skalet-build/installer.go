package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"skalet.app/skalet/internal/version"
)

type packageBuild struct {
	dir, source, version, tag      string
	application, identity, profile string
	err                            error
}

func installer(variant string, release bool) error {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return errors.New("build an installer on arm64 or amd64")
	}
	v := os.Getenv("SKALET_VERSION")
	if v == "" {
		v = version.Version
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(v) {
		return errors.New("installer version must be numeric major.minor.patch")
	}
	b := packageBuild{version: v, tag: strings.Join([]string{"Skalet", v, variant, runtime.GOOS, runtime.GOARCH}, "-")}
	if release {
		b.application, b.identity, b.profile = os.Getenv("APPLE_APPLICATION_IDENTITY"), os.Getenv("APPLE_INSTALLER_IDENTITY"), os.Getenv("APPLE_KEYCHAIN_PROFILE")
		if runtime.GOOS != "darwin" || b.application == "" || b.identity == "" || b.profile == "" {
			return errors.New("release signing requires macOS and both Developer ID identities and a notary keychain profile")
		}
	}
	if err := buildWeb(variant, true); err != nil {
		return err
	}
	var err error
	b.source, err = binary(variant, runtime.GOOS+"/"+runtime.GOARCH)
	if err != nil {
		return err
	}
	b.dir, err = os.MkdirTemp("", "skalet-installer-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(b.dir) }()
	var ext []string
	switch runtime.GOOS {
	case "darwin":
		b.mac()
		ext = []string{".pkg", ".dmg", ".zip"}
	case "linux":
		b.linux()
		ext = []string{".deb"}
	case "windows":
		b.windows()
		ext = []string{".exe"}
	default:
		return errors.New("unsupported installer OS")
	}
	if b.err != nil {
		return b.err
	}
	out := filepath.Join("bin", "installers")
	if err := os.MkdirAll(out, 0750); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(out, ".building-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for _, e := range ext {
		if err := copyFile(b.path(b.tag+e), filepath.Join(stage, b.tag+e), 0644); err != nil {
			return err
		}
	}
	for _, e := range ext {
		dest := filepath.Join(out, b.tag+e)
		if err := os.Rename(filepath.Join(stage, b.tag+e), dest); err != nil {
			return err
		}
		fmt.Println(dest)
	}
	return nil
}
func (b *packageBuild) path(names ...string) string {
	return filepath.Join(append([]string{b.dir}, names...)...)
}
func (b *packageBuild) exec(program string, args ...string) {
	if b.err == nil {
		b.err = run(nil, program, args...)
	}
}
func (b *packageBuild) copy(src, dst string, mode os.FileMode) {
	if b.err == nil {
		b.err = copyFile(src, dst, mode)
	}
}
func (b *packageBuild) template(name, dst string, mode os.FileMode, vars ...string) {
	if b.err != nil {
		return
	}
	raw, err := os.ReadFile(filepath.Join("scripts", "installer", name)) // #nosec G304 -- repository build input or privately staged output.
	if err != nil {
		b.err = err
		return
	}
	root, err := os.OpenRoot(b.dir)
	if err != nil {
		b.err = err
		return
	}
	defer func() { _ = root.Close() }()
	rel, err := filepath.Rel(b.dir, dst)
	if err != nil {
		b.err = err
		return
	}
	if b.err = root.MkdirAll(filepath.Dir(rel), 0755); b.err == nil {
		b.err = root.WriteFile(rel, []byte(strings.NewReplacer(vars...).Replace(string(raw))), mode)
	}
}
func (b *packageBuild) payload(dir string) {
	exe := "skalet"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	b.copy(b.source, filepath.Join(dir, exe), 0755)
	b.copy("LICENSE", filepath.Join(dir, "LICENSE"), 0644)
}
func (b *packageBuild) linux() {
	base := b.path("deb")
	dir := filepath.Join(base, "usr", "lib", "skalet-installer")
	b.payload(dir)
	b.template("linux-setup.sh", filepath.Join(dir, "setup"), 0755)
	b.template("linux.desktop", filepath.Join(base, "usr", "share", "applications", "app.skalet.open.desktop"), 0644)
	if b.err == nil {
		b.err = os.MkdirAll(filepath.Join(base, "usr", "bin"), 0755) // #nosec G301 -- staged public assets must be readable by the installed service.
	}
	if b.err == nil {
		b.err = os.Symlink("../lib/skalet-installer/skalet", filepath.Join(base, "usr", "bin", "skalet"))
	}
	b.template("deb-control", filepath.Join(base, "DEBIAN", "control"), 0644, "@VERSION@", b.version, "@ARCH@", runtime.GOARCH)
	for _, n := range []string{"postinst", "prerm"} {
		b.template("deb-"+n+".sh", filepath.Join(base, "DEBIAN", n), 0755)
	}
	b.template("finished.txt", filepath.Join(dir, "finished.txt"), 0644)
	b.exec("dpkg-deb", "--root-owner-group", "--build", base, b.path(b.tag+".deb"))
}
func (b *packageBuild) windows() {
	stage := b.path("files")
	b.payload(stage)
	for _, n := range []string{"windows.iss", "windows-setup.ps1", "welcome.txt", "finished.txt"} {
		b.template(n, filepath.Join(stage, n), 0644)
	}
	compiler := os.Getenv("SKALET_ISCC")
	if compiler == "" {
		compiler = filepath.Join(os.Getenv("ProgramFiles(x86)"), "Inno Setup 6", "ISCC.exe")
	}
	arch := "arm64"
	if runtime.GOARCH == "amd64" {
		arch = "x64compatible"
	}
	b.exec(compiler, "/DVersion="+b.version, "/DArch="+arch, "/F"+b.tag, "/O"+b.dir, filepath.Join(stage, "windows.iss"))
}
func (b *packageBuild) notarize(file string) {
	if b.profile == "" {
		return
	}
	b.exec("/usr/bin/xcrun", "notarytool", "submit", file, "--keychain-profile", b.profile, "--wait")
	b.exec("/usr/bin/xcrun", "stapler", "staple", file)
	b.exec("/usr/bin/xcrun", "stapler", "validate", file)
}
func (b *packageBuild) mac() {
	bin := b.path("payload/Library/Application Support/Skalet Installer")
	app := b.path("payload/Applications/Skalet.app")
	contents := filepath.Join(app, "Contents")
	b.payload(bin)
	b.template("mac-app.plist", filepath.Join(contents, "Info.plist"), 0644, "@VERSION@", b.version)
	b.template("mac-open.sh", filepath.Join(contents, "MacOS", "Skalet"), 0755)
	if b.err == nil {
		b.err = os.MkdirAll(filepath.Join(contents, "Resources"), 0755) // #nosec G301 -- staged public assets must be readable by the installed service.
	}
	b.exec("/usr/bin/sips", "-s", "format", "icns", "web/launcher/icon-512.png", "--out", filepath.Join(contents, "Resources", "Skalet.icns"))
	b.template("mac-open.sh", filepath.Join(bin, "mac-open.sh"), 0644)
	b.template("mac-remove-shortcut.sh", filepath.Join(bin, "remove-shortcut.sh"), 0644)
	if b.application != "" {
		b.exec("/usr/bin/codesign", "--force", "--timestamp", "--sign", b.application, app)
		b.exec("/usr/bin/codesign", "--force", "--options", "runtime", "--timestamp", "--sign", b.application, filepath.Join(bin, "skalet"))
	}
	volume := b.path("Skalet")
	if b.err == nil {
		b.err = os.MkdirAll(volume, 0755) // #nosec G301 -- staged public assets must be readable by the installed service.
	}
	for _, action := range []string{"install", "uninstall"} {
		title, welcome, finished := "Install Skalet", "welcome.txt", "finished.txt"
		args := []string{"--root", b.path("payload"), "--component-plist", "scripts/installer/mac-component.plist", "--ownership", "recommended", "--install-location", "/"}
		if action == "uninstall" {
			title, welcome, finished = "Uninstall Skalet", "uninstall.txt", "removed.txt"
			args = []string{"--nopayload"}
		}
		id := "app.skalet." + action
		b.template("mac-postinstall.sh", b.path(action, "scripts/postinstall"), 0755, "@ACTION@", action)
		b.template(welcome, b.path(action, "resources/welcome.txt"), 0644)
		b.template(finished, b.path(action, "resources/finished.txt"), 0644)
		b.exec("/usr/bin/pkgbuild", append(args, "--scripts", b.path(action, "scripts"), "--identifier", id, "--version", b.version, b.path(action, "component.pkg"))...)
		arch := runtime.GOARCH
		if arch == "amd64" {
			arch = "x86_64"
		}
		b.template("mac-distribution.xml", b.path(action, "distribution.xml"), 0644, "@TITLE@", title, "@ID@", id, "@ARCH@", arch)
		args = []string{"--distribution", b.path(action, "distribution.xml"), "--resources", b.path(action, "resources"), "--package-path", b.path(action)}
		if b.identity != "" {
			args = append(args, "--sign", b.identity)
		}
		pkg := filepath.Join(volume, title+".pkg")
		b.exec("/usr/bin/productbuild", append(args, pkg)...)
		b.notarize(pkg)
	}
	dmg := b.path(b.tag + ".dmg")
	b.exec("/usr/bin/hdiutil", "makehybrid", "-hfs", "-hfs-volume-name", "Skalet", "-o", b.path("volume.dmg"), volume)
	b.exec("/usr/bin/hdiutil", "convert", b.path("volume.dmg"), "-format", "UDZO", "-o", dmg)
	if b.application != "" {
		b.exec("/usr/bin/codesign", "--timestamp", "--sign", b.application, dmg)
		b.notarize(dmg)
	}
	b.exec("/usr/bin/ditto", "-c", "-k", "--keepParent", volume, b.path(b.tag+".zip"))
	b.copy(filepath.Join(volume, "Install Skalet.pkg"), b.path(b.tag+".pkg"), 0644)
}
