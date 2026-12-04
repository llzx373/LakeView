#!/bin/bash
# 在 macOS 上构建 LakeView.app，并产出 zip 与 dmg 安装镜像。
# 用法：deploy/macos/package.sh [版本号]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
VERSION="${1:-0.1.0-dev}"
BUILD="$ROOT/build/macos"
DIST="$ROOT/dist"
APP="$BUILD/staging/LakeView.app"

cd "$ROOT"
rm -rf "$BUILD"
mkdir -p "$BUILD" "$DIST"

echo "==> 构建前端"
npm --prefix web ci
npm --prefix web run build

echo "==> 编译 darwin/arm64 与 darwin/amd64"
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$BUILD/lakeview-arm64" ./cmd/lakeview
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$BUILD/lakeview-amd64" ./cmd/lakeview
lipo -create "$BUILD/lakeview-arm64" "$BUILD/lakeview-amd64" -output "$BUILD/lakeview-universal"

echo "==> 组装 LakeView.app ($VERSION)"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources/web"
cp "$BUILD/lakeview-universal" "$APP/Contents/MacOS/lakeview"
cp deploy/macos/launcher "$APP/Contents/MacOS/LakeView"
chmod +x "$APP/Contents/MacOS/LakeView" "$APP/Contents/MacOS/lakeview"
sed "s/__VERSION__/$VERSION/g" deploy/macos/Info.plist > "$APP/Contents/Info.plist"
cp -R web/dist "$APP/Contents/Resources/web/dist"
ln -sf /Applications "$BUILD/staging/Applications"

echo "==> 冒烟测试"
LISTEN_ADDR=127.0.0.1:18080 UI_DIST="$APP/Contents/Resources/web/dist" \
	"$APP/Contents/MacOS/lakeview" > "$BUILD/smoke.log" 2>&1 &
SMOKE_PID=$!
trap 'kill "$SMOKE_PID" 2>/dev/null || true' EXIT
for _ in $(seq 1 30); do
	if curl -fsS http://127.0.0.1:18080/ | grep -qi "<html"; then
		break
	fi
	sleep 1
done
curl -fsS http://127.0.0.1:18080/ | grep -qi "<html"
kill "$SMOKE_PID" 2>/dev/null || true
trap - EXIT

echo "==> ad-hoc 签名"
codesign --force --deep --sign - "$APP"

echo "==> 产出 zip 与 dmg"
ditto -c -k --keepParent "$APP" "$DIST/LakeView-$VERSION-macos-universal.zip"
hdiutil create -volname "LakeView" -srcfolder "$BUILD/staging" -ov -format UDZO \
	"$DIST/LakeView-$VERSION-macos-universal.dmg" > /dev/null

echo "==> 完成"
ls -lh "$DIST"
