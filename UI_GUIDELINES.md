# Tally 界面规范

本文档约束 `ui` 包构建的全部窗口、页面、弹窗、菜单与自定义容器。长度单位是设备无关像素（DIP）。设计体系基于 MyGo 1.0 原生主题（`tallyLightTheme()` / `tallyDarkTheme()` 与 `style.Palette` / `style.LightDark` 符号令牌，定义见 `ui_theme.go`）：`Spacing` 基准单位为 `4px`，正文基准字号为 `14px`（`baseBodySize`），默认控件高度为 36px（`controlHeight(t)`），卡片与容器使用语义圆角常量（`uiRadiusSM`–`uiRadiusFull`）。新增或修改界面代码必须先满足本文档，再处理页面局部表现。

## 1. Design Tokens（基准常量表）

### 1.1 间距档位

所有 `Padding`、`Margin`、`Gap` 从下表取值。`t.Space(n)` 的 1 个单位等于 4px。

| Token | 像素 | 使用位置 |
|---|---:|---|
| `t.Space(0.5)` | 2 | 图标内部留白、紧密两行之间 |
| `t.Space(1)` | 4 | 标签内边距、紧凑堆叠 |
| `t.Space(1.5)` | 6 | 图标与文字之间、徽标内边距 |
| `t.Space(2)` | 8 | 控件之间的默认间距、按钮内部图文间距、字段标题与控件之间 |
| `t.Space(3)` | 12 | 分区内部间距、卡片紧凑内边距、提示条上下内边距 |
| `t.Space(4)` | 16 | 分区之间、卡片标准内边距、弹窗内容横向留白、表单元数据之间 |
| `t.Space(5)` | 20 | 表单分组与总览卡片内边距、胶囊按钮横向内边距 |
| `t.Space(6)` | 24 | 页面区块之间、大卡片内边距、弹窗标准内边距 |
| `t.Space(7)` | 28 | 页面四边内边距（`pagePadding`） |
| `t.Space(8)` | 32 | 页面底部、大型区块内边距、空状态容器内边距、表格表头高度 |
| `t.Space(9)` | 36 | 默认控件高度（`controlHeight`）、侧栏导航项高度 |
| `t.Space(10)` | 40 | 表格数据行高（`tableRowHeight`）、窗口标题条高度（`topStripHeight`） |

禁止在新增代码中使用 5、7、9、11、13、15 这类非标准步进数值。表格单元格左右内边距由 `ui.Table` 自身决定，不属于自定义间距。

### 1.2 字号梯度

字体族使用 `fonts.UIFontFamily`（Allo + 霞鹜文楷屏幕阅读版），通过 `applyNativeTheme` 注入到 `ui.LightTheme()` / `ui.DarkTheme()`。字号以主题的 `FontSize` 与系统无障碍偏好（`WithPreferences(c.Preferences())`）为基准，跟随系统文字缩放（`textScale(t)`）；12px 是正文可读字号底线。

| 角色 | 基准字号 | 字重 | 行高 | 计算函数 | 使用位置 |
|---|---:|---:|---:|---|---|
| 辅助文字 / 说明 / 计数 | 13 | 400 | 1.4 | `captionSize(t)` | 字段说明、提示、计数、徽标、单元格元数据 |
| 正文 / 输入框 / 表格 / 按钮 | 14 | 400 / 500 | 1.5 | `bodySize(t)` | 页面说明、表格正文、输入框、下拉选项、按钮、导航 |
| 分区标题 / 卡片标题 | 18 | 500 / 600 | 1.6 | `sectionSize(t)` | `sectionHeading`、卡片标题、弹窗标题 |
| 页面标题 / 指标数字 | 24 | 500 | 1.3 | `titleSize(t)` | `pageHeading` 主标题、`metric` 数值 |

