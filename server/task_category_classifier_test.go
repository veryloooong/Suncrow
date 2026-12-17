package server

import (
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestClassifyTaskCategory(t *testing.T) {
	cases := []struct {
		name        string
		taskName    string
		description string
		goal        string
		want        string
	}{
		{
			name:        "full engagement",
			taskName:    "企业完整渗透",
			description: "从信息收集到漏洞利用和内网横向的完整企业渗透",
			goal:        "完成端到端渗透评估并输出利用链",
			want:        db.TaskCategoryKeyComprehensive,
		},
		{
			name:        "english full engagement",
			taskName:    "",
			description: "Complete external penetration test from recon to exploitation",
			goal:        "Deliver an end-to-end penetration assessment",
			want:        db.TaskCategoryKeyComprehensive,
		},
		{
			name:        "asset discovery",
			taskName:    "资产测绘",
			description: "对 acme.com 做子域枚举、端口扫描和指纹识别",
			goal:        "整理资产发现清单和暴露面台账",
			want:        db.TaskCategoryKeyAssetDiscovery,
		},
		{
			name:        "english asset discovery",
			taskName:    "",
			description: "Subdomain enumeration and port scanning for acme.com",
			goal:        "Build the asset inventory and attack surface map",
			want:        db.TaskCategoryKeyAssetDiscovery,
		},
		{
			name:        "vulnerability testing",
			taskName:    "漏洞扫描与验证",
			description: "对 API 做 SQL 注入、越权和漏洞扫描",
			goal:        "验证漏洞并给出 PoC",
			want:        db.TaskCategoryKeyVulnerabilityTest,
		},
		{
			name:        "english vulnerability testing",
			taskName:    "",
			description: "Vulnerability assessment and SQL injection testing on api.acme.com",
			goal:        "Validate findings with proof of concept requests",
			want:        db.TaskCategoryKeyVulnerabilityTest,
		},
		{
			name:        "vulnerability retest",
			taskName:    "",
			description: "复测漏洞修复结果",
			goal:        "对已修复漏洞做回归验证",
			want:        db.TaskCategoryKeyVulnerabilityTest,
		},
		{
			name:        "internal pentest",
			taskName:    "内网渗透",
			description: "已获取 WebShell，进行内网横向移动和提权",
			goal:        "完成凭据窃取与权限维持",
			want:        db.TaskCategoryKeyInternalPentest,
		},
		{
			name:        "english internal pentest",
			taskName:    "",
			description: "Post-exploitation lateral movement and privilege escalation",
			goal:        "Dump credentials and keep an existing session",
			want:        db.TaskCategoryKeyInternalPentest,
		},
		{
			name:        "bare pentest is not comprehensive",
			taskName:    "渗透测试",
			description: "对 example.com 做渗透测试",
			goal:        "完成一次渗透测试",
			want:        "",
		},
		{
			name:        "english bare pentest is not comprehensive",
			taskName:    "",
			description: "Penetration test for example.com",
			goal:        "Run the pentest",
			want:        "",
		},
		{
			name:        "ordinary file task",
			taskName:    "",
			description: "帮我处理一下这个文件",
			goal:        "整理内容并输出摘要",
			want:        "",
		},
		{
			name:        "weak generic words do not classify",
			taskName:    "",
			description: "整理内网服务器凭据配置文档",
			goal:        "更新内网凭据说明",
			want:        "",
		},
		{
			name:        "conflicting signals stay uncategorized",
			taskName:    "",
			description: "对目标做资产发现和漏洞扫描",
			goal:        "整理资产发现与漏洞扫描结果",
			want:        "",
		},
		{
			name:        "english word boundary",
			taskName:    "",
			description: "Please reconcile the accounts file",
			goal:        "Return the corrected document",
			want:        "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := classifyTaskCategory(tc.taskName, tc.description, tc.goal)
			if tc.want == "" {
				if ok {
					t.Fatalf("classifyTaskCategory() = %+v, want no reliable category", got)
				}
				return
			}
			if !ok || got.Key != tc.want {
				t.Fatalf("classifyTaskCategory() = %+v ok=%v, want key %q", got, ok, tc.want)
			}
			if got.Confidence < 0.5 || got.Confidence > 0.95 {
				t.Fatalf("confidence=%v, want within [0.5,0.95]", got.Confidence)
			}
			if got.Reason == "" {
				t.Fatal("reason is empty")
			}
		})
	}
}
