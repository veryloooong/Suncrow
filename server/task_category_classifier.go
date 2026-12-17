package server

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/LCUstiEcho/suncrow/db"
)

const (
	taskCategoryClassifierVersion = "rules-v1"
	minTaskCategoryScore          = 3.2
	minTaskCategoryMargin         = 1.2
	minTaskCategoryRatio          = 1.15
	// A category needs at least one concrete signal. Generic words such as
	// "漏洞", "内网" or "渗透测试" must not accumulate into a reliable label.
	minTaskCategoryStrongWeight = 4.5
)

type taskCategoryClassification struct {
	Key        string
	Confidence float64
	Reason     string
}

type taskCategoryRule struct {
	category string
	label    string
	weight   float64
	phrase   string
	pattern  *regexp.Regexp
}

type taskCategoryText struct {
	value  string
	weight float64
}

type taskCategoryCandidate struct {
	key     string
	score   float64
	strong  bool
	signals map[string]struct{}
}

var taskCategoryOrder = []string{
	db.TaskCategoryKeyComprehensive,
	db.TaskCategoryKeyAssetDiscovery,
	db.TaskCategoryKeyVulnerabilityTest,
	db.TaskCategoryKeyInternalPentest,
}

var taskCategoryRules = []taskCategoryRule{
	// 综合渗透 requires an explicit end-to-end / full-scope / multi-stage
	// signal. A bare "渗透测试" / "pentest" is intentionally not a rule.
	{category: db.TaskCategoryKeyComprehensive, label: "完整渗透", weight: 10, pattern: mustCategoryPattern(`(完整|综合|全面|整体|端到端|全流程|全链路).{0,10}(渗透|攻防|安全测试|安全评估|安全巡检)`)},
	{category: db.TaskCategoryKeyComprehensive, label: "端到端流程", weight: 9, pattern: mustCategoryPattern(`(从|由).{0,10}(信息收集|资产发现|侦察).{0,16}(到|至).{0,10}(内网|后渗透|横向|利用|漏洞|提权)`)},
	{category: db.TaskCategoryKeyComprehensive, label: "综合渗透", weight: 9, pattern: mustCategoryPattern(`\b(end[- ]to[- ]end|full[- ]scope|comprehensive|full[- ]chain)\b.{0,24}\b(penetration|pentest|assessment|security test)\b|\b(penetration|pentest|assessment|security test)\b.{0,24}\b(end[- ]to[- ]end|full[- ]scope|comprehensive|full[- ]chain)\b`)},
	{category: db.TaskCategoryKeyComprehensive, label: "完整测试", weight: 10, pattern: mustCategoryPattern(`\b(complete|full)\b.{0,20}\b(penetration|pentest|assessment|security test)\b`)},
	{category: db.TaskCategoryKeyComprehensive, label: "多阶段", weight: 7, pattern: mustCategoryPattern(`多阶段.{0,10}(渗透|测试|评估|攻防|利用)|(渗透|测试|评估|攻防|利用).{0,10}多阶段`)},
	{category: db.TaskCategoryKeyComprehensive, label: "多阶段流程", weight: 7, pattern: mustCategoryPattern(`\bmulti[- ]stage\b.{0,16}\b(penetration|pentest|assessment|attack|testing)\b|\b(penetration|pentest|assessment|attack|testing)\b.{0,16}\bmulti[- ]stage\b`)},

	{category: db.TaskCategoryKeyAssetDiscovery, label: "信息收集", weight: 5, phrase: "信息收集"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "情报收集", weight: 5, phrase: "情报收集"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "暴露面", weight: 4.5, phrase: "暴露面"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "攻击面", weight: 4, phrase: "攻击面"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "子域枚举", weight: 5.5, pattern: mustCategoryPattern(`子域名?.{0,4}(枚举|收集|发现|爆破|测绘|扫描|探测)|(枚举|收集|发现|爆破|测绘|扫描|探测).{0,4}子域名?`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "端口探测", weight: 5.5, pattern: mustCategoryPattern(`端口.{0,4}(扫描|发现|探测|识别)|(扫描|探测|识别).{0,4}端口`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "指纹识别", weight: 4.5, pattern: mustCategoryPattern(`指纹.{0,4}(识别|探测|收集|采集)|(识别|探测|收集|采集).{0,4}指纹`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "资产测绘", weight: 5.5, pattern: mustCategoryPattern(`(资产|暴露面|攻击面).{0,6}(发现|测绘|梳理|收集|探测|盘点|清点)|(发现|测绘|梳理|收集|探测|盘点|清点).{0,6}(资产|暴露面|攻击面)`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "asset discovery", weight: 6, phrase: "asset discovery"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "asset inventory", weight: 6, phrase: "asset inventory"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "asset mapping", weight: 5, phrase: "asset mapping"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "reconnaissance", weight: 5, phrase: "reconnaissance"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "recon", weight: 4.5, phrase: "recon"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "OSINT", weight: 6, phrase: "osint"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "open-source intelligence", weight: 5.5, phrase: "open-source intelligence"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "subdomain", weight: 4, phrase: "subdomain"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "subdomains", weight: 4, phrase: "subdomains"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "subdomain enumeration", weight: 6, pattern: mustCategoryPattern(`\b(subdomain|subdomains)\b.{0,12}\b(enumeration|enumerate|bruteforce|discovery|discover|scan|scanning)\b|\b(enumeration|enumerate|bruteforce|discovery|discover|scan|scanning)\b.{0,12}\b(subdomain|subdomains)\b`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "dns enumeration", weight: 5.5, phrase: "dns enumeration"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "port scan", weight: 5.5, pattern: mustCategoryPattern(`\b(port scan|port scanning|scan ports|scanning ports)\b|\b(scan|scanning|discover|discovery)\b.{0,10}\bports?\b|\bports?\b.{0,10}\b(scan|scanning|discover|discovery)\b`)},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "fingerprinting", weight: 4.5, phrase: "fingerprinting"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "information gathering", weight: 5, phrase: "information gathering"},
	{category: db.TaskCategoryKeyAssetDiscovery, label: "attack surface", weight: 4.5, phrase: "attack surface"},

	{category: db.TaskCategoryKeyVulnerabilityTest, label: "安全扫描", weight: 4.5, phrase: "安全扫描"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "风险扫描", weight: 4.5, phrase: "风险扫描"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "漏洞评估", weight: 5.5, pattern: mustCategoryPattern(`(扫描|检测|评估|分析|测试|验证|复现|利用|挖掘).{0,8}(漏洞|风险)|(漏洞|风险).{0,8}(扫描|检测|评估|分析|测试|挖掘|验证|复现|利用|复测|重测|修复验证)`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "复测", weight: 5.5, pattern: mustCategoryPattern(`(复测|重测).{0,6}(漏洞|修复|风险)`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "回归验证", weight: 5, pattern: mustCategoryPattern(`(漏洞|修复|风险).{0,6}(回归验证|回归测试)`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "代码审计", weight: 5.5, phrase: "代码审计"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "源码审计", weight: 5.5, phrase: "源码审计"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "代码审查", weight: 5.5, pattern: mustCategoryPattern(`(审计|审查).{0,6}(源码|代码|源代码)|(源码|代码|源代码).{0,6}(审计|审查)`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "业务逻辑漏洞", weight: 5.5, pattern: mustCategoryPattern(`业务逻辑.{0,4}(漏洞|缺陷|测试|验证)`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "弱口令", weight: 5, phrase: "弱口令"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "PoC", weight: 5.5, phrase: "poc"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "proof of concept", weight: 5.5, phrase: "proof of concept"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "exploit", weight: 4.5, phrase: "exploit"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "exploitation", weight: 4.5, phrase: "exploitation"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "SQL注入", weight: 6, pattern: mustCategoryPattern(`sql\s*注入`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "SQL injection", weight: 6, pattern: mustCategoryPattern(`sql\s+injection`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "XSS", weight: 5, phrase: "xss"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "SSRF", weight: 5, phrase: "ssrf"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "CSRF", weight: 5, phrase: "csrf"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "RCE", weight: 5, phrase: "rce"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "IDOR", weight: 5, phrase: "idor"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "XXE", weight: 5, phrase: "xxe"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "SSTI", weight: 5, phrase: "ssti"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "越权", weight: 4.5, phrase: "越权"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "认证绕过", weight: 5, phrase: "认证绕过"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "权限绕过", weight: 5, phrase: "权限绕过"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "命令执行", weight: 5, phrase: "命令执行"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "文件上传", weight: 4.5, phrase: "文件上传"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "反序列化", weight: 5, phrase: "反序列化"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "信息泄露", weight: 4, phrase: "信息泄露"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "信息泄漏", weight: 4, phrase: "信息泄漏"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "CVE", weight: 6, pattern: mustCategoryPattern(`\bcve-\d{4}-\d+\b`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "CWE", weight: 5, pattern: mustCategoryPattern(`\bcwe-\d+\b`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability scan", weight: 6, phrase: "vulnerability scan"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability scanning", weight: 6, phrase: "vulnerability scanning"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability assessment", weight: 6, phrase: "vulnerability assessment"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability testing", weight: 5.5, phrase: "vulnerability testing"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability", weight: 2.2, pattern: mustCategoryPattern(`\bvulnerabilit(y|ies)\b`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "vulnerability scan", weight: 5.5, pattern: mustCategoryPattern(`\bscan\b.{0,14}\bvulnerabilit|\bvulnerabilit(y|ies)\b.{0,14}\bscan\b`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "verify vulnerability", weight: 5, pattern: mustCategoryPattern(`\b(verify|validate|exploit|reproduce|confirm)\b.{0,14}\bvulnerabilit`)},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "code audit", weight: 5.5, phrase: "code audit"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "source audit", weight: 5.5, phrase: "source audit"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "source code review", weight: 5.5, phrase: "source code review"},
	{category: db.TaskCategoryKeyVulnerabilityTest, label: "retest", weight: 5, pattern: mustCategoryPattern(`\bretest\b.{0,14}\b(vulnerabilit|finding|fix|issue)|\b(vulnerabilit|finding|fix|issue)\b.{0,14}\bretest\b`)},

	{category: db.TaskCategoryKeyInternalPentest, label: "内网渗透", weight: 7, phrase: "内网渗透"},
	{category: db.TaskCategoryKeyInternalPentest, label: "后渗透", weight: 7, phrase: "后渗透"},
	{category: db.TaskCategoryKeyInternalPentest, label: "内网漫游", weight: 6, phrase: "内网漫游"},
	{category: db.TaskCategoryKeyInternalPentest, label: "域渗透", weight: 6.5, phrase: "域渗透"},
	{category: db.TaskCategoryKeyInternalPentest, label: "横向移动", weight: 6, phrase: "横向移动"},
	{category: db.TaskCategoryKeyInternalPentest, label: "横向渗透", weight: 6, phrase: "横向渗透"},
	{category: db.TaskCategoryKeyInternalPentest, label: "内网横向", weight: 5.5, phrase: "内网横向"},
	{category: db.TaskCategoryKeyInternalPentest, label: "提权", weight: 5, phrase: "提权"},
	{category: db.TaskCategoryKeyInternalPentest, label: "权限提升", weight: 5, phrase: "权限提升"},
	{category: db.TaskCategoryKeyInternalPentest, label: "权限维持", weight: 5, phrase: "权限维持"},
	{category: db.TaskCategoryKeyInternalPentest, label: "持久化", weight: 3.5, phrase: "持久化"},
	{category: db.TaskCategoryKeyInternalPentest, label: "凭据窃取", weight: 5.5, phrase: "凭据窃取"},
	{category: db.TaskCategoryKeyInternalPentest, label: "密码抓取", weight: 5.5, phrase: "密码抓取"},
	{category: db.TaskCategoryKeyInternalPentest, label: "凭据窃取", weight: 5.5, pattern: mustCategoryPattern(`(抓取|窃取|导出|转储|dump).{0,6}(凭据|密码|hash|哈希|票据)`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "哈希传递", weight: 5, phrase: "哈希传递"},
	{category: db.TaskCategoryKeyInternalPentest, label: "票据传递", weight: 5, phrase: "票据传递"},
	{category: db.TaskCategoryKeyInternalPentest, label: "WebShell", weight: 3, phrase: "webshell"},
	{category: db.TaskCategoryKeyInternalPentest, label: "反弹Shell", weight: 5, pattern: mustCategoryPattern(`反弹\s*shell`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "C2", weight: 4, phrase: "c2"},
	{category: db.TaskCategoryKeyInternalPentest, label: "内网", weight: 1.2, phrase: "内网"},
	{category: db.TaskCategoryKeyInternalPentest, label: "凭据", weight: 1.8, phrase: "凭据"},
	{category: db.TaskCategoryKeyInternalPentest, label: "已获取权限", weight: 6.5, pattern: mustCategoryPattern(`(已获取|已获得|已取得|已经有|已有|现有|拿到).{0,8}(权限|shell|会话|webshell|凭据|后台)`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "内网行动", weight: 6, pattern: mustCategoryPattern(`内网.{0,8}(渗透|横向|漫游|提权|域|探测|扫描)`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "post-exploitation", weight: 7, phrase: "post-exploitation"},
	{category: db.TaskCategoryKeyInternalPentest, label: "post exploitation", weight: 7, phrase: "post exploitation"},
	{category: db.TaskCategoryKeyInternalPentest, label: "lateral movement", weight: 6, phrase: "lateral movement"},
	{category: db.TaskCategoryKeyInternalPentest, label: "privilege escalation", weight: 6, phrase: "privilege escalation"},
	{category: db.TaskCategoryKeyInternalPentest, label: "persistence", weight: 3.5, phrase: "persistence"},
	{category: db.TaskCategoryKeyInternalPentest, label: "credential dumping", weight: 5.5, phrase: "credential dumping"},
	{category: db.TaskCategoryKeyInternalPentest, label: "dump credentials", weight: 5.5, pattern: mustCategoryPattern(`\bdump\b.{0,12}\b(credential|credentials|hash|secret|password)\b|\b(credential|credentials|hash|secret|password)\b.{0,12}\bdump\b`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "internal pentest", weight: 7, phrase: "internal pentest"},
	{category: db.TaskCategoryKeyInternalPentest, label: "internal penetration", weight: 7, phrase: "internal penetration"},
	{category: db.TaskCategoryKeyInternalPentest, label: "internal network", weight: 6.5, pattern: mustCategoryPattern(`\binternal[- ]network\b.{0,16}\b(penetration|pentest|assessment|exploitation|lateral)\b|\b(penetration|pentest|assessment|exploitation|lateral)\b.{0,16}\binternal[- ]network\b`)},
	{category: db.TaskCategoryKeyInternalPentest, label: "domain penetration", weight: 6, phrase: "domain penetration"},
	{category: db.TaskCategoryKeyInternalPentest, label: "existing session", weight: 6, phrase: "existing session"},
	{category: db.TaskCategoryKeyInternalPentest, label: "reverse shell", weight: 5, phrase: "reverse shell"},
	{category: db.TaskCategoryKeyInternalPentest, label: "pivoting", weight: 5, phrase: "pivoting"},
}

func mustCategoryPattern(expression string) *regexp.Regexp {
	return regexp.MustCompile(expression)
}

func normalizeTaskCategoryText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func isASCIIWordByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func hasASCIIWordBoundary(text, phrase string) bool {
	if phrase == "" {
		return false
	}
	ascii := true
	for i := 0; i < len(phrase); i++ {
		if phrase[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if !ascii {
		return strings.Contains(text, phrase)
	}
	for offset := 0; offset <= len(text)-len(phrase); {
		index := strings.Index(text[offset:], phrase)
		if index < 0 {
			return false
		}
		index += offset
		end := index + len(phrase)
		beforeOK := index == 0 || !isASCIIWordByte(text[index-1])
		afterOK := end == len(text) || !isASCIIWordByte(text[end])
		if beforeOK && afterOK {
			return true
		}
		offset = index + 1
	}
	return false
}

func taskCategoryRuleMatches(rule taskCategoryRule, text string) bool {
	if text == "" {
		return false
	}
	if rule.pattern != nil {
		return rule.pattern.MatchString(text)
	}
	return hasASCIIWordBoundary(text, rule.phrase)
}

func classifyTaskCategory(name, description, goal string) (taskCategoryClassification, bool) {
	fields := []taskCategoryText{
		{value: normalizeTaskCategoryText(name), weight: 0.9},
		{value: normalizeTaskCategoryText(description), weight: 1.25},
		{value: normalizeTaskCategoryText(goal), weight: 1.6},
	}
	candidates := make([]taskCategoryCandidate, len(taskCategoryOrder))
	index := make(map[string]int, len(taskCategoryOrder))
	for i, key := range taskCategoryOrder {
		candidates[i] = taskCategoryCandidate{key: key, signals: map[string]struct{}{}}
		index[key] = i
	}
	for _, rule := range taskCategoryRules {
		for _, field := range fields {
			if !taskCategoryRuleMatches(rule, field.value) {
				continue
			}
			candidate := &candidates[index[rule.category]]
			candidate.score += rule.weight * field.weight
			if rule.weight >= minTaskCategoryStrongWeight {
				candidate.strong = true
			}
			candidate.signals[rule.label] = struct{}{}
		}
	}
	topIndex := -1
	for i := range candidates {
		if !candidates[i].strong {
			continue
		}
		if topIndex < 0 || candidates[i].score > candidates[topIndex].score {
			topIndex = i
		}
	}
	if topIndex < 0 {
		return taskCategoryClassification{}, false
	}
	top := candidates[topIndex]
	if top.score < minTaskCategoryScore {
		return taskCategoryClassification{}, false
	}
	secondScore := 0.0
	for i, candidate := range candidates {
		if i == topIndex || !candidate.strong {
			continue
		}
		if candidate.score > secondScore {
			secondScore = candidate.score
		}
	}
	margin := top.score - secondScore
	if secondScore > 0 && (margin < minTaskCategoryMargin || top.score < secondScore*minTaskCategoryRatio) {
		return taskCategoryClassification{}, false
	}
	confidence := 0.35 + 0.035*math.Min(top.score, 12) + 0.025*math.Min(margin, 4)
	confidence = math.Round(math.Max(0.5, math.Min(0.95, confidence))*100) / 100
	labels := make([]string, 0, len(top.signals))
	for _, rule := range taskCategoryRules {
		if rule.category != top.key {
			continue
		}
		if _, ok := top.signals[rule.label]; !ok {
			continue
		}
		delete(top.signals, rule.label)
		labels = append(labels, rule.label)
		if len(labels) == 4 {
			break
		}
	}
	return taskCategoryClassification{
		Key:        top.key,
		Confidence: confidence,
		Reason:     "命中：" + strings.Join(labels, "、"),
	}, true
}
