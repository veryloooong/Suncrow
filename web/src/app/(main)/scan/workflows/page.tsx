"use client";

import * as React from "react";

import "@xyflow/react/dist/style.css";

import {
  Background,
  BackgroundVariant,
  type Connection,
  Controls,
  type Edge,
  type EdgeChange,
  Handle,
  MarkerType,
  type Node,
  type NodeChange,
  type NodeProps,
  Position,
  ReactFlow,
} from "@xyflow/react";
import {
  ArrowRightIcon,
  BoxesIcon,
  BracesIcon,
  CheckIcon,
  CircleAlertIcon,
  CopyIcon,
  FileCode2Icon,
  GitBranchIcon,
  KeyRoundIcon,
  LayersIcon,
  PlusIcon,
  ShieldCheckIcon,
  WorkflowIcon,
  WrenchIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { StatCard } from "@/components/stat-card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { ScanContent, ScanDiscoveryProvider, ScanEnginePack, ScanProfile } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

import { JsonBlock, ScanTime } from "../_components/scan-shared";

type StageDefinition = {
  id: string;
  stage: string;
  engine: string;
  depends_on?: string[];
  input: string;
  batch_size?: number;
  params?: Record<string, unknown>;
};

type ProfileDefinition = {
  version: number;
  stages: StageDefinition[];
};

type EditableStage = {
  key: string;
  id: string;
  stage: string;
  engine: string;
  input: string;
  batchSize: string;
  dependsOn: string;
  params: string;
};

const INPUT_KINDS = ["root_domain", "domain", "subdomain", "host", "ip", "cidr", "http_url", "url", "service"];

const KNOWN_ENGINES = [
  "subfinder",
  "dnsx",
  "httpx",
  "naabu",
  "katana",
  "rad",
  "nuclei",
  "ffuf",
  "nmap",
  "fingerprintx",
  "urls",
  "trufflehog",
];

const SEVERITY_PARAMS = { severity: ["low", "medium", "high", "critical"] };

// A remote node can only run an image it can pull by digest. Keep this in sync
// with db.ValidImageDigest on the server.
const PINNED_DIGEST = /^sha256:[0-9a-f]{64}$/;

// crypto.randomUUID is only available in secure contexts (https/localhost);
// it degrades when the UI is opened via IP + http.
function newStageKey(): string {
  return (
    globalThis.crypto?.randomUUID?.() ?? `stage-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
  );
}

const WORKFLOW_PRESETS = [
  {
    id: "web-baseline",
    label: "Web baseline",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["websites"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "web-deep",
    label: "Deep web",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      { id: "crawl", stage: "crawl", engine: "katana", input: "http_url", batch_size: 50, depends_on: ["websites"] },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["crawl"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "port-surface",
    label: "Port surface",
    stages: [
      { id: "ports", stage: "ports", engine: "naabu", input: "host", batch_size: 1 },
      { id: "services", stage: "services", engine: "nmap", input: "host", batch_size: 10, depends_on: ["ports"] },
    ],
  },
  {
    id: "service-fast",
    label: "Service fingerprint (fast)",
    stages: [
      { id: "ports", stage: "ports", engine: "naabu", input: "host", batch_size: 1 },
      {
        id: "services",
        stage: "services",
        engine: "fingerprintx",
        input: "host",
        batch_size: 20,
        depends_on: ["ports"],
        params: { fast: false, timeout: 2 },
      },
    ],
  },
  {
    id: "domain-sweep",
    label: "Subdomain sweep",
    stages: [{ id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 }],
  },
  {
    id: "subdomain-bruteforce",
    label: "Subdomain brute force",
    stages: [
      {
        id: "bruteforce",
        stage: "bruteforce",
        engine: "dnsx",
        input: "root_domain",
        batch_size: 1,
        params: { auto_wildcard: true },
      },
    ],
  },
  {
    id: "subdomain-bruteforce-balanced",
    label: "Subdomain brute force (balanced 20k)",
    stages: [
      {
        id: "bruteforce",
        stage: "bruteforce",
        engine: "dnsx",
        input: "root_domain",
        batch_size: 1,
        params: { auto_wildcard: true, wordlist_profile: "balanced" },
      },
    ],
  },
  {
    id: "domain-full-discovery",
    label: "Passive + brute-force discovery",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "bruteforce",
        stage: "bruteforce",
        engine: "dnsx",
        input: "root_domain",
        batch_size: 1,
        params: { auto_wildcard: true },
      },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery", "bruteforce"],
      },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["websites"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "domain-full-discovery-balanced",
    label: "Passive + balanced brute-force discovery",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "bruteforce",
        stage: "bruteforce",
        engine: "dnsx",
        input: "root_domain",
        batch_size: 1,
        params: { auto_wildcard: true, wordlist_profile: "balanced" },
      },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery", "bruteforce"],
      },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["websites"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "web-dir",
    label: "Directory discovery (ffuf)",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "directories",
        stage: "directories",
        engine: "ffuf",
        input: "http_url",
        batch_size: 1,
        depends_on: ["websites"],
        params: { auto_calibrate: true, recursion: true, recursion_depth: 1 },
      },
    ],
  },
  {
    id: "web-dir-balanced",
    label: "Directory discovery (balanced 20k)",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "directories",
        stage: "directories",
        engine: "ffuf",
        input: "http_url",
        batch_size: 1,
        depends_on: ["websites"],
        params: {
          auto_calibrate: true,
          recursion: true,
          recursion_depth: 1,
          wordlist_profile: "balanced",
        },
      },
    ],
  },
  {
    id: "full-surface",
    label: "Full surface",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      { id: "ports", stage: "ports", engine: "naabu", input: "host", batch_size: 1, depends_on: ["websites"] },
      { id: "services", stage: "services", engine: "nmap", input: "host", batch_size: 10, depends_on: ["ports"] },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["websites"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "web-full",
    label: "Web full (passive URLs + takeover + secrets)",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "takeover",
        stage: "takeover",
        engine: "nuclei",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
        params: {
          templates: ["/opt/nuclei-templates/http/takeovers/", "/opt/nuclei-templates/dns/detect-dangling-cname.yaml"],
          severity: ["low", "medium", "high", "critical"],
          rate: 30,
          candidate_category: "takeover",
        },
      },
      {
        id: "urls",
        stage: "urls",
        engine: "urls",
        input: "domain",
        batch_size: 10,
        params: {
          providers: "wayback,commoncrawl,otx,urlscan",
          max_urls: 2000,
          exclude_static: true,
          threads: 10,
        },
      },
      { id: "crawl", stage: "crawl", engine: "katana", input: "http_url", batch_size: 50, depends_on: ["websites"] },
      {
        id: "secrets",
        stage: "secrets",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["crawl"],
        params: {
          templates: [
            "/opt/nuclei-templates/http/exposures/tokens/",
            "/opt/nuclei-templates/http/exposures/configs/",
            "/opt/nuclei-templates/http/exposures/logs/",
            "/opt/suncrow/templates/secrets/",
          ],
          severity: ["medium", "high", "critical"],
          rate: 25,
          redact: true,
          candidate_category: "secret",
        },
      },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["websites", "crawl"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "web-browser",
    label: "Browser crawl (rad + Chromium)",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "crawl",
        stage: "crawl",
        engine: "rad",
        input: "http_url",
        batch_size: 5,
        depends_on: ["websites"],
        params: { max_urls: 2000, exclude_static: true },
      },
      {
        id: "vulnerability",
        stage: "vulnerability",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["crawl"],
        params: SEVERITY_PARAMS,
      },
    ],
  },
  {
    id: "web-secrets",
    label: "Web secrets (trufflehog files + PDFs)",
    stages: [
      { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
      {
        id: "websites",
        stage: "websites",
        engine: "httpx",
        input: "subdomain",
        batch_size: 100,
        depends_on: ["discovery"],
      },
      {
        id: "urls",
        stage: "urls",
        engine: "urls",
        input: "domain",
        batch_size: 10,
        params: { providers: "wayback,commoncrawl,otx,urlscan", max_urls: 2000, exclude_static: true, threads: 10 },
      },
      { id: "crawl", stage: "crawl", engine: "katana", input: "http_url", batch_size: 50, depends_on: ["websites"] },
      {
        id: "secrets",
        stage: "secrets",
        engine: "nuclei",
        input: "http_url",
        batch_size: 50,
        depends_on: ["crawl"],
        params: {
          templates: [
            "/opt/nuclei-templates/http/exposures/tokens/",
            "/opt/nuclei-templates/http/exposures/configs/",
            "/opt/nuclei-templates/http/exposures/logs/",
            "/opt/suncrow/templates/secrets/",
          ],
          severity: ["medium", "high", "critical"],
          rate: 25,
          redact: true,
          candidate_category: "secret",
        },
      },
      {
        id: "secret-files",
        stage: "secrets",
        engine: "trufflehog",
        input: "http_url",
        batch_size: 20,
        depends_on: ["crawl"],
        params: {
          max_urls: 200,
          max_bytes: 5242880,
          timeout: 10,
          concurrency: 8,
          verify: false,
          redact: true,
          candidate_category: "secret",
        },
      },
    ],
  },
] as const;

type StageNodeData = { stage: EditableStage; index: number };
type StageFlowNode = Node<StageNodeData, "stage">;

function splitDeps(value: string): string[] {
  return value
    .split(",")
    .map((dep) => dep.trim())
    .filter(Boolean);
}

function nextStageId(stages: EditableStage[]): string {
  const used = new Set(stages.map((stage) => stage.id));
  for (let index = 1; ; index += 1) {
    const id = `stage-${index}`;
    if (!used.has(id)) return id;
  }
}

// autoLayout places dependency depths on the x axis and siblings on the y
// axis, so a saved workflow reads left-to-right like a pipeline.
function autoLayout(stages: EditableStage[]): Record<string, { x: number; y: number }> {
  const byId = new Map(stages.map((stage) => [stage.id, stage]));
  const depth = new Map<string, number>();
  const visiting = new Set<string>();
  const resolve = (id: string): number => {
    const cached = depth.get(id);
    if (cached != null) return cached;
    const stage = byId.get(id);
    if (!stage || visiting.has(id)) return 0;
    visiting.add(id);
    const deps = splitDeps(stage.dependsOn);
    const level = deps.length > 0 ? 1 + Math.max(...deps.map(resolve)) : 0;
    visiting.delete(id);
    depth.set(id, level);
    return level;
  };
  for (const stage of stages) resolve(stage.id);
  const rows = new Map<number, number>();
  const positions: Record<string, { x: number; y: number }> = {};
  for (const stage of stages) {
    const level = depth.get(stage.id) ?? 0;
    const row = rows.get(level) ?? 0;
    rows.set(level, row + 1);
    positions[stage.key] = { x: level * 300, y: row * 120 };
  }
  return positions;
}

function buildFlowEdges(stages: EditableStage[]): Edge[] {
  const byId = new Map(stages.map((stage) => [stage.id, stage]));
  const edges: Edge[] = [];
  for (const target of stages) {
    for (const dep of new Set(splitDeps(target.dependsOn))) {
      const source = byId.get(dep);
      if (!source || source.key === target.key) continue;
      edges.push({
        id: `${source.key}->${target.key}`,
        source: source.key,
        target: target.key,
        type: "smoothstep",
        markerEnd: { type: MarkerType.ArrowClosed, width: 14, height: 14, color: "var(--muted-foreground)" },
        style: { stroke: "var(--muted-foreground)", strokeWidth: 1.2, opacity: 0.65 },
      });
    }
  }
  return edges;
}

function createsCycle(stages: EditableStage[], sourceId: string, targetId: string): boolean {
  if (sourceId === targetId) return true;
  const byId = new Map(stages.map((stage) => [stage.id, stage]));
  const seen = new Set<string>();
  const reachesTarget = (id: string): boolean => {
    if (id === targetId) return true;
    if (seen.has(id)) return false;
    seen.add(id);
    const stage = byId.get(id);
    return stage ? splitDeps(stage.dependsOn).some(reachesTarget) : false;
  };
  return reachesTarget(sourceId);
}

const StageNode = React.memo(function StageNode({ data, selected }: NodeProps<StageFlowNode>) {
  const { stage, index } = data;
  return (
    <div
      className={cn(
        "w-56 rounded-xl border bg-card px-3 py-2 text-left shadow-sm transition-shadow",
        selected ? "border-primary/60 ring-2 ring-primary/20" : "border-border",
      )}
    >
      <Handle
        type="target"
        position={Position.Left}
        className="!size-2.5 !border-2 !border-background !bg-muted-foreground"
      />
      <div className="flex items-center justify-between gap-2">
        <span className="truncate font-medium text-xs">
          {stage.stage || stage.id || t("Stage {index}", { index: index + 1 })}
        </span>
        <Badge variant="secondary" className="shrink-0 font-mono text-[9px]">
          {stage.engine || "—"}
        </Badge>
      </div>
      <p className="mt-1 truncate font-mono text-[9px] text-muted-foreground">{stage.id || "—"}</p>
      <div className="mt-1.5 flex items-center justify-between gap-2 text-[9px] text-muted-foreground">
        <span className="truncate">{stage.input}</span>
        <span className="shrink-0 tabular-nums">×{stage.batchSize || 1}</span>
      </div>
      <Handle type="source" position={Position.Right} className="!size-2.5 !border-2 !border-background !bg-primary" />
    </div>
  );
});

const stageNodeTypes = { stage: StageNode };

export default function ScanWorkflowsPage() {
  const [profiles, setProfiles] = React.useState<ScanProfile[]>([]);
  const [packs, setPacks] = React.useState<ScanEnginePack[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [createOpen, setCreateOpen] = React.useState(false);
  const [seed, setSeed] = React.useState<{ profile?: ScanProfile }>({});
  const [discoveryOpen, setDiscoveryOpen] = React.useState(false);
  const [discovery, setDiscovery] = React.useState<ScanDiscoveryProvider | null>(null);
  const [discoveryYAML, setDiscoveryYAML] = React.useState("");
  const [discoveryEnabled, setDiscoveryEnabled] = React.useState(false);
  const [discoveryBusy, setDiscoveryBusy] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      const [templateResp, packResp] = await Promise.all([api.scanTemplates(), api.scanEnginePacks()]);
      setProfiles(templateResp.templates ?? []);
      setPacks(packResp.engine_packs ?? []);
    } catch (err) {
      toast.error(t("Failed to load scan workflows: {error}", { error: (err as Error).message }));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    setLoading(true);
    void load();
  }, [load]);

  const loadDiscovery = React.useCallback(async () => {
    try {
      const status = await api.scanDiscoveryProviders();
      setDiscovery(status);
      setDiscoveryEnabled(status.enabled);
      setDiscoveryYAML("");
    } catch (err) {
      toast.error(t("Failed to load discovery providers: {error}", { error: (err as Error).message }));
    }
  }, []);

  const saveDiscovery = async (clear = false) => {
    setDiscoveryBusy(true);
    try {
      const status = await api.saveScanDiscoveryProviders({
        enabled: discoveryEnabled,
        yaml: clear ? "" : discoveryYAML,
        clear,
      });
      setDiscovery(status);
      setDiscoveryEnabled(status.enabled);
      setDiscoveryYAML("");
      toast.success(clear ? t("Provider keys cleared") : t("Provider configuration saved"));
    } catch (err) {
      toast.error(t("Failed to save discovery providers: {error}", { error: (err as Error).message }));
    } finally {
      setDiscoveryBusy(false);
    }
  };

  const groups = React.useMemo(() => {
    const out = new Map<string, ScanProfile[]>();
    for (const profile of profiles) {
      const list = out.get(profile.name) ?? [];
      list.push(profile);
      out.set(profile.name, list);
    }
    return [...out.entries()]
      .map(([name, versions]) => ({ name, versions: versions.sort((a, b) => b.version - a.version) }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [profiles]);

  const enabledPacks = packs.filter((pack) => pack.enabled);
  const pinnedPacks = packs.filter((pack) => PINNED_DIGEST.test(pack.image_digest));
  const engineNames = React.useMemo(() => [...new Set(packs.map((pack) => pack.engine))].sort(), [packs]);
  return (
    <div>
      <PageHeader
        className="mb-5"
        title={t("Scan workflows")}
        description={t(
          "Workflows are versioned, structured Stage/Step definitions. They contain no shell commands; the scan node maps each engine and typed input to a hardened adapter.",
        )}
        actions={
          <>
            <RefreshButton busy={loading} onClick={() => void load()} />
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setDiscoveryOpen(true);
                void loadDiscovery();
              }}
            >
              <KeyRoundIcon className="size-4" /> {t("Discovery sources")}
            </Button>
            <Button
              size="sm"
              onClick={() => {
                setSeed({});
                setCreateOpen(true);
              }}
            >
              <PlusIcon className="size-4" /> {t("New workflow")}
            </Button>
          </>
        }
      />

      <div className="mb-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          label={t("Workflows")}
          value={groups.length}
          hint={t("{count} versions", { count: profiles.length })}
          icon={<WorkflowIcon className="size-4" />}
        />
        <StatCard
          label={t("Engine packs")}
          value={packs.length}
          hint={t("{count} enabled", { count: enabledPacks.length })}
          tone="sky"
          icon={<BoxesIcon className="size-4" />}
        />
        <StatCard
          label={t("Pinned digests")}
          value={pinnedPacks.length}
          hint={t("sha256-locked images")}
          tone={pinnedPacks.length === 0 ? "amber" : "emerald"}
          icon={<ShieldCheckIcon className="size-4" />}
        />
        <StatCard
          label={t("Stages")}
          value={profiles.reduce((sum, profile) => sum + definitionOf(profile).stages.length, 0)}
          hint={t("across all versions")}
          tone="amber"
          icon={<LayersIcon className="size-4" />}
        />
      </div>

      <Tabs defaultValue="workflows">
        <TabsList className="flex h-auto flex-wrap justify-start">
          <TabsTrigger value="workflows">
            {t("Workflows")} ({groups.length})
          </TabsTrigger>
          <TabsTrigger value="engines">
            {t("Engine packs")} ({packs.length})
          </TabsTrigger>
        </TabsList>

        <TabsContent value="workflows" className="mt-4">
          {loading ? (
            <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              {[0, 1, 2, 3].map((i) => (
                <Skeleton key={i} className="h-64 rounded-xl" />
              ))}
            </div>
          ) : groups.length === 0 ? (
            <Card>
              <CardContent className="flex flex-col items-center gap-3 py-14 text-center">
                <WorkflowIcon className="size-10 text-muted-foreground/50" />
                <div>
                  <p className="font-medium">{t("No workflows yet")}</p>
                  <p className="mt-1 text-muted-foreground text-sm">
                    {t("Create a versioned workflow from structured stages.")}
                  </p>
                </div>
                <Button
                  onClick={() => {
                    setSeed({});
                    setCreateOpen(true);
                  }}
                >
                  <PlusIcon className="size-4" /> {t("New workflow")}
                </Button>
              </CardContent>
            </Card>
          ) : (
            <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              {groups.map((group) => (
                <WorkflowGroup
                  key={group.name}
                  name={group.name}
                  versions={group.versions}
                  onNewVersion={(profile) => {
                    setSeed({ profile });
                    setCreateOpen(true);
                  }}
                />
              ))}
            </div>
          )}
        </TabsContent>

        <TabsContent value="engines" className="mt-4">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-base">
                <WrenchIcon className="size-4" /> {t("Engine packs")}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="mb-3 text-muted-foreground text-xs">
                {t(
                  "Local runs can use an explicitly allowed unpinned image. Remote nodes only receive packs pinned by a sha256 digest.",
                )}
              </p>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("Engine")}</TableHead>
                    <TableHead>{t("Version")}</TableHead>
                    <TableHead>{t("Image")}</TableHead>
                    <TableHead>{t("Digest")}</TableHead>
                    <TableHead>{t("Scope")}</TableHead>
                    <TableHead>{t("Enabled")}</TableHead>
                    <TableHead>{t("Created")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {packs.map((pack) => (
                    <TableRow key={pack.id}>
                      <TableCell>
                        <Badge variant="secondary" className="font-mono text-[10px]">
                          {pack.engine}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-xs">{pack.version}</TableCell>
                      <TableCell className="max-w-[260px] truncate font-mono text-[10px]" title={pack.image}>
                        {pack.image}
                      </TableCell>
                      <TableCell>
                        <DigestBadge digest={pack.image_digest} />
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant="outline"
                          className={cn(
                            "text-[10px]",
                            PINNED_DIGEST.test(pack.image_digest)
                              ? "border-emerald-500/30 text-emerald-700 dark:text-emerald-400"
                              : "border-amber-500/30 text-amber-700 dark:text-amber-400",
                          )}
                        >
                          {PINNED_DIGEST.test(pack.image_digest) ? t("All nodes") : t("Local only")}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Badge variant={pack.enabled ? "default" : "secondary"} className="text-[10px]">
                          {pack.enabled ? t("Enabled") : t("Disabled")}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <ScanTime value={pack.created_at} />
                      </TableCell>
                    </TableRow>
                  ))}
                  {!loading && packs.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={7} className="py-8 text-center text-muted-foreground text-sm">
                        {t("No engine packs configured.")}
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <Dialog open={discoveryOpen} onOpenChange={setDiscoveryOpen}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("Subdomain discovery providers")}</DialogTitle>
            <DialogDescription>
              {t(
                "Subfinder provider keys are write-only. Values are encrypted at rest and delivered only to scan nodes when subfinder runs; they never appear in work-item params or artifacts.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-4 rounded-md border p-3">
              <div className="space-y-1">
                <Label>{t("Provider keys enabled")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("Configured providers")}: {discovery?.providers.length ?? 0}
                </p>
              </div>
              <Switch checked={discoveryEnabled} onCheckedChange={setDiscoveryEnabled} />
            </div>
            <div className="flex flex-wrap gap-1.5">
              {(discovery?.providers ?? []).map((provider) => (
                <Badge key={provider.name} variant="secondary" className="font-mono text-[10px]">
                  {provider.name} · {provider.count}
                </Badge>
              ))}
              {discovery && discovery.providers.length === 0 && (
                <span className="text-muted-foreground text-xs">{t("No provider keys configured yet.")}</span>
              )}
            </div>
            <div className="space-y-2">
              <Label htmlFor="discovery-provider-yaml">{t("Paste provider YAML")}</Label>
              <Textarea
                id="discovery-provider-yaml"
                value={discoveryYAML}
                onChange={(event) => setDiscoveryYAML(event.target.value)}
                spellCheck={false}
                className="min-h-[180px] font-mono text-xs"
                placeholder={"shodan:\n  - YOUR_API_KEY\nfofa:\n  - email@example.com:YOUR_KEY\ncensys:\n  - id:secret"}
              />
              <p className="text-muted-foreground text-xs">
                {t(
                  "Leave empty to keep the current keys. Saving replaces the whole provider set. Only subfinder provider names are accepted.",
                )}
              </p>
            </div>
          </div>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => void saveDiscovery(true)}
              disabled={discoveryBusy || !discovery?.configured}
            >
              {t("Clear keys")}
            </Button>
            <Button onClick={() => void saveDiscovery(false)} disabled={discoveryBusy}>
              {t("Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <WorkflowDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        seed={seed.profile}
        onSaved={load}
        engines={engineNames}
      />
    </div>
  );
}

function WorkflowGroup({
  name,
  versions,
  onNewVersion,
}: {
  name: string;
  versions: ScanProfile[];
  onNewVersion: (profile: ScanProfile) => void;
}) {
  const [selectedID, setSelectedID] = React.useState(String(versions[0]?.id ?? ""));
  const [viewOpen, setViewOpen] = React.useState(false);
  const selected = versions.find((version) => String(version.id) === selectedID) ?? versions[0];
  const def = definitionOf(selected);

  return (
    <Card>
      <CardHeader className="gap-2 pb-2">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="truncate text-base">{name}</CardTitle>
            <p className="mt-1 line-clamp-2 text-muted-foreground text-xs">
              {selected?.description || t("No description")}
            </p>
          </div>
          <Badge variant={selected?.enabled ? "default" : "secondary"} className="text-[10px]">
            {selected?.enabled ? t("Enabled") : t("Disabled")}
          </Badge>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select value={selectedID} onValueChange={setSelectedID}>
            <SelectTrigger size="sm" className="w-fit gap-1 font-mono text-[10px]" aria-label={t("Workflow version")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {versions.map((version) => (
                <SelectItem key={version.id} value={String(version.id)} className="font-mono text-[10px]">
                  v{version.version} · #{version.id}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <span className="text-[10px] text-muted-foreground">
            {t("Updated")} <ScanTime value={selected?.updated_at} />
          </span>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex gap-2 overflow-x-auto pb-1">
          {def.stages.length === 0 ? (
            <span className="text-muted-foreground text-xs">{t("No stages defined.")}</span>
          ) : (
            stageWaves(def.stages).map((wave, waveIndex) => (
              <React.Fragment key={wave[0]?.id ?? waveIndex}>
                {waveIndex > 0 && <ArrowRightIcon className="mt-5 size-3 shrink-0 text-muted-foreground/50" />}
                <div className="min-w-28 space-y-1.5">
                  <p className="text-[9px] text-muted-foreground uppercase tracking-wide">
                    {t("Wave {index}", { index: waveIndex + 1 })}
                  </p>
                  {wave.map((stage) => (
                    <div
                      key={stage.id}
                      className={cn("rounded-md border px-2 py-1", waveIndex === 0 && "border-primary/30 bg-primary/5")}
                    >
                      <p className="truncate font-medium text-[10px]">{stage.stage}</p>
                      <p className="truncate font-mono text-[9px] text-muted-foreground">{stage.engine}</p>
                      {stage.depends_on?.length ? (
                        <p
                          className="mt-0.5 truncate text-[8px] text-muted-foreground"
                          title={stage.depends_on.join(", ")}
                        >
                          ← {stage.depends_on.join(", ")}
                        </p>
                      ) : null}
                    </div>
                  ))}
                </div>
              </React.Fragment>
            ))
          )}
        </div>
        <div className="flex flex-wrap items-center justify-end gap-1 border-t pt-2">
          <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setViewOpen(true)}>
            <BracesIcon className="size-3.5" /> {t("View definition")}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs"
            onClick={() => selected && onNewVersion(selected)}
          >
            <GitBranchIcon className="size-3.5" /> {t("New version")}
          </Button>
        </div>
      </CardContent>

      <Dialog open={viewOpen} onOpenChange={setViewOpen}>
        <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>{t("{name} v{version}", { name, version: selected?.version ?? 0 })}</DialogTitle>
            <DialogDescription>
              {t("The definition is immutable for running jobs. Saving an edit creates a new version.")}
            </DialogDescription>
          </DialogHeader>
          <DefinitionView definition={def} />
        </DialogContent>
      </Dialog>
    </Card>
  );
}

function DefinitionView({ definition }: { definition: ProfileDefinition }) {
  return (
    <Tabs defaultValue="structured">
      <TabsList className="flex h-auto flex-wrap justify-start">
        <TabsTrigger value="structured">{t("Structured")}</TabsTrigger>
        <TabsTrigger value="json">JSON</TabsTrigger>
        <TabsTrigger value="yaml">YAML</TabsTrigger>
      </TabsList>
      <TabsContent value="structured" className="mt-3 space-y-2">
        {definition.stages.map((stage, index) => (
          <div key={stage.id} className="rounded-lg border p-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="flex size-5 items-center justify-center rounded-full bg-muted font-mono text-[10px]">
                {index + 1}
              </span>
              <span className="font-medium text-sm">{stage.stage}</span>
              <Badge variant="secondary" className="font-mono text-[10px]">
                {stage.engine}
              </Badge>
              <Badge variant="outline" className="font-mono text-[10px]">
                {stage.input}
              </Badge>
            </div>
            <p className="mt-2 font-mono text-[10px] text-muted-foreground">
              id={stage.id}
              {stage.depends_on?.length ? ` · depends_on=${stage.depends_on.join(",")}` : ""}
              {stage.batch_size ? ` · batch_size=${stage.batch_size}` : ""}
            </p>
            {stage.params && Object.keys(stage.params).length > 0 && (
              <JsonBlock value={stage.params} className="mt-2 max-h-40" />
            )}
          </div>
        ))}
      </TabsContent>
      <TabsContent value="json" className="mt-3">
        <JsonBlock value={definition} className="max-h-[55vh]" />
      </TabsContent>
      <TabsContent value="yaml" className="mt-3">
        <pre className="max-h-[55vh] overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-[10px] leading-relaxed">
          {toYaml(definition)}
        </pre>
      </TabsContent>
    </Tabs>
  );
}

function WorkflowDialog({
  open,
  onOpenChange,
  seed,
  onSaved,
  engines,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  seed?: ScanProfile;
  onSaved: () => Promise<void>;
  engines: string[];
}) {
  const [name, setName] = React.useState("");
  const [description, setDescription] = React.useState("");
  const [enabled, setEnabled] = React.useState(true);
  const [stages, setStages] = React.useState<EditableStage[]>([]);
  const [positions, setPositions] = React.useState<Record<string, { x: number; y: number }>>({});
  const [selectedKey, setSelectedKey] = React.useState<string | null>(null);
  const [selectedEdges, setSelectedEdges] = React.useState<Set<string>>(new Set());
  const [busy, setBusy] = React.useState(false);
  const [copied, setCopied] = React.useState(false);
  const [preset, setPreset] = React.useState("web-baseline");
  const [contentItems, setContentItems] = React.useState<ScanContent[]>([]);
  const resolvedThemeMode = usePreferencesStore((state) => state.resolvedThemeMode);

  React.useEffect(() => {
    if (!open) return;
    const seedDef = seed ? definitionOf(seed) : { version: 1, stages: [] as StageDefinition[] };
    const initial = (seedDef.stages.length ? seedDef.stages : defaultStages()).map(toEditableStage);
    setName(seed ? seed.name : "");
    setDescription(seed?.description ?? "");
    setEnabled(seed?.enabled ?? true);
    setStages(initial);
    setPositions(autoLayout(initial));
    setSelectedKey(initial[0].key);
    setSelectedEdges(new Set());
    setPreset(seed ? "" : "web-baseline");
    setCopied(false);
  }, [open, seed]);

  React.useEffect(() => {
    if (!open) return;
    api
      .scanContent()
      .then((result) => setContentItems(result.content ?? []))
      .catch(() => setContentItems([]));
  }, [open]);

  const preview = React.useMemo(() => {
    try {
      return buildDefinition(stages);
    } catch {
      return { version: 1, stages: [] };
    }
  }, [stages]);

  const nodes = React.useMemo<StageFlowNode[]>(
    () =>
      stages.map((stage, index) => ({
        id: stage.key,
        type: "stage",
        position: positions[stage.key] ?? { x: index * 300, y: 0 },
        data: { stage, index },
        selected: stage.key === selectedKey,
      })),
    [stages, positions, selectedKey],
  );

  const edges = React.useMemo(() => buildFlowEdges(stages), [stages]);
  const displayEdges = React.useMemo(() => {
    if (selectedEdges.size === 0) return edges;
    return edges.map((edge) =>
      selectedEdges.has(edge.id)
        ? { ...edge, selected: true, style: { ...edge.style, stroke: "var(--primary)", strokeWidth: 2 } }
        : edge,
    );
  }, [edges, selectedEdges]);

  React.useEffect(() => {
    setSelectedEdges((current) => {
      if (current.size === 0) return current;
      const ids = new Set(edges.map((edge) => edge.id));
      const next = new Set([...current].filter((id) => ids.has(id)));
      return next.size === current.size ? current : next;
    });
  }, [edges]);

  const selected = stages.find((stage) => stage.key === selectedKey);
  const selectedIndex = stages.findIndex((stage) => stage.key === selectedKey);
  const selectedParams = React.useMemo(() => {
    if (!selected?.params.trim()) return {} as Record<string, unknown>;
    try {
      const parsed = JSON.parse(selected.params);
      return parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : ({} as Record<string, unknown>);
    } catch {
      return {} as Record<string, unknown>;
    }
  }, [selected]);
  const wordlistContentID = Number(selectedParams.wordlist_content_id) || 0;
  const wordlistProfile =
    typeof selectedParams.wordlist_profile === "string" ? selectedParams.wordlist_profile : "small";
  const templateContentIDs = Array.isArray(selectedParams.template_content_ids)
    ? selectedParams.template_content_ids.map(Number).filter((id) => Number.isFinite(id) && id > 0)
    : [];
  const wordlists = contentItems.filter((item) => item.kind === "wordlist");
  const nucleiTemplates = contentItems.filter((item) => item.kind === "nuclei_template");
  const paramsError = React.useMemo(() => {
    if (!selected?.params.trim()) return "";
    try {
      JSON.parse(selected.params);
      return "";
    } catch (err) {
      return (err as Error).message;
    }
  }, [selected]);
  const engineOptions = React.useMemo(() => [...new Set([...KNOWN_ENGINES, ...engines])].sort(), [engines]);
  const colorMode = resolvedThemeMode;

  const updateStage = (key: string, patch: Partial<EditableStage>) => {
    setStages((current) => {
      const previous = current.find((stage) => stage.key === key);
      const renamed = previous && patch.id !== undefined && patch.id !== previous.id;
      return current.map((stage) => {
        if (stage.key === key) return { ...stage, ...patch };
        if (!renamed || !previous?.id.trim()) return stage;
        const deps = splitDeps(stage.dependsOn);
        if (!deps.includes(previous.id)) return stage;
        return {
          ...stage,
          dependsOn: deps.map((dep) => (dep === previous.id ? (patch.id ?? "").trim() : dep)).join(", "),
        };
      });
    });
  };

  const updateParam = (key: string, value: unknown) => {
    if (!selected) return;
    let params: Record<string, unknown> = {};
    if (selected.params.trim()) {
      try {
        const parsed = JSON.parse(selected.params);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
          throw new Error("params must be an object");
        }
        params = parsed as Record<string, unknown>;
      } catch {
        toast.error(t("Params must be valid JSON before using the content picker"));
        return;
      }
    }
    if (value === undefined) {
      delete params[key];
    } else {
      params[key] = value;
    }
    updateStage(selected.key, {
      params: Object.keys(params).length > 0 ? JSON.stringify(params, null, 2) : "",
    });
  };

  const changeEngine = (engine: string) => {
    if (!selected) return;
    let params = selected.params;
    if (selected.params.trim()) {
      try {
        const parsed = JSON.parse(selected.params) as Record<string, unknown>;
        if (engine !== "ffuf" && engine !== "dnsx") {
          delete parsed.wordlist_content_id;
          delete parsed.wordlist_profile;
        }
        if (engine !== "nuclei") delete parsed.template_content_ids;
        params = Object.keys(parsed).length > 0 ? JSON.stringify(parsed, null, 2) : "";
      } catch {
        // Keep the raw text unchanged; the params error below tells the operator.
      }
    }
    updateStage(selected.key, { engine, params });
  };

  const addStage = () => {
    const nextStage: EditableStage = {
      key: newStageKey(),
      id: nextStageId(stages),
      stage: "",
      engine: "",
      input: "subdomain",
      batchSize: "50",
      dependsOn: stages.at(-1)?.id ?? "",
      params: "",
    };
    const next = [...stages, nextStage];
    setStages(next);
    setPositions((current) => ({ ...current, [nextStage.key]: autoLayout(next)[nextStage.key] ?? { x: 0, y: 0 } }));
    setSelectedKey(nextStage.key);
  };

  const removeStage = (key: string) => {
    const target = stages.find((stage) => stage.key === key);
    const next = stages
      .filter((stage) => stage.key !== key)
      .map((stage) => {
        if (!target?.id) return stage;
        return {
          ...stage,
          dependsOn: splitDeps(stage.dependsOn)
            .filter((dep) => dep !== target.id)
            .join(", "),
        };
      });
    setStages(next);
    setPositions((current) => {
      const copy = { ...current };
      delete copy[key];
      return copy;
    });
    setSelectedKey((current) => (current === key ? null : current));
  };

  const applyPreset = (id: string) => {
    setPreset(id);
    const found = WORKFLOW_PRESETS.find((item) => item.id === id);
    if (!found) return;
    const next = found.stages.map(toEditableStage);
    setStages(next);
    setPositions(autoLayout(next));
    setSelectedKey(next[0]?.key ?? null);
    if (!name.trim()) setName(found.label);
  };

  const addDependency = React.useCallback((sourceKey: string, targetKey: string) => {
    setStages((current) => {
      const source = current.find((stage) => stage.key === sourceKey);
      const target = current.find((stage) => stage.key === targetKey);
      if (!source?.id || !target?.id || source.key === target.key) return current;
      const deps = splitDeps(target.dependsOn);
      if (deps.includes(source.id)) return current;
      if (createsCycle(current, source.id, target.id)) {
        toast.error(t("Dependency would create a cycle."));
        return current;
      }
      return current.map((stage) =>
        stage.key === target.key ? { ...stage, dependsOn: [...deps, source.id].join(", ") } : stage,
      );
    });
  }, []);

  const removeDependency = React.useCallback((sourceKey: string, targetKey: string) => {
    setStages((current) => {
      const source = current.find((stage) => stage.key === sourceKey);
      const target = current.find((stage) => stage.key === targetKey);
      if (!source?.id || !target?.id) return current;
      return current.map((stage) => {
        if (stage.key !== target.key) return stage;
        return {
          ...stage,
          dependsOn: splitDeps(stage.dependsOn)
            .filter((dep) => dep !== source.id)
            .join(", "),
        };
      });
    });
  }, []);

  const onNodesChange = React.useCallback((changes: NodeChange[]) => {
    setPositions((current) => {
      let next = current;
      for (const change of changes) {
        if (change.type === "position" && change.position) {
          if (next === current) next = { ...current };
          next[change.id] = change.position;
        }
      }
      return next;
    });
  }, []);

  const onEdgesChange = React.useCallback((changes: EdgeChange[]) => {
    setSelectedEdges((current) => {
      let next = current;
      for (const change of changes) {
        if (change.type === "select") {
          if (next === current) next = new Set(current);
          if (change.selected) next.add(change.id);
          else next.delete(change.id);
        }
      }
      return next;
    });
  }, []);

  const onConnect = React.useCallback(
    (connection: Connection) => {
      if (connection.source && connection.target) addDependency(connection.source, connection.target);
    },
    [addDependency],
  );

  const onEdgesDelete = React.useCallback(
    (deleted: Edge[]) => {
      for (const edge of deleted) removeDependency(edge.source, edge.target);
    },
    [removeDependency],
  );

  const submit = async () => {
    if (!name.trim()) {
      toast.error(t("Workflow name is required"));
      return;
    }
    if (stages.length === 0) {
      toast.error(t("Add at least one stage"));
      return;
    }
    let definition: ProfileDefinition;
    try {
      definition = buildDefinition(stages);
    } catch (err) {
      toast.error((err as Error).message);
      return;
    }
    setBusy(true);
    try {
      await api.scanCreateTemplate({
        name: name.trim(),
        description: description.trim(),
        definition: definition as unknown as Record<string, unknown>,
        enabled,
      });
      toast.success(seed ? t("New workflow version created") : t("Workflow created"));
      onOpenChange(false);
      await onSaved();
    } catch (err) {
      toast.error(t("Create workflow failed: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  const copyDefinition = async () => {
    if (await copyText(JSON.stringify(preview, null, 2))) {
      setCopied(true);
      toast.success(t("Definition copied"));
      window.setTimeout(() => setCopied(false), 1500);
    } else {
      toast.error(t("Copy failed; select the content manually to copy"));
    }
  };

  const submitLabel = seed ? t("Create version") : t("Create workflow");

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[92dvh] max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:w-[95vw] sm:max-w-[1500px]">
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>
            {seed ? t("Create new version of {name}", { name: seed.name }) : t("New scan workflow")}
          </DialogTitle>
          <DialogDescription>
            {t(
              "Define structured stages only. Stage IDs and dependencies are validated on the server; edits create a new immutable version.",
            )}
          </DialogDescription>
        </DialogHeader>

        <div className="flex min-h-0 flex-1 flex-col overflow-y-auto lg:flex-row lg:overflow-hidden">
          <div className="flex h-[420px] shrink-0 flex-col lg:h-auto lg:min-h-0 lg:flex-1">
            <div className="flex flex-wrap items-center gap-2 border-b bg-muted/20 px-3 py-2">
              {!seed && (
                <>
                  <span className="text-[10px] text-muted-foreground">{t("Start from template")}</span>
                  {WORKFLOW_PRESETS.map((item) => (
                    <Button
                      key={item.id}
                      type="button"
                      variant={preset === item.id ? "default" : "outline"}
                      size="sm"
                      className="h-7 text-[10px]"
                      onClick={() => applyPreset(item.id)}
                    >
                      {t(item.label)}
                    </Button>
                  ))}
                </>
              )}
              <div className="ml-auto flex items-center gap-2">
                <label className="flex items-center gap-1.5 text-xs">
                  <input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} />
                  {t("Enabled")}
                </label>
                <Button variant="outline" size="sm" className="h-7" onClick={addStage}>
                  <PlusIcon className="size-3.5" /> {t("Add stage")}
                </Button>
              </div>
            </div>

            <div className="min-h-0 flex-1">
              <ReactFlow
                nodes={nodes}
                edges={displayEdges}
                nodeTypes={stageNodeTypes}
                onNodesChange={onNodesChange}
                onEdgesChange={onEdgesChange}
                onEdgesDelete={onEdgesDelete}
                onBeforeDelete={({ edges: deletedEdges }) => Promise.resolve({ nodes: [], edges: deletedEdges })}
                onConnect={onConnect}
                onNodeClick={(_, node) => setSelectedKey(node.id)}
                onPaneClick={() => setSelectedKey(null)}
                fitView
                fitViewOptions={{ padding: 0.25 }}
                minZoom={0.25}
                maxZoom={1.6}
                colorMode={colorMode}
                deleteKeyCode={["Backspace", "Delete"]}
              >
                <Background variant={BackgroundVariant.Dots} gap={18} size={1} />
                <Controls showInteractive={false} />
              </ReactFlow>
            </div>

            <p className="border-t px-3 py-1.5 text-[10px] text-muted-foreground">
              {t(
                "Connect a node's right handle to another node's left handle to add a dependency. Select a connection and press Delete to remove it.",
              )}
            </p>
          </div>

          <aside className="min-h-0 w-full shrink-0 space-y-3 border-t p-4 lg:w-[340px] lg:overflow-y-auto lg:border-t-0 lg:border-l">
            <div className="grid gap-1.5">
              <Label>{t("Name")}</Label>
              <Input value={name} onChange={(event) => setName(event.target.value)} />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("Description")}</Label>
              <Input value={description} onChange={(event) => setDescription(event.target.value)} />
            </div>

            {selected ? (
              <div className="space-y-3 border-t pt-3">
                <div className="flex items-center justify-between gap-2">
                  <p className="font-medium text-sm">{t("Stage {index}", { index: selectedIndex + 1 })}</p>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-destructive text-xs"
                    onClick={() => removeStage(selected.key)}
                    disabled={stages.length === 1}
                  >
                    {t("Remove")}
                  </Button>
                </div>
                <Field label={t("ID")}>
                  <Input
                    value={selected.id}
                    onChange={(event) => updateStage(selected.key, { id: event.target.value })}
                    className="h-8 font-mono text-xs"
                  />
                </Field>
                <Field label={t("Stage")}>
                  <Input
                    value={selected.stage}
                    onChange={(event) => updateStage(selected.key, { stage: event.target.value })}
                    className="h-8 text-xs"
                    placeholder="discovery"
                  />
                </Field>
                <Field label={t("Engine")}>
                  <Input
                    list="scan-engine-names"
                    value={selected.engine}
                    onChange={(event) => changeEngine(event.target.value)}
                    className="h-8 font-mono text-xs"
                    placeholder="subfinder"
                  />
                </Field>
                <div className="grid grid-cols-2 gap-2">
                  <Field label={t("Input")}>
                    <Select
                      value={selected.input}
                      onValueChange={(value) => updateStage(selected.key, { input: value })}
                    >
                      <SelectTrigger className="w-full font-mono text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {INPUT_KINDS.map((input) => (
                          <SelectItem key={input} value={input} className="font-mono text-xs">
                            {input}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field label={t("Batch size")}>
                    <Input
                      type="number"
                      min={1}
                      value={selected.batchSize}
                      onChange={(event) => updateStage(selected.key, { batchSize: event.target.value })}
                      className="h-8 text-xs"
                    />
                  </Field>
                </div>
                <Field label={t("Depends on")}>
                  <Input
                    value={selected.dependsOn}
                    onChange={(event) => updateStage(selected.key, { dependsOn: event.target.value })}
                    className="h-8 font-mono text-xs"
                    placeholder="discovery"
                  />
                </Field>
                <Field label={t("Params JSON")}>
                  <Textarea
                    value={selected.params}
                    onChange={(event) => updateStage(selected.key, { params: event.target.value })}
                    rows={5}
                    className="font-mono text-xs"
                    placeholder={'{\n  "severity": ["low", "medium", "high", "critical"]\n}'}
                  />
                  {paramsError ? <p className="text-[10px] text-destructive">{paramsError}</p> : null}
                  {selected.engine === "nuclei" ? (
                    <p className="text-[10px] text-muted-foreground">
                      {t(
                        "nuclei: set dast for fuzzing templates, headless for browser templates, and template_urls for online POCs.",
                      )}
                    </p>
                  ) : null}
                  {selected.engine === "katana" ? (
                    <p className="text-[10px] text-muted-foreground">
                      {t(
                        "Katana: JS/XHR extraction is on by default; set headless for SPA rendering and form_extraction for forms.",
                      )}
                    </p>
                  ) : null}
                  {selected.engine === "rad" ? (
                    <p className="text-[10px] text-muted-foreground">
                      {t(
                        "rad: Chromium executes JavaScript and follows rendered links; max_urls and exclude_static are enforced by the node before results are stored.",
                      )}
                    </p>
                  ) : null}
                  {selected.engine === "ffuf" ? (
                    <p className="text-[10px] text-muted-foreground">
                      {t(
                        "ffuf: auto-calibrate is on by default; set recursion and recursion_depth to crawl deeper. Use wordlist_profile=balanced for the pinned 20k pack.",
                      )}
                    </p>
                  ) : null}
                </Field>
                {selected.engine === "ffuf" || selected.engine === "dnsx" ? (
                  <Field label={t("Wordlist")}>
                    <Select
                      value={wordlistContentID ? String(wordlistContentID) : "default"}
                      onValueChange={(value) =>
                        updateParam("wordlist_content_id", value === "default" ? undefined : Number(value))
                      }
                    >
                      <SelectTrigger className="w-full text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="default">{t("Built-in default")}</SelectItem>
                        {wordlists.map((item) => (
                          <SelectItem key={item.id} value={String(item.id)}>
                            {item.name} · {item.filename}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <p className="text-[10px] text-muted-foreground">
                      {wordlists.length > 0
                        ? t("Uploaded wordlists are downloaded by the node before the engine starts.")
                        : t("Upload a wordlist in Content library to override the built-in dictionary.")}
                    </p>
                  </Field>
                ) : null}
                {selected.engine === "ffuf" || selected.engine === "dnsx" ? (
                  <Field label={t("Built-in wordlist profile")}>
                    <Select
                      value={wordlistProfile}
                      disabled={wordlistContentID > 0}
                      onValueChange={(value) => updateParam("wordlist_profile", value === "small" ? undefined : value)}
                    >
                      <SelectTrigger className="w-full text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="small">{t("Small · fast starter pack")}</SelectItem>
                        <SelectItem value="balanced">{t("Balanced · pinned 20k pack")}</SelectItem>
                      </SelectContent>
                    </Select>
                    <p className="text-[10px] text-muted-foreground">
                      {wordlistContentID > 0
                        ? t("The uploaded wordlist takes precedence over the built-in profile.")
                        : t(
                            "Balanced uses a commit-pinned SecLists pack baked into the scan image; it is slower but much broader.",
                          )}
                    </p>
                  </Field>
                ) : null}
                {selected.engine === "nuclei" ? (
                  <Field label={t("Uploaded templates")}>
                    {nucleiTemplates.length === 0 ? (
                      <p className="rounded-md border border-dashed p-2 text-[11px] text-muted-foreground">
                        {t("No nuclei templates uploaded yet. Add one in Content library.")}
                      </p>
                    ) : (
                      <div className="max-h-40 overflow-auto rounded-md border p-2">
                        {nucleiTemplates.map((item) => {
                          const checked = templateContentIDs.includes(item.id);
                          return (
                            <div
                              key={item.id}
                              className="flex cursor-pointer items-center gap-2 rounded px-1 py-1 text-xs hover:bg-muted/60"
                            >
                              <Checkbox
                                id={`nuclei-content-${item.id}`}
                                checked={checked}
                                onCheckedChange={(value) => {
                                  const next =
                                    value === true
                                      ? [...new Set([...templateContentIDs, item.id])]
                                      : templateContentIDs.filter((id) => id !== item.id);
                                  updateParam("template_content_ids", next.length > 0 ? next : undefined);
                                }}
                              />
                              <label htmlFor={`nuclei-content-${item.id}`} className="min-w-0 flex-1 truncate">
                                {item.name}
                              </label>
                              <span className="max-w-[40%] truncate font-mono text-[10px] text-muted-foreground">
                                {item.filename}
                              </span>
                            </div>
                          );
                        })}
                      </div>
                    )}
                    <p className="text-[10px] text-muted-foreground">
                      {t("Selected templates run in addition to any template paths or online URLs in Params JSON.")}
                    </p>
                  </Field>
                ) : null}
              </div>
            ) : (
              <div className="rounded-lg border border-dashed p-4 text-center text-muted-foreground text-xs">
                {t("Select a stage to edit its fields.")}
              </div>
            )}

            <datalist id="scan-engine-names">
              {engineOptions.map((engine) => (
                <option key={engine} value={engine} />
              ))}
            </datalist>

            <details className="rounded-lg border bg-muted/20 p-2">
              <summary className="flex cursor-pointer items-center gap-1.5 font-medium text-xs">
                <FileCode2Icon className="size-3.5" /> {t("Definition preview")}
              </summary>
              <div className="mt-2 space-y-2">
                <Button variant="outline" size="sm" className="h-7 px-2 text-xs" onClick={() => void copyDefinition()}>
                  {copied ? <CheckIcon className="size-3.5" /> : <CopyIcon className="size-3.5" />} {t("Copy JSON")}
                </Button>
                <pre className="max-h-48 overflow-auto rounded-md bg-background/60 p-2 font-mono text-[10px]">
                  {JSON.stringify(preview, null, 2)}
                </pre>
              </div>
            </details>
          </aside>
        </div>

        <DialogFooter className="border-t px-5 py-3">
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={busy}>
            {busy ? t("Saving…") : submitLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Field({ label, className, children }: { label: string; className?: string; children: React.ReactNode }) {
  return (
    <div className={cn("grid gap-1", className)}>
      <span className="text-[9px] text-muted-foreground uppercase tracking-wide">{label}</span>
      {children}
    </div>
  );
}

function DigestBadge({ digest }: { digest: string }) {
  const pinned = PINNED_DIGEST.test(digest);
  return (
    <div className="flex items-center gap-1.5">
      {pinned ? (
        <ShieldCheckIcon className="size-3 text-emerald-500" />
      ) : (
        <CircleAlertIcon className="size-3 text-amber-500" />
      )}
      <span
        className={cn("max-w-[180px] truncate font-mono text-[10px]", !pinned && "text-amber-600 dark:text-amber-400")}
        title={pinned ? t("Pinned by sha256") : t("Unpinned local development image")}
      >
        {digest || "—"}
      </span>
    </div>
  );
}

function definitionOf(profile: ScanProfile | undefined): ProfileDefinition {
  if (!profile) return { version: 1, stages: [] };
  const raw = profile.definition as Partial<ProfileDefinition> | undefined;
  const stages = Array.isArray(raw?.stages) ? raw.stages : [];
  return { version: Number(raw?.version) || 1, stages };
}

// stageWaves groups stages by dependency depth so the card view reads as a DAG
// instead of a flat list. Missing or unknown dependencies fall back to wave 0.
function stageWaves(stages: StageDefinition[]): StageDefinition[][] {
  const byID = new Map(stages.map((stage) => [stage.id, stage]));
  const depth = new Map<string, number>();
  const resolve = (id: string, visiting: Set<string>): number => {
    const cached = depth.get(id);
    if (cached != null) return cached;
    if (visiting.has(id)) return 0;
    const stage = byID.get(id);
    if (!stage) return 0;
    visiting.add(id);
    const deps = stage.depends_on ?? [];
    const level = deps.length === 0 ? 0 : 1 + Math.max(...deps.map((dep) => resolve(dep, visiting)));
    visiting.delete(id);
    depth.set(id, level);
    return level;
  };
  for (const stage of stages) resolve(stage.id, new Set());
  const max = Math.max(0, ...depth.values());
  const waves: StageDefinition[][] = Array.from({ length: max + 1 }, () => []);
  for (const stage of stages) waves[depth.get(stage.id) ?? 0].push(stage);
  return waves;
}

function defaultStages(): StageDefinition[] {
  return [
    { id: "discovery", stage: "discovery", engine: "subfinder", input: "root_domain", batch_size: 1 },
    {
      id: "websites",
      stage: "websites",
      engine: "httpx",
      input: "subdomain",
      batch_size: 100,
      depends_on: ["discovery"],
    },
    {
      id: "vulnerability",
      stage: "vulnerability",
      engine: "nuclei",
      input: "http_url",
      batch_size: 50,
      depends_on: ["websites"],
      params: { severity: ["low", "medium", "high", "critical"] },
    },
  ];
}

function toEditableStage(
  stage: Omit<StageDefinition, "depends_on" | "params"> & {
    depends_on?: readonly string[];
    params?: Readonly<Record<string, unknown>>;
  },
): EditableStage {
  return {
    key: newStageKey(),
    id: stage.id,
    stage: stage.stage,
    engine: stage.engine,
    input: stage.input,
    batchSize: String(stage.batch_size ?? 1),
    dependsOn: (stage.depends_on ?? []).join(", "),
    params: stage.params && Object.keys(stage.params).length > 0 ? JSON.stringify(stage.params, null, 2) : "",
  };
}

function buildDefinition(stages: EditableStage[]): ProfileDefinition {
  const ids = new Set<string>();
  const out: StageDefinition[] = stages.map((stage, index) => {
    const id = stage.id.trim();
    const stageName = stage.stage.trim();
    const engine = stage.engine.trim();
    if (!id) throw new Error(t("Stage {index}: ID is required", { index: index + 1 }));
    if (ids.has(id)) throw new Error(t("Stage {index}: duplicate ID {id}", { index: index + 1, id }));
    ids.add(id);
    if (!stageName) throw new Error(t("Stage {index}: name is required", { index: index + 1 }));
    if (!engine) throw new Error(t("Stage {index}: engine is required", { index: index + 1 }));
    const batchSize = Number(stage.batchSize) || 1;
    const dependsOn = stage.dependsOn
      .split(",")
      .map((value) => value.trim())
      .filter(Boolean);
    let params: Record<string, unknown> | undefined;
    if (stage.params.trim()) {
      try {
        params = JSON.parse(stage.params) as Record<string, unknown>;
      } catch {
        throw new Error(t("Stage {index}: params must be valid JSON", { index: index + 1 }));
      }
    }
    return {
      id,
      stage: stageName,
      engine,
      input: stage.input,
      batch_size: batchSize,
      ...(dependsOn.length > 0 ? { depends_on: dependsOn } : {}),
      ...(params && Object.keys(params).length > 0 ? { params } : {}),
    };
  });
  return { version: 1, stages: out };
}

function toYaml(value: unknown, indent = 0): string {
  const pad = " ".repeat(indent);
  if (value === null || value === undefined) return "null";
  if (typeof value !== "object") return JSON.stringify(value);
  if (Array.isArray(value)) {
    if (value.length === 0) return "[]";
    return value
      .map((item) => {
        if (item && typeof item === "object" && !Array.isArray(item)) {
          const body = toYaml(item, indent + 2);
          return `${pad}- ${body.trimStart()}`;
        }
        return `${pad}- ${toYaml(item, indent + 2)}`;
      })
      .join("\n");
  }
  const entries = Object.entries(value as Record<string, unknown>);
  if (entries.length === 0) return "{}";
  return entries
    .map(([key, item]) => {
      if (item && typeof item === "object") {
        return `${pad}${key}:\n${toYaml(item, indent + 2)}`;
      }
      return `${pad}${key}: ${toYaml(item, indent + 2)}`;
    })
    .join("\n");
}
