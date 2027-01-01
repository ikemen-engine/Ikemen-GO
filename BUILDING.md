# Building Ikemen GO

Ikemen GO links against **FFmpeg** (background video: VP8/VP9/Opus/Vorbis in WebM/Matroska), **libxmp** (module music: MOD/XM/S3M/IT, etc.), and **SDL2** (windowing, input, and game controller support via go-sdl2).
All three must be available as development packages via **pkg-config** (`libav*`, `libxmp`, and `sdl2`).
`build/build.sh` **auto-detects your OS** and, by default, **auto-builds a decoder-only libvpx and minimal FFmpeg**
(same config as CI). You don't need system FFmpeg dev packages unless you prefer them.

## Go version requirement

Ikemen GO requires **Go 1.27 or newer** (`go.mod` declares `go 1.27.0`; CI builds with 1.27.x).

> **Distro Go packages are usually too old.** Ubuntu 24.04's `golang-go` is 1.22
> and Debian 12's is 1.19. Install an official toolchain from
> <https://go.dev/dl/> (or a channel that tracks upstream, e.g. `snap install go
> --classic`) rather than `apt install golang-go`.

## What the builds require at runtime

See [README.md](./README.md#system-requirements) for the user-facing table.

- **Windows 10 / macOS 13** are Go 1.27's own minimums. `releases.yml` pins the
  macOS deployment target to 13.0 so it does not follow the runner's SDK.
- **Linux glibc 2.35** comes from `libavutil` (`hypot@GLIBC_2.35`).
  `build/glibc_compat.h` remaps glibc 2.38's `__isoc23_*` and `fmod` aliases, and
  release builds set `BUILD_SDL2=yes` so SDL2 is not taken from the runner
  (Ubuntu's needs 2.38). The workflow prints the measured floor of every shipped
  ELF; check the build log rather than assuming.

Local builds use system SDL2 (`BUILD_SDL2` defaults to `no`), so they match your
distro. The floors above apply to the published archives.

---

## Windows (MSYS2 / UCRT64)

### Dependencies
Install MSYS2 from https://www.msys2.org and open **MSYS2 UCRT64**, then:
```bash
pacman -Syu --noconfirm
pacman -S --noconfirm \
  git make diffutils mingw-w64-ucrt-x86_64-pkg-config \
  mingw-w64-ucrt-x86_64-go mingw-w64-ucrt-x86_64-toolchain \
  mingw-w64-ucrt-x86_64-nasm \
  mingw-w64-ucrt-x86_64-tools mingw-w64-ucrt-x86_64-libxmp \
  mingw-w64-ucrt-x86_64-SDL2
```

> On MSYS2 we auto-fix "trimmed" Go by setting `GOROOT=/ucrt64/lib/go` if needed.

> **Coming from MINGW64?** MSYS2 deprecated it and is removing its packages.
> Install the packages above and build from the UCRT64 shell. `build.sh` rebuilds
> its cached libs on the first run.

### Build (Ikemen_GO.exe)

```bash
git clone https://github.com/ikemen-engine/Ikemen-GO.git
cd Ikemen-GO
# build.sh (matches CI default)
./build/build.sh Win64
# or make
make Ikemen_GO.exe
```

32-bit Windows is not supported.

### Run (Windows)

```bash
./Ikemen_GO.exe
```

### Use system FFmpeg instead (optional)

Install `mingw-w64-ucrt-x86_64-ffmpeg`, then:

```bash
BUILD_FFMPEG=no ./build/build.sh Win64
```

---

## Linux

### Dependencies (Debian/Ubuntu)

Install Go 1.27+ from <https://go.dev/dl/> (see "Go version requirement" above),
then the C toolchain and libraries:

```bash
sudo apt update && sudo apt install -y \
  git pkg-config make nasm yasm build-essential \
  libxmp-dev libsdl2-dev