单行文本放在 40px 行高的容器内；多行正文显式使用 `Pretty()`，标题不额外设置负字距。`textScale(t)` 必须同时作用于页面文字与控件文字，禁止在页面中硬编码低于 12px 的可读字号。

### 1.3 色彩体系

页面只使用 `uiPalette`（来自 `ui_theme.go` 的 `uiPaletteFor()`），所有颜色均映射为 MyGo 1.0 `style.Palette` 符号令牌，浅/深色切换在绘制期自动解析，页面与组件代码不得写物理色值（`style.Hex`、`style.RGBA`）或 `dark` 条件分支。

| 用途 | MyGo 符号令牌 | `uiPalette` 字段 |
|---|---|---|
| 主色（核心主动作与选中指示） | `style.Palette.Accent` | `p.accent` |
| 主色前景 | `style.Palette.AccentText` | `p.accentText` |
| 主色柔和表面 | `style.Palette.AccentSoft` | `p.accentSoft` |
| 页面画布底色 | `style.Palette.Background` | `p.canvas` |
| 卡片、侧栏与容器表面 | `style.Palette.Surface` | `p.panel` / `p.panelMuted` / `p.fill` |
| 悬停表面 | `style.Palette.SurfaceHover` | `p.hover` / `p.panelHover` |
| 按压表面 | `style.Palette.SurfacePressed` | `p.pressed` |
| 边框 / 强调边框 | `style.Palette.Border` / `style.Palette.BorderStrong` | `p.border` / `p.borderStrong` |
| 键盘焦点环 | `style.Palette.Focus` | `p.focus` |
| 主文字 / 弱化文字 | `style.Palette.Text` / `style.Palette.TextMuted` | `p.ink` / `p.muted` |
| 危险 / 危险柔和底 | `style.Palette.Danger` / `style.Palette.DangerSoft` | `p.danger` / `p.dangerSoft` |
| 警告 / 警告柔和底 | `style.Palette.Warning` / `style.Palette.WarningSoft` | `p.warning` / `p.warningSoft` |
| 成功 / 成功柔和底 | `style.Palette.Success` / `style.Palette.SuccessSoft` | `p.success` / `p.successSoft` |
| 信息 / 信息柔和底 | `style.Palette.Info` / `style.Palette.InfoSoft` | `p.info` / `p.infoSoft` |

主色（`style.Palette.Accent`）仅用于每个视图核心主按钮、焦点环与选中态指示；成功色用于完成与通过，警告色用于待处理与提示图标，危险色只用于错误与不可恢复操作。提示条（`notice`）保持「表面卡片 + 1px 细边，状态色仅用于图标，正文保持 `p.ink` 主文字色」。

### 1.4 标准控件尺寸

| 项目 | 标准值 | 说明 |
|---|---:|---|
| 默认控件高度 | 36 | `controlHeight(t)`（默认 36 DIP，随 `textScale(t)` 缩放），按钮、输入框、下拉框、分段控制器统一高度 |
| 紧凑控件高度 | 32 | `controlHeightSM(t)`（`t.Space(8)`），用于弹窗关闭钮、筛选胶囊等辅助控件 |
| 大号控件高度 | 36 | `controlHeightLG(t)`，与标准 36px 控件高度保持一致 |
| 表格行高 | 40px | `tableRowHeight(t)`（`t.Space(10)`） |
| 表格表头高度 | 32px | `t.Space(8)` |
| 按钮横向内边距 | 16px | `ui.Button` / `ui.PrimaryButton` / `pageActionButton` |
| 主导航侧栏宽度 | 232 | `sidebarWidth` |
| 设置侧栏宽度 | 236 | `settingsSidebarWidth` |
| 标题条高度 | 40 | `topStripHeight` |
| 页面内边距 | 28 | `pagePadding`，左右与底部一致 |
| 页面顶部内边距 | 52 | `topStrip + 12` |
| 主窗口默认尺寸 | 1280 × 800 | `main.go` |
| 主窗口最小尺寸 | 1024 × 640 | `main.go` |
| 设置窗口默认尺寸 | 760 × 620 | `settings_window.go` |
| 设置窗口最小尺寸 | 640 × 440 | `settings_window.go` |
| 弹窗宽度档位 | 400、520、680 | 确认框、标准表单、复杂内容 |
| 弹窗最大高度 | 窗口高度减 64 | 超出时内容区滚动 |
| 图标尺寸 | 16、20、32 | 行内/按钮（16）、强调（20）、空状态/上传区（32）；极小装饰图标使用 12 |
| 筛选控件宽度 | 128、160、224、288 | 短、标准、长、超长 |
| 表格固定列宽 | 72、80、96、112、128 | 防止数值与短文本截断 |

