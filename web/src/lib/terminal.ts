// Terminal output is untrusted text, never HTML. Strip CSI/OSC escapes and C0
// control bytes before rendering it in a <pre>.
// biome-ignore lint/suspicious/noControlCharactersInRegex: sanitizing terminal output necessarily matches control bytes
export function stripTerminalControls(value: string): string {
  return (
    value
      // biome-ignore lint/suspicious/noControlCharactersInRegex: terminal output intentionally strips OSC control bytes
      .replace(/\x1b\][^\x07]*(?:\x07|\x1b\\)/g, "")
      // biome-ignore lint/suspicious/noControlCharactersInRegex: terminal output intentionally strips CSI control bytes
      .replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "")
      // biome-ignore lint/suspicious/noControlCharactersInRegex: terminal output intentionally strips C0 control bytes
      .replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, "")
  );
}
