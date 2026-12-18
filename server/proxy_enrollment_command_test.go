package server

import (
	"strings"
	"testing"
)

func TestEnrollmentBinaryNames(t *testing.T) {
	tests := []struct {
		channel string
		linux   string
		windows string
	}{
		{"modern", "./suncrow-runner", `.\suncrow-runner.exe`},
		{"legacy", "./suncrow-runner-legacy", `.\suncrow-runner-legacy.exe`},
		{"", "./suncrow-runner", `.\suncrow-runner.exe`},
	}
	for _, tt := range tests {
		linux, windows := enrollmentBinaryNames(tt.channel)
		if linux != tt.linux || windows != tt.windows {
			t.Fatalf("channel %q = (%q, %q), want (%q, %q)",
				tt.channel, linux, windows, tt.linux, tt.windows)
		}
	}
}

func enrollmentCommandTestInput() proxyEnrollmentCommandInput {
	return proxyEnrollmentCommandInput{
		Channel:         "modern",
		Mode:            "tunnel",
		PanelURL:        "https://panel.example:8443",
		DownloadBaseURL: "https://panel.example:9443",
		Token:           "sc_enroll_0123456789abcdef0123456789abcdef",
		CAFingerprint:   "sha256:abcdef0123456789",
		DataDirLinux:    "/var/lib/suncrow/agent",
		DataDirWindows:  `C:\ProgramData\Suncrow\agent`,
		LinuxChecksums: map[string]string{
			"amd64": strings.Repeat("a", 64),
			"arm64": strings.Repeat("b", 64),
		},
		WindowsChecksum: strings.Repeat("c", 64),
	}
}

func requireContains(t *testing.T, label, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s missing %q:\n%s", label, want, text)
		}
	}
}

func requireNotContains(t *testing.T, label, text string, unwanted ...string) {
	t.Helper()
	for _, item := range unwanted {
		if strings.Contains(text, item) {
			t.Errorf("%s unexpectedly contains %q:\n%s", label, item, text)
		}
	}
}

func requireOrdered(t *testing.T, label, text string, parts ...string) {
	t.Helper()
	last := -1
	for _, part := range parts {
		index := strings.Index(text, part)
		if index < 0 {
			t.Fatalf("%s missing %q:\n%s", label, part, text)
		}
		if index <= last {
			t.Errorf("%s expected %q after previous step:\n%s", label, part, text)
		}
		last = index
	}
}

func TestEnrollmentBinaryPaths(t *testing.T) {
	tests := []struct {
		channel string
		linux   string
		windows string
	}{
		{"modern", "/usr/local/bin/suncrow-runner", `C:\Program Files\Suncrow\suncrow-runner.exe`},
		{"legacy", "/usr/local/bin/suncrow-runner-legacy", `C:\Program Files\Suncrow\suncrow-runner-legacy.exe`},
		{"", "/usr/local/bin/suncrow-runner", `C:\Program Files\Suncrow\suncrow-runner.exe`},
	}
	for _, tt := range tests {
		linux, windows := enrollmentBinaryPaths(tt.channel)
		if linux != tt.linux || windows != tt.windows {
			t.Fatalf("channel %q = (%q, %q), want (%q, %q)",
				tt.channel, linux, windows, tt.linux, tt.windows)
		}
	}
}

