# 主题系统审查与优化方案

> 状态：已实施并通过自动化校验（2026-12-18）。
> “审查前实现快照”和“审查问题清单”保留落地前的基线，便于追溯；
> “落地结果”记录当前实现，实际行为仍以源码和验证结果为准。
>
> 相关文档：[品牌标识与主题预设](branding.zh-CN.md) · [文档索引](README.zh-CN.md)

## 范围与方法

本次审查覆盖 11 套主题的亮色 / 深色 Token、全局选择器、共享表面层、登录页、
主题启动与持久化流程、主题选择器、第三方组件接入、数据可视化配色以及现有截图。

审查方式：

- 静态阅读主题注册、启动脚本、Provider、CSS 预设与消费组件；
- 对照 `screenshots/v2/themes/` 中全部 11 套亮色 / 深色截图；
- 用只读脚本计算主色相和关键文字/表面配对的对比度；
- 审查阶段只沉淀结论和计划，随后按优先级落地代码并补充自动化校验。

## 落地结果

- **运行时单一来源**：`PreferencesStoreProvider` 同时监听 `themeMode` 和 `themePreset`；
  `sonner.tsx` 与工作流页面已移除 `next-themes` 依赖，Toast 和 React Flow 直接消费
  `resolvedThemeMode`；React Flow 的 `--xy-*` 变量已映射到主题令牌；启动脚本会校验
  未知 preset 并回退到默认值，同时保留旧 Cookie 别名迁移。
- **统一共享完成度**：`SUNCROW_FAMILY_PRESETS` 直接跟随 `THEME_PRESET_VALUES`，11 套主题
  全部通过 `data-theme-family="suncrow"` 继承 `suncrow-family.css`。侧栏选中、卡片、按钮、
  标签页、额度条和选区不再出现“半套生效”；Mono 暗色的 `--sidebar-primary` 也已回到中性灰。
- **登录页统一**：主登录页与 SSO 页共用 `--login-card-radius` / `--login-card-shadow`；
  阴影由当前 `--primary` 推导，圆角保持 `0.625rem`；品牌区深色底改由主题主色着色，
  冷色 / 暖色主题不再共用固定暖黑底。
- **配色与对比度**：Signal 恢复红色危险语义并改用半透明描边；Iris 柔化边框并恢复阴影；
  Dusk 主色改为明确的靛蓝，与 Iris 的紫罗兰拉开色相；暗色 `background` / `card` /
  `popover` 建立可见层级。抽查的 10 组关键文字 / 表面配对在亮暗模式下均 ≥ 5.5:1。
- **语义令牌与可视化**：新增 `success`、`warning`、`info`、`destructive-foreground`、
  `overlay` 令牌；`status.ts`、导航徽标、任务拦截徽标、总览风险环与研判进度条已接入语义色；
  弹层遮罩统一使用 `bg-overlay`；覆盖图的 tested 描边跟随主题主色，节点类别色保留稳定语义；
  运行时同步 `meta[name="theme-color"]`。
- **主题选择器与快捷切换**：设置中的主题下拉升级为 Neutral / Cool / Warm 分组的预览卡片，
  使用生成器提取的真实亮暗令牌绘制缩略表面；顶栏按钮改为明确的亮 / 暗两态切换，
  `system` 留在 Preferences 中。
- **工具链**：预设生成器会解析并校验分组、主色和预览令牌，支持 `npm run check:themes`；
  新增 `npm run test:themes`，覆盖 CSS 导入、共享层作用域、启动校验、令牌完整性、圆角一致性、
  关键对比度、暗色表面层级和 Dusk / Iris 色相区分。

## 审查前实现快照（已修复）

11 套主题由 1 套默认中性和 10 套 `suncrow-*` 预设组成；全部提供亮色和深色 Token，
通过客户端 Cookie 持久化并由 `ThemeBootScript` 在首屏绘制前应用。

| 主题 | `theme_preset` | 当前归类 | 当前实现 |
| --- | --- | --- | --- |
| Suncrow Mono | `default` | 默认中性主题 | 使用 `web/src/app/globals.css` 的 `:root` / `.dark` 基础 Token，无独立 preset 文件，不带 `data-theme-family` |
| Suncrow Aurora | `suncrow-aurora` | 旧四套 | 独立 preset，自带阴影 Token；不进入 `suncrow` family |
| Suncrow Citrus | `suncrow-citrus` | 旧四套 | 独立 preset，自带阴影/圆角 Token；不进入 `suncrow` family |
| Suncrow Iris | `suncrow-iris` | 旧四套 | 独立 preset，自带阴影/圆角 Token；不进入 `suncrow` family |
| Suncrow Signal | `suncrow-signal` | 旧四套 | 独立 preset，自带阴影/圆角 Token；不进入 `suncrow` family |
| Suncrow Cyan | `suncrow-cyan` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |
| Suncrow Dawn | `suncrow-dawn` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |
| Suncrow Dusk | `suncrow-dusk` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |
| Suncrow Ember | `suncrow-ember` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |
| Suncrow Gold | `suncrow-gold` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |
| Suncrow Jade | `suncrow-jade` | 家族六套 | 只写颜色 Token，继承 `suncrow-family.css` |

