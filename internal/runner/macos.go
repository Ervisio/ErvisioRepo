package runner

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/runner/config"
)

// A job of GitHub's macOS runners (runs-on: macos-*) runs on a Linux
// runner in a container whose default target is macOS, so that cargo,
// maturin, the cc crate and go build macOS programs from an unchanged
// workflow. zig links them without Apple's SDK: programs that need only
// libSystem build, Apple frameworks cannot be linked. The container cannot
// run what it builds: cargo's target runner and go's exec wrapper fail with
// a message that says so.

// macRecipe names macDockerfile: change it whenever that changes, so that
// runners rebuild (the files in macos/ are hashed into the version).
const macRecipe = "1"

const macDir = "/opt/ervisio-macos"

//go:embed macos
var macFS embed.FS

var macFiles, macVersion = readMacFiles()

// readMacFiles returns the build context files of macos/ (scripts in bin/
// are executable) and the image version: macRecipe plus their hash.
func readMacFiles() ([]contextFile, string) {
	var files []contextFile
	h := sha256.New()
	err := fs.WalkDir(macFS, "macos", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := macFS.ReadFile(path)
		if err != nil {
			return err
		}
		f := contextFile{name: strings.TrimPrefix(path, "macos/"), mode: 0o755, data: string(data)}
		files = append(files, f)
		fmt.Fprintf(h, "%s\x00%s\x00", f.name, f.data)
		return nil
	})
	if err != nil {
		panic(fmt.Sprintf("embedded macOS image files: %v", err))
	}
	return files, macRecipe + "-" + hex.EncodeToString(h.Sum(nil)[:6])
}

// macImage is the macOS cross-compilation image of arch (aarch64, x86_64).
func macImage(arch string) localImage {
	return localImage{
		repo:    "ervisio-runner/macos-" + arch,
		label:   "dev.ervisio.runner.macos-base",
		version: macVersion,
		adds:    "the macOS cross-compilation toolchain (" + arch + "-apple-darwin)",
		context: func(base, stamp, user string) []contextFile {
			return append([]contextFile{{name: "Dockerfile", data: macDockerfile(base, stamp, user, arch)}}, macFiles...)
		},
	}
}

// macOSArch is the architecture a job builds for when runs-on names one of
// GitHub's macOS runners, "" otherwise.
func macOSArch(matched string, runsOn []string) string {
	if a := config.MacOSArch(matched); a != "" {
		return a
	}
	for _, name := range runsOn {
		if a := config.MacOSArch(name); a != "" {
			return a
		}
	}
	return ""
}

// macDockerfile installs the toolchain of both macOS architectures, the
// lines that differ come last so that the second image reuses the layers
// of the first; arch becomes the default target of cargo, maturin and go.
func macDockerfile(base, stamp, user, arch string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FROM %s\n", base)
	fmt.Fprintf(&b, "LABEL dev.ervisio.runner.keep=\"true\" dev.ervisio.runner.macos-base=%q\n", stamp)
	b.WriteString("USER root\n")
	fmt.Fprintf(&b, "ENV CARGO_HOME=/root/.cargo RUSTUP_HOME=/root/.rustup PATH=%[1]s/bin:/root/.cargo/bin:$PATH RUSTC_WRAPPER=%[1]s/bin/ervisio-rustc", macDir)
	for _, a := range []string{"aarch64", "x86_64"} {
		target := a + "-apple-darwin"
		env := strings.ReplaceAll(target, "-", "_")
		fmt.Fprintf(&b, " \\\n    CARGO_TARGET_%[1]s_LINKER=%[2]s/bin/%[3]s-cc CARGO_TARGET_%[1]s_RUNNER=%[2]s/bin/ervisio-macos-exec", strings.ToUpper(env), macDir, target)
		fmt.Fprintf(&b, " \\\n    CC_%[1]s=%[2]s/bin/%[3]s-cc CXX_%[1]s=%[2]s/bin/%[3]s-c++ AR_%[1]s=%[2]s/bin/%[3]s-ar RANLIB_%[1]s=%[2]s/bin/%[3]s-ranlib", env, macDir, target)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "COPY bin/ %s/bin/\n", macDir)
	b.WriteString("COPY install.sh /tmp/ervisio-macos-install.sh\n")
	b.WriteString("RUN sh /tmp/ervisio-macos-install.sh && rm /tmp/ervisio-macos-install.sh\n")
	goarch := map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[arch]
	fmt.Fprintf(&b, "ENV ERVISIO_MACOS_TARGET=%[1]s CARGO_BUILD_TARGET=%[1]s GOOS=darwin GOARCH=%[2]s\n", arch+"-apple-darwin", goarch)
	if user != "" {
		fmt.Fprintf(&b, "USER %s\n", user)
	}
	return b.String()
}
