package server

import (
	"fmt"
	"path"
	"strings"
)

const (
	linuxAgentServiceName   = "suncrow-agent"
	windowsAgentServiceName = "SuncrowAgent"
)

type proxyEnrollmentCommandInput struct {
	Channel         string
	Mode            string
	PanelURL        string
	DownloadBaseURL string
	Token           string
	CAFingerprint   string
	DataDirLinux    string
	DataDirWindows  string
	ProxyURL        string
	WorkerMode      bool
	LinuxChecksums  map[string]string
	WindowsChecksum string
}

type proxyEnrollmentCommands struct {
	OneClickLinux         string
	OneClickWindows       string
	InstallLinux          string
	InstallWindows        string
	DownloadLinux         string
	SetupLinux            string
	DownloadWindows       string
	SetupWindows          string
	BinaryPathLinux       string
	BinaryPathWindows     string
	DirectDownloadLinux   string
	DirectRunLinux        string
	DirectDownloadWindows string
	DirectRunWindows      string
	DirectBinaryLinux     string
	DirectBinaryWindows   string
}

const (
	directAgentDataDirLinux   = "./suncrow-agent"
	directAgentDataDirWindows = `.\suncrow-agent`
)

func enrollmentBinaryPaths(channel string) (linux, windows string) {
	name := "suncrow-runner"
	if channel == "legacy" {
		name += "-legacy"
	}
	return "/usr/local/bin/" + name, `C:\Program Files\Suncrow\` + name + ".exe"
}

func buildProxyEnrollmentCommands(in proxyEnrollmentCommandInput) proxyEnrollmentCommands {
	linuxBin, windowsBin := enrollmentBinaryPaths(in.Channel)
	directLinuxBin, directWindowsBin := enrollmentBinaryNames(in.Channel)
	linuxDownload := strings.TrimSpace(in.DownloadBaseURL) != "" &&
		(strings.TrimSpace(in.LinuxChecksums["amd64"]) != "" || strings.TrimSpace(in.LinuxChecksums["arm64"]) != "")
	windowsDownload := strings.TrimSpace(in.DownloadBaseURL) != "" && strings.TrimSpace(in.WindowsChecksum) != ""

	linuxInstall := linuxBinaryInstallLines(in, linuxBin, linuxDownload)
	linuxConfigure := linuxConfigureLines(in, linuxBin)
	linuxDownloadStep := shellSubshell(append([]string{linuxPrivilegeCheck()}, linuxInstall...))
	linuxSetupStep := shellSubshell(append([]string{linuxPrivilegeCheck()}, linuxConfigure...))
	linuxOneClick := shellSubshell(append(
		append([]string{linuxPrivilegeCheck()}, linuxInstall...),
		linuxConfigure...,
	))

	return proxyEnrollmentCommands{
		OneClickLinux:         linuxOneClick,
		OneClickWindows:       windowsOneClickScript(in, windowsBin, windowsDownload),
		InstallLinux:          installerShortCommand(in.DownloadBaseURL, "linux", in.Token),
		InstallWindows:        installerShortCommand(in.DownloadBaseURL, "windows", in.Token),
		DownloadLinux:         linuxDownloadStep,
		SetupLinux:            linuxSetupStep,
		DownloadWindows:       windowsDownloadScript(in, windowsBin, windowsDownload),
		SetupWindows:          windowsSetupScript(in, windowsBin),
		BinaryPathLinux:       linuxBin,
		BinaryPathWindows:     windowsBin,
		DirectDownloadLinux:   linuxDirectDownloadCommand(in, directLinuxBin, linuxDownload),
		DirectRunLinux:        linuxDirectRunCommand(in, directLinuxBin),
		DirectDownloadWindows: windowsDirectDownloadCommand(in, directWindowsBin, windowsDownload),
		DirectRunWindows:      windowsDirectRunCommand(in, directWindowsBin),
		DirectBinaryLinux:     directLinuxBin,
		DirectBinaryWindows:   directWindowsBin,
	}
}

func linuxDirectDownloadCommand(in proxyEnrollmentCommandInput, bin string, download bool) string {
	if !download {
		return ""
	}
	parts := []string{
		`BASE=` + shellQuote(strings.TrimRight(in.DownloadBaseURL, "/")),
		`TOKEN=` + shellQuote(in.Token),
		`case "$(uname -m)" in aarch64|arm64) ARCH=arm64 ;; *) ARCH=amd64 ;; esac`,
		`curl -fsSL "$BASE/api/proxy/agent/` + in.Channel + `/linux/$ARCH?token=$TOKEN" -o ` + shellQuote(bin),
	}
	return strings.Join(parts, "; ")
}

func linuxDirectRunCommand(in proxyEnrollmentCommandInput, bin string) string {
	return "chmod +x " + shellQuote(bin) + " && " + shellQuote(bin) + " enroll " +
		linuxEnrollArgsWithDataDir(in, directAgentDataDirLinux, false)
}

func windowsDirectDownloadCommand(in proxyEnrollmentCommandInput, bin string, download bool) string {
	if !download {
		return ""
	}
	url := strings.TrimRight(in.DownloadBaseURL, "/") +
		"/api/proxy/agent/" + in.Channel + "/windows/amd64?token=" + in.Token
	return "Invoke-WebRequest -UseBasicParsing -Uri " + powershellQuote(url) +
		" -OutFile " + powershellQuote(bin)
}

func windowsDirectRunCommand(in proxyEnrollmentCommandInput, bin string) string {
	return bin + " enroll " + windowsEnrollArgsWithDataDir(in, directAgentDataDirWindows, false)
}

func installerShortCommand(downloadBaseURL, goos, token string) string {
	base := strings.TrimRight(strings.TrimSpace(downloadBaseURL), "/")
	token = strings.TrimSpace(token)
	if base == "" || token == "" {
		return ""
	}
	url := base + "/api/proxy/agent/install/" + goos + "?token=" + token
	switch goos {
	case "linux":
		return "curl -fsSL " + shellQuote(url) + " | sudo sh"
	case "windows":
		return `powershell -NoProfile -ExecutionPolicy Bypass -Command "irm '` +
			strings.ReplaceAll(url, "'", "''") + `' | iex"`
	default:
		return ""
	}
}

