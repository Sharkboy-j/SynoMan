# SynoMan

[Русский](README.ru.md) · [Download an SPK](https://github.com/Sharkboy-j/SynoMan/releases) · [Build from source](#build-from-source)

SynoMan adds **Task Manager** to the Synology DSM desktop. See which process is using the CPU, which drive is busy, or which network adapter is carrying a transfer. The collector keeps the last hour of measurements in memory on the NAS.

![Task Manager overview with CPU, memory, HDD and network charts above a sortable process table](docs/screenshots/overview.png)

The screenshots show the English interface with sample data. The app follows your DSM session language. When opened directly, it uses the browser language. Russian and English are supported, with English as the fallback.

## Install or update

The current SPK targets **r1000** NAS devices running **DSM 7.4-90074 or later**. The development system is a DS1522+. You need a DSM administrator account.

1. Download the `.spk` and matching `.spk.sha256` from [Releases](https://github.com/Sharkboy-j/SynoMan/releases). In the download directory, run `shasum -a 256 -c TaskManager-r1000-1.0.0-11.spk.sha256` with the filename for your release.
2. In DSM, open **Package Center → Manual Install** and select the SPK. The package ID is `TaskManager`, so an existing installation updates in place.
3. Launch **Task Manager** from the DSM main menu. If DSM was open during the update, refresh the desktop to load the new UI.

### Enable per-process disk and network statistics

For counters belonging to other accounts and UDP accounting, run the following command over SSH as a DSM administrator after installation and after each upgrade.

```sh
sudo /var/packages/TaskManager/scripts/enable-io
```

The script verifies the collector against the packaged checksum, grants the collector `CAP_DAC_READ_SEARCH`, `CAP_SYS_PTRACE` and `CAP_NET_RAW`, then starts or restarts the package. The collector drops `CAP_NET_RAW` after opening the filtered UDP statistics socket. The web gateway runs without these capabilities. Unavailable readings appear as a dash.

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
make spk
```

The build cross-compiles the Linux amd64 collector and CGI gateway with CGO disabled. It writes the SPK and its SHA-256 file to `dist/`. The default version comes from [INFO](INFO). To build a specific release locally, run `SPK_VERSION=1.0.1-12 make spk`.

## Release a version

Push a version tag such as `v1.0.1-12` to GitHub. The [release workflow](.github/workflows/release.yml) builds the tagged commit, verifies the checksum and publishes the SPK and checksum together in a GitHub Release. Only the publishing job has write access through the built-in GitHub token.

| Tag | DSM package version |
| --- | --- |
| `v1.0.1-12` or `1.0.1-12` | `1.0.1-12` |
| `v1.0.1` or `1.0.1` | `1.0.1-N`, where `N` is the build number in the tagged commit's `INFO` |

Use the full tag to specify the DSM build number explicitly. The same version is applied to the package metadata and the URLs of the desktop assets. Branch pushes do not publish releases.

See [ARCHITECTURE.md](ARCHITECTURE.md) for collection methods, access controls and metric limitations.