### 1.5 圆角与材质

| 用途 | 值 | 常量 |
|---|---:|---|
| 微表面、进度条、菜单选项 | 4 | `uiRadiusSM` |
| 分段滑块 | 6 | `uiRadiusMD` |
| 按钮、输入框、下拉框、搜索框、分段轨道、行内提示条 | 8 | `uiRadiusLG` |
| 提示条（`notice`）、返回条、紧凑卡片 | 10 | `uiRadiusXL` |
| 内容卡片（`panel`）、拖拽上传区、侧滑抽屉、大型容器 | 12 | `uiRadius2XL` |
| 胶囊徽标、筛选胶囊、多选开关、关闭按钮、圆点 | 999 | `uiRadiusFull` |

采用**三层材质契约**：
1. **画布与内容层（实底语义表面）**：浅色模式画布为极淡冷灰（`#F6F7F9`）、卡片/输入/控件表面为纯白（`#FFFFFF`）+ 1px 柔和描边（`#E2E6EC`）；深色模式遵循 `Canvas (#18181B) < Surface (#27272A) < Elevated (#323236/#34343B)` 阶梯。`panel()`、`kpiCard()`、`notice()`、`inlineNotice()`、`badge()`、`returnContextBanner()`、`fileDropZone()`、`segmentedField()` 与全部按钮/输入框均使用实底表面 + 1px 描边 + `ui.Animate` 平滑过渡。
2. **侧滑抽屉（高不透明度实底浮层）**：`sideDrawer` 使用高不透明度实底面板（`p.panel` + 1px `p.border` + 左侧投影 + `s.X(120)` 弹簧滑出），避免底层色彩透出干扰正文数值阅读。
3. **居中模态与悬浮弹层（Liquid Glass）**：仅 `modal`、`confirmDangerModal` 与 `selectField` 下拉弹层保留 `plugins/glass`（`glass.Glass{}`），在系统开启 `ReduceTransparency` 时自动退化为不透明主题表面。

## 2. 布局与对齐强制规则

### 2.1 同一横排的控件等高

- 同一横排内，所有常规控件的高度差不得超过 1px。
- 默认控件高度为 36（`controlHeight(t)`）。紧凑行可以使用 32；同一行不得混用不同高度档位。
- 输入框、下拉框、搜索框、分段控制器、按钮、图标按钮在同一行时，均保持 36 高度对齐。
- 表格行内的操作按钮高度不得超过行高 40。

### 2.2 横向容器的垂直位置

- 不带字段标签的横向容器默认 `AlignItems(ui.Center)`。
- 带上方字段标签的表单行使用 `AlignItems(ui.End)`，让控件底边齐平，标签仍位于控件上方。
- 页头的标题块与操作按钮使用 `AlignItems(ui.End)`，操作按钮与标题块底部齐平；所有页头统一使用 `pageHeading`（字重 `500`）。
- 图标与多行文字并排时使用 `AlignItems(ui.Start)`，图标与首行文字齐平。

### 2.3 容器最小内边距