```

### Build x86-64 (Ikemen_GO_Linux)

```bash
git clone https://github.com/ikemen-engine/Ikemen-GO.git
cd Ikemen-GO
# build.sh (matches CI default)
./build/build.sh Linux
# or make
make Ikemen_GO_Linux
```

### Build ARM64 on an ARM host (Ikemen_GO_LinuxARM)

> On an **ARM64 (aarch64) machine**, the same dependencies apply.

```bash
# build.sh
./build/build.sh LinuxARM
# or make
make Ikemen_GO_LinuxARM
```

> Cross-compiling x86→ARM with CGO/FFmpeg requires an ARM cross toolchain and is not covered here.

### Run (Linux)

```bash
./Ikemen_GO_Linux        # x86-64
./Ikemen_GO_LinuxARM     # ARM64
# If you need a GL fallback on some drivers:
MESA_GL_VERSION_OVERRIDE=2.1 ./Ikemen_GO_Linux
```

You can also double-click **`build/Ikemen_GO.command`** on Linux.

### Use system FFmpeg instead (optional)

```bash
sudo apt install -y ffmpeg libavcodec-dev libavformat-dev libavutil-dev libswscale-dev libswresample-dev libavfilter-dev
BUILD_FFMPEG=no ./build/build.sh Linux      # or LinuxARM
```

---

## macOS (Apple Silicon by default; Intel supported)

### Dependencies (Homebrew)

```bash
brew update && brew install git go pkg-config nasm libxmp sdl2 molten-vk
# Optional: brew install yasm
```

### Build (Apple Silicon default)

```bash
git clone https://github.com/ikemen-engine/Ikemen-GO.git
cd Ikemen-GO
# build.sh (matches CI default)
./build/build.sh MacOSARM
# or make
make Ikemen_GO_MacOSARM
```

### Build (Intel)

```bash
./build/build.sh MacOS
# or
make Ikemen_GO_MacOS
```

### App bundle (optional)

```bash
make appbundle BINNAME=bin/Ikemen_GO_MacOSARM   # or BINNAME=bin/Ikemen_GO_MacOS
open I.K.E.M.E.N-Go.app
```

You can also double-click **`build/Ikemen_GO.command`**; it starts the bundle or the binary.

### Run (raw binary)

```bash
./bin/Ikemen_GO_MacOSARM   # Apple Silicon
./bin/Ikemen_GO_MacOS      # Intel
```

### Use system FFmpeg instead (optional)

```bash
brew install ffmpeg
BUILD_FFMPEG=no ./build/build.sh MacOSARM   # or MacOS
```

---

## Android (APK via Docker)

This builds the engine **and** produces a ready-to-install **APK** inside Docker. No Android Studio required.

### Requirements

* Docker (Docker Desktop on Windows/macOS, or Docker Engine on Linux)

### Build (from repo root)

#### Option A: one-liner helper script

```bash
./build/build_android.sh
```

This script wraps the docker compose commands and runs the Android build inside the container.

### Option B: run Docker Compose directly

```bash
docker compose -f build/docker/android/docker-compose.yml build
docker compose -f build/docker/android/docker-compose.yml run --rm android-build
```

### Outputs

After a successful run, these will exist in your repo:

* `bin/ikemen-go.apk` (the APK)
* `bin/libmain.so` and `bin/libmain.h` (engine shared library + header)
* `lib/*.so` (Android runtime dependencies: SDL2, FFmpeg libs, libxmp, etc.)
* `build/android-apk/ikemen-droid` (cloned Android wrapper project)

### Configuration knobs (optional)

You can override build metadata and wrapper source:

```bash
APP_VERSION=my-build APP_BUILDTIME=2026.01.13 \
ANDROID_APK_REPO=https://github.com/Jesuszilla/ikemen-droid.git \
ANDROID_APK_REF=main \
docker compose -f build/docker/android/docker-compose.yml run --rm android-build
```

To skip APK packaging (only build `.so` + deps):

```bash
BUILD_ANDROID_APK=0 docker compose -f build/docker/android/docker-compose.yml run --rm android-build
```

### Customizing the Android wrapper (package name, manifest, icons, etc.)

The APK is built from the `ikemen-droid` wrapper project, which is cloned into:
`build/android-apk/ikemen-droid`

If you need changes in that wrapper, fork it and point the build to your fork via:
`ANDROID_APK_REPO` and `ANDROID_APK_REF` (shown above).

---

## iOS / iPadOS (IPA, macOS only)

This builds the engine **and** produces an unsigned **IPA** from the
[ikemen-ios](https://github.com/Jesuszilla/ikemen-ios) Xcode wrapper.

### Requirements

* macOS with Xcode 26 or newer
* Go 1.27+ and Homebrew: `brew install pkg-config git nasm`

All other dependencies (FFmpeg, libxmp, SDL2, MoltenVK) are built or downloaded for the device automatically.

### Build (from repo root)

```bash
./build/build.sh iOS
# or
make ios-ipa
```

### Outputs

* `bin/ikemen-go.ipa` (unsigned IPA, see [Running](./README.md#running))
* `bin/libikemen.a` and `bin/libikemen.h` (engine static library + header)
* `build/ios-app/ikemen-ios` (cloned wrapper project, ready to open in Xcode)

To run it straight from Xcode instead, open `build/ios-app/ikemen-ios/I.K.E.M.E.N-Go.xcodeproj`,
choose your team under *Signing & Capabilities*, and press Run with your device connected.
Simulator builds are not supported.

### Customizing the iOS wrapper

Same as Android: fork `ikemen-ios` and point the build to it with `IOS_APP_REPO` and
`IOS_APP_REF`, or set `IOS_WRAPPER_DIR` to use an existing local checkout in place.

---

## Web (WebAssembly)

Use the same Go toolchain as the native builds, plus Bash, Git and Python 3.
The browser build uses WebGL 2 and Web Audio, so it skips the native SDL,
FFmpeg and libxmp dependencies.

Run both commands from the repository root.

```bash
./build/build.sh Web
python3 bin/Ikemen_GO-Web/serve.py 8080
```

Open <http://127.0.0.1:8080/>. The development server listens only on the local machine.
The build also adds double-click launchers for Windows, macOS and Linux
(`Ikemen_GO_Web.exe`, `Ikemen_GO_Web_MacOSARM`, `Ikemen_GO_Web_Linux`), which
serve the folder on port 8780 and open the default browser. Release ZIPs ship them
for players who do not use a terminal.

The first build clones [Ikemen-GO-Screenpack](https://github.com/ikemen-engine/Ikemen-GO-Screenpack)
under `build/screenpack` and combines its runtime files with the engine's
`data`, `external` and `font` directories. Subsequent builds reuse that checkout.
Set `SCREENPACK_DIR` to use a different checkout.

To package your own game, pass its directory as the second argument or set
`CONTENT_DIR`. Supply a complete game with the directory layout of a desktop
installation, including the scripts, fonts, motif, characters and stages.
The packager includes `chars`, `data`, `external`, `font`, `modules`, `music`,
`sound`, `stages` and `video`. Use a clean copy of those directories.

To set defaults for a screenpack or complete game, copy
`src/resources/defaultConfig.ini` to `resources/defaultConfig.ini` in the
game directory and edit the copy. It replaces the entire built-in configuration.
The packager skips other files in `resources` and the player's `save` directory.

```bash
./build/build.sh Web /path/to/game
```

Release ZIPs include `pack.py`, so a game can be packaged without a source checkout.
Run it from the extracted folder to replace the bundled game:

```bash
python3 pack.py content.zip /path/to/game
```

Publish the contents of `bin/Ikemen_GO-Web/` except `serve.py`, `pack.py` and the
launchers on a static HTTPS server.
Keep `ikemen.wasm` and the matching `wasm_exec.js` together. Serve the WASM
file as `application/wasm`. HTTP byte ranges let the browser fetch characters
and stages on demand. Hosts without range support send the full `content.zip`
before startup. Browser use requires WebAssembly, WebGL 2, Web Audio and
`DecompressionStream` with `deflate-raw` support.

---

## Assets required to run (desktop builds)

Place these folders **next to the executable or app bundle**:
`data`, `external`, `font`, and a screenpack (see our Elecbyte screenpack repo).
The release CI bundles these automatically.

---

## Notes & licensing

* The minimal FFmpeg we build matches CI: shared libs (static on iOS, where apps cannot ship their own dylibs); `file` protocol; Matroska/WebM demuxers;
  libvpx VP8/VP9 decoders (including WebM alpha), Opus/Vorbis decoders, and parsers; no FFmpeg CLI tools.
* FFmpeg is used under **LGPL v2.1**; releases attach the corresponding source snapshot.
* libvpx is statically linked into FFmpeg and used under its BSD-style license.
* Ikemen GO sources are MIT; bundled screenpack assets have their own licenses.

---

## Troubleshooting

* **Missing tools**: re-run the dependency commands for your OS/arch.
* **FFmpeg link errors**: use the default `build.sh` (auto-builds FFmpeg), or install system FFmpeg dev packages and run with `BUILD_FFMPEG=no`.
* **libxmp not found**: install libxmp-dev (Linux), libxmp (macOS/Homebrew), or the MSYS2 package mingw-w64-ucrt-x86_64-libxmp on Windows.
* **SDL2 not found / pkg-config errors**: if you see an error mentioning that the sdl2 package is missing from the pkg-config search path, install SDL2 development files.
* **Windows DLLs**: verify `.\lib\*.dll` exists (local build places FFmpeg DLLs there).
* **Linux GL compatibility**: try `MESA_GL_VERSION_OVERRIDE=2.1` for a fallback.