旧 Cookie 值 `neon`、`tangerine`、`soft-pop`、`brutalist` 会分别映射到
`suncrow-aurora`、`suncrow-citrus`、`suncrow-iris`、`suncrow-signal`。

### 色相分布

把各主题 `--primary` 转换到近似 HSL 色相后，分布大致如下：

| 色相簇 | 主题 | 观察 |
| --- | --- | --- |
| 无彩色 | Mono | 唯一纯中性主题 |
| 青绿 / 青 / 绿 | Aurora（约 170°）、Cyan（约 190°）、Jade（约 150°） | 三者相邻，但 Cyan 仍可与青绿区分 |
| 蓝 / 紫 | Dusk（约 235°）、Iris（约 240°） | 主色相几乎重合，是最明显的重复 |
| 暖色 | Dawn（约 345°）、Ember（约 10–20°）、Gold（约 35°）、Citrus（约 13°）、Signal（约 360°/0°） | 五套集中，主要依靠表面和边框风格区分 |

### 基础健康度

- 11 套主题全部具备亮色 / 深色 Token，基础语义命名清晰。
- 主题预设在首屏前注入，旧主题值已有迁移映射，现有 11 套截图可作回归基线。
- 所有主题当前实际圆角均为 `0.625rem`；抽查的 10 组关键文字/表面配对对比度均高于
  4.5:1，但部分组合处于 4.73–5.03:1 的边缘。

## 审查问题清单（基线）

### P0：运行时接入与共享完成度

1. **`next-themes` 与项目自有主题系统脱节**
   - `web/src/app/layout.tsx` 没有挂载 `next-themes` 的 `ThemeProvider`，但
     `web/src/components/ui/sonner.tsx` 和
     `web/src/app/(main)/scan/workflows/page.tsx` 仍调用 `useTheme()`。
   - 这两个位置拿不到用户手动选择的亮 / 暗模式，Toast 会退化为跟随系统；工作流
     React Flow 画布的 `colorMode` 也固定为 `"system"`，手动切换主题模式时不跟随。
   - React Flow 也没有把 `--xy-*` 颜色变量映射到当前主题 Token，画布控件、连接线和
     背景仍使用组件库内置的亮 / 暗配色。

2. **主题 preset 的 DOM 同步依赖调用方**
   - `web/src/stores/preferences/preferences-provider.tsx` 的 store 订阅只监听
     `themeMode`；`themePreset` 目前由 `layout-controls.tsx` 在写入 store 前手动调用
     `applyThemePreset()`。
   - 当前入口可用，但这会让未来的主题预览卡片、设置页或快捷入口容易漏掉 DOM 更新。

3. **启动脚本不校验未知 preset**
   - `web/src/scripts/theme-boot.tsx` 只处理旧值映射，不把 Cookie 中的 preset 与当前
     合法列表比对。失效或未知值会在首屏短暂落入未知 `data-theme-preset` 状态，
     依赖 Provider 水合后再回退。

4. **共享完成度只覆盖了一部分主题和一部分组件**
   - `web/src/styles/suncrow-family.css` 中，侧栏选中 / 图标样式使用
     `[data-theme-preset]:not([data-theme-preset="default"])`，对所有 10 套非默认主题生效；
     卡片、按钮、Tab、额度条和选区样式则使用 `[data-theme-family="suncrow"]`，只对家族六套
     生效。
   - 结果是 Aurora、Citrus、Iris、Signal 4 套旧主题拿到了家族侧栏效果，却没有家族卡片 /
     按钮 / Tab / 额度条效果，呈现“半套共享完成度”。
   - Mono 完全不进入 family，因此侧栏选中条、选区颜色等细节也与其余 10 套不同。

