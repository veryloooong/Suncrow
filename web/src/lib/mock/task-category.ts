export type MockTaskCategoryKey = "comprehensive" | "asset_discovery" | "vulnerability_testing" | "internal_pentest";

export interface MockTaskCategoryClassification {
  key: MockTaskCategoryKey;
  confidence: number;
  reason: string;
}

export const MOCK_TASK_CATEGORY_CLASSIFIER_VERSION = "rules-v1";

const MIN_SCORE = 3.2;
const MIN_MARGIN = 1.2;
const MIN_RATIO = 1.15;
const MIN_STRONG_WEIGHT = 4.5;

const CATEGORY_ORDER: MockTaskCategoryKey[] = [
  "comprehensive",
  "asset_discovery",
  "vulnerability_testing",
  "internal_pentest",
];

interface Rule {
  category: MockTaskCategoryKey;
  label: string;
  weight: number;
  matcher: string | RegExp;
}

const RULES: Rule[] = [
  // 综合渗透需要明确的端到端/全流程/多阶段信号，单独的“渗透测试/pentest”不归类。
  {
    category: "comprehensive",
    label: "完整渗透",
    weight: 10,
    matcher: /(完整|综合|全面|整体|端到端|全流程|全链路).{0,10}(渗透|攻防|安全测试|安全评估|安全巡检)/,
  },
  {
    category: "comprehensive",
    label: "端到端流程",
    weight: 9,
    matcher: /(从|由).{0,10}(信息收集|资产发现|侦察).{0,16}(到|至).{0,10}(内网|后渗透|横向|利用|漏洞|提权)/,
  },
  {
    category: "comprehensive",
    label: "综合渗透",
    weight: 9,
    matcher:
      /\b(end[- ]to[- ]end|full[- ]scope|comprehensive|full[- ]chain)\b.{0,24}\b(penetration|pentest|assessment|security test)\b|\b(penetration|pentest|assessment|security test)\b.{0,24}\b(end[- ]to[- ]end|full[- ]scope|comprehensive|full[- ]chain)\b/,
  },
  {
    category: "comprehensive",
    label: "完整测试",
    weight: 10,
    matcher: /\b(complete|full)\b.{0,20}\b(penetration|pentest|assessment|security test)\b/,
  },
  {
    category: "comprehensive",
    label: "多阶段",
    weight: 7,
    matcher: /多阶段.{0,10}(渗透|测试|评估|攻防|利用)|(渗透|测试|评估|攻防|利用).{0,10}多阶段/,
  },
  {
    category: "comprehensive",
    label: "多阶段流程",
    weight: 7,
    matcher:
      /\bmulti[- ]stage\b.{0,16}\b(penetration|pentest|assessment|attack|testing)\b|\b(penetration|pentest|assessment|attack|testing)\b.{0,16}\bmulti[- ]stage\b/,
  },

  { category: "asset_discovery", label: "信息收集", weight: 5, matcher: "信息收集" },
  { category: "asset_discovery", label: "情报收集", weight: 5, matcher: "情报收集" },
  { category: "asset_discovery", label: "暴露面", weight: 4.5, matcher: "暴露面" },
  { category: "asset_discovery", label: "攻击面", weight: 4, matcher: "攻击面" },
  {
    category: "asset_discovery",
    label: "子域枚举",
    weight: 5.5,
    matcher: /子域名?.{0,4}(枚举|收集|发现|爆破|测绘|扫描|探测)|(枚举|收集|发现|爆破|测绘|扫描|探测).{0,4}子域名?/,
  },
  {
    category: "asset_discovery",
    label: "端口探测",
    weight: 5.5,
    matcher: /端口.{0,4}(扫描|发现|探测|识别)|(扫描|探测|识别).{0,4}端口/,
  },
  {
    category: "asset_discovery",
    label: "指纹识别",
    weight: 4.5,
    matcher: /指纹.{0,4}(识别|探测|收集|采集)|(识别|探测|收集|采集).{0,4}指纹/,
  },
  {
    category: "asset_discovery",
    label: "资产测绘",
    weight: 5.5,
    matcher:
      /(资产|暴露面|攻击面).{0,6}(发现|测绘|梳理|收集|探测|盘点|清点)|(发现|测绘|梳理|收集|探测|盘点|清点).{0,6}(资产|暴露面|攻击面)/,
  },
  { category: "asset_discovery", label: "asset discovery", weight: 6, matcher: "asset discovery" },
  { category: "asset_discovery", label: "asset inventory", weight: 6, matcher: "asset inventory" },
  { category: "asset_discovery", label: "asset mapping", weight: 5, matcher: "asset mapping" },
  { category: "asset_discovery", label: "reconnaissance", weight: 5, matcher: "reconnaissance" },
  { category: "asset_discovery", label: "recon", weight: 4.5, matcher: "recon" },
  { category: "asset_discovery", label: "OSINT", weight: 6, matcher: "osint" },
  { category: "asset_discovery", label: "open-source intelligence", weight: 5.5, matcher: "open-source intelligence" },
  { category: "asset_discovery", label: "subdomain", weight: 4, matcher: "subdomain" },
  { category: "asset_discovery", label: "subdomains", weight: 4, matcher: "subdomains" },
  {
    category: "asset_discovery",
    label: "subdomain enumeration",
    weight: 6,
    matcher:
      /\b(subdomain|subdomains)\b.{0,12}\b(enumeration|enumerate|bruteforce|discovery|discover|scan|scanning)\b|\b(enumeration|enumerate|bruteforce|discovery|discover|scan|scanning)\b.{0,12}\b(subdomain|subdomains)\b/,
  },
  { category: "asset_discovery", label: "dns enumeration", weight: 5.5, matcher: "dns enumeration" },
  {
    category: "asset_discovery",
    label: "port scan",
    weight: 5.5,
    matcher:
      /\b(port scan|port scanning|scan ports|scanning ports)\b|\b(scan|scanning|discover|discovery)\b.{0,10}\bports?\b|\bports?\b.{0,10}\b(scan|scanning|discover|discovery)\b/,
  },
  { category: "asset_discovery", label: "fingerprinting", weight: 4.5, matcher: "fingerprinting" },
  { category: "asset_discovery", label: "information gathering", weight: 5, matcher: "information gathering" },
  { category: "asset_discovery", label: "attack surface", weight: 4.5, matcher: "attack surface" },

  { category: "vulnerability_testing", label: "安全扫描", weight: 4.5, matcher: "安全扫描" },
  { category: "vulnerability_testing", label: "风险扫描", weight: 4.5, matcher: "风险扫描" },
  {
    category: "vulnerability_testing",
    label: "漏洞评估",
    weight: 5.5,
    matcher:
      /(扫描|检测|评估|分析|测试|验证|复现|利用|挖掘).{0,8}(漏洞|风险)|(漏洞|风险).{0,8}(扫描|检测|评估|分析|测试|挖掘|验证|复现|利用|复测|重测|修复验证)/,
  },
  { category: "vulnerability_testing", label: "复测", weight: 5.5, matcher: /(复测|重测).{0,6}(漏洞|修复|风险)/ },
  {
    category: "vulnerability_testing",
    label: "回归验证",
    weight: 5,
    matcher: /(漏洞|修复|风险).{0,6}(回归验证|回归测试)/,
  },
  { category: "vulnerability_testing", label: "代码审计", weight: 5.5, matcher: "代码审计" },
  { category: "vulnerability_testing", label: "源码审计", weight: 5.5, matcher: "源码审计" },
  {
    category: "vulnerability_testing",
    label: "代码审查",
    weight: 5.5,
    matcher: /(审计|审查).{0,6}(源码|代码|源代码)|(源码|代码|源代码).{0,6}(审计|审查)/,
  },
  {
    category: "vulnerability_testing",
    label: "业务逻辑漏洞",
    weight: 5.5,
    matcher: /业务逻辑.{0,4}(漏洞|缺陷|测试|验证)/,
  },
  { category: "vulnerability_testing", label: "弱口令", weight: 5, matcher: "弱口令" },
  { category: "vulnerability_testing", label: "PoC", weight: 5.5, matcher: "poc" },
  { category: "vulnerability_testing", label: "proof of concept", weight: 5.5, matcher: "proof of concept" },
  { category: "vulnerability_testing", label: "exploit", weight: 4.5, matcher: "exploit" },
  { category: "vulnerability_testing", label: "exploitation", weight: 4.5, matcher: "exploitation" },
  { category: "vulnerability_testing", label: "SQL注入", weight: 6, matcher: /sql\s*注入/ },
  { category: "vulnerability_testing", label: "SQL injection", weight: 6, matcher: /sql\s+injection/ },
  { category: "vulnerability_testing", label: "XSS", weight: 5, matcher: "xss" },
  { category: "vulnerability_testing", label: "SSRF", weight: 5, matcher: "ssrf" },
  { category: "vulnerability_testing", label: "CSRF", weight: 5, matcher: "csrf" },
  { category: "vulnerability_testing", label: "RCE", weight: 5, matcher: "rce" },
  { category: "vulnerability_testing", label: "IDOR", weight: 5, matcher: "idor" },
  { category: "vulnerability_testing", label: "XXE", weight: 5, matcher: "xxe" },
  { category: "vulnerability_testing", label: "SSTI", weight: 5, matcher: "ssti" },
  { category: "vulnerability_testing", label: "越权", weight: 4.5, matcher: "越权" },
  { category: "vulnerability_testing", label: "认证绕过", weight: 5, matcher: "认证绕过" },
  { category: "vulnerability_testing", label: "权限绕过", weight: 5, matcher: "权限绕过" },
  { category: "vulnerability_testing", label: "命令执行", weight: 5, matcher: "命令执行" },
  { category: "vulnerability_testing", label: "文件上传", weight: 4.5, matcher: "文件上传" },
  { category: "vulnerability_testing", label: "反序列化", weight: 5, matcher: "反序列化" },
  { category: "vulnerability_testing", label: "信息泄露", weight: 4, matcher: "信息泄露" },
  { category: "vulnerability_testing", label: "信息泄漏", weight: 4, matcher: "信息泄漏" },
  { category: "vulnerability_testing", label: "CVE", weight: 6, matcher: /\bcve-\d{4}-\d+\b/ },
  { category: "vulnerability_testing", label: "CWE", weight: 5, matcher: /\bcwe-\d+\b/ },
  { category: "vulnerability_testing", label: "vulnerability scan", weight: 6, matcher: "vulnerability scan" },
  { category: "vulnerability_testing", label: "vulnerability scanning", weight: 6, matcher: "vulnerability scanning" },
  {
    category: "vulnerability_testing",
    label: "vulnerability assessment",
    weight: 6,
    matcher: "vulnerability assessment",
  },
  { category: "vulnerability_testing", label: "vulnerability testing", weight: 5.5, matcher: "vulnerability testing" },
  { category: "vulnerability_testing", label: "vulnerability", weight: 2.2, matcher: /\bvulnerabilit(y|ies)\b/ },
  {
    category: "vulnerability_testing",
    label: "vulnerability scan",
    weight: 5.5,
    matcher: /\bscan\b.{0,14}\bvulnerabilit|\bvulnerabilit(y|ies)\b.{0,14}\bscan\b/,
  },
  {
    category: "vulnerability_testing",
    label: "verify vulnerability",
    weight: 5,
    matcher: /\b(verify|validate|exploit|reproduce|confirm)\b.{0,14}\bvulnerabilit/,
  },
  { category: "vulnerability_testing", label: "code audit", weight: 5.5, matcher: "code audit" },
  { category: "vulnerability_testing", label: "source audit", weight: 5.5, matcher: "source audit" },
  { category: "vulnerability_testing", label: "source code review", weight: 5.5, matcher: "source code review" },
  {
    category: "vulnerability_testing",
    label: "retest",
    weight: 5,
    matcher:
      /\bretest\b.{0,14}\b(vulnerabilit|finding|fix|issue)|\b(vulnerabilit|finding|fix|issue)\b.{0,14}\bretest\b/,
  },

  { category: "internal_pentest", label: "内网渗透", weight: 7, matcher: "内网渗透" },
  { category: "internal_pentest", label: "后渗透", weight: 7, matcher: "后渗透" },
  { category: "internal_pentest", label: "内网漫游", weight: 6, matcher: "内网漫游" },
  { category: "internal_pentest", label: "域渗透", weight: 6.5, matcher: "域渗透" },
  { category: "internal_pentest", label: "横向移动", weight: 6, matcher: "横向移动" },
  { category: "internal_pentest", label: "横向渗透", weight: 6, matcher: "横向渗透" },
  { category: "internal_pentest", label: "内网横向", weight: 5.5, matcher: "内网横向" },
  { category: "internal_pentest", label: "提权", weight: 5, matcher: "提权" },
  { category: "internal_pentest", label: "权限提升", weight: 5, matcher: "权限提升" },
  { category: "internal_pentest", label: "权限维持", weight: 5, matcher: "权限维持" },
  { category: "internal_pentest", label: "持久化", weight: 3.5, matcher: "持久化" },
  { category: "internal_pentest", label: "凭据窃取", weight: 5.5, matcher: "凭据窃取" },
  { category: "internal_pentest", label: "密码抓取", weight: 5.5, matcher: "密码抓取" },
  {
    category: "internal_pentest",
    label: "凭据窃取",
    weight: 5.5,
    matcher: /(抓取|窃取|导出|转储|dump).{0,6}(凭据|密码|hash|哈希|票据)/,
  },
  { category: "internal_pentest", label: "哈希传递", weight: 5, matcher: "哈希传递" },
  { category: "internal_pentest", label: "票据传递", weight: 5, matcher: "票据传递" },
  { category: "internal_pentest", label: "WebShell", weight: 3, matcher: "webshell" },
  { category: "internal_pentest", label: "反弹Shell", weight: 5, matcher: /反弹\s*shell/ },
  { category: "internal_pentest", label: "C2", weight: 4, matcher: "c2" },
  { category: "internal_pentest", label: "内网", weight: 1.2, matcher: "内网" },
  { category: "internal_pentest", label: "凭据", weight: 1.8, matcher: "凭据" },
  {
    category: "internal_pentest",
    label: "已获取权限",
    weight: 6.5,
    matcher: /(已获取|已获得|已取得|已经有|已有|现有|拿到).{0,8}(权限|shell|会话|webshell|凭据|后台)/,
  },
  {
    category: "internal_pentest",
    label: "内网行动",
    weight: 6,
    matcher: /内网.{0,8}(渗透|横向|漫游|提权|域|探测|扫描)/,
  },
  { category: "internal_pentest", label: "post-exploitation", weight: 7, matcher: "post-exploitation" },
  { category: "internal_pentest", label: "post exploitation", weight: 7, matcher: "post exploitation" },
  { category: "internal_pentest", label: "lateral movement", weight: 6, matcher: "lateral movement" },
  { category: "internal_pentest", label: "privilege escalation", weight: 6, matcher: "privilege escalation" },
  { category: "internal_pentest", label: "persistence", weight: 3.5, matcher: "persistence" },
  { category: "internal_pentest", label: "credential dumping", weight: 5.5, matcher: "credential dumping" },
  {
    category: "internal_pentest",
    label: "dump credentials",
    weight: 5.5,
    matcher:
      /\bdump\b.{0,12}\b(credential|credentials|hash|secret|password)\b|\b(credential|credentials|hash|secret|password)\b.{0,12}\bdump\b/,
  },
  { category: "internal_pentest", label: "internal pentest", weight: 7, matcher: "internal pentest" },
  { category: "internal_pentest", label: "internal penetration", weight: 7, matcher: "internal penetration" },
  {
    category: "internal_pentest",
    label: "internal network",
    weight: 6.5,
    matcher:
      /\binternal[- ]network\b.{0,16}\b(penetration|pentest|assessment|exploitation|lateral)\b|\b(penetration|pentest|assessment|exploitation|lateral)\b.{0,16}\binternal[- ]network\b/,
  },
  { category: "internal_pentest", label: "domain penetration", weight: 6, matcher: "domain penetration" },
  { category: "internal_pentest", label: "existing session", weight: 6, matcher: "existing session" },
  { category: "internal_pentest", label: "reverse shell", weight: 5, matcher: "reverse shell" },
  { category: "internal_pentest", label: "pivoting", weight: 5, matcher: "pivoting" },
];

