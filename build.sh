#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export COPYFILE_DISABLE=1 GOWORK=off CGO_ENABLED=0 GOOS=linux
export GOAMD64=v1 GOARM64=v8.0 GOARM=7
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
default_version=$(sed -n 's/^version="\(.*\)"/\1/p' INFO)
version=${SPK_VERSION:-$default_version}
# Для короткого тега берём номер сборки DSM из INFO того же коммита.
if [[ $version != *-* ]]; then
    version="$version-${default_version##*-}"
fi
if [[ $version =~ ^([0-9]{1,10})\.([0-9]{1,10})\.([0-9]{1,10})-([0-9]{1,10})$ ]]; then
    for component in "${BASH_REMATCH[@]:1}"; do
        if (( 10#$component > 2147483647 )); then
            echo "DSM version component out of range: $component" >&2
            exit 1
        fi
    done
else
    echo "Expected X.Y.Z or X.Y.Z-N for SPK_VERSION" >&2
    exit 1
fi

# У платформ с одной архитектурой совпадают оба бинарника и контрольная сумма сборщика.
build_payload() {
    local -x GOARCH="$1"
    local root="$stage/$GOARCH"
    local payload="$root/target" file
    echo "Building linux/$GOARCH"
    mkdir -p "$payload/bin"
    cp -R ui "$payload/"
    for file in config desktop.js index.html; do
        sed "s/@VERSION@/$version/g" "ui/$file" > "$payload/ui/$file"
    done
    go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$payload/bin/collector" .
    go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$payload/ui/api.cgi" ./gateway
    go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$payload/bin/updater" ./updater
    chmod 700 "$payload/bin/collector"
    cp -R conf scripts "$root/"
    (cd "$payload/bin" && shasum -a 256 collector) > "$root/scripts/collector.sha256"
    (cd "$payload/bin" && shasum -a 256 updater) > "$root/scripts/updater.sha256"
    cp ui/images/monitor_64.png "$root/PACKAGE_ICON.PNG"
    cp ui/images/monitor_256.png "$root/PACKAGE_ICON_256.PNG"
    tar --exclude=.DS_Store -czf "$root/package.tgz" -C "$payload" bin ui
}

target=${PLATFORM:-$(sed -n 's/^arch="\(.*\)"/\1/p' INFO)}
awk -v target="$target" '
    NF != 2 || $1 !~ /^[a-z0-9]+$/ || $2 !~ /^(amd64|arm64|arm)$/ || seen[$1]++ {
        print "Invalid or duplicate platform: " $0 > "/dev/stderr"
        exit 1
    }
    target == "all" || target == $1 { print }
' platforms.txt > "$stage/platforms"
if [[ ! -s "$stage/platforms" ]]; then
    echo "Unknown platform: $target (see platforms.txt)" >&2
    exit 1
fi

output=dist
if [[ $target == all ]]; then
    output="dist/$version"
fi
output=${SPK_OUT:-$output}
mkdir -p "$output"
while read -r platform arch; do
    root="$stage/$arch"
    [[ -f "$root/package.tgz" ]] || build_payload "$arch"
    sed -e "s/^version=.*/version=\"$version\"/" -e "s/^arch=.*/arch=\"$platform\"/" INFO > "$root/INFO"
    printf 'extractsize="%s"\n' "$(du -sk "$root/target" | cut -f1)" >> "$root/INFO"
    archive="TaskManager-$platform-$version.spk"
    tar --exclude=.DS_Store -cf "$output/$archive" -C "$root" INFO conf scripts package.tgz PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG
    (cd "$output" && shasum -a 256 "$archive") | tee "$output/$archive.sha256" >> "$stage/SHA256SUMS"
    echo "$output/$archive"
done < "$stage/platforms"
if [[ $target == all ]]; then
    LC_ALL=C sort -k 2 "$stage/SHA256SUMS" > "$output/SHA256SUMS"
fi