func TestModernEnrollmentCommandsInstallStablePath(t *testing.T) {
	commands := buildProxyEnrollmentCommands(enrollmentCommandTestInput())

	if commands.InstallLinux != `curl -fsSL 'https://panel.example:9443/api/proxy/agent/install/linux?token=sc_enroll_0123456789abcdef0123456789abcdef' | sudo sh` {
		t.Errorf("unexpected linux short install command: %q", commands.InstallLinux)
	}
	if commands.InstallWindows != `powershell -NoProfile -ExecutionPolicy Bypass -Command "irm 'https://panel.example:9443/api/proxy/agent/install/windows?token=sc_enroll_0123456789abcdef0123456789abcdef' | iex"` {
		t.Errorf("unexpected windows short install command: %q", commands.InstallWindows)
	}

	requireContains(t, "linux one-click", commands.OneClickLinux,
		"set -eu",
		`TMP="$(mktemp /tmp/suncrow-runner.XXXXXX)"`,
		`curl -fsSL "$URL" -o "$TMP"`,
		`wget -qO "$TMP" "$URL"`,
		`sha256sum -c -`,
		`shasum -a 256 -c -`,
		`install -m 0755 "$TMP" '/usr/local/bin/suncrow-runner'`,
		`BIN='/usr/local/bin/suncrow-runner'`,
		`$SUDO "$BIN" enroll `,
		`--run=false`,
		`$SUDO "$BIN" install-service --data-dir '/var/lib/suncrow/agent'`,
		`$SUDO systemctl restart suncrow-agent`,
	)
	requireContains(t, "linux download step", commands.DownloadLinux,
		`BASE='https://panel.example:9443'`,
		`TOKEN='sc_enroll_0123456789abcdef0123456789abcdef'`,
		`https://panel.example:9443`, // patched through BASE variable at runtime
		`/api/proxy/agent/modern/linux/$ARCH?token=$TOKEN`,
		`x86_64|amd64) ARCH="amd64"; SUM=`,
		`aarch64|arm64) ARCH="arm64"; SUM=`,
		`install -m 0755 "$TMP" '/usr/local/bin/suncrow-runner'`,
		`trap - EXIT`,
	)
	// BASE is kept in a variable so shell quoting never needs to splice a URL
	// literal containing $ARCH into the command text.
	requireNotContains(t, "linux download step literal URL", commands.DownloadLinux,
		`https://panel.example:9443/api/proxy/agent`)
	requireNotContains(t, "linux download step", commands.DownloadLinux,
		" enroll ",
		" install-service ",
	)
	requireContains(t, "linux setup step", commands.SetupLinux,
		`BIN='/usr/local/bin/suncrow-runner'`,
		`[ -x "$BIN" ]`,
		`enroll --panel 'https://panel.example:8443'`,
		`--run=false`,
		`install-service --data-dir '/var/lib/suncrow/agent'`,
		`systemctl restart suncrow-agent`,
	)
	requireNotContains(t, "linux setup step", commands.SetupLinux,
		"mktemp",
		"curl -fsSL",
		"wget -qO",
	)

	requireContains(t, "windows download step", commands.DownloadWindows,
		`$bin = 'C:\Program Files\Suncrow\suncrow-runner.exe'`,
		`$tmp = Join-Path ([IO.Path]::GetTempPath())`,
		`Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $tmp`,
		`Get-FileHash -Algorithm SHA256`,
		strings.Repeat("c", 64),
		`Unblock-File -LiteralPath $tmp`,
		`Copy-Item -LiteralPath $tmp -Destination $bin -Force`,
		`finally {`,
		`Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue`,
	)
	requireNotContains(t, "windows download step", commands.DownloadWindows,
		`& $tmp enroll`,
		`install-service`,
	)
	requireContains(t, "windows setup step", commands.SetupWindows,
		`$bin = 'C:\Program Files\Suncrow\suncrow-runner.exe'`,
		`if (-not (Test-Path -LiteralPath $bin -PathType Leaf))`,
		`& $bin enroll `,
		`--run=false`,
		`sc.exe delete SuncrowAgent`,
		`& $bin install-service --data-dir "C:\ProgramData\Suncrow\agent"`,
		`Start-Service -Name 'SuncrowAgent'`,
		`WaitForStatus('Running'`,
	)
	requireNotContains(t, "windows setup step", commands.SetupWindows,
		`Invoke-WebRequest`,
		`Get-FileHash`,
	)
	requireContains(t, "windows one-click", commands.OneClickWindows,
		`$tmp = Join-Path ([IO.Path]::GetTempPath())`,
		`Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $tmp`,
		`& $tmp enroll `,
		`& sc.exe delete SuncrowAgent | Out-Null`,
		`Copy-Item -LiteralPath $tmp -Destination $bin -Force`,
		`& $bin install-service --data-dir "C:\ProgramData\Suncrow\agent"`,
		`Start-Service -Name 'SuncrowAgent'`,
	)
	requireNotContains(t, "windows one-click", commands.OneClickWindows,
		`& $tmp install-service`,
	)
	requireOrdered(t, "windows one-click", commands.OneClickWindows,
		`& $tmp enroll `,
		`& sc.exe delete SuncrowAgent`,
		`Copy-Item -LiteralPath $tmp -Destination $bin -Force`,
		`& $bin install-service `,
		`Start-Service -Name 'SuncrowAgent'`,
	)
}