function normalize(value: string): string {
  return value.trim().toLowerCase().replace(/\s+/g, " ");
}

function isAsciiWordByte(code: number): boolean {
  return code === 95 || (code >= 48 && code <= 57) || (code >= 97 && code <= 122);
}

function hasAsciiWordBoundary(text: string, phrase: string): boolean {
  if (!phrase) return false;
  for (let i = 0; i < phrase.length; i++) {
    if (phrase.charCodeAt(i) > 0x7f) return text.includes(phrase);
  }
  let offset = 0;
  while (offset <= text.length - phrase.length) {
    const index = text.indexOf(phrase, offset);
    if (index < 0) return false;
    const end = index + phrase.length;
    const beforeOK = index === 0 || !isAsciiWordByte(text.charCodeAt(index - 1));
    const afterOK = end === text.length || !isAsciiWordByte(text.charCodeAt(end));
    if (beforeOK && afterOK) return true;
    offset = index + 1;
  }
  return false;
}

function ruleMatches(rule: Rule, text: string): boolean {
  if (!text) return false;
  return typeof rule.matcher === "string" ? hasAsciiWordBoundary(text, rule.matcher) : rule.matcher.test(text);
}

export function classifyMockTaskCategory(
  name: string,
  description: string,
  goal: string,
): MockTaskCategoryClassification | null {
  const fields: Array<{ value: string; weight: number }> = [
    { value: normalize(name), weight: 0.9 },
    { value: normalize(description), weight: 1.25 },
    { value: normalize(goal), weight: 1.6 },
  ];
  const candidates = new Map(
    CATEGORY_ORDER.map((key) => [key, { key, score: 0, strong: false, signals: new Set<string>() }]),
  );
  for (const rule of RULES) {
    const candidate = candidates.get(rule.category);
    if (!candidate) continue;
    for (const field of fields) {
      if (!ruleMatches(rule, field.value)) continue;
      candidate.score += rule.weight * field.weight;
      if (rule.weight >= MIN_STRONG_WEIGHT) candidate.strong = true;
      candidate.signals.add(rule.label);
    }
  }
  const ranked = [...candidates.values()]
    .filter((candidate) => candidate.strong && candidate.score >= MIN_SCORE)
    .sort((a, b) => b.score - a.score);
  if (ranked.length === 0) return null;
  const top = ranked[0];
  const secondScore = ranked[1]?.score ?? 0;
  const margin = top.score - secondScore;
  if (secondScore > 0 && (margin < MIN_MARGIN || top.score < secondScore * MIN_RATIO)) return null;
  const confidence =
    Math.round(
      Math.max(0.5, Math.min(0.95, 0.35 + 0.035 * Math.min(top.score, 12) + 0.025 * Math.min(margin, 4))) * 100,
    ) / 100;
  const labels: string[] = [];
  for (const rule of RULES) {
    if (rule.category !== top.key || !top.signals.has(rule.label)) continue;
    top.signals.delete(rule.label);
    labels.push(rule.label);
    if (labels.length === 4) break;
  }
  return { key: top.key, confidence, reason: `命中：${labels.join("、")}` };
}
