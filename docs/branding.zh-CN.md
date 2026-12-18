# 品牌标识与主题预设

Suncrow 使用“四鸟逐日”标识：四只鸟围绕暖色日核旋转，外侧是一圈细环。当前版本为
**铜质浮雕（Burnished Copper Relief）**，以实心铜色块、雕刻状羽纹和发亮的核心取代了早期
的线框描边。该标识用于登录页、初始化页、侧边栏和 README。

![Suncrow 标识](../web/public/logo.svg)

## 资源说明

| 路径 | 用途 |
| --- | --- |
| `web/public/logo.svg` | 标识的唯一源文件，修改从这里开始。 |
| `web/public/logo.png` | 512×512 位图回退，用于旧渲染器和 README 预览。 |
| `web/public/logo.webp` | 512×512 WebP 回退，质量 92。 |
| `web/src/app/icon.png` | Next.js 应用图标，必须与 `logo.png` 完全一致。 |
| `web/src/app/favicon.ico` | 浏览器标签页图标，包含 16、32、48、64 px 四档。 |

修改标识时请遵守以下规则：

- 所有位图都从 SVG 重新生成，不要放大旧 PNG。
- favicon 的每一档都应直接从 SVG 渲染。把 512 px PNG 缩小到 16 px 会产生发虚或带色边的
  图标。
- `logo.png`、`logo.webp`、`icon.png`、`favicon.ico` 必须一起更新，否则登录页、侧边栏、
  安装图标和标签页图标会不一致。
- 提交前在深色背景上检查透明边缘。

Next.js 会给输出的图标 URL 附加内容哈希，因此新构建通常会产生新地址。但已经打开的标签页
可能继续显示旧图标，需要刷新或关闭后重新打开。浏览器自动化扩展也可能在标签页上叠加自己的
徽标；那是扩展界面，不是 Suncrow 的 favicon。

## 主题预设

主题预设位于 `web/src/styles/presets/`，列表由 `web/src/lib/preferences/theme.ts` 生成。
默认偏好仍是原来的中性主题：`theme_preset = "default"`，亮色模式。

| 值 | 风格 |
| --- | --- |
| `default` | Suncrow Mono：中性黑白灰，作为默认配色。 |
| `suncrow-signal` | Suncrow Signal：高对比红橙色强调和硬朗边界。 |
| `suncrow-aurora` | Suncrow Aurora：深色底配亮青色强调。 |
| `suncrow-iris` | Suncrow Iris：柔和紫色强调和圆润表面。 |
| `suncrow-cyan` | 冷青色强调，保留中性明暗底。 |
| `suncrow-gold` | 与铜质标识呼应的暖铜 / 金色配色。 |
| `suncrow-dawn` | 玫瑰与蜜桃色的晨光，搭配暖象牙底色。 |
| `suncrow-jade` | 安静的茶绿与松柏色，带一点矿物冷感。 |
| `suncrow-dusk` | 靛蓝与紫色暮光，叠加柔和的蓝紫微光。 |
| `suncrow-ember` | 陶土红与余烬橙，落在温暖的石质底色上。 |
| `suncrow-citrus` | Suncrow Citrus：橙色强调，整体更轻快。 |

每个预设都同时提供亮色和深色令牌。预设只改变 CSS 自定义属性（颜色、边框、阴影和图表色），
不会改变路由、数据、权限或组件行为。所选预设保存在客户端 Cookie 中，并由主题启动脚本在
首屏绘制前应用。

全部 11 套主题的亮色 / 深色对比截图存放在 `screenshots/v2/themes/`；README 的“界面主题”一节
以可折叠画廊的形式嵌入了这些图片，新增预设时请同步补一张对比图。

10 个 `suncrow-*` 预设的显示名统一为 `Suncrow <语义名>`，内部 `value` 使用同名 slug
（例如 `suncrow-aurora`、`suncrow-citrus`、`suncrow-iris`、`suncrow-signal`）；默认中性
主题为了兼容旧 Cookie 保留内部值 `default`，显示名为 Suncrow Mono。改名前的主题 Cookie
（`neon`、`tangerine`、`soft-pop`、`brutalist`）会由启动脚本映射到新值并自动改写。

11 套主题现在全部使用 `web/src/styles/suncrow-family.css` 的共享完成度，预设文件只负责
颜色和表面令牌。共享层统一覆盖侧栏选中、卡片、按钮、标签页、额度条和选区；
`SUNCROW_FAMILY_PRESETS` 直接跟随生成的主题值列表，新增预设无需再单独维护家族名单。
完整审查与落地记录见 [`theme-audit.zh-CN.md`](theme-audit.zh-CN.md)。

登录页使用 `web/src/styles/login.css` 里的 `--login-card-radius` 和
`--login-card-shadow`。主登录页与 SSO 页统一复用这组变量，所有主题共用 `0.625rem`
圆角，阴影由当前主题的 `--primary` 推导；品牌区深色底也按当前主题主色着色，不再固定为
暖黑色。

## 新增预设

1. 新建 `web/src/styles/presets/<value>.css`。
2. 写入生成器需要的头部注释：

   ```css
   /*
   label: 显示名称
   value: display-name
   */
   ```

3. 在 `:root[data-theme-preset="display-name"]` 下定义亮色配色，在
   `.dark:root[data-theme-preset="display-name"]` 下定义深色配色，并为
   `--background`、`--card`、`--foreground`、`--primary`、`--sidebar`、
   `--sidebar-accent`、`--border` 提供具体值（可引用同块内其他令牌）。所有已注册预设
   自动使用共享完成度；同时要在生成器的 `GROUP_BY_VALUE` 中为它指定
   `neutral` / `cool` / `warm` 分组。
4. 沿用默认主题的语义令牌名称（`--background`、`--foreground`、`--card`、`--primary`、
   `--sidebar-*`、`--chart-*`、各类阴影等），不要在组件中写死颜色。
5. 在 `web/src/app/globals.css` 中导入新的预设 CSS 文件。
6. 在 `web/` 目录执行 `npm run generate:presets`，更新生成的预设列表。
7. 在亮色和深色模式下分别检查新预设，然后执行：

   ```bash
   npm run test:themes
   npx tsc --noEmit -p tsconfig.json
   npm run build
   ```