func TestEnrollmentCommandsUseWorkerEgressFlag(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.Mode = "worker"
	in.WorkerMode = true
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "linux setup", commands.SetupLinux,
		`--execution-mode 'worker'`,
		`--egress-listen 0.0.0.0:0`,
		`install-service --data-dir '/var/lib/suncrow/agent' --egress-listen 0.0.0.0:0`,
	)
	requireContains(t, "windows setup", commands.SetupWindows,
		`--execution-mode "worker"`,
		`--egress-listen 0.0.0.0:0`,
		`install-service --data-dir "C:\ProgramData\Suncrow\agent" --egress-listen 0.0.0.0:0`,
	)
}

func TestLegacyEnrollmentCommands(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.Channel = "legacy"
	in.LinuxChecksums = map[string]string{"amd64": strings.Repeat("d", 64)}
	commands := buildProxyEnrollmentCommands(in)

	if commands.BinaryPathLinux != "/usr/local/bin/suncrow-runner-legacy" ||
		commands.BinaryPathWindows != `C:\Program Files\Suncrow\suncrow-runner-legacy.exe` {
		t.Fatalf("unexpected legacy paths: %q, %q", commands.BinaryPathLinux, commands.BinaryPathWindows)
	}
	requireContains(t, "legacy linux download", commands.DownloadLinux,
		`/api/proxy/agent/legacy/linux/$ARCH?token=$TOKEN`,
		`x86_64|amd64) ARCH="amd64"; SUM=`,
	)
	requireNotContains(t, "legacy linux download", commands.DownloadLinux,
		`aarch64|arm64)`,
	)
	requireContains(t, "legacy linux setup", commands.SetupLinux,
		`BIN='/usr/local/bin/suncrow-runner-legacy'`,
		`--build-channel 'legacy'`,
		`enroll `,
	)
	requireNotContains(t, "legacy linux setup", commands.SetupLinux,
		`--run=false`,
		`install-service`,
		`systemctl restart`,
	)
	requireContains(t, "legacy windows download", commands.DownloadWindows,
		`$bin = 'C:\Program Files\Suncrow\suncrow-runner-legacy.exe'`,
		`/api/proxy/agent/legacy/windows/amd64?token=`,
	)
}

func TestEnrollmentCommandsFallbackWithoutBundledBinary(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.Channel = "legacy"
	in.LinuxChecksums = nil
	in.WindowsChecksum = ""
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "linux fallback download", commands.DownloadLinux,
		`SRC='./suncrow-runner-legacy'`,
		`[ -f "$SRC" ]`,
		`install -m 0755 "$SRC" '/usr/local/bin/suncrow-runner-legacy'`,
	)
	requireNotContains(t, "linux fallback download", commands.DownloadLinux,
		"mktemp",
		"curl -fsSL",
		"sha256sum",
	)
	requireContains(t, "linux fallback one-click", commands.OneClickLinux,
		`SRC='./suncrow-runner-legacy'`,
		`BIN='/usr/local/bin/suncrow-runner-legacy'`,
		`$SUDO "$BIN" enroll `,
	)
	requireContains(t, "windows fallback download", commands.DownloadWindows,
		`$bin = 'C:\Program Files\Suncrow\suncrow-runner-legacy.exe'`,
		`$src = '.\suncrow-runner-legacy.exe'`,
		`if (-not (Test-Path -LiteralPath $src -PathType Leaf))`,
		`Copy-Item -LiteralPath $src -Destination $bin -Force`,
	)
	requireNotContains(t, "windows fallback download", commands.DownloadWindows,
		`Invoke-WebRequest`,
		`Get-FileHash`,
	)
	requireContains(t, "windows fallback one-click", commands.OneClickWindows,
		`& $src enroll `,
		`& sc.exe delete SuncrowAgent`,
		`Copy-Item -LiteralPath $src -Destination $bin -Force`,
		`& $bin install-service `,
	)
	requireOrdered(t, "windows fallback one-click", commands.OneClickWindows,
		`& $src enroll `,
		`& sc.exe delete SuncrowAgent`,
		`Copy-Item -LiteralPath $src -Destination $bin -Force`,
		`& $bin install-service `,
		`Start-Service -Name 'SuncrowAgent'`,
	)
}