- 页面内容与窗口边缘之间保持 28px；顶部为 52px。
- 卡片紧凑内边距为 12px（`t.Space(3)`），标准内边距为 16px（`t.Space(4)`），表单/总览卡片为 20px（`t.Space(5)`）或 24px（`t.Space(6)`）；同一页面并列卡片保持同一内边距档位。
- 弹窗（`modal`）内容左右各 24px（`t.Space(6)`），底部留白 20px（`t.Space(5)`）。
- 卡片、弹窗、页面级容器的内边距不得小于 12px；徽标与表格单元格按组件自身内边距执行。
- 空状态容器内边距不得小于 24px（标准为 `t.Space(8)` = 32px）。

### 2.4 表单 Label 对齐方式

- 使用 `formGroup` 与 `formFieldItem` 组织表单，垂直布局时标签在控件上方，左边缘与控件左边缘齐平。
- 标签字号 `bodySize(t)`（14px）、字重 500、颜色为 `p.ink`。
- 标签与说明之间使用 `t.Space(0.5)`–`t.Space(1)`，标签块与控件之间使用 `t.Space(2)`。
- 说明文字 `captionSize(t)`（13px）、颜色 `p.muted`，允许换行（`Pretty()`）。
- 同一表单的字段之间使用 `t.Space(3)` 或 `t.Space(4)`；同一页面内保持一致。

### 2.5 固定宽度与滚动条

- 所有固定宽度取 4 的倍数；重复出现的宽度必须命名为常量或复用现有 helper。
- 页面主体只允许纵向滚动。横向滚动只能出现在 `ui.Table` 内部。
- 滚动容器不得互相嵌套；`ui.Table` 已经包含自己的滚动区，不得外包 `ui.ScrollView`。

### 2.6 检查方式

完成任何界面修改后，必须运行以下检查并全部通过：

```sh
eval "$(mise activate zsh)"
go tool mygo vet
go tool mygo i18n check
go test -race -run 'TestThirdBatch|TestUIComponents|TestRuntime' .
```

`ui.NewTester` 需要在 1280 × 800 与 1024 × 640 两个尺寸下分别断言关键控件的 `Bounds`，并确认 `tt.Animating() || tt.FrameRequested()` 为 `false`。

### 2.7 运行态几何与内容规则

以下规则针对实际渲染后的边界，静态代码检查不能代替。

- **滚动区域与页头隔离**：固定页头、筛选栏与下方滚动区必须上下分块。`ui.ScrollView` 与 `ui.Table` 必须裁剪到自身边界，滚动内容不得与页头、筛选栏或窗口标题条发生 Bounds 重叠。滚动区在页面布局中必须获得明确的可视高度，不能按内容高度撑开。
- **单行与多行列表项高度**：36px 与 40px 只用于纯单行导航项与表格行。包含主标题与副标题的双行列表项（考试记录、导入记录等）必须按内容自适应高度，上下内边距不小于 12px，总高度通常不低于 56px。
- **数字步进框宽度**：3 位数字的步进框宽度不小于 112px，4 位数字不小于 128px。数字区域必须容纳完整数值，上下箭头不得遮挡或截断数字。
- **分栏布局留白**：左右分栏的左栏容器必须裁剪文字。分割线左右两侧各保留至少 16px 间距，左侧列表文字不得越过左栏右边界。
- **垂直留白上限**：搜索栏或页头与下方列表之间的垂直间距控制在 16px–24px。由布局撑开或位置计算产生的空白不得超过 48px。
- **复合组件文案只出现一次**：图标按钮、状态标签、清单行等复合组件中，同一文案只能绘制一次。按钮的 `Label` 只提供无障碍名称，不得再额外绘制同名文本。
- **输入提示与选项完整性**：搜索框宽度必须容纳当前 Placeholder；需要缩短文案时先精简 Placeholder。下拉框宽度不小于 128px，3–4 字常规选项不得省略。最小窗口高度 640px 下，侧边栏每个导航项必须完整显示，不得出现半截行。

## 3. 视觉层级与操作规范

