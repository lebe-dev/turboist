#!/usr/bin/env bash
# Build a probe variant of the desktop shell for transport measurements.
#
#   build.sh <name> <window-url> <csp> [observer]
#
# Copies the current frontend build (plus the probe page) into a scratch dist,
# optionally injects the SPA observer, and bundles an arm64 .app with a config
# override. Nothing here is part of the product bundle.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
frontend="$(dirname "$root")"
work="${T01_PROBE_DIR:-/tmp/t01-probe}"

name="${1:?usage: build.sh <name> <window-url> <csp> [observer]}"
window_url="${2:-probe.html}"
csp="${3:-}"
observer="${4:-}"

mkdir -p "$work"
dist="$work/dist-$name"
rm -rf "$dist"
mkdir -p "$dist"
cp -R "$frontend/build/." "$dist"
cp "$root/probe/probe.html" "$root/probe/probe.js" "$dist"
cp "$root/probe/session-probe.html" "$root/probe/session-probe.js" "$dist"
cp "$root/probe/stale-boot.html" "$dist"
cp "$root/probe/t08-panel-probe.html" "$root/probe/t08-panel-probe.js" "$dist"
cp "$root/probe/t08-panel-observer.js" "$dist"
cp "$root/probe/t10-share-probe.html" "$root/probe/t10-share-probe.js" "$dist"
cp "$root/probe/t10-share-observer.js" "$dist"

if [ "${T10_SHARE_PROBE:-0}" = 1 ]; then
	python3 - "$dist/index.html" <<'PYINJECT'
import sys

path = sys.argv[1]
with open(path, encoding="utf-8") as handle:
    html = handle.read()
injection = '\t\t<script src="/t10-share-observer.js"></script>\n\t</body>'
if "/t10-share-observer.js" not in html:
    html = html.replace("\t</body>", injection)
with open(path, "w", encoding="utf-8") as handle:
    handle.write(html)
PYINJECT
fi

if [ -n "${T08_PANEL_URL:-}" ] && [ "${T10_SHARE_PROBE:-0}" != 1 ]; then
	python3 - "$dist/index.html" <<'PYINJECT'
import sys

path = sys.argv[1]
with open(path, encoding="utf-8") as handle:
    html = handle.read()
injection = '\t\t<script src="/t08-panel-observer.js"></script>\n\t</body>'
if "/t08-panel-observer.js" not in html:
    html = html.replace("\t</body>", injection)
with open(path, "w", encoding="utf-8") as handle:
    handle.write(html)
PYINJECT
fi

if [ "$observer" = "observer" ]; then
	cp "$root/probe/observer.js" "$dist/t01-observer.js"
	python3 - "$dist/index.html" <<'PY'
import sys

path = sys.argv[1]
with open(path, encoding="utf-8") as handle:
    html = handle.read()
injection = '\t\t<script src="/t01-observer.js"></script>\n\t</body>'
if "/t01-observer.js" not in html:
    html = html.replace("\t</body>", injection)
with open(path, "w", encoding="utf-8") as handle:
    handle.write(html)
PY
fi

config="$work/config-$name.json"
T01_DIST="$dist" T01_CSP="$csp" T01_WINDOW_URL="$window_url" T01_VERSION="${T01_VERSION:-}" python3 - "$config" <<'PY'
import json
import os
import sys

windows = [
    {
        "label": "main",
        "title": "Turboist T01",
        "width": 1024,
        "height": 900,
        "url": os.environ["T01_WINDOW_URL"],
    }
]
security = {"csp": os.environ["T01_CSP"]}
panel_url = os.environ.get("T08_PANEL_URL", "").strip()
if panel_url:
    windows.append(
        {
            "label": "quick-add",
            "title": "Quick Add",
            "url": panel_url,
            "width": 640,
            "height": 248,
            "center": True,
            "visible": False,
            "focus": False,
            "resizable": False,
            "decorations": False,
            "transparent": True,
            "shadow": True,
            "alwaysOnTop": True,
            "visibleOnAllWorkspaces": True,
            "acceptFirstMouse": True,
            "skipTaskbar": True,
            "dragDropEnabled": False,
        }
    )
    # Probe-only: close the main window from the harness page.
    security["capabilities"] = [
        "default",
        {
            "identifier": "probe-main",
            "windows": ["main"],
            "permissions": [
                "core:default",
                "core:window:allow-close",
                "core:window:allow-hide",
            ],
        },
    ]

config = {
    "productName": "Turboist T01",
    "identifier": os.environ.get("T01_IDENTIFIER", "ru.tinyops.turboist.desktop"),
    "build": {
        "beforeBuildCommand": "",
        "frontendDist": os.environ["T01_DIST"],
    },
    "app": {
        "withGlobalTauri": True,
        "windows": windows,
        "security": security,
    },
    "bundle": {"active": True, "targets": ["app"]},
}

version = os.environ.get("T01_VERSION", "").strip()
if version:
    config["version"] = version

with open(sys.argv[1], "w", encoding="utf-8") as handle:
    json.dump(config, handle, indent=2)
PY

cd "$frontend"
yarn tauri build --target aarch64-apple-darwin --config "$config"
