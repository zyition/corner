# corner — UI/UX 重设计方案

状态：**方案，未实现**。这份文件说的是「要变成什么样、为什么」，不含实现代码。
DESIGN.md 仍然是工程契约；两者冲突时，以 DESIGN.md 的约束为准（无外链、SSR 优先、
单二进制、1 GB 机器）。

用户原话：「这个叫 demo 都有点勉强」「很难想象是个 26 年的页面」「需要炫酷一些的展示和动画」。

---

## 0. 症状 → 根因 → 对策

用户给的清单是对的，但每条都是症状。先把根因摊开，否则改一版还是同一个东西。

| 症状 | 根因（不是「太小/太空」这种） | 对策章节 |
|---|---|---|
| 整页窄栏居中，右侧大片空白 | 用**整页宽度**去控制阅读度量。度量本该由栏宽 + 卡片内边距决定，结果把整页缩到 672px，屏幕一大就只剩空白 | §1 布局骨架 |
| 卡片等高等宽同类圆角矩形 | 单列 + 统一 `border-radius` + 统一 padding ⇒ 视觉上必然是「表单」。不规则间距落在 2–4px，**低于人眼在滚动时的分辨阈值** | §1.3、§3.2 |
| 页脚三栏像文档片段 | 三栏 + 各自小标题 + 项目符号列表 = **文档的目录结构**，不是「一个地方」的收尾 | §6 页脚 |
| 首屏标题没有冲击力 | slogan 上限 2.75rem，而它承载全部品牌信息；字号阶梯从 16px 到 44px 只跨了 2.75 倍，没有「一个巨大的东西」 | §3.1、§4 首屏 |
| 深色纯黑+灰、无质感 | 深色只是把浅色反转：`#14140F` 当背景、卡片用灰。缺少**层次**（近黑到近白的 4 档）和**表面**（噪点/纹理） | §3.3 |
| （潜台词）没有「这是 2026 年的页面」的感觉 | 没有动效语言、没有签名细节、字体只有一套系统 serif 兜底 | §5 动效、§3.1 |

一句话原则：

> **一屏里只允许一个巨大的东西、一条动起来的线、一种强调色。**

三条不可谈判的约束（来自 SPEC/DESIGN，方案不能违反）：
1. 不引外链（字体、图标、图片、CDN、分析），一切内联或同源；
2. 首屏内容 SSR，无 JS 可读；JS 只做增强；
3. 单进程 ≤ 1 GB，服务端不缓存页面，客户端新增资源预算 ≤ 40 KB 未压缩 / ≤ 15 KB gzip。

---

## 1. 布局骨架

### 1.1 容器与断点

三段式，只有一个容器类 `.shell`：

| 断点 | 视口 | shell 最大宽 | 两侧留白 | 卡片列数 | 卡片间距 |
|---|---|---|---|---|---|
| S | < 640px | 100% | 20px | 1 | 16–28px |
| M | 640–1023px | 100% | 40px | 2（≥896px 起） | 32px |
| L | 1024–1439px | 1120px | 48px | 2–3 | 40px |
| XL | ≥ 1440px | 1320px | 64px | 3 | 48px |

- 阅读度量：**列宽随断点变化，但正文行宽落在 32–38 个汉字 / 55–70 个西文字符**。3 列时列宽 ≈ 400px，减去卡片内边距 ≈ 360px，正好落在舒适区。屏幕上出现大片「空」的唯一位置是首屏右侧——那是**留白**，不是空白，见 §4。
- 与现状的差别：现在 `--shell: 78rem (1248px)` 在 1024–1280 之间显得偏窄，且在 1440+ 不再增长。改成 1320px 上限 + 40/48/64px 的三档留白，才是「宽屏用好」。
- 例外：`/privacy`、`/feedback`、`/p/{id}`、404/500 用 `narrow` 模式（`max-width: 42rem`），因为它们**只有文字**，宽了反而难读。

### 1.2 卡片如何错落：四种手法对比

