# SynoMan

[Русский](README.ru.md) · [Download an SPK](https://github.com/Sharkboy-j/SynoMan/releases) · [In-app updates](#in-app-updates) · [Build from source](#build-from-source)

SynoMan adds **Task Manager** to the Synology DSM desktop. See which process is using the CPU, which drive is busy, or which network adapter is carrying a transfer. The collector keeps the last hour of measurements in memory on the NAS.

![Live CPU, memory including cache, HDD and network charts above the process table](docs/animations/overview.gif)

The animations show the English interface with sample data. The app follows your DSM session language. When opened directly, it uses the browser language. Russian and English are supported, with English as the fallback.

## Install or update

You need **DSM 7.4-90074 or later** and a DSM administrator account. The release workflow builds a separate SPK for each of the 29 platforms in the [Synology DSM 7.4 Toolkit](https://archive.synology.com/download/ToolChain/toolkit/7.4).

1. Find your model in [Synology’s hardware table](https://kb.synology.com/en-global/DSM/tutorial/What_kind_of_CPU_does_my_NAS_have). Use the **Package Arch** column. For example, the DS1522+ uses `r1000`.
2. Download `TaskManager-<platform>-<version>.spk`, `SHA256SUMS` and `SHA256SUMS.sigstore.json` from the same [release](https://github.com/Sharkboy-j/SynoMan/releases). [Verify the signature and package](#verify-a-download) before installing.
3. In DSM, open **Package Center → Manual Install** and select the SPK. The package ID is `TaskManager`, so an existing installation updates in place.
4. Launch **Task Manager** from the DSM main menu. If DSM was open during the update, refresh the desktop to load the new UI.

### Verify a download

Starting with `v1.0.0-17`, the release workflow signs `SHA256SUMS` with Sigstore. [DSM 7 still warns about third-party packages](https://help.synology.com/developer-guide/breaking_changes.html). To verify the signature yourself, install [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/) on your computer. In the download directory, use the exact GitHub tag and SPK filename for your release.

```sh
tag='v1.0.0-17'
spk='TaskManager-r1000-1.0.0-17.spk'
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity "https://github.com/Sharkboy-j/SynoMan/.github/workflows/release.yml@refs/tags/$tag" &&
  awk -v spk="$spk" '$2 == spk' SHA256SUMS | sha256sum -c -
```

On macOS, you can replace `sha256sum -c -` with `shasum -a 256 -c -`. Proceed only if Cosign verifies the signature and your SPK is listed as `OK`.

### In-app updates

Starting with `v1.0.0-17`, Task Manager checks for a new stable [Sharkboy-j/SynoMan release](https://github.com/Sharkboy-j/SynoMan/releases/latest) when you open it and every six hours while it stays open. Click the version number at the bottom of the window to check now.

To enable the **Update** button, run this once over SSH as a DSM administrator.

```sh
sudo /var/packages/TaskManager/scripts/enable-updates
```

This installs a local helper that runs as root on demand. When a new version appears, click **Update**. The helper verifies the signature, SPK checksum, package ID, platform and version before installation. It accepts only signed releases from `Sharkboy-j/SynoMan`. Install local builds manually.

Updating restarts the collector, clears the in-memory history and restores per-process statistics if you enabled them with `enable-io`. To remove the helper, run this command **before uninstalling SynoMan**.

```sh
sudo /var/packages/TaskManager/scripts/enable-updates --disable
```

### Enable per-process disk and network statistics

For counters belonging to other accounts and UDP accounting, run the following command over SSH as a DSM administrator after installation and after each manual upgrade.

```sh
sudo /var/packages/TaskManager/scripts/enable-io
```

The script verifies the collector against the packaged checksum, grants the collector `CAP_DAC_READ_SEARCH`, `CAP_SYS_PTRACE` and `CAP_NET_RAW`, then starts or restarts the package. The collector drops `CAP_NET_RAW` after opening the filtered UDP statistics socket. The web gateway runs without these capabilities. Older kernels may lack per-process TCP byte counters. Unavailable readings appear as a dash.

## Using Task Manager

**Sampling and history.** By default, SynoMan samples once per second and charts show the last minute. Choose 250 ms, 500 ms, 1 s, 2 s or 5 s in the toolbar. This setting applies to every window on the NAS and survives restarts. The chart range is independent, from 5 seconds to 1 hour. Pause freezes your view while collection continues. Restarting the package clears the in-memory history.

**Units.** Use **MiB / MB** in the top toolbar to choose binary units (powers of 1024, the default) or decimal units (powers of 1000) for all sizes and transfer rates in bytes. Your browser remembers the choice. Bit rates and negotiated port speeds always use decimal units.

**CPU.** The blue area shows active CPU time. The orange band adds **I/O wait**, the time Linux estimates the CPUs were idle with I/O pending. The top edge and headline percentage show their sum. The unfilled area shows remaining idle time. Hover over the chart for a breakdown. Per-core and per-process charts show active CPU time only.

**Memory.** The purple line shows all occupied RAM, including the cache shown in orange. In **Resources → Memory**, **Free** shows unused RAM. **Available** estimates how much RAM Linux can provide to applications without swapping, including memory it can reclaim from cache.

**Processes.** Expand a Docker container or a shared service group to see its processes. Search by container name, process name, PID or user to expand matches automatically. Select a process to chart CPU, resident memory, disk reads and writes, and network traffic. Use **Ended processes** to inspect processes that exited during the selected period.

**Process and group memory.** Each process has its own **RSS**. The group row shows **Group RAM** and the **Group cache** included in that total only once. Select a process for a separate chart of both group measurements. A dash means no separate measurement is available.

SynoMan reads container names from local Docker metadata using the collector's existing read permissions. If the metadata is unavailable, the table shows a short container ID. Names refresh within 30 seconds.

![Switching between rsync and ffmpeg updates the CPU, RSS, group memory, disk and network charts](docs/animations/process.gif)

**Resources.** Inspect individual CPU cores, RAM and swap. Select **HDD** to compare drives and volumes, then select a device to see its active time, throughput and IOPS. The overview averages physical HDD activity and excludes volumes from throughput totals.

![Activity, throughput and IOPS for all HDDs, then Disk 3 and Volume 1](docs/animations/storage.gif)

**Network.** Switch between bytes and bits per second. The total counts physical ports once. Virtual interfaces have separate charts. Process traffic can include local connections, exclude shared sockets and miss short-lived connections, so process totals may differ from physical port totals.

![Total and per-adapter traffic rates switch from bytes to bits per second](docs/animations/network.gif)

## Build from source

Use Go 1.25.8 or later, Make, Bash, tar, gzip and shasum. The lint target also requires Node.js and golangci-lint v2.

```sh
make lint
make spk-all
```

`make spk-all` builds the Linux collector, CGI gateway and updater once per CPU architecture (amd64, ARM64 and ARMv7) with CGO disabled. It creates one SPK per [DSM platform](platforms.txt), individual checksums and a combined `SHA256SUMS` in `dist/<version>/`.

For a single package in `dist/`, run `make spk PLATFORM=armada38x` or `make spk` for the default `r1000`. The version comes from [INFO](INFO). To override it, run `SPK_VERSION=1.0.1-18 make spk-all`.

## Release a version

Increase the DSM build number `N` for every release, even when `X.Y.Z` changes. Push a version tag to GitHub. The [release workflow](.github/workflows/release.yml) builds all platforms, checks each SPK against `SHA256SUMS` and signs the manifest. Both Cosign and the packaged updater verify the signature before publication.

| Tag | DSM package version |
| --- | --- |
| `v1.0.1-18` or `1.0.1-18` | `1.0.1-18` |
| `v1.0.1` or `1.0.1` | `1.0.1-N`, where `N` is the build number in the tagged commit's `INFO` |

Use the full tag to specify the DSM build number explicitly. The same version is applied to the package metadata and the URLs of the desktop assets. Branch pushes do not publish releases.