func TestWindowsDownloadCommandQuotesPanelBaseAndToken(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.DownloadBaseURL = "https://panel.example:9443/o'brien"
	in.Token = "sc_enroll_quote'test_0123456789abcdef"
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "windows download quoting", commands.DownloadWindows,
		`$base = 'https://panel.example:9443/o''brien'`,
		`$url = $base + '/api/proxy/agent/modern/windows/amd64?token=' + 'sc_enroll_quote''test_0123456789abcdef'`,
	)
	requireContains(t, "linux short install quoting", commands.InstallLinux,
		`curl -fsSL 'https://panel.example:9443/o'\''brien/api/proxy/agent/install/linux?token=sc_enroll_quote'\''test_0123456789abcdef' | sudo sh`,
	)
	requireContains(t, "windows short install quoting", commands.InstallWindows,
		`powershell -NoProfile -ExecutionPolicy Bypass -Command "irm 'https://panel.example:9443/o''brien/api/proxy/agent/install/windows?token=sc_enroll_quote''test_0123456789abcdef' | iex"`,
	)
}

func TestShortInstallCommandsRequireDownloadBaseURL(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.DownloadBaseURL = ""
	commands := buildProxyEnrollmentCommands(in)
	if commands.InstallLinux != "" || commands.InstallWindows != "" {
		t.Fatalf("expected empty short install commands, got %q / %q", commands.InstallLinux, commands.InstallWindows)
	}
}

func TestDirectEnrollmentCommands(t *testing.T) {
	commands := buildProxyEnrollmentCommands(enrollmentCommandTestInput())

	if commands.DirectBinaryLinux != "./suncrow-runner" {
		t.Errorf("direct linux binary = %q, want ./suncrow-runner", commands.DirectBinaryLinux)
	}
	if commands.DirectBinaryWindows != `.\suncrow-runner.exe` {
		t.Errorf("direct windows binary = %q, want .\\suncrow-runner.exe", commands.DirectBinaryWindows)
	}

	if commands.DirectDownloadLinux != `BASE='https://panel.example:9443'; TOKEN='sc_enroll_0123456789abcdef0123456789abcdef'; case "$(uname -m)" in aarch64|arm64) ARCH=arm64 ;; *) ARCH=amd64 ;; esac; curl -fsSL "$BASE/api/proxy/agent/modern/linux/$ARCH?token=$TOKEN" -o './suncrow-runner'` {
		t.Errorf("unexpected direct linux download command: %q", commands.DirectDownloadLinux)
	}
	requireNotContains(t, "direct linux download", commands.DirectDownloadLinux,
		"sudo", "install -m", "/usr/local/bin", "mktemp", "sha256sum", " enroll ",
	)

	requireContains(t, "direct linux run", commands.DirectRunLinux,
		`chmod +x './suncrow-runner' && './suncrow-runner' enroll `,
		`--panel 'https://panel.example:8443'`,
		`--token 'sc_enroll_0123456789abcdef0123456789abcdef'`,
		`--ca-fingerprint 'sha256:abcdef0123456789'`,
		`--data-dir './suncrow-agent'`,
		`--execution-mode 'tunnel'`,
		`--build-channel 'modern'`,
	)
	requireNotContains(t, "direct linux run", commands.DirectRunLinux,
		`--run=false`, "install-service", "systemctl", "sudo", "/var/lib/suncrow", "/usr/local/bin",
	)

	if commands.DirectDownloadWindows != `Invoke-WebRequest -UseBasicParsing -Uri 'https://panel.example:9443/api/proxy/agent/modern/windows/amd64?token=sc_enroll_0123456789abcdef0123456789abcdef' -OutFile '.\suncrow-runner.exe'` {
		t.Errorf("unexpected direct windows download command: %q", commands.DirectDownloadWindows)
	}
	requireNotContains(t, "direct windows download", commands.DirectDownloadWindows,
		"install-service", `C:\Program Files`, "Get-FileHash", " enroll ",
	)

	requireContains(t, "direct windows run", commands.DirectRunWindows,
		`.\suncrow-runner.exe enroll `,
		`--panel "https://panel.example:8443"`,
		`--token "sc_enroll_0123456789abcdef0123456789abcdef"`,
		`--ca-fingerprint "sha256:abcdef0123456789"`,
		`--data-dir ".\suncrow-agent"`,
		`--execution-mode "tunnel"`,
		`--build-channel "modern"`,
	)
	requireNotContains(t, "direct windows run", commands.DirectRunWindows,
		`--run=false`, "install-service", "sc.exe", "Start-Service", `C:\Program Files`, `C:\ProgramData`,
	)
}

