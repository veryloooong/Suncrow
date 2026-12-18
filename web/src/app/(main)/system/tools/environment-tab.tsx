"use client";

import * as React from "react";

import { CheckIcon } from "lucide-react";

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { MCPServer, ScanEnginePack, SkillItem, ToolEnvironment } from "@/lib/types";

const LAYER_ORDER = ["recon", "web", "network", "dns", "cracking", "browser", "reverse", "runtime", "scan"];

const LAYER_LABEL: Record<string, string> = {
  recon: "Recon",
  web: "Web / DB",
  network: "Network",
  dns: "DNS",
  cracking: "Cracking",
  browser: "Browser",
  reverse: "Reverse engineering",
  runtime: "Runtime",
  scan: "Scan node",
};

type MatrixRow = {
  name: string;
  layer: string;
  panel: boolean;
  worker: boolean;
  engineVersion?: string;
};

// buildMatrix unions the three execution surfaces so the table answers one
// question per row: can this binary run on the panel, in a task, or on a node?
function buildMatrix(env: ToolEnvironment | null, packs: ScanEnginePack[]): MatrixRow[] {
  const panel = new Map((env?.panel ?? []).map((bin) => [bin.name, bin]));
  const worker = new Set((env?.worker ?? []).map((bin) => bin.name));
  const engines = new Map<string, string>();
  for (const pack of packs) {
    if (!engines.has(pack.engine)) engines.set(pack.engine, pack.version);
  }

  const names = new Set<string>([...panel.keys(), ...worker, ...engines.keys()]);
  const rows: MatrixRow[] = [...names].map((name) => ({
    name,
    layer: panel.get(name)?.layer ?? (engines.has(name) ? "scan" : "runtime"),
    panel: panel.get(name)?.available ?? false,
    worker: worker.has(name),
    engineVersion: engines.get(name),
  }));
  rows.sort((a, b) => {
    const rank = LAYER_ORDER.indexOf(a.layer) - LAYER_ORDER.indexOf(b.layer);
    return rank !== 0 ? rank : a.name.localeCompare(b.name);
  });
  return rows;
}

function groupRows(rows: MatrixRow[]): [string, MatrixRow[]][] {
  const groups = new Map<string, MatrixRow[]>();
  for (const row of rows) {
    const list = groups.get(row.layer) ?? [];
    list.push(row);
    groups.set(row.layer, list);
  }
  return [...groups.entries()];
}

function Yes() {
  return <CheckIcon className="mx-auto size-3.5 text-emerald-600" aria-label={t("available")} />;
}

function No() {
  return <span className="text-muted-foreground/40">—</span>;
}

export function EnvironmentTab() {
  const [env, setEnv] = React.useState<ToolEnvironment | null>(null);
  const [engines, setEngines] = React.useState<ScanEnginePack[]>([]);
  const [skills, setSkills] = React.useState<SkillItem[]>([]);
  const [mcp, setMcp] = React.useState<MCPServer[]>([]);
  const [failed, setFailed] = React.useState(false);

  React.useEffect(() => {
    let cancelled = false;
    void Promise.allSettled([api.toolEnvironment(), api.scanEnginePacks(), api.skills(), api.mcpServers()]).then(
      (results) => {
        if (cancelled) return;
        if (results[0].status === "fulfilled") setEnv(results[0].value);
        if (results[1].status === "fulfilled") setEngines(results[1].value.engine_packs ?? []);
        if (results[2].status === "fulfilled") setSkills(results[2].value);
        if (results[3].status === "fulfilled") setMcp(results[3].value);
        if (results.some((r) => r.status === "rejected")) setFailed(true);
      },
    );
    return () => {
      cancelled = true;
    };
  }, []);

  const rows = React.useMemo(() => buildMatrix(env, engines), [env, engines]);
  const groups = React.useMemo(() => groupRows(rows), [rows]);

  const panelTotal = env?.panel.length ?? 0;
  const panelReady = (env?.panel ?? []).filter((bin) => bin.available).length;
  const workerCount = env?.worker.length ?? 0;
  const enabledMcp = mcp.filter((server) => server.enabled);
  const enabledMcpNames = new Set(enabledMcp.map((server) => server.name));
  const blockedSkills = skills.filter((skill) => (skill.mcps ?? []).some((name) => !enabledMcpNames.has(name)));

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("Execution surfaces")}</CardTitle>
        <CardDescription>
          {t(
            "One row per binary: whether it is installed in the panel image, callable from a task's Bash (worker image), or shipped by a scan node. A check means that layer can run it today.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4 p-0">
        <div className="text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 px-6 text-xs">
          <span>
            {t("Sandbox")} <span className="text-foreground font-mono">{env?.sandbox_mode ?? "required"}</span>
          </span>
          <span>
            {t("Panel image")}{" "}
            <span className="text-foreground font-mono">
              {panelReady}/{panelTotal}
            </span>
          </span>
          <span>
            {t("Task worker")} <span className="text-foreground font-mono">{workerCount}</span>
          </span>
          <span>
            {t("Scan engines")} <span className="text-foreground font-mono">{engines.length}</span>
          </span>
          <span>
            {t("Skills")} <span className="text-foreground font-mono">{skills.length}</span>
          </span>
          <span>
            {t("MCP enabled")}{" "}
            <span className="text-foreground font-mono">
              {enabledMcp.length}/{mcp.length}
            </span>
          </span>
        </div>

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-[40%]">{t("Binary")}</TableHead>
              <TableHead className="text-center">{t("Panel image")}</TableHead>
              <TableHead className="text-center">{t("Task worker")}</TableHead>
              <TableHead className="text-center">{t("Scan node")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.length === 0 ? (
              <TableRow>
                <TableCell colSpan={4} className="text-muted-foreground py-8 text-center text-sm">
                  {t("Loading…")}
                </TableCell>
              </TableRow>
            ) : (
              groups.map(([layer, list]) => (
                <React.Fragment key={layer}>
                  <TableRow className="bg-muted/40 hover:bg-muted/40">
                    <TableCell colSpan={4} className="text-muted-foreground py-1.5 text-[11px] uppercase tracking-wide">
                      {t(LAYER_LABEL[layer] ?? layer)}
                    </TableCell>
                  </TableRow>
                  {list.map((row) => (
                    <TableRow key={row.name}>
                      <TableCell className="font-mono text-xs">{row.name}</TableCell>
                      <TableCell className="text-center">{row.panel ? <Yes /> : <No />}</TableCell>
                      <TableCell className="text-center">{row.worker ? <Yes /> : <No />}</TableCell>
                      <TableCell className="text-center">
                        {row.engineVersion ? (
                          <span className="text-muted-foreground font-mono text-[11px]">{row.engineVersion}</span>
                        ) : (
                          <No />
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </React.Fragment>
              ))
            )}
          </TableBody>
        </Table>

        <div className="text-muted-foreground flex flex-col gap-1.5 border-t px-6 pb-5 pt-3 text-xs">
          <p>
            {t(
              "Task Bash runs in {source}; panel-only binaries are therefore not callable from a task. Bulk scanning belongs in create_scan_job.",
              { source: env?.worker_image_source ?? "Dockerfile.worker" },
            )}
          </p>
          {blockedSkills.length > 0 && (
            <p>
              {t("Skills waiting on a disabled MCP: {names}", {
                names: blockedSkills.map((skill) => skill.name).join(", "),
              })}
            </p>
          )}
          {failed && <p className="text-destructive">{t("Some runtime data could not be loaded.")}</p>}
        </div>
      </CardContent>
    </Card>
  );
}