| 手法 | 真实效果 | 代价 | 判定 |
|---|---|---|---|
| `grid-template-rows: masonry` | 正是想要的 | **浏览器没实现**（Firefox 实验 flag，Chromium 未表态） | ✗ 不能用 |
| `column-count`（CSS 多列） | 真正的高度自适应瀑布流，零 JS | 内容是**列优先**排序；列首永远对齐；首元素 `margin-top` 被折叠 | ✓ 首页用它 |
| `grid` + 每列不同 `padding-top` | 列首可错开 | 行高按行对齐，卡片高度会被拉平 = 又变回网格 | ✗ |
| JS 分列（round-robin 灌进 N 个 flex 列） | 行优先顺序 + 可逐列偏移 | 需要 JS；列底不齐（最后一行下方留白） | ✓ 历史页用它 |

结论：**同一套卡片，两种排布模式**。

- **wall 模式（首页）**：`column-count: 3`（1/2/3 响应式）+ JS 给第 2、3 列首卡加 `col-b/col-c`（+26px/+52px）。列优先顺序在「一面墙」的语境里不是问题——你本来就不按时间读它。
- **feed 模式（/history、/search 结果）**：JS 按索引 `i % cols` 分配到 N 个列容器，行优先，阅读顺序 = 从左到右、从上到下。列底不齐是瀑布流的正常观感。
- 降级：无 JS ⇒ wall 模式仍由 CSS 完成（列首选齐，可接受）；无 CSS 多列（几乎不存在）⇒ 单列，顺序正确。

### 1.3 间距节奏（这是「不规则」能不能被看见的关键）

现状把不规则做在 2–4px，等于没做。新规则是**8px 基线 + 4 档错落**：

```
卡片竖向：
  padding-top    16 / 24 / 32          (3 档，来自 hash)
  额外上偏移      0 / 12 / 24 / 36      (4 档，来自 hash)  ← 关键：36px 才看得见
  padding-bottom 12 / 16 / 20          (3 档)
  卡片下间距      16 / 22 / 28 / 34     (4 档，来自 hash，用 margin)
  水平左缩进      0 / 10 / 20           (3 档，制造参差的左边缘)
```

由此单张卡片的外部节奏在 **44–102px** 之间变化，相邻两张的差通常 ≥ 12px——滚动时能看出「不是自动排的」。

三条硬规则：
1. **错落必须落在 `padding-top`，不能落在 `margin-top`**（多列布局会折叠掉列首元素的 top margin，这个坑已经踩过一次，见 DESIGN §11.2）。
2. 卡片**不是盒子**：无边框、无圆角、无底色，只有一条 1px 下划线 + 参差的左缩进。控件（输入框、按钮、浮层）才允许有边框盒子。
3. 下划线只出现在**内容下方**，不与左缩进对齐——线的起点参差，是「人工」的视觉证据。

---

## 2. 组件清单与状态矩阵

先定义清楚有哪些东西，动效与视觉才能挂上去。

| 组件 | 状态 | 备注 |
|---|---|---|
| 头 | 默认 / 滚动后（吸顶收缩？） | 方案：**不吸顶**。吸顶会让人一直看到 chrome，削弱首屏 |
| 主题按钮 | auto / light / dark | 图标随态变化，`aria-pressed` 表示是否手动 |
| 语言按钮 | zh / en | 文案显示**另一种**语言，不翻译自己 |
| 首屏 | 默认 / 已写过一句话（有 tally） | |
| 写作区 | 收起 / 展开 / 计数越界 / 提交中 / 失败 / 成功 | 现状缺：成功后的落点动画 |
| 卡片 | 默认 / hover / 已赞 / 刚发布 / 已删除 | |
| 确认浮层 | 打开 / 关闭（Esc / 取消 / 确认） | 原生 `<dialog>`，已被删除流程复用 |
| Toast | 信息 / 错误，自动消失 | |
| 空状态 | 首页 / 历史 / 搜索无结果 | 三种文案，同一种骨架 |
| 分页 | 上一页 / 下一页可用 | |

---

## 3. 视觉语言