func TestDirectEnrollmentCommandsLegacyAndWorker(t *testing.T) {
	legacy := enrollmentCommandTestInput()
	legacy.Channel = "legacy"
	legacy.LinuxChecksums = map[string]string{"amd64": strings.Repeat("d", 64)}
	legacyCommands := buildProxyEnrollmentCommands(legacy)

	if legacyCommands.DirectBinaryLinux != "./suncrow-runner-legacy" ||
		legacyCommands.DirectBinaryWindows != `.\suncrow-runner-legacy.exe` {
		t.Fatalf("unexpected legacy direct binaries: %q, %q",
			legacyCommands.DirectBinaryLinux, legacyCommands.DirectBinaryWindows)
	}
	requireContains(t, "legacy direct linux download", legacyCommands.DirectDownloadLinux,
		`/api/proxy/agent/legacy/linux/$ARCH?token=$TOKEN`, `-o './suncrow-runner-legacy'`,
	)
	requireContains(t, "legacy direct linux run", legacyCommands.DirectRunLinux,
		`'./suncrow-runner-legacy' enroll `, `--build-channel 'legacy'`, `--data-dir './suncrow-agent'`,
	)
	requireContains(t, "legacy direct windows download", legacyCommands.DirectDownloadWindows,
		`/api/proxy/agent/legacy/windows/amd64?token=`, `-OutFile '.\suncrow-runner-legacy.exe'`,
	)
	requireContains(t, "legacy direct windows run", legacyCommands.DirectRunWindows,
		`.\suncrow-runner-legacy.exe enroll `, `--build-channel "legacy"`, `--data-dir ".\suncrow-agent"`,
	)

	worker := enrollmentCommandTestInput()
	worker.Mode = "worker"
	worker.WorkerMode = true
	workerCommands := buildProxyEnrollmentCommands(worker)
	requireContains(t, "worker direct linux run", workerCommands.DirectRunLinux,
		`--execution-mode 'worker'`, `--egress-listen 0.0.0.0:0`, `--data-dir './suncrow-agent'`,
	)
	requireContains(t, "worker direct windows run", workerCommands.DirectRunWindows,
		`--execution-mode "worker"`, `--egress-listen 0.0.0.0:0`, `--data-dir ".\suncrow-agent"`,
	)
}

func TestDirectEnrollmentCommandsWithoutBundledBinary(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.Channel = "legacy"
	in.DownloadBaseURL = ""
	in.LinuxChecksums = nil
	in.WindowsChecksum = ""
	commands := buildProxyEnrollmentCommands(in)

	if commands.DirectDownloadLinux != "" || commands.DirectDownloadWindows != "" {
		t.Fatalf("expected no direct download commands, got %q / %q",
			commands.DirectDownloadLinux, commands.DirectDownloadWindows)
	}
	requireContains(t, "fallback direct linux run", commands.DirectRunLinux,
		`'./suncrow-runner-legacy' enroll `, `--data-dir './suncrow-agent'`,
	)
	requireContains(t, "fallback direct windows run", commands.DirectRunWindows,
		`.\suncrow-runner-legacy.exe enroll `, `--data-dir ".\suncrow-agent"`,
	)
}

func TestDirectEnrollmentDownloadsQuoteInputs(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.DownloadBaseURL = "https://panel.example:9443/o'brien"
	in.Token = "sc_enroll_quote'test_0123456789abcdef"
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "linux direct download quoting", commands.DirectDownloadLinux,
		`BASE='https://panel.example:9443/o'\''brien'`,
		`TOKEN='sc_enroll_quote'\''test_0123456789abcdef'`,
	)
	requireContains(t, "windows direct download quoting", commands.DirectDownloadWindows,
		`-Uri 'https://panel.example:9443/o''brien/api/proxy/agent/modern/windows/amd64?token=sc_enroll_quote''test_0123456789abcdef'`,
		`-OutFile '.\suncrow-runner.exe'`,
	)
}