func linuxPrivilegeCheck() string {
	return `if [ "$(id -u)" -eq 0 ]; then SUDO=""; elif command -v sudo >/dev/null 2>&1; then SUDO="sudo"; else echo "root privileges or sudo are required" >&2; exit 1; fi`
}

func shellSubshell(lines []string) string {
	return "(\nset -eu\n" + strings.Join(lines, "\n") + "\n)"
}

func linuxEnrollArgs(in proxyEnrollmentCommandInput) string {
	return linuxEnrollArgsWithDataDir(in, in.DataDirLinux, true)
}

func linuxEnrollArgsWithDataDir(in proxyEnrollmentCommandInput, dataDir string, persistProxy bool) string {
	args := fmt.Sprintf("--panel %s --token %s --ca-fingerprint %s --data-dir %s --execution-mode %s --build-channel %s",
		shellQuote(in.PanelURL), shellQuote(in.Token), shellQuote(in.CAFingerprint),
		shellQuote(dataDir), shellQuote(in.Mode), shellQuote(in.Channel))
	if in.WorkerMode {
		args += " --egress-listen 0.0.0.0:0"
	}
	args += proxyEnrollArgsLinux(in, persistProxy)
	return args
}

func linuxServiceArgs(in proxyEnrollmentCommandInput) string {
	args := "--data-dir " + shellQuote(in.DataDirLinux)
	if in.WorkerMode {
		args += " --egress-listen 0.0.0.0:0"
	}
	return args
}