### 3.1 字体

**不引外链**。只用系统栈，但把中文断掉的地方补上：

```css
--serif: "Iowan Old Style", "Palatino Linotype", Palatino, "Songti SC",
         "Noto Serif CJK SC", "Source Han Serif SC", "SimSun", Georgia, serif;
--sans:  -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
         "Noto Sans CJK SC", "Microsoft YaHei", Roboto, sans-serif;
--mono:  ui-monospace, "SF Mono", "Cascadia Mono", "JetBrains Mono",
         "Noto Sans Mono", monospace;
```

- 中文 serif 必须显式列 `Noto Serif CJK SC` / `Source Han Serif SC`（Linux）与 `SimSun`（Windows），否则中文会掉到无衬线，和拉丁 serif 混排时**字重与 x-height 都对不上**。
- 现状缺这两个，是「中文页面看起来像随便贴上去」的直接原因之一。
- mono 只用于：eyebrow、meta（id / 计数 / 时间）、页脚 colophon、按钮。**绝不用 mono 排正文**。
- 一律不用 `@font-face`。理由：1 GB 机器 + 冷启动 + 无 CDN，加载一个 200 KB 的中文字体子集会把 LCP 打穿。

### 3.2 字号阶梯（1.25 比例，8 个台阶）

| token | 值 | 用途 |
|---|---|---|
| `--t-micro` | 10px / 1.4 | eyebrow、colophon |
| `--t-meta` | 12px / 1.5 | 卡片 meta、按钮、分页 |
| `--t-body` | 16px / 1.6 | 默认正文 |
| `--t-post` | 17–19px / 1.6 | 卡片正文（clamp，随列宽） |
| `--t-lede` | 18–20px / 1.6 | 首屏副标题 |
| `--t-h2` | 28–36px / 1.15 | 页面标题（全部 / 搜索） |
| `--t-h1` | 56–96px / 1.0 | **slogan**，见 §4 |
| `--t-mega` | 120–180px / 0.95 | 保留给 §4 候选 B/C，默认不用 |

- 字距：大字**收紧**（slogan `-0.03em`），小字**放开**（mono `+0.06em`，eyebrow `+0.3em`）。现状 slogan 只收了 -0.028em 但字号不够大，收紧看不出来。
- 中文大字不要用 `letter-spacing` 负值超过 `-0.02em`，会粘连；不如用 `text-wrap: balance` + 更紧的 `line-height`（1.02–1.05）。

### 3.3 色彩

两套 token，语义命名，浅/深各一份。数值后面是对比度（对 `--paper`）。

**浅色**

| token | 值 | 对比度 | 用途 |
|---|---|---|---|
| `--paper` | `#FAFAF7` | — | 底 |
| `--surface` | `#F2F1EB` | — | hover 底、浮层底 |
| `--ink` | `#16161A` | 15.8:1 | 标题、可点文字 |
| `--ink-soft` | `#33333A` | 11.2:1 | 卡片正文 |
| `--muted` | `#6E6C65` | 5.1:1 | meta、说明 |
| `--line` | `#E3E0D6` | — | 分隔线（1px） |
| `--line-strong` | `#C9C5B8` | — | 控件边框 |
| `--signal` | `#0B7A4B` | 5.6:1 | 唯一强调色，仅交互 |
| `--danger` | `#A63228` | 6.1:1 | 删除 |

**深色**（不是反色：底更暖、面更亮、强调更亮）

| token | 值 | 对比度 | 用途 |
|---|---|---|---|
| `--paper` | `#12120F` | — | 底（暖黑，带一点绿灰） |
| `--surface` | `#1B1B17` | — | 浮层、hover |
| `--ink` | `#EFEBE2` | 14.6:1 | 标题 |
| `--ink-soft` | `#C8C3B7` | 9.8:1 | 卡片正文 |
| `--muted` | `#8B8578` | 4.9:1 | meta（12px 也要过 AA） |
| `--line` | `#2A2A24` | — | 分隔线 |
| `--line-strong` | `#3E3E35` | — | 控件边框 |
| `--signal` | `#5BD39A` | 9.1:1 | 强调（深底上必须提亮） |
| `--danger` | `#E8776A` | 6.2:1 | 删除 |

