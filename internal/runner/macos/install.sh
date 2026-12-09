#!/bin/sh
# Installs the toolchain of the macOS cross-compilation image (see
# internal/runner/macos.go): zig, cargo-zigbuild, rcodesign, rustup with
# the macOS targets, the LLVM tools for Mach-O files and the wrappers in
# /opt/ervisio-macos/bin. Downloads are pinned and checked by SHA-256.
set -eu

dir=/opt/ervisio-macos
zig_version=0.17.1
czb_version=0.24.1
rcs_version=0.29.0
rustup_version=1.29.3

case "$(uname -m)" in
x86_64 | amd64)
	arch=x86_64
	zig_sum=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
	czb_triple=x86_64-unknown-linux-musl
	czb_sum=f09b180a517af0e4dd4bffc921bb88e5ab705452a9dd948c61e489b3020c68c2
	rcs_sum=dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002
	rustup_sum=b1c8cb14e30889e7e2999e6b69e62d9e9b9ffc0f4df8180564d306d9680e6c55
	;;
aarch64 | arm64)
	arch=aarch64
	zig_sum=a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795
	czb_triple=aarch64-unknown-linux-gnu
	czb_sum=70bb4c9cc71a6d16211b9079996e3cd588671053312adeff4d043499ed887601
	rcs_sum=4af92c87ddf52f5f2d1258a3b4e56c7dcb8f1b2468df744976c5f139e031961f
	rustup_sum=9f608c142e0e38a78957d0661ba1dfaf0b6fb37184cfaa4b9a0aa57af6184282
	;;
*)
	echo "no macOS cross toolchain for $(uname -m) machines" >&2
	exit 1
	;;
esac

if command -v apt-get >/dev/null 2>&1; then
	export DEBIAN_FRONTEND=noninteractive
	apt-get update
	apt-get install -y --no-install-recommends ca-certificates curl xz-utils llvm util-linux file
	apt-get clean
	rm -rf /var/lib/apt/lists/*
fi

tmp=$(mktemp -d)
fetch() { # url sha256 file
	curl -fsSL --retry 3 -o "$tmp/$3" "$1"
	echo "$2  $tmp/$3" | sha256sum -c -
}

fetch "https://ziglang.org/download/$zig_version/zig-$arch-linux-$zig_version.tar.xz" "$zig_sum" zig.tar.xz
mkdir -p "$dir/zig" "$dir/lib"
tar -xJf "$tmp/zig.tar.xz" -C "$dir/zig" --strip-components=1
ln -sf ../zig/zig "$dir/bin/zig"

fetch "https://github.com/rust-cross/cargo-zigbuild/releases/download/v$czb_version/cargo-zigbuild-$czb_triple.tar.xz" "$czb_sum" czb.tar.xz
tar -xJf "$tmp/czb.tar.xz" -C "$dir/bin" --strip-components=1 "cargo-zigbuild-$czb_triple/cargo-zigbuild"

fetch "https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign%2F$rcs_version/apple-codesign-$rcs_version-$arch-unknown-linux-musl.tar.gz" "$rcs_sum" rcs.tar.gz
tar -xzf "$tmp/rcs.tar.gz" -C "$dir/bin" --strip-components=1 "apple-codesign-$rcs_version-$arch-unknown-linux-musl/rcodesign"

if ! command -v rustup >/dev/null 2>&1; then
	fetch "https://static.rust-lang.org/rustup/archive/$rustup_version/$arch-unknown-linux-gnu/rustup-init" "$rustup_sum" rustup-init
	chmod +x "$tmp/rustup-init"
	"$tmp/rustup-init" -y --no-modify-path --profile minimal --default-toolchain stable
fi
rustup target add aarch64-apple-darwin x86_64-apple-darwin

for t in aarch64 x86_64; do
	ln -sf zigcc "$dir/bin/$t-apple-darwin-cc"
	ln -sf zigcc "$dir/bin/$t-apple-darwin-c++"
	ln -sf zigar "$dir/bin/$t-apple-darwin-ar"
	ln -sf zigar "$dir/bin/$t-apple-darwin-ranlib"
done
ln -sf ervisio-macos-exec "$dir/bin/go_darwin_arm64_exec"
ln -sf ervisio-macos-exec "$dir/bin/go_darwin_amd64_exec"

# Apple's names for the LLVM tools that handle Mach-O files.
llvm_tool() {
	command -v "$1" 2>/dev/null || ls /usr/lib/llvm-*/bin/"$1" 2>/dev/null | sort -V | tail -n 1
}
for pair in lipo:llvm-lipo install_name_tool:llvm-install-name-tool otool:llvm-otool \
	nm:llvm-nm vtool:llvm-vtool; do
	tool=$(llvm_tool "${pair#*:}")
	if [ -n "$tool" ]; then
		ln -sf "$tool" "$dir/bin/${pair%%:*}"
	fi
done

# C: compile, archive and link against the archive.
cd "$tmp"
printf 'int add(int a, int b) { return a + b; }\n' >add.c
printf 'int add(int, int);\nint main(void) { return add(1, 2) - 3; }\n' >main.c
for t in aarch64-apple-darwin x86_64-apple-darwin; do
	"$t-cc" -c add.c -o add.o
	rm -f libadd.a
	"$t-ar" cq libadd.a add.o
	"$t-ranlib" libadd.a
	"$t-cc" main.c -L. -ladd -o main
	file main | grep -q Mach-O
done

# cargo-zigbuild writes stubs of the libiconv Rust's standard library links
# (zig has none) next to its builds: keep them for plain cargo builds. The
# build of a hello world also checks the toolchain and fills zig's cache.
cd "$tmp"
cargo new --quiet --vcs none hello
cd hello
for t in aarch64-apple-darwin x86_64-apple-darwin; do
	cargo zigbuild --quiet --release --target "$t"
	cp target/"$t"/release/deps/*.tbd "$dir/lib/"
	CARGO_TARGET_DIR="$tmp/plain" cargo build --quiet --release --target "$t"
	file "$tmp/plain/$t/release/hello" | grep -q Mach-O
	otool -l "$tmp/plain/$t/release/hello" | grep -qE "minos (11|10)\.|version 10\."
done

cd /
rm -rf "$tmp" "$CARGO_HOME/registry" "$CARGO_HOME/git"