5. **登录页适配不完整**
   - `web/src/styles/login.css` 只对 Signal、Aurora、Iris、Citrus 4 套旧主题写了专属阴影；
     Cyan、Dawn、Dusk、Ember、Gold、Jade 和 Mono 仍共用默认阴影。
   - `web/src/app/(auth)/login/sso/page.tsx` 的卡片使用固定 `rounded-2xl shadow-2xl`，
     而主登录页使用 `--login-card-radius` / `--login-card-shadow`，两个入口表面不一致。
   - 主登录页品牌区 `BRAND_BACKDROP` 的基础渐变固定为暖黑 `#0e0b08 → #050404`，
     冷色主题（如 Cyan、Aurora、Dusk）仍落在暖褐色底上，主题色彩表达偏弱。

### P1：语义、配色与可访问性

6. **Signal / Iris 的硬编码语义问题**
   - `web/src/styles/presets/suncrow-signal.css` 把 `--destructive` 设为黑 / 白，删除、
     错误、危险确认等组件会失去红色危险语义；亮色边框为纯黑、暗色为纯白，视觉噪声很重。
   - `web/src/styles/presets/suncrow-iris.css` 亮色边框为纯黑，阴影几乎为零，卡片像被
     黑色描边框住，与其余主题的层次不一致。

7. **Mono 暗色仍残留蓝紫 Token**
   - `web/src/app/globals.css` 中 Mono 亮色 `--sidebar-primary` 为中性灰；
     暗色却是蓝紫色 `oklch(0.488 0.243 264.376)`，与“纯中性 Mono”的定义矛盾。

8. **主题主色相重叠，暗色表面层级偏弱**
   - Dusk 与 Iris 主色相只差数度，选择器里很难区分。
   - 家族六套中，部分主题暗色的 `--background` 与 `--card` 基础明度差很小（例如
     Cyan、Dusk、Gold），目前主要依靠共享层渐变和阴影补层次；若后续移除或减弱渐变，
     卡片与画布会迅速融在一起。
   - Citrus 亮色与暗色复用同一个 `--primary`，暗色模式的层级感弱于其他主题。
   - 默认值的内部 slug 仍为 `default`，与其余 `suncrow-*` 的命名规则不一致；需要兼容
     旧 Cookie 的迁移方案。

9. **可访问性边缘与硬编码状态色**
   - 只读抽查中，Mono 亮色 `muted-foreground/background`、Cyan 亮色
     `accent-foreground/accent`、Signal 亮色 `accent-foreground/accent`、
     Citrus `primary-foreground/primary` 等组合约为 4.73–5.03:1，虽过 4.5:1，
     对 9–11px 小字仍偏紧。
   - 约 91 个前端文件中存在约 1400 处固定 Tailwind 颜色类；其中如
     `web/src/app/(main)/_components/sidebar/nav-main.tsx` 的 `bg-amber-500` +
     `text-white` 小号徽标对比度偏低。状态色虽然应有稳定语义，但应有统一的亮 / 暗 Token，
     而不是散落在页面中。
   - `--chart-1..5` 已经为每套主题定义，但实际被消费的位置很少；概览页风险环
     （`web/src/app/(main)/overview/page.tsx`）和资产覆盖图
     （`web/src/app/(main)/function/tasks/detail/_tabs/coverage-graph-tab.tsx`）使用固定
     hex 色，图表和图谱无法完整表达主题配色。

### P2：交互与长期维护

10. **主题选择器缺少预览和分组**
    - `web/src/app/(main)/_components/sidebar/layout-controls.tsx` 当前是标准 Select 下拉框 +
      10px 主色圆点；11 套主题没有整体表面预览，也没有中性 / 冷色 / 暖色分组。
    - 对第一眼选择来说，仅凭主色圆点和英文名称，Dusk / Iris、Cyan / Aurora 等相近主题
      辨识成本较高。

11. **快捷模式按钮的图标语义与循环顺序不一致**
    - `web/src/app/(main)/_components/sidebar/theme-switcher.tsx` 的循环顺序为
      `light → dark → system`，但图标在亮色显示月亮、暗色显示太阳、系统显示显示器：
      暗色下点太阳实际进入“跟随系统”，系统下点显示器实际切到亮色。

12. **次级主题控件缺少 Token 化**
    - `dialog.tsx`、`drawer.tsx`、`sheet.tsx`、`alert-dialog.tsx` 的遮罩固定
      `bg-black/10`，在深色主题下遮罩反馈偏弱；建议提供 `--overlay` Token。
    - 根布局 metadata 没有 `theme-color`，移动浏览器顶栏 / 状态栏不会跟随主题；
      可在亮暗 / preset 变化时同步更新。

