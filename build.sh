#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export COPYFILE_DISABLE=1 GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64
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
payload="$stage/target"
mkdir -p "$payload/bin" dist
cp -R ui "$payload/"
for file in config desktop.js index.html; do
    sed "s/@VERSION@/$version/g" "ui/$file" > "$payload/ui/$file"
done
go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$payload/bin/collector" .
go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$payload/ui/api.cgi" ./gateway
chmod 700 "$payload/bin/collector"
cp -R conf scripts "$stage/"
sed "s/^version=.*/version=\"$version\"/" INFO > "$stage/INFO"
(cd "$payload/bin" && shasum -a 256 collector) > "$stage/scripts/collector.sha256"
cp ui/images/monitor_64.png "$stage/PACKAGE_ICON.PNG"
cp ui/images/monitor_256.png "$stage/PACKAGE_ICON_256.PNG"
printf 'extractsize="%s"\n' "$(du -sk "$payload" | cut -f1)" >> "$stage/INFO"
tar --exclude=.DS_Store -czf "$stage/package.tgz" -C "$payload" bin ui
archive="TaskManager-r1000-$version.spk"
tar --exclude=.DS_Store -cf "dist/$archive" -C "$stage" INFO conf scripts package.tgz PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG
(cd dist && shasum -a 256 "$archive" | tee "$archive.sha256")
