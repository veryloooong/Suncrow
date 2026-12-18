"use client";

import * as React from "react";

import {
  ActivityIcon,
  ArrowLeftIcon,
  BadgeCheckIcon,
  CheckIcon,
  ChevronRightIcon,
  CircleAlertIcon,
  ClockIcon,
  ContainerIcon,
  CopyIcon,
  DownloadIcon,
  EyeIcon,
  InfoIcon,
  PlusIcon,
  ServerCogIcon,
  ShieldAlertIcon,
  TerminalIcon,
  Trash2Icon,
  WaypointsIcon,
  WifiOffIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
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
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { updateQuery } from "@/lib/navigation";
import type {
  Company,
  ProxyAccessAuditItem,
  ProxyAuditEvent,
  ProxyEnrollmentCommand,
  ProxyNode,
  ProxyNodeSummary,
} from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

type ActionKind = "reject" | "drain" | "revoke";

const NODE_TABS = ["nodes", "audit"] as const;
const NODE_STATUSES = ["all", "pending", "approved", "online", "draining", "offline", "revoked"] as const;
const NODE_MODES = ["all", "worker", "tunnel"] as const;
const NODE_CHANNELS = ["all", "modern", "legacy"] as const;
const AUDIT_DECISIONS = ["all", "allow", "deny"] as const;
const AUDIT_KINDS = ["all", "connect", "dns", "handshake"] as const;
const AUDIT_RANGES = ["1h", "24h", "7d"] as const;

const CAPABILITY_LABELS: Record<string, string> = {
  exec: "Runs task commands",
  taskfs: "TaskFS",
  egress: "Worker egress",
  proxy: "TCP egress",
  connect: "HTTP CONNECT",
  pivot: "Pivot chain",
};

const ROLE_OPTIONS = [
  {
    value: "worker" as const,
    title: "Execution node",
    description: "Runs task containers on Linux. Requires Docker Engine 24+.",
    icon: ContainerIcon,
  },
  {
    value: "tunnel" as const,
    title: "Egress node",
    description: "Provides a controlled outbound path. Windows Server 2016+ only needs one exe.",
    icon: WaypointsIcon,
  },
] as const;

function defaultProxyNodeName(mode: "worker" | "tunnel") {
  const now = new Date();
  const pad = (value: number) => String(value).padStart(2, "0");
  const stamp = `${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
  return `${mode === "worker" ? "worker" : "egress"}-${stamp}`;
}

const EMPTY_SUMMARY: ProxyNodeSummary = {
  nodes: { online: 0, total: 0, pending: 0, offline: 0, draining: 0 },
  cert_expiring: 0,
  active_proxy_streams: 0,
  coverage: { covered: 0, gaps: 0, overreach: 0, unverified: 0 },
};

export default function ProxyNodesPage() {
  const [nodes, setNodes] = React.useState<ProxyNode[]>([]);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [summary, setSummary] = React.useState<ProxyNodeSummary>(EMPTY_SUMMARY);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [queryInput, setQueryInput, query] = useDebouncedQueryParam("q");
  const [companyId, setCompanyId] = useQueryState("company", "all");
  const [status, setStatus] = useQueryState("status", "all", NODE_STATUSES);
  const [mode, setMode] = useQueryState("mode", "all", NODE_MODES);
  const [channel, setChannel] = useQueryState("channel", "all", NODE_CHANNELS);
  const [tab, setTab] = useQueryState("tab", "nodes", NODE_TABS);
  const [detailId, setDetailId] = useQueryState("node", "");
  const [createOpen, setCreateOpen] = React.useState(false);
  const [enrollNode, setEnrollNode] = React.useState<ProxyNode | null>(null);
  const [action, setAction] = React.useState<{ nodes: ProxyNode[]; kind: ActionKind } | null>(null);
  const [selected, setSelected] = React.useState<Set<string>>(() => new Set());
  const loadSeq = React.useRef(0);

  const load = React.useCallback(
    async (quiet = false) => {
      const seq = ++loadSeq.current;
      if (!quiet) setRefreshing(true);
      try {
        const parsedCompany = Number(companyId);
        const cid =
          companyId !== "all" && Number.isSafeInteger(parsedCompany) && parsedCompany > 0 ? parsedCompany : undefined;
        const [nodeResp, summaryResp, companyResp] = await Promise.all([
          api.proxyNodes({
            company_id: cid,
            q: query.trim() || undefined,
            status: status === "all" ? undefined : status,
            mode: mode === "all" ? undefined : mode,
            channel: channel === "all" ? undefined : channel,
          }),
          api.proxySummary(cid),
          api.companies(),
        ]);
        if (seq !== loadSeq.current) return;
        const nextNodes = nodeResp.items ?? [];
        const nodeIDs = new Set(nextNodes.map((node) => node.id));
        setNodes(nextNodes);
        setSelected((current) => {
          const next = new Set([...current].filter((id) => nodeIDs.has(id)));
          return next.size === current.size ? current : next;
        });
        setSummary(summaryResp);
        setCompanies(companyResp ?? []);
      } catch (err) {
        if (seq !== loadSeq.current) return;
        toast.error(t("Failed to load proxy nodes: {error}", { error: (err as Error).message }));
      } finally {
        if (seq === loadSeq.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [companyId, query, status, mode, channel],
  );

  const refreshNodes = React.useCallback(() => load(true), [load]);

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void load(true);
    }, 10_000);
    return () => window.clearInterval(timer);
  }, [load]);

  const filterKey = `${companyId}:${query}:${status}:${mode}:${channel}`;
  const previousFilterKey = React.useRef(filterKey);
  React.useEffect(() => {
    if (previousFilterKey.current === filterKey) return;
    previousFilterKey.current = filterKey;
    setSelected(new Set());
  }, [filterKey]);

  const selectedNodes = React.useMemo(() => nodes.filter((node) => selected.has(node.id)), [nodes, selected]);
  const allSelected = nodes.length > 0 && nodes.every((node) => selected.has(node.id));
  const someSelected = nodes.some((node) => selected.has(node.id));
  let pageSelection: boolean | "indeterminate" = false;
  if (allSelected) pageSelection = true;
  else if (someSelected) pageSelection = "indeterminate";

  const act = async (fn: () => Promise<unknown>, message: string) => {
    try {
      await fn();
      toast.success(message);
      setAction(null);
      await load(true);
      return true;
    } catch (err) {
      toast.error((err as Error).message);
      return false;
    }
  };

  const toggleSelected = (id: string, checked: boolean) => {
    setSelected((current) => {
      const next = new Set(current);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const toggleSelectedPage = (checked: boolean) => {
    setSelected((current) => {
      const next = new Set(current);
      for (const node of nodes) {
        if (checked) next.add(node.id);
        else next.delete(node.id);
      }
      return next;
    });
  };

  const approveSelected = async () => {
    const targets = selectedNodes.filter((node) => node.status === "pending" && node.enrolled_at);
    if (targets.length === 0) return;
    if (
      await act(async () => {
        for (const node of targets) await api.proxyApproveNode(node.id);
      }, t("Proxy node approved"))
    ) {
      setSelected(new Set());
    }
  };

  const pending = summary.nodes.pending;
  let nodeContent: React.ReactNode;
  if (loading) {
    nodeContent = (
      <div className="space-y-2 p-4">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    );
  } else if (nodes.length === 0) {
    nodeContent = (
      <div className="flex flex-col items-center gap-3 px-4 py-14 text-center">
        <ServerCogIcon className="size-10 text-muted-foreground/50" />
        <div>
          <p className="font-medium">{t("No proxy nodes yet")}</p>
          <p className="mt-1 text-muted-foreground text-sm">
            {t("Create a node, install the agent, then approve it here.")}
          </p>
        </div>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <PlusIcon className="size-4" /> {t("Connect agent")}
        </Button>
      </div>
    );
  } else {
    nodeContent = (
      <Table containerClassName="h-full overflow-auto overscroll-contain">
        <TableHeader className="sticky top-0 z-10 bg-card">
          <TableRow>
            <TableHead className="w-10 pr-2">
              <Checkbox
                checked={pageSelection}
                onCheckedChange={(checked) => toggleSelectedPage(checked === true)}
                aria-label={t("Select all on this page")}
              />
            </TableHead>
            <TableHead>{t("Company")}</TableHead>
            <TableHead>{t("Name")}</TableHead>
            <TableHead>{t("Role and capabilities")}</TableHead>
            <TableHead>{t("Status")}</TableHead>
            <TableHead>{t("Platform")}</TableHead>
            <TableHead>{t("Capacity")}</TableHead>
            <TableHead>{t("Heartbeat")}</TableHead>
            <TableHead>{t("Certificate")}</TableHead>
            <TableHead className="w-44 text-right">{t("Actions")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {nodes.map((node) => (
            <TableRow
              key={node.id}
              data-state={selected.has(node.id) ? "selected" : undefined}
              className="cursor-pointer"
              onClick={() => setDetailId(node.id)}
            >
              <TableCell className="pr-2" onClick={(event) => event.stopPropagation()}>
                <Checkbox
                  checked={selected.has(node.id)}
                  onCheckedChange={(checked) => toggleSelected(node.id, checked === true)}
                  aria-label={node.name}
                />
              </TableCell>
              <TableCell>{node.company_name}</TableCell>
              <TableCell>
                <div className="font-medium">{node.name}</div>
                <div className="mt-0.5 flex flex-wrap gap-1">
                  {Object.entries(node.labels ?? {}).map(([k, v]) => (
                    <Badge key={k} variant="outline" className="px-1 py-0 text-[10px]">
                      {k}={v}
                    </Badge>
                  ))}
                </div>
              </TableCell>
              <TableCell>
                <NodeRole node={node} />
                <div className="mt-1 text-[10px] text-muted-foreground">
                  {node.build_channel === "legacy" ? t("Compatibility") : t("Standard")}
                </div>
              </TableCell>
              <TableCell>
                <NodeStatusBadge node={node} />
              </TableCell>
              <TableCell>
                <div className="text-xs">{node.platform || "—"}</div>
                <div className="text-[10px] text-muted-foreground">{node.version || "—"}</div>
              </TableCell>
              <TableCell className="tabular-nums">
                {node.capacity}
                {node.execution_mode === "tunnel" ? " streams" : " tasks"}
              </TableCell>
              <TableCell className="text-xs">{formatAgo(node.last_seen_at)}</TableCell>
              <TableCell className="text-xs">{formatCert(node.cert_not_after)}</TableCell>
              <TableCell className="text-right" onClick={(e) => e.stopPropagation()}>
                <NodeActions
                  node={node}
                  onOpen={() => setDetailId(node.id)}
                  onAction={(value) => setAction({ nodes: [value.node], kind: value.kind })}
                  onEnroll={setEnrollNode}
                  onApprove={() =>
                    void act(async () => {
                      await api.proxyApproveNode(node.id);
                    }, t("Proxy node approved"))
                  }
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    );
  }
  const kpis = [
    {
      label: t("Online"),
      value: `${summary.nodes.online}/${summary.nodes.total}`,
      detail: t("{count} pending approval", { count: pending }),
      icon: <ActivityIcon className="size-4" />,
    },
    {
      label: t("Pending approval"),
      value: String(pending),
      detail: t("Approve before the node can serve tasks"),
      icon: <BadgeCheckIcon className="size-4" />,
    },
    {
      label: t("Certificate <30d"),
      value: String(summary.cert_expiring),
      detail: t("Rotate before expiry"),
      icon: <ClockIcon className="size-4" />,
    },
    {
      label: t("Offline"),
      value: String(summary.nodes.offline),
      detail: t("Heartbeat older than 15s"),
      icon: <WifiOffIcon className="size-4" />,
    },
    {
      label: t("Unverified scope"),
      value: String(summary.coverage.unverified),
      detail: t("Authorization registered; reachability probe pending"),
      icon: <ShieldAlertIcon className="size-4" />,
    },
  ];

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader
        className="mb-4 shrink-0"
        title={t("Proxy nodes")}
        description={t(
          "Manage outbound agents deployed inside target company networks. Execution nodes run tasks; egress nodes forward TCP streams and never execute commands.",
        )}
        actions={
          <>
            <RefreshButton busy={refreshing} onClick={() => void load()} />
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <PlusIcon className="size-4" /> {t("Connect agent")}
            </Button>
          </>
        }
      />

      {pending > 0 && (
        <div className="mb-4 flex shrink-0 items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-sm">
          <CircleAlertIcon className="size-4 text-amber-600" />
          <span>{t("{count} node(s) are waiting for approval.", { count: pending })}</span>
          <Button variant="link" size="sm" className="h-auto px-0 text-amber-700" onClick={() => setStatus("pending")}>
            {t("Review now")}
          </Button>
        </div>
      )}

      <div className="mb-4 grid shrink-0 gap-3 sm:grid-cols-2 lg:grid-cols-5">
        {kpis.map((kpi) => (
          <Card key={kpi.label}>
            <CardContent className="flex items-start justify-between gap-3 p-4">
              <div>
                <p className="text-muted-foreground text-xs">{kpi.label}</p>
                <p className="mt-1 font-semibold text-2xl tabular-nums">{kpi.value}</p>
                <p className="mt-1 text-[11px] text-muted-foreground">{kpi.detail}</p>
              </div>
              <span className="rounded-md bg-muted p-1.5 text-muted-foreground">{kpi.icon}</span>
            </CardContent>
          </Card>
        ))}
      </div>

      <Tabs value={tab} onValueChange={setTab} className="flex min-h-0 flex-1 flex-col gap-3">
        <TabsList className="shrink-0 self-start">
          <TabsTrigger value="nodes">{t("Nodes")}</TabsTrigger>
          <TabsTrigger value="audit">{t("Access audit")}</TabsTrigger>
        </TabsList>
        <TabsContent value="nodes" className="mt-0 flex min-h-0 flex-1 flex-col">
          <Card className="flex min-h-0 flex-1 flex-col gap-0 overflow-hidden py-0">
            <CardHeader className="shrink-0 gap-3 border-b">
              <CardTitle className="text-base">{t("Nodes")}</CardTitle>
              <div className="flex flex-wrap items-center gap-2">
                <Input
                  value={queryInput}
                  onChange={(e) => setQueryInput(e.target.value)}
                  placeholder={t("Search name, company, or label")}
                  className="h-8 w-64"
                />
                <FilterSelect
                  value={companyId}
                  onChange={setCompanyId}
                  placeholder={t("Company")}
                  options={[
                    ["all", t("All companies")],
                    ...companies.map((c) => [String(c.id), c.name] as [string, string]),
                  ]}
                />
                <FilterSelect
                  value={status}
                  onChange={setStatus}
                  placeholder={t("Status")}
                  options={[
                    ["all", t("All statuses")],
                    ["pending", t("Pending")],
                    ["approved", t("Approved")],
                    ["online", t("Online")],
                    ["draining", t("Draining")],
                    ["offline", t("Offline")],
                    ["revoked", t("Revoked")],
                  ]}
                />
                <FilterSelect
                  value={mode}
                  onChange={setMode}
                  placeholder={t("Node role")}
                  options={[
                    ["all", t("All types")],
                    ["worker", t("Execution node")],
                    ["tunnel", t("Egress node")],
                  ]}
                />
                <FilterSelect
                  value={channel}
                  onChange={setChannel}
                  placeholder={t("Install channel")}
                  options={[
                    ["all", t("All channels")],
                    ["modern", t("Standard")],
                    ["legacy", t("Compatibility")],
                  ]}
                />
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setQueryInput("");
                    updateQuery({ q: null, company: null, status: null, mode: null, channel: null }, "replace");
                  }}
                >
                  {t("Clear filters")}
                </Button>
              </div>
              {selected.size > 0 ? (
                <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/35 px-3 py-2">
                  <span className="mr-auto font-medium text-xs">{t("{count} selected", { count: selected.size })}</span>
                  <Button
                    size="sm"
                    className="h-7 px-2 text-xs"
                    disabled={!selectedNodes.some((node) => node.status === "pending" && node.enrolled_at)}
                    onClick={() => void approveSelected()}
                  >
                    {t("Approve")}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    disabled={!selectedNodes.some((node) => node.status === "online" || node.status === "approved")}
                    onClick={() =>
                      setAction({
                        nodes: selectedNodes.filter((node) => node.status === "online" || node.status === "approved"),
                        kind: "drain",
                      })
                    }
                  >
                    {t("Drain")}
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-destructive text-xs"
                    disabled={!selectedNodes.some((node) => node.status !== "revoked")}
                    onClick={() =>
                      setAction({
                        nodes: selectedNodes.filter((node) => node.status !== "revoked"),
                        kind: "revoke",
                      })
                    }
                  >
                    {t("Revoke")}
                  </Button>
                  <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setSelected(new Set())}>
                    {t("Clear selection")}
                  </Button>
                </div>
              ) : null}
            </CardHeader>
            <CardContent className="min-h-0 flex-1 p-0">{nodeContent}</CardContent>
          </Card>
        </TabsContent>
        <TabsContent value="audit" className="mt-0 flex min-h-0 flex-1 flex-col">
          <AccessAuditPanel companies={companies} />
        </TabsContent>
      </Tabs>

      <CreateNodeDialog
        open={createOpen}
        companies={companies}
        defaultCompanyId={companyId !== "all" && Number.isFinite(Number(companyId)) ? Number(companyId) : undefined}
        onOpenChange={setCreateOpen}
        onCreated={async (node) => {
          setCreateOpen(false);
          setEnrollNode(node);
          await load(true);
        }}
      />

      <ReasonDialog
        action={action}
        onClose={() => setAction(null)}
        onSubmit={(reason) => {
          if (!action) return;
          const { nodes: targets, kind } = action;
          let message = t("Proxy node revoked");
          if (kind === "reject") message = t("Proxy node rejected");
          else if (kind === "drain") message = t("Proxy node is draining");
          void act(async () => {
            for (const node of targets) {
              if (kind === "reject") await api.proxyRejectNode(node.id, reason);
              else if (kind === "drain") await api.proxyDrainNode(node.id, reason);
              else await api.proxyRevokeNode(node.id, reason);
            }
          }, message).then((success) => {
            if (success) setSelected(new Set());
          });
        }}
      />

      <NodeDetailSheet
        nodeId={detailId || null}
        onOpenChange={(open) => !open && setDetailId("")}
        onChanged={() => load(true)}
        onEnroll={(node) => {
          setDetailId("");
          setEnrollNode(node);
        }}
        onAction={(node, kind) => {
          setDetailId("");
          setAction({ nodes: [node], kind });
        }}
      />

      <EnrollmentDialog
        node={enrollNode}
        onOpenChange={(open) => !open && setEnrollNode(null)}
        onOpenNode={(node) => {
          setEnrollNode(null);
          setDetailId(node.id);
        }}
        onRefresh={refreshNodes}
      />
    </div>
  );
}

function FilterSelect({
  value,
  onChange,
  placeholder,
  options,
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  options: [string, string][];
}) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="h-8 w-40">
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {options.map(([key, label]) => (
          <SelectItem key={key} value={key}>
            {label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function NodeStatusBadge({ node }: { node: ProxyNode }) {
  const tones: Record<ProxyNode["status"], string> = {
    online: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700",
    pending: "border-amber-500/30 bg-amber-500/10 text-amber-700",
    draining: "border-amber-500/30 bg-amber-500/10 text-amber-700",
    revoked: "border-destructive/30 bg-destructive/10 text-destructive",
    approved: "border-muted-foreground/30 bg-muted text-muted-foreground",
    offline: "border-muted-foreground/30 bg-muted text-muted-foreground",
  };
  const tone = tones[node.status];
  const label = node.status === "pending" && !node.enrolled_at ? t("Pending enrollment") : nodeStatusLabel(node.status);
  return (
    <div className="flex flex-col items-start gap-1">
      <Badge variant="outline" className={cn("capitalize", tone)}>
        {label}
      </Badge>
      {node.desired_state !== "active" && (
        <span className="text-[10px] text-muted-foreground">
          {node.desired_state === "draining" ? t("Draining") : t("Revoked")}
        </span>
      )}
    </div>
  );
}

function NodeRole({ node }: { node: ProxyNode }) {
  const isWorker = node.execution_mode === "worker";
  const Icon = isWorker ? ContainerIcon : WaypointsIcon;
  let capabilities = node.capabilities;
  if (capabilities.length === 0) {
    capabilities = isWorker ? ["exec", "taskfs", "egress"] : ["proxy", "connect"];
  }

  return (
    <div className="flex flex-col gap-1">
      <span className="inline-flex items-center gap-1.5 font-medium text-sm">
        <Icon className="size-3.5 text-muted-foreground" />
        {isWorker ? t("Execution node") : t("Egress node")}
      </span>
      <div className="flex flex-wrap gap-1">
        {capabilities.slice(0, 4).map((capability) => (
          <Badge key={capability} variant="secondary" className="px-1.5 py-0 font-normal text-[10px]">
            {t(CAPABILITY_LABELS[capability] ?? capability)}
          </Badge>
        ))}
      </div>
      <span className="text-[10px] text-muted-foreground">
        {isWorker ? t("Executes tasks") : t("Forwards streams only")}
      </span>
    </div>
  );
}

function nodeStatusLabel(status: ProxyNode["status"]): string {
  switch (status) {
    case "pending":
      return t("Pending approval");
    case "approved":
      return t("Approved");
    case "online":
      return t("Online");
    case "draining":
      return t("Draining");
    case "offline":
      return t("Offline");
    case "revoked":
      return t("Revoked");
  }
}

function NodeActions({
  node,
  onOpen,
  onAction,
  onEnroll,
  onApprove,
}: {
  node: ProxyNode;
  onOpen: () => void;
  onAction: (value: { node: ProxyNode; kind: ActionKind }) => void;
  onEnroll: (node: ProxyNode) => void;
  onApprove: () => void;
}) {
  const openButton = (
    <Button variant="ghost" size="icon" className="size-7" title={t("Open node")} onClick={onOpen}>
      <EyeIcon className="size-3.5" />
    </Button>
  );
  const installButton = (
    <Button variant="ghost" size="icon" className="size-7" title={t("Install command")} onClick={() => onEnroll(node)}>
      <TerminalIcon className="size-3.5" />
    </Button>
  );

  if (node.status === "pending") {
    return (
      <div className="flex items-center justify-end gap-1">
        {openButton}
        {node.enrolled_at ? (
          <>
            <Button size="sm" className="h-7 px-2 text-xs" onClick={onApprove}>
              {t("Approve")}
            </Button>
            {installButton}
          </>
        ) : (
          <Button size="sm" className="h-7 px-2 text-xs" onClick={() => onEnroll(node)}>
            {t("Install command")}
          </Button>
        )}
        <Button
          variant="ghost"
          size="icon"
          className="size-7 text-destructive"
          title={t("Reject")}
          onClick={() => onAction({ node, kind: "reject" })}
        >
          <XIcon className="size-3.5" />
        </Button>
      </div>
    );
  }
  if (node.status === "online" || node.status === "approved" || node.status === "offline") {
    return (
      <div className="flex items-center justify-end gap-1">
        {openButton}
        {installButton}
        {node.status !== "offline" && (
          <Button
            variant="outline"
            size="sm"
            className="h-7 px-2 text-xs"
            onClick={() => onAction({ node, kind: "drain" })}
          >
            {t("Drain")}
          </Button>
        )}
        <Button
          variant="ghost"
          size="sm"
          className="h-7 px-2 text-destructive text-xs"
          onClick={() => onAction({ node, kind: "revoke" })}
        >
          {t("Revoke")}
        </Button>
      </div>
    );
  }
  if (node.status === "draining") {
    return (
      <div className="flex items-center justify-end gap-1">
        {openButton}
        {installButton}
        <Button
          variant="ghost"
          size="sm"
          className="h-7 px-2 text-destructive text-xs"
          onClick={() => onAction({ node, kind: "revoke" })}
        >
          {t("Revoke")}
        </Button>
      </div>
    );
  }
  return <div className="flex items-center justify-end gap-1">{openButton}</div>;
}

function CreateNodeDialog({
  open,
  companies,
  defaultCompanyId,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  companies: Company[];
  defaultCompanyId?: number;
  onOpenChange: (open: boolean) => void;
  onCreated: (node: ProxyNode) => Promise<void>;
}) {
  const [name, setName] = React.useState("");
  const [nameEdited, setNameEdited] = React.useState(false);
  const [company, setCompany] = React.useState("");
  const [mode, setMode] = React.useState<"worker" | "tunnel">("tunnel");
  const [capacity, setCapacity] = React.useState("1");
  const [labels, setLabels] = React.useState("network=office");
  const [advancedOpen, setAdvancedOpen] = React.useState(false);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    if (!open) return;
    setMode("tunnel");
    setName(defaultProxyNodeName("tunnel"));
    setNameEdited(false);
    setCapacity("1");
    setLabels("network=office");
    setAdvancedOpen(false);
    setSaving(false);
    setCompany("");
  }, [open]);

  React.useEffect(() => {
    if (!open || company || !companies[0]) return;
    if (defaultCompanyId && companies.some((item) => item.id === defaultCompanyId)) {
      setCompany(String(defaultCompanyId));
    } else {
      setCompany(String(companies[0].id));
    }
  }, [open, company, companies, defaultCompanyId]);

  const activeRole = mode === "worker" ? ROLE_OPTIONS[0] : ROLE_OPTIONS[1];
  const nameValid = name.trim().length >= 3;

  async function submit() {
    if (!company) {
      toast.error(t("Select a company first"));
      return;
    }
    if (!nameValid) {
      return;
    }
    setSaving(true);
    try {
      const node = await api.proxyCreateNode({
        name: name.trim(),
        company_id: Number(company),
        execution_mode: mode,
        build_channel: "modern",
        capacity: Number(capacity) || 1,
        labels: parseLabels(labels),
      });
      toast.success(t("Proxy node created"));
      setName("");
      await onCreated(node);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <TerminalIcon className="size-4" />
            {t("Connect agent")}
          </DialogTitle>
          <DialogDescription>
            {t("Create a node and get one outbound command to run on the target host.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 py-1">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-2">
              <Label>{t("Company")}</Label>
              <Select value={company} onValueChange={setCompany}>
                <SelectTrigger>
                  <SelectValue placeholder={t("Select a company")} />
                </SelectTrigger>
                <SelectContent>
                  {companies.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="proxy-name">{t("Name")}</Label>
              <Input
                id="proxy-name"
                value={name}
                onChange={(e) => {
                  setName(e.target.value);
                  setNameEdited(true);
                }}
                placeholder={defaultProxyNodeName(mode)}
              />
            </div>
          </div>
          <div className="grid gap-2">
            <div className="flex items-center justify-between gap-2">
              <Label>{t("Node role")}</Label>
              <span className="text-[11px] text-muted-foreground">{t("Fixed after creation")}</span>
            </div>
            <div role="radiogroup" aria-label={t("Node role")} className="grid grid-cols-2 gap-2">
              {ROLE_OPTIONS.map((option) => {
                const Icon = option.icon;
                const selected = mode === option.value;
                return (
                  <label
                    key={option.value}
                    className={cn(
                      "flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2.5 text-left text-sm transition-colors focus-within:ring-2 focus-within:ring-ring",
                      selected
                        ? "border-primary bg-primary/5 ring-1 ring-primary"
                        : "hover:border-muted-foreground/40 hover:bg-muted/30",
                    )}
                  >
                    <input
                      type="radio"
                      name="proxy-node-role"
                      value={option.value}
                      checked={selected}
                      onChange={() => {
                        setMode(option.value);
                        if (!nameEdited) setName(defaultProxyNodeName(option.value));
                      }}
                      className="sr-only"
                    />
                    <Icon className={cn("size-4 shrink-0", selected ? "text-primary" : "text-muted-foreground")} />
                    <span className="font-medium">{t(option.title)}</span>
                    {selected ? <CheckIcon className="ml-auto size-3.5 shrink-0 text-primary" /> : null}
                  </label>
                );
              })}
            </div>
            <p className="text-muted-foreground text-xs leading-relaxed">{t(activeRole.description)}</p>
          </div>
          <div className="grid gap-2">
            <button
              type="button"
              className="inline-flex w-fit items-center gap-1 text-muted-foreground text-xs transition-colors hover:text-foreground"
              onClick={() => setAdvancedOpen((value) => !value)}
              aria-expanded={advancedOpen}
            >
              <ChevronRightIcon className={cn("size-3.5 transition-transform", advancedOpen && "rotate-90")} />
              {t("Advanced options")}
            </button>
            {advancedOpen ? (
              <div className="grid gap-3 rounded-lg border bg-muted/20 p-3 sm:grid-cols-2">
                <div className="grid gap-2">
                  <Label htmlFor="proxy-capacity">{t("Capacity")}</Label>
                  <Input
                    id="proxy-capacity"
                    type="number"
                    min={1}
                    max={64}
                    value={capacity}
                    onChange={(e) => setCapacity(e.target.value)}
                  />
                  <p className="text-[11px] text-muted-foreground">
                    {mode === "tunnel" ? t("Concurrent proxy streams") : t("Concurrent tasks")}
                  </p>
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="proxy-labels">{t("Labels")}</Label>
                  <Input
                    id="proxy-labels"
                    value={labels}
                    onChange={(e) => setLabels(e.target.value)}
                    placeholder="network=office,site=hq"
                  />
                </div>
              </div>
            ) : null}
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={saving || !nameValid}>
            {saving ? t("Creating...") : t("Generate install command")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ReasonDialog({
  action,
  onClose,
  onSubmit,
}: {
  action: { nodes: ProxyNode[]; kind: ActionKind } | null;
  onClose: () => void;
  onSubmit: (reason: string) => void;
}) {
  const [reason, setReason] = React.useState("");
  const actionKey = action ? `${action.nodes.map((node) => node.id).join(",")}:${action.kind}` : "";
  React.useEffect(() => {
    if (actionKey) setReason("");
  }, [actionKey]);
  const labels: Record<ActionKind, string> = {
    reject: t("Reject node"),
    drain: t("Drain node"),
    revoke: t("Revoke node"),
  };
  return (
    <Dialog open={!!action} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{action ? labels[action.kind] : ""}</DialogTitle>
          <DialogDescription>
            {action
              ? `${
                  action.nodes.length > 1
                    ? t("{count} selected", { count: action.nodes.length })
                    : (action.nodes[0]?.name ?? "")
                } · ${t("This action is audited. The reason is shown to operators.")}`
              : ""}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-2 py-2">
          <Label htmlFor="proxy-reason">{t("Reason")}</Label>
          <Input
            id="proxy-reason"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder={t("Why is this action needed?")}
          />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("Cancel")}
          </Button>
          <Button
            variant={action?.kind === "revoke" ? "destructive" : "default"}
            onClick={() => onSubmit(reason.trim())}
            disabled={!reason.trim()}
          >
            {t("Confirm")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function NodeDetailSheet({
  nodeId,
  onOpenChange,
  onChanged,
  onEnroll,
  onAction,
}: {
  nodeId: string | null;
  onOpenChange: (open: boolean) => void;
  onChanged: () => Promise<void> | void;
  onEnroll: (node: ProxyNode) => void;
  onAction: (node: ProxyNode, kind: ActionKind) => void;
}) {
  const [node, setNode] = React.useState<ProxyNode | null>(null);
  const [audit, setAudit] = React.useState<ProxyAuditEvent[]>([]);
  const [confirmDelete, setConfirmDelete] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);
  React.useEffect(() => {
    if (!nodeId) {
      setNode(null);
      setAudit([]);
      setConfirmDelete(false);
      return;
    }
    let alive = true;
    setNode(null);
    setAudit([]);
    void api
      .proxyNode(nodeId)
      .then((resp) => {
        if (!alive) return;
        setNode(resp.node);
        setAudit(resp.audit_tail ?? []);
      })
      .catch((err) => {
        if (alive) toast.error((err as Error).message);
      });
    return () => {
      alive = false;
    };
  }, [nodeId]);

  return (
    <Sheet open={!!nodeId} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle className="flex flex-wrap items-center gap-2">
            {node?.name ?? t("Proxy node")}
            {node && <NodeStatusBadge node={node} />}
          </SheetTitle>
          <SheetDescription>
            {node
              ? `${node.company_name} · ${node.execution_mode === "worker" ? t("Execution node") : t("Egress node")} · ${node.build_channel === "legacy" ? t("Compatibility") : t("Standard")}`
              : ""}
          </SheetDescription>
        </SheetHeader>
        {!node ? (
          <div className="space-y-2 px-4">
            <Skeleton className="h-20 w-full" />
            <Skeleton className="h-40 w-full" />
          </div>
        ) : (
          <div className="space-y-5 px-4 pb-6">
            <div className="rounded-lg border p-3">
              <NodeRole node={node} />
              <p className="mt-2 flex items-start gap-1.5 text-muted-foreground text-xs">
                <InfoIcon className="mt-0.5 size-3.5 shrink-0" />
                {node.execution_mode === "worker"
                  ? t(
                      "This node runs task commands and TaskFS. Target traffic still leaves through a separate egress node.",
                    )
                  : t("This node only forwards TCP streams. It cannot run task commands or read task files.")}
              </p>
            </div>
            <div className="grid grid-cols-2 gap-3 text-sm">
              <Detail label={t("Platform")} value={`${node.platform || "—"} ${node.version || ""}`} />
              <Detail label={t("Capacity")} value={String(node.capacity)} />
              <Detail label={t("Heartbeat")} value={formatAgo(node.last_seen_at)} />
              <Detail label={t("Certificate")} value={formatCert(node.cert_not_after)} />
              <Detail label={t("Enrollment")} value={node.enrolled_at ? t("Enrolled") : t("Not enrolled")} />
              <Detail
                label={t("Labels")}
                value={
                  Object.entries(node.labels ?? {})
                    .map(([k, v]) => `${k}=${v}`)
                    .join(", ") || "—"
                }
              />
              <Detail label={t("Created")} value={formatDate(node.created_at)} />
            </div>
            {node.last_error && (
              <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm">
                <div className="font-medium text-destructive">{t("Last error")}</div>
                <p className="mt-1 whitespace-pre-wrap text-xs">{node.last_error}</p>
              </div>
            )}
            {node.status === "pending" && !node.enrolled_at && (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-sm">
                <div className="flex items-center gap-2 font-medium text-amber-700">
                  <InfoIcon className="size-4" />
                  {t("Waiting for the agent to enroll")}
                </div>
                <p className="mt-1 text-muted-foreground text-xs">
                  {t(
                    "Generate the command, run it on the target host, then approve the node after its certificate is registered.",
                  )}
                </p>
              </div>
            )}
            {node.status === "approved" && (
              <div className="rounded-lg border border-muted-foreground/20 bg-muted/40 p-3 text-sm">
                <div className="font-medium">{t("Waiting for the first heartbeat")}</div>
                <p className="mt-1 text-muted-foreground text-xs">
                  {t("The node turns online automatically after the agent reconnects.")}
                </p>
              </div>
            )}
            <div className="flex flex-wrap gap-2">
              {node.status === "pending" && !node.enrolled_at && (
                <Button size="sm" onClick={() => onEnroll(node)}>
                  <TerminalIcon className="size-4" />
                  {t("Install command")}
                </Button>
              )}
              {node.status === "pending" && node.enrolled_at && (
                <Button
                  size="sm"
                  onClick={() => {
                    void api
                      .proxyApproveNode(node.id)
                      .then(async () => {
                        toast.success(t("Proxy node approved"));
                        await onChanged();
                        onOpenChange(false);
                      })
                      .catch((err) => toast.error((err as Error).message));
                  }}
                >
                  {t("Approve")}
                </Button>
              )}
              {node.status === "pending" && (
                <Button variant="outline" size="sm" onClick={() => onAction(node, "reject")}>
                  {t("Reject")}
                </Button>
              )}
              {(node.status === "online" || node.status === "approved") && (
                <Button variant="outline" size="sm" onClick={() => onAction(node, "drain")}>
                  {t("Drain")}
                </Button>
              )}
              {node.status !== "revoked" && (
                <Button variant="destructive" size="sm" onClick={() => onAction(node, "revoke")}>
                  {t("Revoke")}
                </Button>
              )}
              {node.status === "revoked" && (
                <Button
                  variant="outline"
                  size="sm"
                  className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                  onClick={() => setConfirmDelete(true)}
                >
                  <Trash2Icon className="size-3.5" />
                  {t("Delete node")}
                </Button>
              )}
            </div>
            <div>
              <h3 className="mb-2 font-medium text-sm">{t("Lifecycle audit")}</h3>
              {audit.length === 0 ? (
                <p className="text-muted-foreground text-xs">{t("No audit events yet.")}</p>
              ) : (
                <div className="space-y-2">
                  {audit.map((event) => (
                    <div key={event.id} className="rounded-md border p-2 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-medium">{event.action}</span>
                        <span className="text-muted-foreground">{formatDate(event.occurred_at)}</span>
                      </div>
                      <p className="mt-1 text-muted-foreground">
                        {event.actor_type}:{event.actor_id || "—"} {event.target ? `· ${event.target}` : ""}
                      </p>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
        <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
          <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>{t("Delete this proxy node?")}</DialogTitle>
              <DialogDescription>
                {t(
                  "The revoked node, its enrollment tokens and certificates are removed. The lifecycle audit is kept. Tasks that still reference this node block deletion; delete those tasks first.",
                )}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={() => setConfirmDelete(false)} disabled={deleting}>
                {t("Cancel")}
              </Button>
              <Button
                variant="destructive"
                disabled={deleting || !node}
                onClick={async () => {
                  if (!node) return;
                  setDeleting(true);
                  try {
                    await api.proxyDeleteNode(node.id);
                    toast.success(t("Proxy node deleted"));
                    setConfirmDelete(false);
                    await onChanged();
                    onOpenChange(false);
                  } catch (error) {
                    toast.error((error as Error).message);
                  } finally {
                    setDeleting(false);
                  }
                }}
              >
                {deleting ? t("Deleting…") : t("Delete")}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </SheetContent>
    </Sheet>
  );
}

function EnrollmentDialog({
  node,
  onOpenChange,
  onOpenNode,
  onRefresh,
}: {
  node: ProxyNode | null;
  onOpenChange: (open: boolean) => void;
  onOpenNode: (node: ProxyNode) => void;
  onRefresh: () => void | Promise<void>;
}) {
  const contentRef = React.useRef<HTMLDivElement>(null);
  const activeNodeIdRef = React.useRef<string | undefined>(undefined);
  const lastStatusRef = React.useRef<string | null>(null);
  const [data, setData] = React.useState<ProxyEnrollmentCommand | null>(null);
  const [polledNode, setPolledNode] = React.useState<ProxyNode | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");
  const [view, setView] = React.useState<"quick" | "manual">("quick");
  const [platform, setPlatform] = React.useState<"linux" | "windows">("linux");
  const [copied, setCopied] = React.useState<string | null>(null);
  const [approving, setApproving] = React.useState(false);
  const [proxyInput, setProxyInput] = React.useState("");
  const [appliedProxy, setAppliedProxy] = React.useState("");
  const [proxyBusy, setProxyBusy] = React.useState(false);
  const nodeId = node?.id;
  const liveNode = polledNode?.id === nodeId ? polledNode : node;

  const refreshLiveNode = React.useCallback(async () => {
    if (!nodeId) return;
    try {
      const resp = await api.proxyNode(nodeId);
      if (activeNodeIdRef.current !== nodeId) return;
      setPolledNode(resp.node);
      const key = `${nodeId}:${resp.node.status}`;
      if (lastStatusRef.current?.startsWith(`${nodeId}:`) && lastStatusRef.current !== key) {
        void onRefresh();
      }
      lastStatusRef.current = key;
    } catch {
      // Transient polling failures keep the last known node state.
    }
  }, [nodeId, onRefresh]);

  React.useEffect(() => {
    activeNodeIdRef.current = nodeId;
    if (!nodeId) {
      setData(null);
      setError("");
      setCopied(null);
      setView("quick");
      setPolledNode(null);
      setApproving(false);
      setProxyInput("");
      setAppliedProxy("");
      setProxyBusy(false);
      return;
    }
    let alive = true;
    setLoading(true);
    setData(null);
    setError("");
    setCopied(null);
    setView("quick");
    setApproving(false);
    setProxyInput("");
    setAppliedProxy("");
    setProxyBusy(false);
    void api
      .proxyEnrollmentToken(nodeId)
      .then((resp) => {
        if (alive) {
          setData(resp);
          setPlatform(resp.execution_mode === "tunnel" ? "windows" : "linux");
        }
      })
      .catch((err) => {
        if (alive) setError((err as Error).message);
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [nodeId]);

  async function applyProxy() {
    if (!nodeId || proxyBusy) return;
    const trimmed = proxyInput.trim();
    if (trimmed === appliedProxy) return;
    setProxyBusy(true);
    try {
      const resp = await api.proxyEnrollmentToken(nodeId, trimmed ? { proxy_url: trimmed } : {});
      if (activeNodeIdRef.current !== nodeId) return;
      setData(resp);
      setAppliedProxy(trimmed);
      setCopied(null);
      toast.success(
        trimmed
          ? t("Install commands updated with the outbound proxy")
          : t("Install commands reset to direct connection"),
      );
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setProxyBusy(false);
    }
  }

  React.useEffect(() => {
    if (!nodeId) return;
    void refreshLiveNode();
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void refreshLiveNode();
    }, 4000);
    return () => window.clearInterval(timer);
  }, [nodeId, refreshLiveNode]);

  async function copyCommand(kind: string, command: string) {
    if (await copyText(command, { container: contentRef.current })) {
      setCopied(kind);
      window.setTimeout(() => setCopied((current) => (current === kind ? null : current)), 1500);
    } else {
      toast.error(t("Copy failed; select the command manually."));
    }
  }

  async function approveLiveNode() {
    if (!liveNode) return;
    setApproving(true);
    try {
      await api.proxyApproveNode(liveNode.id);
      toast.success(t("Proxy node approved"));
      await refreshLiveNode();
      await onRefresh();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setApproving(false);
    }
  }

  let statusLabel = t("Waiting for the agent to enroll");
  let statusDot = "bg-amber-500";
  let statusPulse = true;
  if (liveNode) {
    if (liveNode.status === "pending" && liveNode.enrolled_at) {
      statusLabel = t("Agent connected; waiting for approval");
    } else if (liveNode.status === "approved") {
      statusLabel = `${t("Approved")} · ${t("Waiting for the first heartbeat")}`;
      statusDot = "bg-emerald-500";
      statusPulse = false;
    } else if (liveNode.status === "online") {
      statusLabel = t("Agent online");
      statusDot = "bg-emerald-500";
      statusPulse = false;
    } else if (liveNode.status === "offline") {
      statusLabel = t("Offline");
      statusDot = "bg-muted-foreground/50";
      statusPulse = false;
    } else if (liveNode.status === "draining") {
      statusLabel = t("Draining");
      statusPulse = false;
    } else if (liveNode.status === "revoked") {
      statusLabel = t("Revoked");
      statusDot = "bg-destructive";
      statusPulse = false;
    }
  }

  let body: React.ReactNode;
  if (loading) {
    body = (
      <div className="space-y-2 py-2">
        <Skeleton className="h-8 w-40" />
        <Skeleton className="h-24 w-full" />
      </div>
    );
  } else if (error) {
    body = (
      <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm">
        <div className="font-medium text-destructive">{t("Could not generate the install command")}</div>
        <p className="mt-1 text-muted-foreground text-xs">{error}</p>
      </div>
    );
  } else if (data) {
    const canChooseWindows = data.execution_mode !== "worker";
    const linuxQuickCommand = data.install_command_linux || data.one_click_linux || data.command_linux;
    const windowsQuickCommand = data.install_command_windows || data.one_click_windows || data.command_windows;
    if (view === "quick") {
      const quickCommand = platform === "windows" ? windowsQuickCommand : linuxQuickCommand;
      const quickHint = platform === "windows" ? t("PowerShell (Administrator)") : t("Terminal (root or sudo)");
      const quickAutoDownload =
        platform === "windows" ? Boolean(data.auto_download_windows) : Boolean(data.auto_download_linux);
      body = (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            {canChooseWindows ? (
              <Tabs
                value={platform}
                onValueChange={(value) => {
                  setPlatform(value as "linux" | "windows");
                  setCopied(null);
                }}
              >
                <TabsList className="h-8">
                  <TabsTrigger value="linux" className="px-3 text-xs">
                    Linux
                  </TabsTrigger>
                  <TabsTrigger value="windows" className="px-3 text-xs">
                    Windows
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            ) : (
              <Badge variant="outline" className="font-mono text-[10px]">
                Linux
              </Badge>
            )}
            <button
              type="button"
              className="ml-auto inline-flex items-center gap-1.5 text-muted-foreground text-xs underline-offset-4 hover:text-foreground hover:underline"
              onClick={() => {
                setView("manual");
                setCopied(null);
              }}
            >
              <DownloadIcon className="size-3.5" />
              {t("Step-by-step")}
            </button>
          </div>
          {quickCommand ? (
            <div className="overflow-hidden rounded-lg border bg-muted/25">
              <div className="flex items-center justify-between gap-3 border-b bg-muted/30 px-3 py-2">
                <span className="flex min-w-0 items-center gap-2 text-muted-foreground text-xs">
                  <TerminalIcon className="size-3.5 shrink-0" />
                  <span className="truncate">{quickHint}</span>
                </span>
                <Button
                  size="sm"
                  className="h-7 shrink-0 gap-1.5 px-2.5 text-xs"
                  onClick={() => void copyCommand("quick", quickCommand)}
                >
                  {copied === "quick" ? <CheckIcon className="size-3.5" /> : <CopyIcon className="size-3.5" />}
                  {copied === "quick" ? t("Copied") : t("Copy command")}
                </Button>
              </div>
              <pre className="whitespace-pre-wrap break-all px-3 py-3 font-mono text-xs leading-relaxed">
                {quickCommand}
              </pre>
            </div>
          ) : null}
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-muted-foreground text-xs">
            {[t("Copy command"), t("Run in an elevated terminal"), t("Approve the node on this page")].map(
              (step, index) => (
                <React.Fragment key={step}>
                  {index > 0 ? <span className="text-muted-foreground/40">→</span> : null}
                  <span className="inline-flex items-center gap-1.5">
                    <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-primary/10 font-medium text-[10px] text-primary">
                      {index + 1}
                    </span>
                    {step}
                  </span>
                </React.Fragment>
              ),
            )}
          </div>
          {!quickAutoDownload ? (
            <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-amber-700 text-xs">
              {t(
                "No binary is bundled for this platform. Place the release binary in the current directory; the script installs it to a fixed path, enrolls the node, and starts the agent service.",
              )}
            </div>
          ) : null}
          <p className="text-[11px] text-muted-foreground">
            {t("Single-use token, valid for 15 minutes. No inbound port is required.")}
          </p>
          {data.build_channel === "legacy" ? (
            <p className="text-amber-600 text-xs">{t("Compatibility build")}</p>
          ) : null}
        </div>
      );
    } else {
      const isWindows = platform === "windows";
      const autoDownload = isWindows ? Boolean(data.auto_download_windows) : Boolean(data.auto_download_linux);
      const downloadCommand = isWindows
        ? (data.direct_download_command_windows ?? "")
        : (data.direct_download_command_linux ?? "");
      const runCommand = isWindows ? (data.direct_run_command_windows ?? "") : (data.direct_run_command_linux ?? "");
      const binaryName = isWindows
        ? (data.direct_binary_windows ?? "suncrow-runner.exe")
        : (data.direct_binary_linux ?? "./suncrow-runner");
      body = (
        <div className="space-y-3 py-1">
          <div className="flex items-center justify-between gap-2">
            <Button
              variant="ghost"
              size="sm"
              className="-ml-2 h-7 gap-1.5 px-2 text-muted-foreground text-xs"
              onClick={() => {
                setView("quick");
                setCopied(null);
              }}
            >
              <ArrowLeftIcon className="size-3.5" />
              {t("Back to one-click install")}
            </Button>
            {canChooseWindows ? (
              <Tabs
                value={platform}
                onValueChange={(value) => {
                  setPlatform(value as "linux" | "windows");
                  setCopied(null);
                }}
              >
                <TabsList className="h-8">
                  <TabsTrigger value="linux" className="text-xs">
                    Linux
                  </TabsTrigger>
                  <TabsTrigger value="windows" className="text-xs">
                    Windows
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            ) : (
              <Badge variant="outline" className="font-mono text-[10px]">
                Linux
              </Badge>
            )}
          </div>
          <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
            <div className="flex items-center gap-2">
              <span className="flex size-5 items-center justify-center rounded-full bg-primary/10 font-medium text-[11px] text-primary">
                1
              </span>
              <div className="font-medium text-sm">{t("Download executable")}</div>
            </div>
            {autoDownload && downloadCommand ? (
              <>
                <p className="text-muted-foreground text-xs leading-relaxed">
                  {t("Downloads the matching binary into the current directory. No fixed install path is required.")}
                </p>
                <CommandBlock
                  command={downloadCommand}
                  copied={copied === `${platform}-direct-download`}
                  onCopy={() => void copyCommand(`${platform}-direct-download`, downloadCommand)}
                />
                <p className="text-[11px] text-muted-foreground">
                  {t("If you download or copy the file another way, save it as {name}.", {
                    name: binaryName,
                  })}
                </p>
              </>
            ) : (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-xs">
                <div className="font-medium text-amber-700">{t("Manual binary required")}</div>
                <p className="mt-1 text-muted-foreground leading-relaxed">
                  {t("No {platform} binary is bundled for this channel. Copy the release file to {name}.", {
                    platform: isWindows ? "Windows" : "Linux",
                    name: binaryName,
                  })}
                </p>
              </div>
            )}
          </div>
          <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
            <div className="flex items-center gap-2">
              <span className="flex size-5 items-center justify-center rounded-full bg-primary/10 font-medium text-[11px] text-primary">
                2
              </span>
              <div className="font-medium text-sm">{t("Configure and run in foreground")}</div>
            </div>
            <p className="text-muted-foreground text-xs leading-relaxed">
              {t(
                "Writes node credentials and runs the outbound link in this terminal. Keep the terminal open and approve the node on this page.",
              )}
            </p>
            {runCommand ? (
              <CommandBlock
                command={runCommand}
                copied={copied === `${platform}-direct-run`}
                onCopy={() => void copyCommand(`${platform}-direct-run`, runCommand)}
              />
            ) : (
              <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-destructive text-xs">
                {t("Could not generate the install command")}
              </div>
            )}
            <p className="text-[11px] text-muted-foreground">
              {isWindows
                ? t("Run in PowerShell as Administrator from the directory containing the executable.")
                : t("Run from a writable directory as a normal user; root is not required.")}
            </p>
          </div>
          <div className="rounded-lg border border-muted-foreground/20 bg-muted/30 p-3 text-muted-foreground text-xs leading-relaxed">
            {t(
              "Closing this terminal stops the agent. Use the one-click install if the node must stay online after logout or reboot.",
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            {t("Single-use token, valid for 15 minutes. No inbound port is required.")}
          </p>
          {data.build_channel === "legacy" ? (
            <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-xs">
              <div className="font-medium text-amber-700">{t("Compatibility build")}</div>
              <p className="mt-1 text-muted-foreground">
                {t(
                  "This legacy build is tunnel-only and supports Windows Server 2008 R2 SP1+ / 2012 R2. Download suncrow-legacy-windows-amd64.zip from the release assets and keep the file name.",
                )}
              </p>
            </div>
          ) : null}
        </div>
      );
    }
  }

  return (
    <Dialog
      open={!!node}
      onOpenChange={(open) => {
        if (!open) setView("quick");
        onOpenChange(open);
      }}
    >
      <DialogContent ref={contentRef} className={view === "manual" ? "sm:max-w-3xl" : "sm:max-w-2xl"}>
        <DialogHeader>
          <DialogTitle className="flex min-w-0 items-center gap-2">
            {view === "manual" ? (
              <DownloadIcon className="size-4 shrink-0" />
            ) : (
              <TerminalIcon className="size-4 shrink-0" />
            )}
            <span className="truncate">{view === "manual" ? t("Step-by-step") : t("Install proxy agent")}</span>
          </DialogTitle>
          <DialogDescription>
            {node ? (
              <>
                {t("Node")} <span className="font-mono text-foreground">{node.name}</span>
                {" · "}
              </>
            ) : null}
            {view === "manual"
              ? t(
                  "Download the executable, then configure and run it in the foreground. No service is installed and closing the terminal stops the agent.",
                )
              : t("Run one command as administrator; it downloads, enrolls, and starts the agent automatically.")}
          </DialogDescription>
        </DialogHeader>

        {data && !loading && !error ? (
          <div className="space-y-1.5 rounded-lg border bg-muted/20 p-3">
            <Label htmlFor="proxy-agent-outbound-proxy" className="font-medium text-xs">
              {t("Outbound proxy (optional)")}
            </Label>
            <div className="flex gap-2">
              <Input
                id="proxy-agent-outbound-proxy"
                value={proxyInput}
                onChange={(event) => setProxyInput(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    void applyProxy();
                  }
                }}
                placeholder="socks5://user:pass@10.0.0.10:1080"
                autoComplete="off"
                spellCheck={false}
                className="h-8 font-mono text-xs"
                disabled={proxyBusy}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 shrink-0 text-xs"
                onClick={() => void applyProxy()}
                disabled={proxyBusy || proxyInput.trim() === appliedProxy}
              >
                {proxyBusy ? t("Applying…") : t("Apply")}
              </Button>
            </div>
            <p className="text-[11px] text-muted-foreground leading-relaxed">
              {t(
                "Used for agent enrollment and link. Supports socks5://, socks5h://, http:// and https://. Service install commands save it in agent.json on the agent host; leave empty for a direct connection.",
              )}
            </p>
          </div>
        ) : null}

        {body}

        <DialogFooter className="items-center sm:justify-between">
          <div className="flex items-center gap-2 text-muted-foreground text-xs">
            <span className="relative flex size-2 shrink-0">
              {statusPulse ? (
                <span
                  className={cn("absolute inline-flex size-full animate-ping rounded-full opacity-60", statusDot)}
                />
              ) : null}
              <span className={cn("relative inline-flex size-2 rounded-full", statusDot)} />
            </span>
            <span>{statusLabel}</span>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            {liveNode?.status === "pending" && liveNode.enrolled_at ? (
              <Button size="sm" onClick={() => void approveLiveNode()} disabled={approving}>
                {approving ? t("Approving…") : t("Approve")}
              </Button>
            ) : null}
            {liveNode && ["approved", "online", "offline", "draining"].includes(liveNode.status) ? (
              <Button variant="outline" size="sm" onClick={() => onOpenNode(liveNode)}>
                <ServerCogIcon className="size-3.5" />
                {t("Open node")}
              </Button>
            ) : null}
            <Button variant="outline" size="sm" onClick={() => onOpenChange(false)}>
              {t("Close")}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function CommandBlock({ command, copied, onCopy }: { command: string; copied: boolean; onCopy: () => void }) {
  return (
    <div className="relative rounded-md border bg-muted/45 p-3 pr-12">
      <pre className="whitespace-pre-wrap break-all font-mono text-xs leading-relaxed">{command}</pre>
      <Button
        variant="ghost"
        size="icon"
        className="absolute top-2 right-2 size-7"
        onClick={onCopy}
        title={copied ? t("Copied") : t("Copy")}
      >
        {copied ? <CheckIcon className="size-4 text-emerald-600" /> : <CopyIcon className="size-4" />}
      </Button>
    </div>
  );
}

function AccessAuditPanel({ companies }: { companies: Company[] }) {
  const [items, setItems] = React.useState<ProxyAccessAuditItem[]>([]);
  const [companyId, setCompanyId] = useQueryState("audit_company", "all");
  const [decision, setDecision] = useQueryState("audit_decision", "all", AUDIT_DECISIONS);
  const [kind, setKind] = useQueryState("audit_kind", "all", AUDIT_KINDS);
  const [range, setRange] = useQueryState("audit_range", "24h", AUDIT_RANGES);
  const [queryInput, setQueryInput, query] = useDebouncedQueryParam("audit_q");
  const [loading, setLoading] = React.useState(true);
  const loadSeq = React.useRef(0);

  const load = React.useCallback(async () => {
    const seq = ++loadSeq.current;
    setLoading(true);
    try {
      const now = Date.now();
      let hours = 24;
      if (range === "1h") hours = 1;
      else if (range === "7d") hours = 168;
      const parsedCompany = Number(companyId);
      const resp = await api.proxyAudit({
        company_id:
          companyId !== "all" && Number.isSafeInteger(parsedCompany) && parsedCompany > 0 ? parsedCompany : undefined,
        decision: decision === "all" ? undefined : (decision as "allow" | "deny"),
        kind: kind === "all" ? undefined : (kind as "connect" | "dns" | "handshake"),
        q: query.trim() || undefined,
        from: new Date(now - hours * 3600_000).toISOString(),
        to: new Date(now).toISOString(),
        limit: 200,
      });
      if (seq !== loadSeq.current) return;
      setItems(resp.items ?? []);
    } catch (err) {
      if (seq !== loadSeq.current) return;
      toast.error(t("Failed to load access audit: {error}", { error: (err as Error).message }));
    } finally {
      if (seq === loadSeq.current) setLoading(false);
    }
  }, [companyId, decision, kind, range, query]);

  React.useEffect(() => {
    void load();
  }, [load]);

  let content: React.ReactNode;
  if (loading) {
    content = (
      <div className="space-y-2 p-4">
        {[0, 1, 2].map((i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    );
  } else if (items.length === 0) {
    content = (
      <div className="flex flex-col items-center gap-2 px-4 py-12 text-center">
        <ActivityIcon className="size-9 text-muted-foreground/50" />
        <p className="font-medium">{t("No access records in this window")}</p>
        <p className="max-w-md text-muted-foreground text-sm">
          {t(
            "Connection and rejection records appear after an agent performs a reachability probe or serves a task. Lifecycle events stay in the node detail sheet.",
          )}
        </p>
      </div>
    );
  } else {
    content = (
      <Table containerClassName="h-full overflow-auto overscroll-contain">
        <TableHeader className="sticky top-0 z-10 bg-card">
          <TableRow>
            <TableHead>{t("Time")}</TableHead>
            <TableHead>{t("Company")}</TableHead>
            <TableHead>{t("Task")}</TableHead>
            <TableHead>{t("Node")}</TableHead>
            <TableHead>{t("Initiator")}</TableHead>
            <TableHead>{t("Target")}</TableHead>
            <TableHead>{t("Result")}</TableHead>
            <TableHead>{t("Reason")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((item) => (
            <TableRow key={item.id}>
              <TableCell className="whitespace-nowrap text-xs">{formatDate(item.occurred_at)}</TableCell>
              <TableCell>{item.company_name}</TableCell>
              <TableCell className="text-xs">{item.task_id ? `#${item.task_id}` : "—"}</TableCell>
              <TableCell className="text-xs">{item.node_name || "—"}</TableCell>
              <TableCell className="text-xs">{item.requested_by || "—"}</TableCell>
              <TableCell className="font-mono text-xs">
                {item.target || "—"}
                {item.resolved_ip && <span className="ml-1 text-muted-foreground">→ {item.resolved_ip}</span>}
              </TableCell>
              <TableCell>
                <Badge
                  variant="outline"
                  className={
                    item.decision === "deny"
                      ? "border-destructive/30 bg-destructive/10 text-destructive"
                      : "border-emerald-500/30 bg-emerald-500/10 text-emerald-700"
                  }
                >
                  {item.decision === "deny" ? t("Denied") : t("Allowed")}
                </Badge>
              </TableCell>
              <TableCell className="text-xs">
                {item.reason || "—"}
                {item.scope_revision != null && (
                  <span className="ml-1 text-muted-foreground">r{item.scope_revision}</span>
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    );
  }

  return (
    <Card className="flex min-h-0 flex-1 flex-col gap-0 overflow-hidden py-0">
      <CardHeader className="shrink-0 gap-3 border-b">
        <CardTitle className="text-base">{t("Access audit")}</CardTitle>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            value={queryInput}
            onChange={(e) => setQueryInput(e.target.value)}
            placeholder={t("Search target or request ID")}
            className="h-8 w-64"
          />
          <FilterSelect
            value={companyId}
            onChange={setCompanyId}
            placeholder={t("Company")}
            options={[["all", t("All companies")], ...companies.map((c) => [String(c.id), c.name] as [string, string])]}
          />
          <FilterSelect
            value={decision}
            onChange={setDecision}
            placeholder={t("Result")}
            options={[
              ["all", t("All results")],
              ["allow", t("Allowed")],
              ["deny", t("Denied")],
            ]}
          />
          <FilterSelect
            value={kind}
            onChange={setKind}
            placeholder={t("Type")}
            options={[
              ["all", t("All types")],
              ["connect", t("Connection")],
              ["dns", "DNS"],
              ["handshake", t("Handshake")],
            ]}
          />
          <FilterSelect
            value={range}
            onChange={setRange}
            placeholder={t("Time range")}
            options={[
              ["1h", t("Last hour")],
              ["24h", t("Last 24 hours")],
              ["7d", t("Last 7 days")],
            ]}
          />
        </div>
      </CardHeader>
      <CardContent className="min-h-0 flex-1 p-0">{content}</CardContent>
    </Card>
  );
}

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <div className="text-muted-foreground text-xs">{label}</div>
      <div className="mt-0.5 break-words">{value}</div>
    </div>
  );
}