规则：
- `--signal` **只出现在交互态**：hover、focus ring、已赞、提交中。静态页面上一个绿点都不该有。
- 深色要「有氛围」靠两件事：**4 档近似黑/白**（`#12120F` → `#1B1B17` → `#2A2A24` → `#3E3E35`）形成层次，加**噪点表面**（§3.4）。
- 禁止：渐变（SPEC 明令）、彩虹、任何紫色、纯黑 `#000`、纯白 `#FFF`。

### 3.4 表面与质感（无外链）

现状已经有 `feTurbulence` 噪点，方案把它规范化成三个可选层，按页面分配：

| 层 | 实现 | 成本 | 用在哪 |
|---|---|---|---|
| 噪点 | 内联 SVG `feTurbulence` data URI，160×160 tile，`background-image` on `body` | 0 请求，~0.4 KB CSS，合成层一次 | 全站底 |
| 纸堆叠 | 极淡的 1px 横向重复线（`repeating-linear-gradient`… 但 SPEC 禁渐变）⇒ 改用 `border` + `::after` 定位 | 0 | 不用，放弃 |
| 边缘渐隐 | `mask-image: linear-gradient(...)` | 0 | 长列表底部淡出（仅 wall 模式） |

深色噪点透明度 6–7%，浅色 4–5%。超过 8% 会像脏了屏幕，低于 3% 看不见——建议 4% / 7%。

### 3.5 边框、圆角、阴影

- **卡片**：无边框、无圆角、无阴影，只有 1px 下划线。
- **控件**（按钮、输入框）：1px 边框，圆角 4px（不是 6px——6px 在两个字的按钮上显得软）。
- **浮层**（dialog）：1px 边框 + 8px 圆角 + `::backdrop` 半透明 + 2px backdrop blur。**不投影**，靠边框和 backdrop 分离层。
- 全局零 `box-shadow`，唯一的例外是输入框聚焦的 `0 0 0 3px var(--signal-soft)` 光环（那不是阴影，是 ring）。

---

## 4. 首屏：slogan 的三个候选

首屏是「26 年的页面」与否的判断点。三个候选，都能落地：

### 候选 A — 巨大单行（推荐）

```
an anonymous wall                                  ← eyebrow 10px / .3em

世界很吵，                                  ← 84–96px，line-height 1.0
一句就好。                                     letter-spacing -0.03em

一句话。不用账户，不用名字，什么也不会留下。   ← lede 20px，右侧 8ch 宽

[ 写一句 ]                        墙上有 26 句话
```

- 手法：`font-size: clamp(2.5rem, 7vw, 6rem)`，`max-width: 18ch`，`text-wrap: balance`，中英文都自然断成两行；西文时一行能占满 ~70% 容器宽。
- 为什么有效：字号的绝对跨度（16 → 96px = 6 倍）制造「一个巨大的东西」；右侧留白由 lede 的短行宽和 CTA 在左构成非对称配重，**不是空**。
- 风险：中文 9 个字在 96px 下约 860px，1280 容器放得下但会贴近右侧，需要 `max-width` 卡住。
- 成本：纯 CSS，0 JS。

### 候选 B — 竖排（`writing-mode: vertical-rl`）

```
世界
很吵
，
一句
就好
。          ← 180px 竖排，从右到左，占满首屏高度
```
- 手法：`writing-mode: vertical-rl; text-orientation: upright;` 字号 `--t-mega`，容器高 `min(70vh, 700px)`。
- 为什么有效：中文页面上竖排是最强的「这不是模板」信号，且天然填满纵向。
- 风险：1) 竖排的中文标点在 `upright` 下会占满一个字宽，行距难调；2) 英文 slogan 竖排很丑，需要 `lang` 判断切换成横排（服务端已输出 `lang="en"`，可用 `:root:lang(en)` 回退）；3) 与右侧内容的空间关系要重排，移动端必须放弃。
- 成本：中（需要两套排版 + `lang` 分支），且是**高风险的美学赌博**。