func linuxBinaryInstallLines(in proxyEnrollmentCommandInput, bin string, download bool) []string {
	installDir := path.Dir(bin)
	if !download {
		src, _ := enrollmentBinaryNames(in.Channel)
		return []string{
			`SRC=` + shellQuote(src),
			`[ -f "$SRC" ] || { echo "agent binary not found at $SRC" >&2; exit 1; }`,
			`$SUDO mkdir -p ` + shellQuote(installDir),
			`$SUDO install -m 0755 "$SRC" ` + shellQuote(bin),
		}
	}

	lines := []string{`case "$(uname -m)" in`}
	if sum := strings.TrimSpace(in.LinuxChecksums["amd64"]); sum != "" {
		lines = append(lines, `  x86_64|amd64) ARCH="amd64"; SUM=`+shellQuote(sum)+` ;;`)
	}
	if sum := strings.TrimSpace(in.LinuxChecksums["arm64"]); sum != "" {
		lines = append(lines, `  aarch64|arm64) ARCH="arm64"; SUM=`+shellQuote(sum)+` ;;`)
	}
	lines = append(lines,
		`  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;`,
		`esac`,
		`BASE=`+shellQuote(strings.TrimRight(in.DownloadBaseURL, "/")),
		`TOKEN=`+shellQuote(in.Token),
		`URL="$BASE/api/proxy/agent/`+in.Channel+`/linux/$ARCH?token=$TOKEN"`,
		`TMP="$(mktemp /tmp/suncrow-runner.XXXXXX)"`,
		`trap 'rm -f "$TMP"' EXIT`,
		`if command -v curl >/dev/null 2>&1; then`,
		`  curl -fsSL "$URL" -o "$TMP"`,
		`elif command -v wget >/dev/null 2>&1; then`,
		`  wget -qO "$TMP" "$URL"`,
		`else`,
		`  echo "curl or wget is required" >&2`,
		`  exit 1`,
		`fi`,
		`if command -v sha256sum >/dev/null 2>&1; then`,
		`  echo "$SUM  $TMP" | sha256sum -c - >/dev/null || { echo "agent binary checksum mismatch" >&2; exit 1; }`,
		`elif command -v shasum >/dev/null 2>&1; then`,
		`  echo "$SUM  $TMP" | shasum -a 256 -c - >/dev/null || { echo "agent binary checksum mismatch" >&2; exit 1; }`,
		`else`,
		`  echo "sha256sum or shasum is required" >&2`,
		`  exit 1`,
		`fi`,
		`$SUDO mkdir -p `+shellQuote(installDir),
		`$SUDO install -m 0755 "$TMP" `+shellQuote(bin),
		`rm -f "$TMP"`,
		`trap - EXIT`,
	)
	return lines
}

func linuxConfigureLines(in proxyEnrollmentCommandInput, bin string) []string {
	lines := []string{
		`BIN=` + shellQuote(bin),
		`[ -x "$BIN" ] || { echo "agent binary not found at $BIN; run the download step first" >&2; exit 1; }`,
	}
	if in.Channel == "legacy" {
		return append(lines, `$SUDO "$BIN" enroll `+linuxEnrollArgs(in))
	}
	return append(lines,
		`$SUDO "$BIN" enroll `+linuxEnrollArgs(in)+` --run=false`,
		`$SUDO "$BIN" install-service `+linuxServiceArgs(in),
		`$SUDO systemctl restart `+linuxAgentServiceName,
	)
}

func windowsEnrollArgs(in proxyEnrollmentCommandInput) string {
	return windowsEnrollArgsWithDataDir(in, in.DataDirWindows, true)
}

func windowsEnrollArgsWithDataDir(in proxyEnrollmentCommandInput, dataDir string, persistProxy bool) string {
	args := fmt.Sprintf("--panel %s --token %s --ca-fingerprint %s --data-dir %s --execution-mode %s --build-channel %s",
		windowsQuote(in.PanelURL), windowsQuote(in.Token), windowsQuote(in.CAFingerprint),
		windowsQuote(dataDir), windowsQuote(in.Mode), windowsQuote(in.Channel))
	if in.WorkerMode {
		args += " --egress-listen 0.0.0.0:0"
	}
	args += proxyEnrollArgsWindows(in, persistProxy)
	return args
}

func proxyEnrollArgsLinux(in proxyEnrollmentCommandInput, persistProxy bool) string {
	proxy := strings.TrimSpace(in.ProxyURL)
	if proxy == "" {
		return ""
	}
	args := " --proxy " + shellQuote(proxy)
	if persistProxy {
		args += " --persist-proxy"
	}
	return args
}

