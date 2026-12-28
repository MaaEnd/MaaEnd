# MaaEnd Developer Documentation

This directory contains all the developer documentation for the MaaEnd project.

## Reading Route

```mermaid
flowchart TD
    Start["I want to participate in MaaEnd development"] --> Basic["super-basic-introduction.md\nSuper Basic Introduction (Must-read for absolute beginners)"]
    Basic --> Tutorial["getting-started.md\nMVP Quick Start"]
    Tutorial --> Components["components-guide.md\nProject Architecture & Components"]
    Tutorial --> Tools["tools-and-debug.md\nTools & Debugging"]
    Tutorial --> Standards["coding-standards.md\nCoding Standards"]
    Components --> CB["common-buttons.md"]
    Components --> SI["in-scene.md"]
    Components --> SM["scene-manager.md"]
    Components --> CU["custom.md"]
    Components --> Gopkg["go-service-pkg.md"]
    Components --> Comps["components/*.md"]
    Tools --> NT["node-testing.md"]
```

It is recommended to read in the following order:

1. If you are a complete beginner and feel lost when you see `git clone` or `pnpm install` → `super-basic-introduction.md`
2. Set up the environment, get it running, and make a change → `getting-started.md`
3. Understand the project architecture and reusable nodes → `components-guide.md`
4. Master development tools and debugging workflow → `tools-and-debug.md`
5. Consult coding standards → `coding-standards.md`
6. When you need to write test sets → `node-testing.md`
7. When writing Go Custom components / reusing the utility packages → `custom.md`, `go-service-pkg.md`
8. When using a specific advanced component → refer to the corresponding documentation under `components/`
9. When maintaining a specific task → refer to the corresponding documentation under `tasks/`

> [!WARNING]
> **You must read the [Contributing Guide](../../../CONTRIBUTING.en.md) and the [Coding Standards](./coding-standards.md) before submitting any code.**
> PRs that do not comply with the standards will be rejected outright.

## Documentation Index

### Tier 1 — Quick Start

| Document | Description |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| [Ultra Basic Getting Started Guide](./super-basic-introduction.md) | For absolute beginners: what are Git, Terminal, VS Code, JSON, and how to use them |
| [Quick Start](./getting-started.md) | Set up environment, run the program, make your first change and PR within 10 minutes |

### Tier 2 — Reference Manual