### 候选 C — 手写感（可变字重 / SVG 路径）

```
世界很吵，一句就好。   ← SVG <text> 沿路径轻微波动，或可变字重 300→500 渐变
```
- 手法：手写需要字体文件（违规），所以只能做**伪手写**：SVG `<path>` 描一遍 slogan，或用 `filter: url(#roughen)` + `feTurbulence/feDisplacementMap` 给文字加 0.5px 的抖动。
- 为什么可能有效：一笔真实的「歪」比任何排版技巧都更像人写的。
- 风险：1) 文字变成图片 ⇒ **不可选中、不可搜索、SEO 丢失、i18n 失效**（slogan 要中英切换）；2) 移动端会糊；3) 容易被读成「滤镜坏了」。
- 成本：高，收益不确定。

**推荐 A**，理由：唯一不牺牲可访问性/SEO/i18n 的候选，且字号的绝对跨度本身就够了。B 作为二期可选（只在 `lang=zh` + 桌面 + `prefers-reduced-motion: no-preference` 时启用）；C 不建议。

配套的首屏细节：
- eyebrow 距 slogan 至少 64px（现在是 28px），「远」才有衬。
- CTA 高 ≥ 48px、字号 14px、实心 `--ink` 底；hover 变 `--signal` 并 `translateY(-1px)`。
- tally（「墙上有 26 句话」）与 CTA 同基线，12px mono，`--muted`。
- 首屏总高 ≤ 75vh，滚动一次就能看到第二屏的第一行卡片——**保证「下面是内容」这件事可见**。

---

## 5. 动效

### 5.1 语言（先定规则，再列清单）

- 只用三种属性：`opacity`、`transform`（translate/scale）、`clip-path`。其余一律不动（避免 layout thrash）。
- 三档时长：`--dur-1: 120ms`（反馈）、`--dur-2: 200ms`（状态切换）、`--dur-3: 320ms`（入场）。
- 两条缓动：`--ease-out: cubic-bezier(.2,.7,.3,1)`（进入/结束）、`--ease-inout: cubic-bezier(.4,0,.2,1)`（移动）。
- **禁止**：bounce、elastic、rotate（除非是图标态的 180° 翻转，且只在主题切换时）、彩虹/色相旋转、无限循环装饰动画、`transition: all`。
- 一次入场只发生一次：用 `sessionStorage['corner.seen']` 记住，回退导航不再重放。
- `prefers-reduced-motion: reduce` ⇒ 所有时长归零、位移归零，**只保留 opacity 的瞬时切换**（0ms 也行），并用 `scroll-behavior: auto`。

### 5.2 交互清单