func proxyEnrollArgsWindows(in proxyEnrollmentCommandInput, persistProxy bool) string {
	proxy := strings.TrimSpace(in.ProxyURL)
	if proxy == "" {
		return ""
	}
	args := " --proxy " + windowsQuote(proxy)
	if persistProxy {
		args += " --persist-proxy"
	}
	return args
}

func windowsServiceArgs(in proxyEnrollmentCommandInput) string {
	args := "--data-dir " + windowsQuote(in.DataDirWindows)
	if in.WorkerMode {
		args += " --egress-listen 0.0.0.0:0"
	}
	return args
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func powershellPrelude(download bool) []string {
	lines := []string{
		`# Run these commands in an elevated PowerShell`,
		`$ErrorActionPreference = 'Stop'`,
	}
	if download {
		lines = append(lines,
			`$ProgressPreference = 'SilentlyContinue'`,
			`[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12`,
		)
	}
	return append(lines,
		`$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())`,
		`if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run PowerShell as Administrator.' }`,
	)
}

func indentLines(lines []string, prefix string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = prefix + line
	}
	return out
}

func windowsStopServiceLines() []string {
	return []string{
		`$svc = Get-Service -Name '` + windowsAgentServiceName + `' -ErrorAction SilentlyContinue`,
		`if ($svc -and $svc.Status -ne 'Stopped') {`,
		`  Stop-Service -Name '` + windowsAgentServiceName + `' -Force`,
		`  $svc.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))`,
		`}`,
	}
}

func windowsRemoveServiceLines() []string {
	return []string{
		`$svc = Get-Service -Name '` + windowsAgentServiceName + `' -ErrorAction SilentlyContinue`,
		`if ($svc) {`,
		`  if ($svc.Status -ne 'Stopped') {`,
		`    Stop-Service -Name '` + windowsAgentServiceName + `' -Force`,
		`    $svc.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))`,
		`  }`,
		`  $svc.Close()`,
		`  & sc.exe delete ` + windowsAgentServiceName + ` | Out-Null`,
		`  if ($LASTEXITCODE -ne 0) { throw 'Failed to remove the existing ` + windowsAgentServiceName + ` service.' }`,
		`  $deadline = (Get-Date).AddSeconds(30)`,
		`  while ($true) {`,
		`    $remaining = Get-Service -Name '` + windowsAgentServiceName + `' -ErrorAction SilentlyContinue`,
		`    if (-not $remaining) { break }`,
		`    $remaining.Close()`,
		`    if ((Get-Date) -ge $deadline) { throw 'The existing ` + windowsAgentServiceName + ` service is still pending removal.' }`,
		`    Start-Sleep -Milliseconds 500`,
		`  }`,
		`}`,
	}
}

func windowsDownloadLines(in proxyEnrollmentCommandInput, tmpExpr string) []string {
	return []string{
		`$base = ` + powershellQuote(strings.TrimRight(in.DownloadBaseURL, "/")),
		`$url = $base + '/api/proxy/agent/` + in.Channel + `/windows/amd64?token=' + ` + powershellQuote(in.Token),
		`Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile ` + tmpExpr,
		`if ((Get-FileHash -Algorithm SHA256 -LiteralPath ` + tmpExpr + `).Hash.ToLowerInvariant() -ne ` + powershellQuote(strings.ToLower(strings.TrimSpace(in.WindowsChecksum))) + `) { throw 'Agent binary checksum mismatch.' }`,
		`Unblock-File -LiteralPath ` + tmpExpr,
	}
}

func windowsEnrollLines(in proxyEnrollmentCommandInput, exeExpr string) []string {
	return []string{
		`& ` + exeExpr + ` enroll ` + windowsEnrollArgs(in) + ` --run=false`,
		`if ($LASTEXITCODE -ne 0) { throw "Agent enrollment failed (exit code $LASTEXITCODE)." }`,
	}
}