13. **主题生成与验收缺少自动化**
    - `web/src/scripts/generate-theme-presets.ts` 用正则从 CSS 注释提取 `label` / `value` /
      `primary`，只保留主色；预设既混用 hex / oklch / hsl，又混用 31 个家族 Token 与
      约 40 个旧主题 Token。
    - `globals.css` 的 `@import` 列表和 `SUNCROW_FAMILY_PRESETS` 都需手维护；漏一项即可出现
      “列表里有主题但没有样式”或“有样式但不继承共享层”。
    - 当前没有主题一致性测试、对比度门槛和生成结果同步校验。

14. **现有品牌文档存在与实现不一致的表述**
    - 原品牌文档把 Signal 描述为零圆角、Iris 描述为圆润表面，并称所有预设都会获得专属
      登录页表面；实际所有主题当前都使用 `0.625rem` 圆角，`login.css` 也只特判了 4 套旧主题。
    - 本次审查已同步修正品牌文档中的现状描述；后续主题优化落地后，仍需再次更新为新的
      已实施状态。

## 优化方案

### 目标架构

1. **一套 Token 契约，11 套主题共用**
   - 所有主题至少提供一致的语义 Token：基础表面、前景、边框、输入、主色、次色、强调、
     destructive、ring、chart、sidebar、圆角、阴影和遮罩。
   - 共享完成度由单一层管理；推荐 11 套都使用同一套基础完成度，色板作为主要差异。
   - 如果确实需要“硬边 / 柔和”等风格差异，抽象为显式的 `finish` 变体，并同时作用于
     导航、卡片、按钮、Tab、额度条、选区、弹层和登录页，不再出现半套生效。

2. **一套运行时来源**
   - `PreferencesStore` 是主题模式和主题预选的唯一数据源；Provider 同时订阅 `themeMode`
     和 `themePreset`，所有 UI 只改 store，DOM 更新由 Provider 负责。
   - 移除对 `next-themes` 的组件依赖；Toast、React Flow 等消费
     `resolvedThemeMode` / `themePreset`，并把第三方组件的颜色变量映射到主题 Token。

3. **配色与语义分离**
   - 主题色板负责品牌色、表面、边框和维度层次；
   - 成功 / 警告 / 信息 / 危险等状态色保持稳定语义，但统一由亮 / 暗 Token 控制；
   - 分类图表优先使用 `--chart-1..5`，语义状态图表保留固定状态语义并单独校验对比度。

### 第一批（P0）：统一架构与修正在线问题

- **接入第三方组件**：移除 `sonner.tsx` 和 `workflows/page.tsx` 对 `next-themes` 的
  `useTheme()` 依赖，改从 `usePreferencesStore` 读取实际模式；为 React Flow 映射所需
  `--xy-*` 颜色变量（变量名按当前 `@xyflow/react` 版本核对），确保 Toast 和工作流画布
  手动切换亮 / 暗后立即生效。
- **补齐 Provider 同步**：`PreferencesStoreProvider` 监听 `themeMode` 和 `themePreset`，
  统一调用 `applyThemeMode` / `applyThemePreset`；移除调用方手写 DOM 同步的要求。
- **收紧启动脚本**：在 `theme-boot.tsx` 中校验合法 preset 列表，未知值回退到默认主题；
  保留旧 Cookie 别名迁移，并在水合后修正持久化值。
- **统一完成度作用域**：统一侧栏选中、卡片、按钮、Tab、额度条、选区和登录页的完成度
  归属；默认建议 11 套全集共用同一层，避免再出现“4 套只拿一半样式”。
- **修复明确缺陷**：Signal 的 `--destructive` 在亮 / 暗模式都回到危险红色系，边框改为
  带透明度的深浅描边而不是纯黑 / 纯白；Iris 柔化亮色边框并恢复正常阴影；Mono 暗色
  `--sidebar-primary` 回到中性灰；保留当前 `0.625rem` 圆角作为全主题统一值。
- **统一登录页**：主登录页和 SSO 页共用 `--login-card-radius` / `--login-card-shadow`；
  阴影从 `var(--primary)` 泛化推导而不是逐个主题硬编码；品牌区底色改由
  `--background` / `--foreground` / `--primary` 混合，避免冷色主题落在固定暖黑底上。
- **同步文档**：设计落地后更新本文件、`branding*.md`、README 主题说明和测试说明。

### 第二批（P1）：配色、对比度与可视化

- **拉开重复色相**：建议 Dusk 保持深靛蓝（约 230–240°），Iris 调整为更明确的紫罗兰
  （约 280–290°）；Aurora 保持青绿、Cyan 稍微偏天蓝、Jade 保持松柏绿；暖色系中
  Citrus 可增加更明亮的柑橘黄辅助色，与 Ember 的陶土红、Gold 的金铜、
  Signal 的朱红高对比、Dawn 的玫瑰区分。