### 3.1 主按钮数量

- 单个操作区域最多一个主按钮。操作区域指页头、卡片工具栏、弹窗底部、保存条。
- 主按钮使用 `primaryButton` / `labelledButton(..., true)` / `pageActionButton`（基于 MyGo 原生 `ui.PrimaryButton`），背景为 `p.accent`，文字为 `p.accentText`。
- 次要动作使用 `plainButton` / `labelledButton(..., false)`，轻量动作使用 `textButton` 或 `iconButton`。
- 同一区域出现两个同等重要的动作时，保留一个主按钮，另一个改为次要按钮。

### 3.2 危险操作的视觉隔离

- 删除、清空、覆盖、恢复备份等动作使用 `dangerButton` 或 `dangerIconButton`。
- 危险按钮与正常按钮之间至少间隔 `t.Space(4)`（16px），或放在行的最左侧、独立分组。
- 危险动作不得出现在页面的主按钮位置，不得成为弹窗的默认焦点。
- 不可恢复的操作必须先弹出 `confirmDangerModal` 二次确认；确认文案写出对象，不允许只写“确定”。
- 可撤销的行级删除可以使用 `dangerIconButton`，但必须提供撤销入口或在保存前保留草稿。

### 3.3 弹窗底部按钮

- 底部按钮右对齐，顺序为取消在左、主操作在右，间距 `t.Space(2)`（8px）。
- 底部内边距为 `Padding(t.Space(3), t.Space(6), t.Space(5), t.Space(6))`。
- 主操作标签使用明确动词，例如“保存”“创建”“导入”；危险确认按钮使用带对象的文案；取消使用“取消”或“关闭”。
- 只有单个关闭动作的详情弹窗使用一个次要按钮，不用主按钮。
- 选择型弹窗使用 `NoFooter: true`，在内容区纵向排列动作，主操作在前，取消在末位，间距 `t.Space(2)`（8px）。

### 3.4 反馈位置

- 一次性操作结果使用 `c.Toast` / `c.ToastAction`（由 MyGo 原生 Toast 层渲染），默认 4 秒后消失；需要更短时显式设置 `Timeout`，不短于 1 秒。
- 持续存在的状态使用页面内 `notice`，位于相关区域上方。
- 失败必须同时在界面上出现可见文字；只写日志不算反馈。
- 成功也需要可见反馈；静默成功与静默失败在界面上不可区分。

### 3.5 Tab 栏与分段切换

- Tab 栏与分段切换使用 MyGo 原生 `ui.Tabs` 与 `ui.Segmented`，具有清晰视觉分隔与主题强调色选中指示，未选中态使用次要文字颜色。
- 选中态不能只依靠 `p.panel` 与 `p.canvas` 之间的浅灰差异表达。
- 页签数量多于可用宽度时，优先缩短文案或允许横向滚动，不允许把页签压到文字截断。

## 4. 多数据与极端边界规范

### 4.1 空状态

- 空状态由 `emptyState` 或 `smallEmptyState` 承载。
- 标准空状态包含 32px 图标、标题、说明；当用户可以创建数据时，必须提供创建动作。
- 空状态在数据区域内居中，容器内边距不小于 24px。
- 禁止只显示一行“暂无数据”的次要文字。表格无数据时用空状态替换表体，不用空表头加一行提示。

### 4.2 长文本

- 表格单元格、导航项、下拉选项、按钮标签一律 `SingleLine()`，超出部分使用省略号“…”截断。
- 页面说明、表单说明允许换行，使用 `Pretty()`，最大阅读宽度 680px（`t.Space(170)`）；帮助页可以使用 760px（`t.Space(190)`）。
- 截断后的文本必须通过 `Tooltip` 或详情面板提供完整内容。
- 文件路径使用 `TruncateMiddle`，避免只保留开头的目录名。
- 40px 行高的容器内不允许出现两行文字。

### 4.3 大数据表格