func windowsInstallAndStartLines(in proxyEnrollmentCommandInput, bin string) []string {
	return []string{
		`& ` + bin + ` install-service ` + windowsServiceArgs(in),
		`if ($LASTEXITCODE -ne 0) { throw "Agent service installation failed (exit code $LASTEXITCODE)." }`,
		`Start-Service -Name '` + windowsAgentServiceName + `'`,
		`$svc = Get-Service -Name '` + windowsAgentServiceName + `'`,
		`$svc.WaitForStatus('Running', [TimeSpan]::FromSeconds(30))`,
	}
}

func windowsDownloadScript(in proxyEnrollmentCommandInput, bin string, download bool) string {
	lines := append(powershellPrelude(download), `$bin = `+powershellQuote(bin))
	if !download {
		_, src := enrollmentBinaryNames(in.Channel)
		lines = append(lines,
			`$src = `+powershellQuote(src),
			`if (-not (Test-Path -LiteralPath $src -PathType Leaf)) { throw "Agent binary not found at $src. Place it in the current directory first." }`,
		)
		lines = append(lines, windowsStopServiceLines()...)
		return strings.Join(append(lines,
			`New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bin) | Out-Null`,
			`Copy-Item -LiteralPath $src -Destination $bin -Force`,
		), "\r\n")
	}

	lines = append(lines,
		`$tmp = Join-Path ([IO.Path]::GetTempPath()) ('suncrow-runner-' + [Guid]::NewGuid().ToString('N') + '.exe')`,
		`try {`,
	)
	lines = append(lines, indentLines(windowsDownloadLines(in, `$tmp`), "  ")...)
	lines = append(lines, indentLines(windowsStopServiceLines(), "  ")...)
	lines = append(lines,
		`  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bin) | Out-Null`,
		`  Copy-Item -LiteralPath $tmp -Destination $bin -Force`,
		`} finally {`,
		`  Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue`,
		`}`,
	)
	return strings.Join(lines, "\r\n")
}

func windowsSetupScript(in proxyEnrollmentCommandInput, bin string) string {
	lines := append(powershellPrelude(false),
		`$bin = `+powershellQuote(bin),
		`if (-not (Test-Path -LiteralPath $bin -PathType Leaf)) { throw "Agent binary not found at $bin. Run the download step first." }`,
	)
	lines = append(lines, windowsEnrollLines(in, `$bin`)...)
	lines = append(lines, windowsRemoveServiceLines()...)
	lines = append(lines, windowsInstallAndStartLines(in, `$bin`)...)
	return strings.Join(lines, "\r\n")
}

func windowsOneClickScript(in proxyEnrollmentCommandInput, bin string, download bool) string {
	lines := append(powershellPrelude(download), `$bin = `+powershellQuote(bin))
	if !download {
		_, src := enrollmentBinaryNames(in.Channel)
		lines = append(lines,
			`$src = `+powershellQuote(src),
			`if (-not (Test-Path -LiteralPath $src -PathType Leaf)) { throw "Agent binary not found at $src. Place it in the current directory first." }`,
		)
		lines = append(lines, windowsEnrollLines(in, `$src`)...)
		lines = append(lines, windowsRemoveServiceLines()...)
		lines = append(lines,
			`New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bin) | Out-Null`,
			`Copy-Item -LiteralPath $src -Destination $bin -Force`,
		)
		lines = append(lines, windowsInstallAndStartLines(in, `$bin`)...)
		return strings.Join(lines, "\r\n")
	}

	lines = append(lines,
		`$tmp = Join-Path ([IO.Path]::GetTempPath()) ('suncrow-runner-' + [Guid]::NewGuid().ToString('N') + '.exe')`,
		`try {`,
	)
	nested := windowsDownloadLines(in, `$tmp`)
	nested = append(nested, windowsEnrollLines(in, `$tmp`)...)
	nested = append(nested, windowsRemoveServiceLines()...)
	nested = append(nested,
		`New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bin) | Out-Null`,
		`Copy-Item -LiteralPath $tmp -Destination $bin -Force`,
	)
	nested = append(nested, windowsInstallAndStartLines(in, `$bin`)...)
	lines = append(lines, indentLines(nested, "  ")...)
	lines = append(lines,
		`} finally {`,
		`  Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue`,
		`}`,
	)
	return strings.Join(lines, "\r\n")
}