function parseLabels(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of raw.split(/[,\n]/)) {
    const [key, ...rest] = part.split("=");
    const k = key.trim();
    const v = rest.join("=").trim();
    if (k && v) out[k] = v;
  }
  return out;
}

function formatAgo(value?: string): string {
  if (!value) return "—";
  const delta = Date.now() - new Date(value).getTime();
  if (Number.isNaN(delta) || delta < 0) return "—";
  const sec = Math.floor(delta / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m`;
  const hour = Math.floor(min / 60);
  if (hour < 24) return `${hour}h`;
  return `${Math.floor(hour / 24)}d`;
}

function formatCert(value?: string): string {
  if (!value) return "—";
  const days = Math.ceil((new Date(value).getTime() - Date.now()) / 86_400_000);
  if (Number.isNaN(days)) return "—";
  if (days < 0) return t("Expired");
  return `${days}d`;
}

function formatDate(value?: string): string {
  if (!value) return "—";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString();
}

function useDebouncedValue<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = React.useState(value);
  React.useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

function useDebouncedQueryParam(key: string) {
  const [param, setParam] = useQueryState(key, "");
  const [input, setInput] = React.useState(param);
  const debounced = useDebouncedValue(input, 300);

  React.useEffect(() => {
    if (debounced !== param) setParam(debounced);
  }, [debounced, param, setParam]);
  React.useEffect(() => {
    setInput((current) => (current === param ? current : param));
  }, [param]);

  return [input, setInput, param] as const;
}