func TestEnrollmentCommandsWithoutProxyStayDirect(t *testing.T) {
	commands := buildProxyEnrollmentCommands(enrollmentCommandTestInput())
	for label, text := range map[string]string{
		"linux direct":      commands.DirectRunLinux,
		"windows direct":    commands.DirectRunWindows,
		"linux setup":       commands.SetupLinux,
		"linux one-click":   commands.OneClickLinux,
		"windows setup":     commands.SetupWindows,
		"windows one-click": commands.OneClickWindows,
	} {
		requireNotContains(t, label, text, "--proxy", "--persist-proxy")
	}
}

func TestEnrollmentCommandsAddProxyAndPersist(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.ProxyURL = "socks5://ops:secret@10.0.0.10:1080"
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "linux direct", commands.DirectRunLinux,
		`--proxy 'socks5://ops:secret@10.0.0.10:1080'`,
	)
	requireNotContains(t, "linux direct", commands.DirectRunLinux, "--persist-proxy")
	requireContains(t, "windows direct", commands.DirectRunWindows,
		`--proxy "socks5://ops:secret@10.0.0.10:1080"`,
	)
	requireNotContains(t, "windows direct", commands.DirectRunWindows, "--persist-proxy")

	for label, text := range map[string]string{
		"linux setup":       commands.SetupLinux,
		"linux one-click":   commands.OneClickLinux,
		"windows setup":     commands.SetupWindows,
		"windows one-click": commands.OneClickWindows,
	} {
		requireContains(t, label, text, "--proxy", "--persist-proxy")
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "install-service") {
				requireNotContains(t, label+" install-service line", line, "--proxy", "--persist-proxy")
			}
		}
	}
	requireContains(t, "linux setup", commands.SetupLinux,
		`--proxy 'socks5://ops:secret@10.0.0.10:1080' --persist-proxy`,
	)
	requireContains(t, "windows setup", commands.SetupWindows,
		`--proxy "socks5://ops:secret@10.0.0.10:1080" --persist-proxy`,
	)
}

func TestLegacyEnrollmentCommandsAddProxy(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.Channel = "legacy"
	in.LinuxChecksums = map[string]string{"amd64": strings.Repeat("d", 64)}
	in.ProxyURL = "http://ops:secret@proxy.example:8080"
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "legacy linux direct", commands.DirectRunLinux,
		`--proxy 'http://ops:secret@proxy.example:8080'`,
	)
	requireNotContains(t, "legacy linux direct", commands.DirectRunLinux, "--persist-proxy")
	requireContains(t, "legacy windows direct", commands.DirectRunWindows,
		`--proxy "http://ops:secret@proxy.example:8080"`,
	)
	requireNotContains(t, "legacy windows direct", commands.DirectRunWindows, "--persist-proxy")
	requireContains(t, "legacy linux setup", commands.SetupLinux,
		`--proxy 'http://ops:secret@proxy.example:8080' --persist-proxy`,
	)
	requireContains(t, "legacy linux one-click", commands.OneClickLinux,
		`--proxy 'http://ops:secret@proxy.example:8080' --persist-proxy`,
	)
	requireContains(t, "legacy windows setup", commands.SetupWindows,
		`--proxy "http://ops:secret@proxy.example:8080" --persist-proxy`,
	)
}

func TestProxyEnrollmentCommandQuoting(t *testing.T) {
	in := enrollmentCommandTestInput()
	in.ProxyURL = `socks5://ops:p'a"s$s@proxy.example:1080`
	commands := buildProxyEnrollmentCommands(in)

	requireContains(t, "linux proxy quoting", commands.DirectRunLinux,
		`--proxy 'socks5://ops:p'\''a"s$s@proxy.example:1080'`,
	)
	requireContains(t, "windows proxy quoting", commands.DirectRunWindows,
		"--proxy \"socks5://ops:p'a`\"s`$s@proxy.example:1080\"",
	)
}
