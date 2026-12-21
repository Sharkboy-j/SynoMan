# SynoMan

[Русский](README.ru.md) · [Download an SPK](https://github.com/Sharkboy-j/SynoMan/releases) · [Build from source](#build-from-source)

SynoMan adds **Task Manager** to the Synology DSM desktop. See which process is using the CPU, which drive is busy, or which network adapter is carrying a transfer. The collector keeps the last hour of measurements in memory on the NAS.

![Task Manager overview with CPU, memory, HDD and network charts above a sortable process table](docs/screenshots/overview.png)

The screenshots show the English interface with sample data. The app follows your DSM session language. When opened directly, it uses the browser language. Russian and English are supported, with English as the fallback.

## Install or update

You need **DSM 7.4-90074 or later** and a DSM administrator account. The release workflow builds a separate SPK for each of the 29 platforms in the [Synology DSM 7.4 Toolkit](https://archive.synology.com/download/ToolChain/toolkit/7.4).

1. Find your model in [Synology’s hardware table](https://kb.synology.com/en-global/DSM/tutorial/What_kind_of_CPU_does_my_NAS_have). Use the **Package Arch** column. For example, the DS1522+ uses `r1000`.
2. Download `TaskManager-<platform>-<version>.spk` and the matching `.spk.sha256` from [Releases](https://github.com/Sharkboy-j/SynoMan/releases). In the download directory, run `shasum -a 256 -c TaskManager-r1000-1.0.0-15.spk.sha256` with the filename for your platform and version.
3. In DSM, open **Package Center → Manual Install** and select the SPK. The package ID is `TaskManager`, so an existing installation updates in place.
4. Launch **Task Manager** from the DSM main menu. If DSM was open during the update, refresh the desktop to load the new UI.

### Enable per-process disk and network statistics

For counters belonging to other accounts and UDP accounting, run the following command over SSH as a DSM administrator after installation and after each upgrade.

```sh
sudo /var/packages/TaskManager/scripts/enable-io
```

The script verifies the collector against the packaged checksum, grants the collector `CAP_DAC_READ_SEARCH`, `CAP_SYS_PTRACE` and `CAP_NET_RAW`, then starts or restarts the package. The collector drops `CAP_NET_RAW` after opening the filtered UDP statistics socket. The web gateway runs without these capabilities. Older kernels may lack per-process TCP byte counters. Unavailable readings appear as a dash.

## Using Task Manager

**Sampling and history.** By default, SynoMan samples once per second and charts show the last minute. Choose 250 ms, 500 ms, 1 s, 2 s or 5 s in the toolbar. This setting applies to every window on the NAS and survives restarts. The chart range is independent, from 5 seconds to 1 hour. Pause freezes your view while collection continues. Restarting the package clears the in-memory history.

**Units.** Use **MiB / MB** in the top toolbar to choose binary units (powers of 1024, the default) or decimal units (powers of 1000) for all sizes and transfer rates in bytes. Your browser remembers the choice. Bit rates and negotiated port speeds always use decimal units.

**Processes.** Search by name, PID or user. Select a row to chart CPU, resident memory, disk reads and writes, and network traffic. Use **Ended processes** to inspect a process that exited during the selected period.

![A selected rsync process with separate CPU, RSS, disk and network charts](docs/screenshots/process.png)

**Resources.** Inspect individual CPU cores, RAM and swap. Select **HDD** to compare drives and volumes, then select a device to see its active time, throughput and IOPS. The overview averages physical HDD activity and excludes volumes from throughput totals.

![HDD activity, throughput and IOPS above individual charts for five drives and a volume](docs/screenshots/storage.png)

**Network.** Switch between bytes and bits per second. The total counts physical ports once. Virtual interfaces have separate charts. Process traffic can include local connections, exclude shared sockets and miss short-lived connections, so process totals may differ from physical port totals.

![Total receive and send rates, physical port link speeds and virtual adapter charts](docs/screenshots/network.png)

## Build from source

Use Go 1.23 or later, Make, Bash, tar, gzip and shasum. The lint target also requires Node.js and golangci-lint v2.

```sh
make lint
make spk-all
```

`make spk-all` builds the Linux collector and CGI gateway once per CPU architecture (amd64, ARM64 and ARMv7) with CGO disabled. It creates one SPK per [DSM platform](platforms.txt), individual checksums and a combined `SHA256SUMS` in `dist/<version>/`.

For a single package in `dist/`, run `make spk PLATFORM=armada38x` or `make spk` for the default `r1000`. The version comes from [INFO](INFO). To override it, run `SPK_VERSION=1.0.1-15 make spk-all`.

## Release a version

Push a version tag such as `v1.0.1-15` to GitHub. The [release workflow](.github/workflows/release.yml) builds all platforms from the tagged commit, verifies the complete set of packages and checksums against `SHA256SUMS`, then publishes them together in one GitHub Release. Only the publishing job has write access through the built-in GitHub token.

| Tag | DSM package version |
| --- | --- |
| `v1.0.1-15` or `1.0.1-15` | `1.0.1-15` |
| `v1.0.1` or `1.0.1` | `1.0.1-N`, where `N` is the build number in the tagged commit's `INFO` |

Use the full tag to specify the DSM build number explicitly. The same version is applied to the package metadata and the URLs of the desktop assets. Branch pushes do not publish releases.
