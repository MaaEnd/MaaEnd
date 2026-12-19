# Go Service 公共包（`pkg/`）参考

`agent/go-service/pkg/` 放的是**跨业务复用**的工具包：不注册 Custom 节点，不承载完整业务流程，只提供「识别结果解包、表达式求值、OCR 数值、环境变量、i18n、资源读取」等通用能力。

业务包（如 `autostockpile/`、`ims/`）和公共 Custom（如 `common/expressionrecognition/`）应优先复用这里的实现，**不要在业务侧再抄一份**。

> [!TIP]
> 写 Custom 组件本身请先看 [Custom 动作与识别](./custom.md) 与 [Go Service 编码规范](./coding-standards.md#go-service-规范)。本文只讲 `pkg/` 里「被谁用、怎么用、不要重复造」。

## 包一览

按日常复用频率大致排序：

| 包 | 一句话 | 典型调用方 |
| ------------------------------------- | -------------------------------------------------------- | -------------------------------------------------------- |
| [`i18n`](#i18n多语言文案) | `T` / `RenderHTML`，按客户端语言取文案 | 几乎所有要给用户看提示的 Action |
| [`maafocus`](#maafocus向客户端推-focus) | 把提示推到客户端 Focus UI | `FocusOCRAction`、战斗 / 据点交易等 |
| [`recogtarget`](#recogtargetand-识别解包) | 从 Pipeline 节点（含 `And`）选出真正要用的子识别结果 | `ExpressionRecognition`、`FocusOCRAction` |
| [`boolexpr`](#boolexpr条件计算) | `{占位符}` 替换 + 整型布尔表达式求值 | `ExpressionRecognition`、IMS R1 |
| [`ocrnum`](#ocrnumocr-数值解析) | OCR 文本 → `int`（支持 `1.38万` / `13.8K` 等） | `ExpressionRecognition`、`iconqty` |
| [`jsonclean`](#jsoncleanjsonc-清洗) | 去掉注释 / 尾逗号 / BOM，变成严格 JSON | `resource`、`i18n`、各类配置加载 |
| [`pienv`](#pienvproject-interface-环境) | 读取 `PI_*` 环境变量（语言、控制器、资源） | `i18n`、`iconqty`、启动期逻辑 |
| [`resource`](#resource资源文件定位与读取) | 按相对路径找安装根目录下的文件 | 商品目录、据点数据等 JSON 配置 |
| [`fsutil`](#fsutil路径基准与原子写文件) | 安装根与用户数据两个路径基准；临时文件 + rename，避免半截写入 | 日志 / debug / 持久化缓存 |
| [`levenshtein`](#levenshtein编辑距离) | rune 级编辑距离 | OCR / 名称模糊匹配 |
| [`iconrecognition`](#iconrecognition--iconqty) | IconRecognition 参数与 detail 的公共结构 | IMS（经 `iconqty`）、据点交易商品识别 |
| [`iconqty`](#iconrecognition--iconqty) | 扫格 + 格内数量 OCR | IMS A2 / A3 |
| [`characterrecognition`](#characterrecognition) | CharacterRecognition 参数与 detail 的公共结构 | 干员头像识别 |
| [`gamesetting`](#gamesetting游戏设置注册表) | 读写游戏设置注册表、判定区服、定位启动器安装目录（仅 Windows） | `LaunchGamePC`、`CloseGamePC`、分辨率 / HDR 检查 |
| [`openurl`](#openurl用默认程序打开链接) | 用系统默认程序打开网页或自定义协议链接，不依赖 PATH | `IntelArchiveShowInventoryAction`、`LaunchGamePC` |
| [`parentwatch`](#parentwatch父进程监视) | 父进程退出则结束自身，避免孤儿 Agent | 仅 `main` 启动期 |
| [`processutil`](#processutil进程查询) | 按进程名检测进程是否运行（忽略大小写） | `LaunchGamePC`、`ProcessRunningRecognition` |

---

## `i18n`：多语言文案

路径：`agent/go-service/pkg/i18n/`

- 文案目录：`assets/locales/go-service/<lang>.json`（并会合并同级 `interface` locale）
- `i18n.T("key", args...)`：短文案
- `i18n.RenderHTML("registered.key", data)`：HTML 模板（须在包内 `htmlTemplates` 注册）

给用户看的提示优先走 i18n，再交给 `maafocus`，不要在 Go 里写死中文。

---

## `maafocus`：向客户端推 Focus

路径：`agent/go-service/pkg/maafocus/`

| 函数 | 场景 |
| --------------------------- | ------------------------------------------------ |
| `Print` | 普通 Focus 提示 |
| `PrintThrottle` | 每心跳都会跑的识别 / Action，避免同文案刷屏 |
| `PrintLargeContent` | 大段内容走 stdout，减轻 Maa 日志体积 |
| `PrintLargeContentTrimNewline` | 大段 HTML，压成单行避免客户端解析问题 |

---

## `recogtarget`：And 识别解包

路径：`agent/go-service/pkg/recogtarget/`

Pipeline 里常见两种「数字 / 文本来源」：

1. 纯 `OCR` 节点 —— `RunRecognition` 的 detail 本身就是 OCR 结果。
2. `And` 节点 —— detail 是 `CombinedResult`，真正要用的是 `box_index` 指向的那一项（往往是 OCR）。

业务代码若自己去翻 `CombinedResult`，很容易和扁平写法 / v2 写法、嵌套 And 名引用对不上。**凡是「跑某个识别节点，再取 OCR 文本或框」的逻辑，都应走本包。**

### 它解决什么

- 兼容扁平与 v2 节点 JSON：
    - 扁平：`"recognition":"And","all_of":[...],"box_index":n`
    - v2：`"recognition":{"type":"And","param":{"all_of":[...],"box_index":n}}`
- 按节点原生 `box_index` 从 `CombinedResult` 取子结果。
- 子项若仍是 And 节点名引用，会沿 `box_index` 链继续下钻（环路则报错）。

### 常用 API

| 函数 | 用途 |
| ---------------------- | ------------------------------------------------------------ |
| `ParseNodeJSON` | 解析节点 JSON → `Fields{Type, AllOf, BoxIndex}` |
| `ResolveAndBoxIndex` | 判断是否为 And，并返回合法 `box_index` |
| `SelectDetail` | **首选**：给定 `ctx` + 节点名 + detail，选出目标子结果（支持嵌套） |
| `SelectDetailFromJSON` | 已有节点 JSON 时选一层（嵌套 And 请用 `SelectDetail`） |
| `SelectedDetail` | 已知索引时直接取 `CombinedResult[i]` |
| `EffectiveType` | 沿 And 链解析「有效识别类型」（如最终是 `OCR`） |

### 推荐写法

```go
import (
    "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/ocrnum"
    "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
)

detail, err := ctx.RunRecognition(nodeName, arg.Img)
if err != nil {
    return 0, err
}

selected, err := recogtarget.SelectDetail(ctx, nodeName, detail)
if err != nil {
    return 0, err
}

// 数字：交给 ocrnum；文本 / Box：直接读 selected
return ocrnum.Extract(selected)
```

参考实现：`common/expressionrecognition`（取数值）、`common/focusocr`（取 OCR 文本再 `maafocus.Print`）。

### 不要做的事

- 不要手写 `detail.CombinedResult[0]` 然后假设永远是 OCR。
- 不要为「OCR 或 And→OCR」再新造一套解析；扩展请改 `recogtarget`。
- 不要用业务自定义的「假 box_index」覆盖节点原生字段；解包语义与 Pipeline 节点定义保持一致。

---

## `boolexpr`：条件计算

路径：`agent/go-service/pkg/boolexpr/`

把「带占位符的表达式字符串」变成可求值的整型 / 布尔表达式。Pipeline 侧的 [`ExpressionRecognition`](./custom.md#expressionrecognition) 与 IMS R1 `ItemQuantitySatisfied` 都建立在它上面：前者占位符是识别节点名，后者是物品 ID。

### 两步流程

1. **`ResolvePlaceholders(expr, resolve)`**  
   用正则匹配 `{name}`，调用 `resolve(name) (int, error)` 得到整数，替换进表达式，并返回 `map[string]int` 便于打日志。
2. **`Evaluate(resolved)`**  
   用 Go 标准库 `go/parser` 解析 AST，在整型 / 布尔上求值。识别是否命中时，调用方必须断言结果为 `bool`。

### 支持的运算

| 类别 | 运算符 |
| ---- | -------------------------- |
| 算术 | `+` `-` `*` `/` `%` |
| 比较 | `<` `<=` `>` `>=` `==` `!=` |
| 逻辑 | `&&` `\|\|` `!` |
| 分组 | `(...)` |

字面量超出平台 `int` 范围时会钳制到 `IntMax` / `IntMin` 并打 warn，求值继续而不是直接失败（与 `ocrnum` 溢出策略一致）。

### 推荐写法

```go
import "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/boolexpr"

resolved, values, err := boolexpr.ResolvePlaceholders(
    `{CurrentCredit}-{RefreshCost}<400`,
    func(name string) (int, error) {
        // 节点名 → OCR 整数；或物品 ID → 缓存数量
        return lookup(name)
    },
)
if err != nil {
    return false, err
}

result, err := boolexpr.Evaluate(resolved)
if err != nil {
    return false, err
}
matched, ok := result.(bool)
if !ok {
    return false, fmt.Errorf("expression must evaluate to bool")
}
_ = values // 打日志用
return matched, nil
```

### 和 Pipeline 的分工

| 需求 | 用什么 |
| -------------------------------- | ------------------------------------------------------------ |
| 多个 OCR 数值比大小 / 加减后判断 | Pipeline 节点 + `ExpressionRecognition`（内部已用本包） |
| IMS 缓存数量是否满足 | IMS R1 `ItemQuantitySatisfied`（占位符是物品 ID，不是节点名） |
| Go 里自己算一段同类表达式 | 直接调 `boolexpr`，不要再嵌一套表达式解析器 |

---

## `ocrnum`：OCR 数值解析

路径：`agent/go-service/pkg/ocrnum/`

把 OCR 文本里的数量读成 `int`：

- 英文量级：`k` / `m` / `b`（大小写不敏感）
- 中文 / 韩文：`万` `萬` `만`、`亿` `億` `억`
- 小数与单个千分位逗号（如 `12,345`）

| 函数 | 用途 |
| --------- | -------------------------------- |
| `Parse` | 纯文本 → `int` |
| `Extract` | 从 `RecognitionDetail` 取 OCR 再 `Parse` |

典型链路：`RunRecognition` → `recogtarget.SelectDetail` → `ocrnum.Extract`。

---

## 其它高复用包（简表 + 用法要点）

### `jsonclean`：JSONC 清洗

路径：`pkg/jsonclean/`

仓库里大量配置是 **JSONC**（`//`、`/* */`、尾逗号、可选 BOM）。`encoding/json` 吃不下时：

```go
json.Unmarshal(jsonclean.Clean(raw), &out)
```

行号尽量保留（注释行用换行占位），方便报错定位。几乎所有「读项目 JSON 配置」都应先过一遍。

### `pienv`：Project Interface 环境

路径：`pkg/pienv/`

启动时 Client 会注入 `PI_*`（见 Project Interface v2.11）。`Init()` / `Get()` 解析为单例：

- `ClientLanguage()` → 交给 `i18n`
- `ControllerType()` / `ControllerName()` → 区分 Win32 / Adb 等
- `ControllerKind()` / `NormalizeControllerKind()` / `IsAdbLikeControllerType()` → 归一化后的控制器类别（`adb` / `playcover` / `native_android` / `win32` / `macos` / `linux` / `gamepad`），大小写、`play_cover` 之类的别名都在这里消化
- `ResolveControllerKind(ctrl)` → 归一化类别的兜底版：PI_CONTROLLER 缺失或类型未知时改用 `controller.GetInfo()` 判定。PI 协议允许 Client 省略不可用的变量，所以**不能假定 PI_CONTROLLER 一定存在**
- `ResourceName()`、版本号等

不要自己再 `os.Getenv("PI_...")` 散落解析。`fsutil` 为了在日志初始化前确定输出目录，仅在包初始化时读取 `pienv.EnvUserDataDir`，不触发 `pienv` 的日志输出。

判断控制器类型优先用 `ControllerType()`，比较时走 `ControllerKind()` / `NormalizeControllerKind()`（不要各自 `ToLower` 拼字符串）。需要兼容「Client 省略 `PI_CONTROLLER`」时用 `ResolveControllerKind(ctrl)`——`ctrl` 必须是本回调里已经取得并向下传递的那个，不要为了判断类型再 `GetController()`：同一回调里每多取一次 controller，之前拿到的那个就会失效（见[编码规范 · 回调里的句柄怎么用](./coding-standards.md#回调里的句柄怎么用)）。ADB、PlayCover（含别名 `play_cover`）与 Android 原生共用「触控 + 移动端 UI」分支时，用 `IsAdbLikeControllerType()` 判断。

### `resource`：资源文件定位与读取

路径：`pkg/resource/`

- `FindResource` / `ReadResource` / `ReadJsonResource`（内部已 `jsonclean`）
- 解析规则只有一条：绝对路径直通，相对路径拼到安装根目录。没有多基准、向上查找或兜底
- `BasePath()` 返回 MaaFramework 实际加载的 bundle 路径，仅供日志与诊断，不参与查找

读商品表、据点数据等时用本包，不要写死 `install/...` 绝对路径。

### `fsutil`：路径基准与原子写文件

路径：`pkg/fsutil/`

项目路径只有两个基准，彼此独立：

| 基准 | 由什么决定 | 放什么 |
| --- | --- | --- |
| **安装根目录** | 进程启动时的工作目录（宿主以安装根作为 agent 的 CWD） | 随包发布的只读内容：`resource/`、`data/`、`locales/`、`maafw/` |
| **用户数据目录** | `PI_USER_DATA_DIR`，未注入时即安装根目录 | 可写状态：`config/`、`debug/`、导出的文件 |

`PI_USER_DATA_DIR` 必须是绝对路径，不要求包含项目资源；「未注入时等于安装根」就是协议的默认便携布局。

| 函数 | 用途 |
| --- | --- |
| `InstallDir()` | 返回启动时捕获的安装根目录及捕获错误；`main` 启动期检查一次，失败即退出 |
| `InstallPath(parts...)` | 把相对路径拼到安装根目录下，返回绝对路径 |
| `UserDataDir()` | 返回用户数据目录及解析错误；`main` 在初始化日志前检查，非法相对路径会终止启动 |
| `UserDataPath(parts...)` | 把相对路径拼到用户数据目录下，返回绝对路径 |

```go
record := fsutil.UserDataPath("debug", "record", "IMS.json")
resource := fsutil.InstallPath("resource")
```

- 写文件、以及读回自己写出的文件，都走 `UserDataPath`，保证读写同一位置；不要再写 `filepath.Join("debug", ...)` 这类相对路径。
- 读随包发布的 `data/`、`locales/` 优先用上面的 `resource` 包，其余用 `InstallPath`；临时文件用系统临时目录。
- cpp-algo 侧一一对应：`common::InstallPath` / `common::UserDataPath`（`source/Common/paths.h`），共用文件（如 `debug/record/Ziplines.json`）因此天然对齐。
- MaaFW 动态库默认从安装根目录的 `maafw/` 加载，宿主可用 `MAAFW_BINARY_PATH` 覆盖。

**原子写**：`WriteFileAtomic(path, content, perm)`：同目录临时文件写完再 rename。适合 debug 落盘、可覆盖的缓存；**不保证掉电持久性**（不做目录 fsync）。

### `gamesetting`：游戏设置注册表

路径：`pkg/gamesetting/`

游戏的画面、语言等设置保存在注册表 `HKCU\Software\Hypergryph\Endfield`（国服、B 服）或 `HKCU\Software\Gryphline\Endfield`（国际服），本包负责读写这些值。

- `ApplyAll(region, Settings)`：一次写入显示模式 / 分辨率、语言、画质、帧率、AutoHDR，取值与 `LaunchGamePC` 选项的 case 名一致；需在游戏未运行时调用
- `SetRegion` / `ResolveRegion`：显式指定区服，或根据运行中 `Endfield.exe` 目录下的 SDK DLL 自动判定
- `GetXxx` / `SetXxx`：单项读写，不判定区服，沿用上次选定的注册表路径（默认国服）；要按当前区服读取，用 `IsVideoFullScreen`、`GetResolvedVideoResolutionWidth` / `GetResolvedVideoResolutionHeight`
- `IsAutoHDREnabled` / `ApplyAutoHDR`：读写 Windows 对 `Endfield.exe` 的自动 HDR 设置（`HKCU\Software\Microsoft\DirectX\UserGpuPreferences`），HDR 检查用前者
- `FindLauncherInstallDir(uninstallKey)`：从卸载项读取启动器安装目录

注册表读写仅 Windows 有效：其他平台上多数函数返回 `ErrUnsupported`，`Apply` 返回 `false`，`IsAutoHDREnabled` 视为未开启。

### `levenshtein`：编辑距离

路径：`pkg/levenshtein/`

`Distance(a, b string) int`，按 **rune** 比较，适合中日韩 OCR 噪声下的名称近似匹配。阈值由业务自行决定。

### `iconrecognition` / `iconqty`

| 包 | 职责 |
| ----------------- | ------------------------------------------------------------ |
| `iconrecognition` | `Params` / `Detail` / `Match` / `GridType` 等公共结构，**禁止业务包再声明一份** |
| `iconqty` | 在格子上跑 IconRecognition，再按 `cell_box` OCR 数量（IMS 默认 ROI / 过滤器） |

详细协议与 Pipeline 用法见 [IconRecognition](./components/icon-recognition.md)、[IMS](./components/ims.md)。

### `characterrecognition`

路径：`pkg/characterrecognition/`

提供 `CharacterRecognition` 的 `Params`、`GridType`、`Match`、`Detail` 和结果解析接口。通过 `NewParams` 构造参数，使用 `NewRecognitionDetail` 封装框架识别结果。详细调用方式见 [CharacterRecognition](./components/character-recognition.md#go-service-调用)。

### `openurl`：用默认程序打开链接

路径：`pkg/openurl/`

`Open(url)` 交给系统默认的协议处理程序打开链接，只负责发起，不等待目标程序退出。Windows 上直接调用 `ShellExecuteW`，不经过 `cmd` / `rundll32`，所以 agent 进程的 `PATH` 异常时也能打开，链接里的 `&` 等字符也不会被命令行解析；macOS 用 `/usr/bin/open`，其他平台用 `xdg-open`。

要打开链接时用本包，不要在业务侧自己 `exec.Command("cmd", "/c", "start", ...)`。

### `parentwatch`：父进程监视

路径：`pkg/parentwatch/`

仅在 `main` 启动时 `Start()` 一次：父进程退出则 `os.Exit(0)`，防止 MaaAgentServer 变孤儿。业务包不要依赖它。

### `processutil`：进程查询

路径：`pkg/processutil/`

`IsRunning(name) (bool, error)` 按进程名查找当前进程列表（忽略大小写，使用 `gopsutil`），枚举失败时返回错误。需要判断某进程是否正在运行时统一用本包，不要在业务侧再遍历 `process.Processes()`。

---

## 选型速查

| 我想…… | 用 |
| -------------------------------------------- | -------------------------------- |
| 按当前语言提示用户 | `i18n` + `maafocus` |
| 跑识别节点后取 And 里真正的 OCR / Box | `recogtarget` |
| OCR 文本变整数 | `ocrnum` |
| `{A}+{B}<100` 这类条件 | Pipeline → `ExpressionRecognition`；Go 内 → `boolexpr` |
| 读带注释的 JSON 配置 | `jsonclean`（或经 `resource.ReadJsonResource`） |
| 区分 Adb / Win32 | `pienv.ResolveControllerKind(ctrl)` + `IsAdbLikeControllerType()` |
| 扫背包格子并读数量 | `iconrecognition` + `iconqty` |
| 读随包发布的 `data/`、`locales/` | `resource.ReadResource` / `fsutil.InstallPath` |
| 决定日志 / 记录 / 导出文件写到哪 | `fsutil.UserDataPath` |
| 写文件不留半截内容 | `fsutil.WriteFileAtomic` |
| 用默认浏览器 / 协议处理程序打开链接 | `openurl.Open` |
| 判断某个进程是否正在运行 | `processutil.IsRunning` |

## 相关文档

- [Custom 动作与识别](./custom.md)（`ExpressionRecognition`、`FocusOCRAction` 等）
- [编码规范 · Go Service](./coding-standards.md#go-service-规范)
- [组件指南](./components-guide.md)
- [IconRecognition](./components/icon-recognition.md)
- [CharacterRecognition](./components/character-recognition.md)
- [IMS](./components/ims.md)
