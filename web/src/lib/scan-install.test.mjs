import { buildInstallCommand } from "./scan-install.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("buildInstallCommand emits a self-contained Linux bootstrap", () => {
  const cmd = buildInstallCommand(
    "https://suncrow.example.com/",
    "srt_test",
    "registry.example.com/suncrow-scan-engine:local",
    `sha256:${"a".repeat(64)}`,
    true,
  );

  assert.ok(cmd.startsWith("(\nset -e\n"));
  assert.ok(cmd.endsWith("\n)"));
  assert.match(cmd, /SUDO="sudo"/);
  assert.match(cmd, /apt-get update/);
  assert.match(cmd, /dnf install -y curl/);
  assert.match(cmd, /yum install -y curl/);
  assert.match(cmd, /apk add --no-cache curl/);
  assert.match(cmd, /busybox wget/);
  assert.match(cmd, /SUNCROW_SCAN_CONTROL_PLANE='https:\/\/suncrow\.example\.com'/);
  assert.match(cmd, /SUNCROW_SCAN_AUTO_INSTALL='1'/);
  assert.ok(cmd.includes("X-Scan-Registration-Token: srt_test"));
});

test("buildInstallCommand can disable dependency auto-install", () => {
  const cmd = buildInstallCommand(
    "https://suncrow.example.com",
    "srt_test",
    "registry.example.com/suncrow-scan-engine:local",
    `sha256:${"b".repeat(64)}`,
    false,
  );
  assert.match(cmd, /SUNCROW_SCAN_AUTO_INSTALL='0'/);
});