| 交互 | 动效 | 实现 | 降级 |
|---|---|---|---|
| 首屏载入 | slogan 用 `clip-path: inset(0 0 100% 0)` → `inset(0)` 320ms 上翻；lede/CTA 延后 80/160ms 淡入 | CSS animation + `animation-delay` | 无动画，直接显示 |
| 卡片入场 | 每张卡片 `opacity 0→1` + `translateY(10px→0)`，`--i` 计算延迟 `min(i,11)*40ms`，总时长 ≤ 760ms | CSS animation，`--i` 由模板输出到 `style`… **不行（CSP `style-src 'self'`）** ⇒ 用 `:nth-child(n)` 的 12 条规则生成延迟 | 无动画 |
| 展开写作区 | 高度从 0 到 auto 无法 transition ⇒ 用 `clip-path: inset(0 0 100% 0)` + `opacity`，200ms | CSS transition on `[data-open]` | 直接显示 |
| 字数计数越界 | 数字变 `--danger` + 轻微 `translateY(-1px)`，120ms | CSS | 只变色 |
| 提交成功 | 新卡片 `opacity+translateY` 200ms，并 `scrollIntoView({block:'center'})`，随后卡片 meta 的 id 做一次 400ms 的 `--signal` 高亮衰减（提示「这是你的」） | CSS animation + WAAPI 处理滚动（`behavior: smooth` 受 reduced-motion 约束） | 直接插入 |
| 点赞 | 心形 `scale(1 → 1.18 → 1)` 160ms（不是弹跳，是单次脉冲）+ 计数从 `--muted` 过渡到 `--signal` | CSS transition on `transform` + `aria-pressed` | 只改颜色 |
| 取消点赞 | 无缩放，只颜色回落 120ms | CSS | 同 |
| 删除前 | `<dialog>` `showModal()` + `::backdrop` 从 transparent → 45% 黑，160ms；panel `scale(.98→1)` + `opacity` | CSS `@starting-style`（Chrome 117+）或 `.open` 类 两帧切换 | 无动画 |
| 删除成功 | 卡片 `opacity 1→0` + `translateX(-6px)` + 高度塌陷：用 `grid-template-rows: 1fr → 0` 包裹的技巧，200ms，然后 `remove()` | WAAPI，`element.animate()` 后 `await finished` | 直接 `remove()` |
| 主题切换 | 只过渡 `background-color`/`color` 120ms；**不做**全屏圆形扩散（那是廉价特效） | CSS `transition` on color tokens | 瞬时 |
| 语言切换 | 文案直接替换，仅 toast/dialog 内的文字 120ms 淡入 | CSS | 瞬时 |
| Toast | `translateY(8px) + opacity` 进入 160ms，4.2s 后淡出 200ms | CSS animation | 瞬时 |
| 分页跳转 | 页面整体 `opacity` 从 0.6 淡入 120ms（浏览器原生导航，只做入场） | CSS | 同 |
| 悬停卡片 | 下划线 `--line` → `--line-strong`，160ms；正文 `--ink-soft` → `--ink` | CSS | 触摸设备用 `@media (hover: hover)` 关闭 |

### 5.3 一个「签名动效」（够了，不要更多）

**首屏上翻 + 卡片逐张落位**，一次、仅一次：

```
0ms    slogan 遮罩上翻（clip-path）
200ms  lede / CTA 淡入
320ms  卡片 1 起，每张 +40ms，translateY 10px + opacity
~760ms 最后一帧
```

为什么这算「炫」而不算「廉价」：它**只加载一次**（`sessionStorage` 记忆），只动 `clip-path/transform/opacity`，没有弹性曲线，也不会在你滚回顶部时重放。廉价的标志是「每次都要演一遍」。

明确不做：
- 鼠标跟随的光晕、光斑（GPU 成本 + 俗）；
- 滚动视差（1 GB 机器 + 移动端抖动）；
- 打字机效果（会延迟首屏可读时间，损害 LCP）；
- 数字滚动计数（tally 不是重点，抢 slogan 的戏）。

---

## 6. 头部

参考 omarchy.org 的做法，可以偷的是四条：**单色、细笔画、无文字标签、hover 才显形**。

```
corner                         全部   搜索          [◐]  [EN]
└ 11px mono       └ 11px mono， muted      └ 两个 32×32 icon button
  letter-spacing .24em                       间距 4px
```

- 布局：`display: flex; justify-content: space-between`，左侧 wordmark，右侧 `nav + toggles`。三组之间间距 `clamp(12px, 2vw, 28px)`。
- **不吸顶**。首屏的冲击力来自 chrome 消失。
- 底部 1px 分隔线（现状已有），`padding-bottom: 16px`，`margin-bottom: clamp(48px, 8vw, 96px)`。
- 图标：**内联 SVG**，`width/height: 16px`，`stroke: currentColor`，`stroke-width: 1.5`，`fill: none`，`stroke-linecap: round`。
  - 主题三态：auto = 半圆填充的圆（`◐` 的矢量版）、light = 太阳（圆 + 8 根短线）、dark = 月牙。切换时**只换 path**，不做旋转。
  - 语言：**不放图标**，用「另一种语言」的文字（en 时显示「中文」，zh 时显示「EN」）。理由：图标无法自解释「切到什么」，而文字可以；这也是现状做对的一处，保留。
