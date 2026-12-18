"use client";

import * as React from "react";

import { Loader2Icon, SearchIcon, XIcon } from "lucide-react";

import { Input } from "@/components/ui/input";
import { t } from "@/i18n";
import { cn } from "@/lib/utils";

// ── DSL autocomplete ──────────────────────────────────────────────────────────
// Shared by the global asset view (/function/assets) and the per-task test assets
// search, so both search boxes behave and look identical.

const DSL_FIELDS: { name: string; desc: string; ops: { op: string; desc: string }[] }[] = [
  {
    name: "domain",
    desc: t("Domain (root domain/subdomain/service domain)"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "ip",
    desc: t("IPv4/IPv6 address"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "url",
    desc: t("Full URL (service/endpoint)"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "root_domain",
    desc: t("Root domain"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "page_title",
    desc: t("Page title (HTTP service)"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "icp",
    desc: t("ICP filing number"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "service_name",
    desc: t("Service name (non-HTTP service)"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "app_name",
    desc: t("App name"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "bundle_id",
    desc: t("App Bundle ID"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "category",
    desc: t("App category"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "app_icp",
    desc: t("App ICP filing"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "method",
    desc: t("HTTP method GET/POST/PUT/…"),
    ops: [
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "service_type",
    desc: t("Service type: http | other"),
    ops: [
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "record_type",
    desc: t("DNS record type A/CNAME/MX/…"),
    ops: [
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "source_kind",
    desc: t(
      "Asset source channel: manual | scan | agent | fofa | scopesentry | import | system | legacy (historical/unmarked)",
    ),
    ops: [
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "technology",
    desc: t("Technology fingerprint (array field)"),
    ops: [
      { op: "=", desc: t("fuzzy match") },
      { op: "==", desc: t("exact match") },
      { op: "!=", desc: t("exclude") },
    ],
  },
  {
    name: "port",
    desc: t("Port number (integer)"),
    ops: [
      { op: "==", desc: t("equals") },
      { op: "!=", desc: t("not equals") },
      { op: ">", desc: t("greater than") },
      { op: ">=", desc: t("greater than or equal") },
      { op: "<", desc: t("less than") },
      { op: "<=", desc: t("less than or equal") },
    ],
  },
  {
    name: "status_code",
    desc: t("HTTP status code (integer)"),
    ops: [
      { op: "==", desc: t("equals") },
      { op: "!=", desc: t("not equals") },
      { op: ">", desc: t("greater than") },
      { op: ">=", desc: t("greater than or equal") },
      { op: "<", desc: t("less than") },
      { op: "<=", desc: t("less than or equal") },
    ],
  },
  { name: "company_id", desc: t("Owning company ID (integer)"), ops: [{ op: "==", desc: t("equals") }] },
  { name: "task_id", desc: t("Source task ID (integer)"), ops: [{ op: "==", desc: t("equals") }] },
];

const LOGIC_OPS = [
  { label: "AND", desc: t("AND (both conditions must match)") },
  { label: "OR", desc: t("OR (either one matches)") },
];

interface DslSuggestion {
  kind: "field" | "operator" | "logic";
  label: string;
  desc: string;
  replaceStart: number;
  replaceEnd: number;
  insertText: string;
}

function getDslSuggestions(text: string, cursor: number): DslSuggestion[] {
  const before = text.slice(0, cursor);
  // Current token: non-whitespace, non-paren run ending at cursor
  const tokenMatch = before.match(/([^\s()]*$)/);
  const currentToken = tokenMatch?.[1] ?? "";
  const tokenStart = cursor - currentToken.length;

  // Token already contains field+operator → typing a value, no suggestions
  if (/^[a-z_]+(==|!=|>=|<=|=|>|<)/.test(currentToken)) return [];

  // Complete known field name → suggest operators for that field
  const exactField = DSL_FIELDS.find((f) => f.name === currentToken.toLowerCase());
  if (exactField) {
    return exactField.ops.map(({ op, desc }) => ({
      kind: "operator",
      label: `${exactField.name}${op}`,
      desc,
      replaceStart: tokenStart,
      replaceEnd: cursor,
      insertText: `${exactField.name}${op}`,
    }));
  }

  // Everything before the current token (trimmed)
  const beforeToken = before.slice(0, tokenStart).trimEnd();
  const afterExpression = beforeToken.length > 0 && !/\b(AND|OR)\s*$/i.test(beforeToken) && !beforeToken.endsWith("(");

  // Current token is a prefix of AND/OR and follows a complete expression
  if (/^(a|an|and|o|or)$/i.test(currentToken) && afterExpression) {
    return LOGIC_OPS.filter((l) => l.label.startsWith(currentToken.toUpperCase())).map(({ label, desc }) => ({
      kind: "logic",
      label,
      desc,
      replaceStart: tokenStart,
      replaceEnd: cursor,
      insertText: `${label} `,
    }));
  }

  // No current token, after a complete expression → suggest AND/OR
  if (!currentToken && afterExpression) {
    return LOGIC_OPS.map(({ label, desc }) => ({
      kind: "logic",
      label,
      desc,
      replaceStart: cursor,
      replaceEnd: cursor,
      insertText: `${label} `,
    }));
  }

  // Default: suggest fields filtered by prefix
  const prefix = currentToken.toLowerCase();
  return DSL_FIELDS.filter((f) => f.name.startsWith(prefix)).map((f) => ({
    kind: "field",
    label: f.name,
    desc: f.desc,
    replaceStart: tokenStart,
    replaceEnd: cursor,
    insertText: f.name,
  }));
}

function applyDslSuggestion(text: string, s: DslSuggestion): { text: string; cursor: number } {
  const newText = text.slice(0, s.replaceStart) + s.insertText + text.slice(s.replaceEnd);
  return { text: newText, cursor: s.replaceStart + s.insertText.length };
}

const KIND_STYLE: Record<string, string> = {
  field: "text-blue-500 dark:text-blue-400",
  operator: "text-amber-500 dark:text-amber-400",
  logic: "text-emerald-500 dark:text-emerald-400",
};

// AssetDslSearch is the shared DSL search box: a monospace input with a
// field/operator/logic autocomplete popover and a status line ("found N" /
// error / loading). Used by both the global asset view and the per-task view.
export function AssetDslSearch({
  query,
  onChange,
  loading,
  error,
  count,
  placeholder,
  dsl = true,
  showStatus = true,
}: {
  query: string;
  onChange: (v: string) => void;
  loading: boolean;
  error: string;
  count?: number;
  placeholder?: string;
  dsl?: boolean;
  showStatus?: boolean;
}) {
  const inputRef = React.useRef<HTMLInputElement>(null);
  const [suggestions, setSuggestions] = React.useState<DslSuggestion[]>([]);
  const [selIdx, setSelIdx] = React.useState(0);
  const [open, setOpen] = React.useState(false);

  const refresh = React.useCallback(
    (val: string, pos: number) => {
      if (!dsl) {
        setOpen(false);
        return;
      }
      const suggs = getDslSuggestions(val, pos);
      setSuggestions(suggs);
      setSelIdx(0);
      setOpen(suggs.length > 0);
    },
    [dsl],
  );

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const val = e.target.value;
    onChange(val);
    refresh(val, e.target.selectionStart ?? val.length);
  };

  const apply = React.useCallback(
    (s: DslSuggestion) => {
      const cursor = inputRef.current?.selectionStart ?? query.length;
      // use cursor for logic-kind (insert at cursor), replaceStart/End for others
      const adjusted: DslSuggestion =
        s.kind === "logic" && !query.slice(s.replaceStart, s.replaceEnd)
          ? { ...s, replaceStart: cursor, replaceEnd: cursor }
          : s;
      const { text: newText, cursor: newCursor } = applyDslSuggestion(query, adjusted);
      onChange(newText);
      requestAnimationFrame(() => {
        if (!inputRef.current) return;
        inputRef.current.setSelectionRange(newCursor, newCursor);
        inputRef.current.focus();
        refresh(newText, newCursor);
      });
    },
    [query, onChange, refresh],
  );

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (!open || suggestions.length === 0) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setSelIdx((i) => Math.min(i + 1, suggestions.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setSelIdx((i) => Math.max(i - 1, 0));
    } else if (e.key === "Tab" || e.key === "Enter") {
      const s = suggestions[selIdx];
      if (s) {
        e.preventDefault();
        apply(s);
      }
    } else if (e.key === "Escape") {
      setOpen(false);
    }
  };

  const cursorPos = () => inputRef.current?.selectionStart ?? query.length;

  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1">
      <div className="relative w-full max-w-2xl">
        <div
          className={cn(
            "group flex items-center gap-2 rounded-xl border bg-background/80 px-2 py-1 shadow-sm backdrop-blur-sm transition-all",
            error
              ? "border-destructive/50 focus-within:ring-2 focus-within:ring-destructive/15"
              : "border-border/80 hover:border-border focus-within:border-ring/60 focus-within:ring-2 focus-within:ring-ring/15",
          )}
        >
          <span
            className={cn(
              "flex size-7 shrink-0 items-center justify-center rounded-lg bg-muted/70 text-muted-foreground transition-colors",
              "group-focus-within:bg-primary/10 group-focus-within:text-primary",
              error &&
                "bg-destructive/10 text-destructive group-focus-within:bg-destructive/10 group-focus-within:text-destructive",
            )}
          >
            <SearchIcon className="size-3.5" />
          </span>
          <Input
            ref={inputRef}
            placeholder={placeholder ?? t("Search domain, IP, URL or a DSL query")}
            value={query}
            onChange={handleChange}
            onKeyDown={handleKeyDown}
            onFocus={() => refresh(query, cursorPos())}
            onClick={() => refresh(query, cursorPos())}
            onBlur={() => setTimeout(() => setOpen(false), 120)}
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            className="h-7 flex-1 border-0 bg-transparent px-0 font-mono text-xs shadow-none outline-none focus-visible:border-0 focus-visible:ring-0 dark:bg-transparent"
          />
          {query ? (
            <button
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                onChange("");
                setOpen(false);
                inputRef.current?.focus();
              }}
              className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              aria-label={t("Clear search")}
            >
              <XIcon className="size-3.5" />
            </button>
          ) : dsl ? (
            <span className="hidden shrink-0 rounded-md border border-border/70 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] font-semibold tracking-wide text-muted-foreground sm:inline-flex">
              DSL
            </span>
          ) : null}
        </div>
        {open && suggestions.length > 0 && (
          <div className="scrollbar-soft absolute top-[calc(100%+0.5rem)] left-0 z-50 max-h-72 w-full overflow-y-auto rounded-xl border border-border/80 bg-popover/95 p-1 shadow-xl backdrop-blur">
            {suggestions.map((s, i) => (
              <button
                type="button"
                key={i}
                className={cn(
                  "flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left transition-colors",
                  i === selIdx ? "bg-accent" : "hover:bg-accent/50",
                )}
                onMouseEnter={() => setSelIdx(i)}
                onMouseDown={(e) => {
                  e.preventDefault();
                  apply(s);
                }}
              >
                <span className={cn("shrink-0 font-mono text-xs font-semibold", KIND_STYLE[s.kind])}>{s.label}</span>
                <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{s.desc}</span>
              </button>
            ))}
            <div className="mt-1 border-t px-2 py-1.5 text-[10px] text-muted-foreground">
              {t("↑↓ select · Enter insert · Esc close")}
            </div>
          </div>
        )}
      </div>
      {showStatus && query.trim() && !open && (
        <div className="min-h-4">
          <p className="flex items-center gap-1.5 pl-1 text-[11px] text-muted-foreground">
            {loading ? (
              <>
                <Loader2Icon className="size-3 animate-spin" />
                {t("Searching…")}
              </>
            ) : error ? (
              <span className="text-destructive">{error}</span>
            ) : (
              <>
                <span className="size-1.5 rounded-full bg-emerald-500" />
                {t("Found {count}", { count: count ?? 0 })}
              </>
            )}
          </p>
        </div>
      )}
    </div>
  );
}