| Document | Description |
| ----------------------------------------------------------------- | --------------------------------------------------------------------------- |
| [DeepWiki — MaaEnd](https://deepwiki.com/MaaEnd/MaaEnd) | Online project documentation overview with AI |
| [Component Guide](./components-guide.md) | Project architecture, where to make changes, reusable node directory |
| [Tools & Debugging](./tools-and-debug.md) | Development tools list, common debugging entry points, community group info |
| [Node Testing](./node-testing.md) | How to write and run node tests to verify stable recognition hits |
| [Android Build Environment Setup](./android-build-env.md) | Installing JDK / Android SDK / NDK / CMake and setting environment variables (for the build steps, see `Android/README.md`) |
| [Go Service `pkg/` Shared Packages](./go-service-pkg.md) | Common utilities such as And unwrapping, condition evaluation, OCR numbers, i18n / focus / resource reading |
| [Pipeline Protocol](https://maafw.com/docs/3.1-PipelineProtocol/) | Full text of MaaFramework official Pipeline protocol |
| [Release Process](./release-process.md) | Release cycle, branch model, where to submit PRs, automation details |

### Tier 3 — Standards & Constraints

| Document | Description |
| --------------------------------------------------------- | ------------------------------------------------------------------------ |
| [**Coding Standards (Must-read)**](./coding-standards.md) | Pipeline / Go / Cpp coding rules, pre-submission checks, common pitfalls |

### Pipeline Basic Components

The most commonly used reusable nodes in daily development. All Pipeline developers are advised to consult these during development for reuse.

| Document | Description |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| [Common Buttons](./common-buttons.md) | White/yellow confirm, cancel, close, teleport and other common button nodes |
| [InScene Recognition](./in-scene.md) | Universal scene recognition, determines the current screen's scene |
| [SceneManager Navigation](./scene-manager.md) | Universal navigation mechanism, automatically navigate/teleport from any interface to target scene/UI |
| [Custom Actions & Recognition](./custom.md) | Common Custom nodes like SubTask, ClearHitCount, ExpressionRecognition, etc. |

### Advanced Component Reference (`components/`)

Consult as needed. Only required when using the corresponding component.

| Document | Description |
| ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| [AutoDelivery](./components/auto-delivery.md) | A single entry handles depot pickup and delivery at the destination, and provides stage exit anchors |
| [AutoFight](./components/auto-fight.md) | In-battle automation module, automatically performs basic attacks, skills, link skills, etc. |
| [CharacterController](./components/character-controller.md) | Character view rotation, movement, and automatic movement towards target |
| [BetterSliding](./components/better-sliding.md) | Common custom action for adjusting discrete quantity sliders by target value |
| [RecoGrid / GridTracker / EssenceGrid](./components/recogrid-engine.md) | Layered architecture of single-frame grid recognition, cross-frame tracking, and the Essence business instance |
| [MapLocator](./components/map-locator.md) | AI + CV based minimap positioning system, outputs region, coordinates, and orientation |
| [MapNavigator](./components/map-navigator.md) | Path navigation Action, supports record-free target-based pathfinding and GUI recording |
| [WorldMap](./components/world-map.md) | World map coordinate recognition, confirms the icon at a base map coordinate and hands back its screen position |
| [IMS (Item Management System)](./components/ims.md) | Cultivation-item cache: A2 sync / A1 delta / A3 add / A4 set, R1 quantity gate / R2 readiness gate |
| [CaptureUid](./components/capture-uid.md) | Generic UID acquisition and caching; outputs a hash (default), masked, or raw UID per `output_type` |
| [IconRecognition](./components/icon-recognition.md) | C++ Custom Recognition that locates and classifies item icons inside a known screen and ROI |
| [CharacterRecognition](./components/character-recognition.md) | C++ Custom Recognition that locates and classifies character portraits on known screens; ROI is optional and defaults to full screen |

### Task Maintenance Documents (`tasks/`)

Only required when maintaining the corresponding task.

| Document | Description |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| [AutoStockpile](./tasks/auto-stockpile-maintain.md) | Product templates, product mapping, price thresholds, and region extension maintenance |
| [AutoStockStaple](./tasks/auto-stockstaple-maintain.md) | Regular expression initialization, product recognition chain, quantity control |
| [DijiangRewards](./tasks/dijiang-rewards-maintain.md) | Main flow, stage responsibilities, and interface option override logic |
| [CreditShopping](./tasks/credit-shopping-maintain.md) | Purchase priority, credit-replenishment linkage, refresh strategy, and product extension |
| [EnvironmentMonitoring](./tasks/environment-monitoring-maintain.md) | Observation point route data, `pipeline-generate` automatic generation and new point integration process |
| [EssenceReserve](./tasks/essence-reserve-maintain.md) | Group filtering, inventory scans, scoring and selection, revisit checks and offline replay |
| [OutpostTrading](./tasks/outpost-trading-maintain.md) | Main flow, zmdmap compact game data sync, automatic operators, and dynamic selling-loop maintenance |
| [SeizeDeliveryJobs](./tasks/seize-delivery-jobs-maintain.md) | Data-driven endpoint generation, landmark-name maintenance, fallback text, and locale synchronization |
| [GiftOperator](./tasks/gift-operator-maintain.md) | Navigation pathfinding, contact operator selection, gift giving/receiving branches, and operator extension maintenance |
| [DeliveryJobs](./tasks/delivery-jobs-maintain.md) | Depot node handling modes, anchor landing rules, bid branches, and cargo packing priority maintenance |

### Third-Party Protocol Documents (`protocol/`)

Define the format specifications for files written by MaaEnd, for reliable reading by external tools (data analysis panels, web frontends, etc.).

| Document | Description |
| --------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| [AutoStockpile Daily Price Record](../protocol/autostockpile-daily-storage/protocol.md) | `ElasticGoodsPrices.json` file format, path parsing, and writing rules |

## Quick Jump

| I want to... | Where to look |
| ----------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| I'm a complete beginner, I don't understand the terminology | [super-basic-introduction.md](./super-basic-introduction.md) |
| Participate for the first time, starting from scratch | [getting-started.md](./getting-started.md) |
| Understand the project architecture | [components-guide.md](./components-guide.md) |
| Modify Pipeline nodes | [components-guide.md](./components-guide.md) → [common-buttons.md](./common-buttons.md) / [in-scene.md](./in-scene.md) / [scene-manager.md](./scene-manager.md) |
| Write or debug Go Service | [components-guide.md](./components-guide.md) → [custom.md](./custom.md) → [go-service-pkg.md](./go-service-pkg.md) |
| Consult coding standards | [coding-standards.md](./coding-standards.md) |
| Prepare the Android build environment (before building an APK) | [android-build-env.md](./android-build-env.md) |
| Release / Submit PR, which branch to target | [release-process.md](./release-process.md) |

## Communication

Development QQ Group: [1072587329](https://qm.qq.com/q/EyirQpBiW4) (A working group, welcome to join and develop together, but user issues are not handled here)

## Chinese and English Docs

`docs/en_us` mirrors `docs/zh_cn` path for path, and both are maintained by hand. When you add or change a document, update both languages in the same PR.