- 命中区 32×32（视觉 16，padding 8），边框 1px transparent，hover 时 `--line-strong`、文字变 `--ink`，`active` 时 `--signal-soft` 底 + `--signal` 字。
- 键盘：两个按钮都在 tab 序列里，`:focus-visible` 用 2px `--signal` ring，`aria-pressed` 反映主题是否手动、`aria-label` 由 i18n 提供。
- 移动端：nav 的两个链接在 < 400px 时收成 `全部 / 搜`（保持中文）或直接保留（英文 `everything / search` 会挤），方案：**< 420px 时隐藏 nav，只留 wordmark + 两个按钮**，nav 移到页脚（页脚本来就有）。

---

## 7. 页脚

现状三栏像文档的原因：**并列小标题 + 项目符号列表**是目录的语法。

新方案：页脚只承担「收尾」，不承担导航（导航已经在头部）。

```
──────────────────────────────────────────────────────────────
世界很吵，一句就好。                                    ← 14px，muted，斜体可不用
全部 · 搜索 · 写信 · 隐私 · 隐私说明        没有账户 · 没有 cookie · go + sqlite
──────────────────────────────────────────────────────────────
                                                        ↑ 回到顶部
```

具体：
- 顶部一条 1px 线，`margin-top: clamp(72px, 12vw, 140px)`。
- 第一行：slogan 的**变体**（zh：`世界很吵，一句就好。`；en：`Say one small thing.`），14px，`--muted`，与正文呼应但不抢戏。
- 第二行：链接用 `·` 分隔的**单行**（不是列表），11px mono；右侧是 colophon（`no accounts · no cookies · go + sqlite`）。
- 第三行（可选）：`↑` 回到顶部按钮，32×32，`href="#top"` 纯锚点，无 JS。
- 移动端：第二行折成两行（链接一行、colophon 一行），间距 12px。
- 删掉：三栏 grid、「how it works」标题、项目符号列表。

---

## 8. UI 框架评估（要不要引）

**结论：不引。** 保持 vanilla + SSR，把现在的 `app.js`（约 330 行）按职责拆成三个小文件即可。

逐项：

| 候选 | 体积(gzip) | 能替代我们多少代码 | 真正的成本 |
|---|---|---|---|
| Alpine.js | ~15 KB | 约 60 行（composer 展开/计数、toast、dialog 状态） | 表达式在 HTML 属性里 ⇒ 需要 `unsafe-eval`（CSP 放宽，等于放弃现在的 hash+self 策略）；状态分散到 `x-data`，反而难测 |
| htmx | ~14 KB | 约 40 行（表单提交、局部替换） | 我们是 **JSON API + 手写 DOM**，本来就在 15 行内；htmx 会诱导把服务端改成返回 HTML 片段，破坏「API 与页面分离」 |
| petite-vue | ~6 KB | 同上，~60 行 | 同 Alpine 的 CSP 问题；项目已停止更新 |
| Preact + hooks | ~4 KB + 生态 | 需要重写渲染层 | 与 SSR 模板重复维护两套渲染；1 GB 机器上多一份 runtime 没有收益 |
| 不引 | 0 | — | 需要自己维护 330 行 vanilla（已经在维护） |

数字上看：**我们全部客户端逻辑加起来的「框架可替代部分」不到 60 行**，而引入框架要付 CSP 放宽 + 构建步骤 + 生态依赖 + 一个 1 GB 机器上用不到的 runtime。

替代方案（推荐）：
1. 把 `app.js` 拆成 `ui.js`（toast / dialog / 动画封装，~90 行，可复用）、`wall.js`（卡片、点赞、删除、列排布，~150 行）、`compose.js`（写作区，~90 行）。仍是三个 `<script defer>`，无构建。
2. 动画统一走「CSS 变量 + 类名」，只有需要 `await` 的地方（删除后塌陷、滚动）用 WAAPI——大约 3 处，封装成一个 20 行的 `animate(el, keyframes, opts)`。
3. 组件复用靠 `<template>`（已经在用，删除按钮就是例子）。

