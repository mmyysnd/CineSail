#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ "${SKIP_BUILD:-0}" != 1 && -z "${CINESAIL_TEST_BIN:-}" ]]; then bash scripts/build.sh; fi
if [[ -z "${PLAYWRIGHT_CORE:-}" ]]; then
  tools=dist/stage13-tools
  if ! node -e 'process.exit(require("./dist/stage13-tools/node_modules/playwright-core/package.json").version === "1.65.1" ? 0 : 1)' 2>/dev/null; then
    npm install --prefix "$tools" --no-save --no-package-lock playwright-core@1.65.1
  fi
  node "$tools/node_modules/playwright-core/cli.js" install chromium firefox webkit
fi
node tools/stage13/browser.mjs "$@"