- **修正暗色层级**：确保 `background` / `card` / `popover` 在暗色下有一眼可辨的明度差，
  不依赖共享层渐变才成立；Citrus 暗色主色适当提亮，保持暗色模式的主动作层级。
- **建立对比度门槛**：普通正文 ≥ 4.5:1；9–11px 小字建议以 ≥ 5.5:1 为目标；焦点环 /
  控件边界按 UI 组件要求检查；把对比度计算加入预设校验脚本。
- **状态色 Token 化**：新增共享的成功 / 警告 / 信息 / 危险等语义 Token（亮暗各一套），
  优先替换共享 Badge、导航徽标、状态表、任务/计划状态和告警组件，再分批处理其余页面；
  先从 `nav-main.tsx` 的 `bg-amber-500` + `text-white` 等低对比组合开始。
- **消费图表 Token**：概览风险环、覆盖图节点 / 边、TREND 图表优先接入 `--chart-*` 或
  经对比度校验的语义色；如需保持固定图表语义，则在文档和测试中显式记录。

### 第三批（P2）：体验与自动化

- **主题预览选择器**：把 Select 下拉升级为按 Neutral / Cool / Warm 分组的预览卡片，
  卡片内展示 `background` / `card` / `primary` / `sidebar-accent` 等真实 Token，跟随当前
  亮 / 暗模式；保留“恢复默认”，让 11 套主题在选择前可见。
- **修正快捷按钮语义**：图标与当前模式或下一动作保持一致；也可把顶栏按钮简化为明确的
  亮 / 暗两态切换，`system` 保留在 Preferences 中，减少循环心智负担。
- **补齐次级 Token**：增加 `--overlay` 遮罩 Token；补充 `theme-color` meta 并在模式 /
  preset 变化时更新，覆盖移动端浏览器外壳。
- **主题工具链**：
  - 用 PostCSS 或结构化主题注册表替代纯正则注释解析；统一颜色格式（优先 OKLCH）；
  - 生成器同时输出列表、预览色、共享标记，并校验 `@import`、family 列表和重复项；
  - 增加 `npm run test:themes`（名称待实现时定）检查元数据、亮暗 Token 对齐、合法颜色、
    必需 Token、关键对比度和生成结果是否与源文件一致；
  - 可选增加 Playwright 截图回归，对 11 套 × 亮暗模式生成基线。
- **规范 `default` 值（可选，需兼容）**：可把 `suncrow-mono` 作为规范值，保留 `default`
  为旧 Cookie 别名；在启动脚本、Provider、生成器和文档中统一处理。若不迁移，需在文档
  中明确它是唯一例外。

## 验收标准

- 11 套主题 × 亮 / 暗两套截图均通过视觉检查，截图与当前实现一致；
- 手动 Light / Dark / System 切换、刷新、旧 Cookie 迁移、未知 Cookie 回退、系统主题变更
  均正常，且无首屏闪烁；
- Toast、React Flow 工作流画布、概览图表、覆盖图、弹层遮罩和登录 / SSO 页都跟随当前
  主题模式与配色；
- 所有主题通过自动化的 Token 完整性、对比度、导入和生成同步校验；
- 主题切换不改变路由、数据、权限、任务执行或 Agent 行为；
- 前端 `tsc --noEmit`、Biome 检查、静态构建和新增主题测试全部通过。

## 相关文件

- 主题注册与状态：`web/src/lib/preferences/theme.ts`、
  `web/src/lib/preferences/theme-utils.ts`、`web/src/scripts/theme-boot.tsx`、
  `web/src/stores/preferences/preferences-provider.tsx`
- 主题界面：`web/src/app/(main)/_components/sidebar/layout-controls.tsx`、
  `web/src/app/(main)/_components/sidebar/theme-switcher.tsx`
- 全局与预设样式：`web/src/app/globals.css`、`web/src/styles/presets/*.css`、
  `web/src/styles/suncrow-family.css`、`web/src/styles/login.css`
- 消费方：`web/src/components/ui/sonner.tsx`、
  `web/src/app/(main)/scan/workflows/page.tsx`、
  `web/src/app/(main)/overview/page.tsx`、
  `web/src/app/(main)/function/tasks/detail/_tabs/coverage-graph-tab.tsx`
- 登录页：`web/src/app/(auth)/login/page.tsx`、`web/src/app/(auth)/login/sso/page.tsx`
- 文档：`docs/branding.zh-CN.md`、`docs/branding.md`、
  `docs/README.zh-CN.md`、`docs/README.md`