**什么时候应该重新评估**：出现 ≥5 个带状态的可复用组件，或需要「整块列表局部更新且保序」，或客户端要处理超过 ~800 行逻辑。到那时再谈框架，而不是现在。

---

## 9. 移动端（375×667 具体到数字）

| 项 | 值 |
|---|---|
| shell 左右 padding | 20px（内容宽 335px） |
| 首屏 eyebrow | 10px，距 slogan 28px（桌面 64px 的一半） |
| slogan | `2.25rem`（36px），两行，`line-height 1.05` |
| lede | 16px，最多 3 行 |
| CTA | 高 48px，全宽以外左对齐（不拉满，避免像表单提交按钮） |
| tally | 与 CTA 同行会挤 ⇒ 换行，位于 CTA 下方 8px |
| 卡片 | 1 列，全宽，`padding-inline: 0`；下划线全宽（不做左缩进，20px 的缩进在 335px 里浪费） |
| 卡片正文 | 17px / 1.6，`-webkit-line-clamp: 6` |
| 卡片 meta | `flex-wrap: wrap`，id 与时间可换行；触摸目标 ≥ 44px（按钮 padding 加到 12px） |
| 头部 | < 420px 隐藏 nav，只留 wordmark + 两个 32px 按钮 |
| 页脚 | 链接行 + colophon 行，两行 |
| dialog | `max-width: calc(100vw - 40px)`，按钮纵向排列，确认按钮在下 |
| toast | 距底 16px，左右 16px，`max-width: calc(100vw - 32px)` |
| 横向溢出 | 断言：`document.documentElement.scrollWidth === 375` |

375 首屏必须同时看到：slogan、一句 lede、CTA。这意味着首屏总高 ≤ 560px（含头部 64px）。

---

## 10. 实施顺序与验收

分四步，每步可单独看：

1. **骨架**：容器三档、列数、间距节奏、卡片去盒子化（无圆角/边框/底色）、字体栈补齐中文 serif。→ 验收：1280 与 375 截图，卡片间距肉眼可见地不等。
2. **首屏**：候选 A 的字号与配重、CTA 实心、eyebrow 距离。→ 验收：slogan 在 1280 下占 ≥ 2 行且总高 ≥ 30vh。
3. **头部 + 页脚**：icon button（内联 SVG）、nav 收进头部、页脚改单行。→ 验收：键盘 tab 顺序、两个 icon 的 `aria-pressed`/`aria-label`。
4. **动效 + 深色质感**：入场 stagger、点赞脉冲、删除塌陷、dialog `::backdrop`、噪点分档。→ 验收：`prefers-reduced-motion: reduce` 下零位移零时长；深色截图对比 4 档层次。

验收清单（每次改完都跑）：
- [ ] 1280 / 1024 / 768 / 375 四张截图，375 下 `scrollWidth === 375`
- [ ] 浅色 + 深色各一版
- [ ] `prefers-reduced-motion: reduce` 下无位移
- [ ] 键盘：tab 能到所有控件，Esc 关 dialog，Enter 确认
- [ ] 对比度：`--muted` 在浅/深底上都 ≥ 4.5:1（12px 也按 AA）
- [ ] CSP 仍然没有 `unsafe-inline` / `unsafe-eval`
- [ ] 无外链：`curl` 一遍页面，没有跨域资源

---

## 11. 不做 / 反模式清单

- 不做鼠标跟随光晕、滚动视差、打字机、数字滚动、无限循环背景动画。
- 不做玻璃拟态（backdrop-filter 只用于 dialog 的 backdrop，2px）。
- 不加任何渐变（SPEC 明令），包括「很淡的」。
- 不引入 UI 框架、不引入构建步骤、不引入外链字体/图标。
- 不把 slogan 变成图片或 SVG 路径（SEO／i18n／可选中断）。
- 不在卡片上加作者头像、时间轴、在线人数、今日热榜之类「社交产品」零件——这不是那个东西。