- 使用 `ui.Table`，表头固定，行区独立滚动。
- 表头高度 32px（`t.Space(8)`），数据行高保持 40px（`tableRowHeight(t)`）。
- 每个表格最多两个自适应列；固定列宽从 72、80、96、112、128 中取值，数值列右对齐。
- 行必须提供稳定的 `Key`，选择状态与滚动位置在刷新后保持。
- 一万行以上数据由 `ui.Table` 按可视范围构建行，不得手工一次性构建全部单元格。
- 表格宽度超过内容区时，只在表格内部横向滚动，页面不出现横向滚动条。

### 4.4 数字与缺失值

- 数字列右对齐，并启用 `FontFeatures("tnum")`。
- 分数、均分保留 1 位小数；比率保留 1 位小数并带 `%`；倍数保留 2 位小数并带 `×`。
- 计数使用千位分隔符。
- 缺失值统一显示 `-`，不得显示 `null`、`NaN`、`Inf`、`0.00%` 或空白单元格。
- 百分比在写入前限制在 0 到 1 之间。

### 4.5 最小窗口尺寸

- 主窗口最小 1024 × 640。此时内容区宽度为 736px（1024 − 232 − 28 × 2）。
- 页面主体纵向滚动，筛选行使用 `Wrap()`；筛选控件宽度取 128、160、224、288。
- 设置窗口最小 640 × 440。此时右侧内容区宽度为 384px（640 − 200 − 28 × 2），字段必须单列排列。
- 弹窗最大高度为窗口高度减 64；内容超出时弹窗内容区滚动，底部按钮始终可见。
- 任何页面在最小尺寸下不得出现横向滚动条、控件重叠、文字被裁切或按钮不可点击。

## 5. 严禁出现的反模式（Anti-Patterns）

- 可读文字小于 12px，或未随 `textScale(t)` 缩放。
- 控件高度不在 32（或 28 步进器）、36、40 之内，或同一行控件高度差大于 1px。
- 间距、内边距、外边距硬编码非 token 数值。
- 页面代码出现 `style.Hex`、`style.RGBA`、手写 `Shadow(...)`（弹层封装外）或 `dark` 分支。
- 同一操作区域出现两个主按钮。
- 危险动作使用普通按钮样式，或不确认就执行不可恢复操作。
- 弹窗内容列宽度大于弹窗可用宽度，造成右侧裁切。
- 页面出现横向滚动条；横向滚动只允许出现在表格内部。
- 卡片、弹窗、页面级容器内的文字与容器边缘距离小于 12px。
- 表格单元格换行成两行，或数字列左对齐。
- 界面出现 `null`、`NaN`、`Inf`、`0.00%` 表示缺失值。
- 空状态只有一行“暂无数据”，没有说明或下一步动作。
- 在 `ui.ScrollView` 内再放 `ui.ScrollView` 或 `ui.Table`，形成嵌套滚动。
- 同一列导航项使用不同行高，或主导航行高与设置导航行高不同。
- 同一页面并列卡片使用不同的内边距档位。
- 图标尺寸不在 16、20、32 档位（极小装饰图标 12 除外）。
- 滚动内容越过 `ui.ScrollView` 或 `ui.Table` 的边界，与页头、筛选栏或窗口标题条重叠。
- 双行列表项使用 36px/40px 单行高度，导致副标题或状态标签被裁切。
- 数字步进框宽度不足，数字被箭头遮挡或截断。
- 分栏布局的左栏文字越过容器边界，或分割线两侧间距小于 16px。
- 搜索栏与列表之间出现超过 48px 的无意义空白。
- 同一按钮、状态标签或清单行内连续绘制两次相同文案。
- 搜索框 Placeholder 被末尾裁切；下拉框宽度小于 128px；最小窗口高度下侧边栏出现半截导航项。
- 抽屉与弹窗在关闭动画结束前提前 `return`，导致退出动画被阻断。
